package store

import (
	"bytes"
	"fmt"
	"log/slog"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"gopkg.in/yaml.v3"

	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// mixedRepo is a repository of a few thousand files of many kinds, with
// files that do not decode, files with strings written wrong and records of
// the same id in two months among them.
func mixedRepo(t testing.TB) *Store {
	t.Helper()
	s := openTemp(t)
	c := changer{r: newRand(7), s: s}
	for range 30 {
		if err := s.Apply("t", "seed", c.change()); err != nil {
			t.Fatal(err)
		}
	}
	damaged, err := yaml.Marshal(model.MailThread{Subject: "Offer", Messages: []model.MailMessage{{BodyHTML: "\n<html>\n  <p>Hi</p>\n</html>\n"}}})
	if err != nil {
		t.Fatal(err)
	}
	var files []gitstore.FileWrite
	add := func(name, data string) { files = append(files, gitstore.FileWrite{Path: name, Data: []byte(data)}) }
	for i := range 2500 {
		month := fmt.Sprintf("2026/%02d", 1+i%12)
		// Equal names: their order is the tree's.
		add(fmt.Sprintf("companies/c%05d.yaml", i), fmt.Sprintf("name: Same %d\n", i%7))
		add(fmt.Sprintf("activities/%s/a%05d.yaml", month, i), fmt.Sprintf("subject: Call %d\n", i))
		add(fmt.Sprintf("notes/%s/n%05d.yaml", month, i%2000), fmt.Sprintf("body: Note %d\n", i))
		switch {
		case i%97 == 0:
			add(fmt.Sprintf("people/p%05d.yaml", i), "name: [unclosed\n")
			add(fmt.Sprintf("assistant/u%05d/chat.yaml", i), "a: {\n")
			add(fmt.Sprintf("content/tasks/t%05d.yaml", i), "- not\n- a task\n")
			add(fmt.Sprintf("templates/t%05d.md", i), "---\nname: [\n---\ntext\n")
		case i%89 == 0:
			add(fmt.Sprintf("mail/%s/m%05d.yaml", month, i), string(damaged))
		}
	}
	add("crm/senders.yaml", "senders: 5\n")
	add("deals/README.txt", "not a record")
	add("elsewhere/x.yaml", "a: [\n")
	// Past the check of what is written, as a person's own git would.
	if _, err := s.repo.Commit(gitstore.Action{Name: "hand", Summary: "by hand"}, files); err != nil {
		t.Fatal(err)
	}
	return s
}

// loadInOrder is load with every file decoded where it is read.
func loadInOrder(t testing.TB, s *Store) *loaded {
	t.Helper()
	c, err := s.repo.CommitObject(s.repo.Head())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	l := newLoaded()
	if err := walkRecords(tree, func(f *rawFile) {
		f.decode()
		l.add(f)
	}); err != nil {
		t.Fatal(err)
	}
	l.finish()
	return l
}

// logged runs f and returns what it logged, without the times.
func logged(f func()) string {
	var b bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}})))
	f()
	return b.String()
}

// Whatever the number of processors, a load gives the same records in the
// same order, the same errors and the same log as decoding one file after
// another.
func TestALoadIsTheSameOnAnyNumberOfProcessors(t *testing.T) {
	s := mixedRepo(t)
	var want *loaded
	wantLog := logged(func() { want = loadInOrder(t, s) })
	if len(want.broken) < 100 || len(want.damaged) < 20 || !strings.Contains(wantLog, "crm/senders.yaml") {
		t.Fatalf("the repository is too good: %d broken, %d damaged", len(want.broken), len(want.damaged))
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(0))
	for _, n := range []int{1, 2, 3, 8, 32} {
		runtime.GOMAXPROCS(n)
		var got *loaded
		gotLog := logged(func() {
			var err error
			if got, err = load(s.repo, nil); err != nil {
				t.Fatal(err)
			}
		})
		if gotLog != wantLog {
			t.Errorf("%d processors: another log", n)
		}
		// The one thing load adds to it: the day of the rates.
		if len(got.data.Settings.FXDates) == 0 {
			t.Errorf("%d processors: the rates have no days", n)
		}
		got.data.Settings, got.settingsRun = want.data.Settings, nil
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%d processors: another result; %s", n, diff(got.canon(t), want.canon(t)))
		}
	}
}

// However slow the decoding, only so many files are read ahead of it.
func TestALoadReadsAheadOnlySoFar(t *testing.T) {
	const n = 3
	l := newLoaded()
	d := newDecoders(l, n)
	defer d.stop()
	big := bytes.Repeat([]byte("a"), chunkBytes/4)
	for i := range 2000 {
		f := &rawFile{name: fmt.Sprintf("elsewhere/%04d.txt", i), top: "elsewhere"}
		if i%2 == 0 {
			f.raw = big
		}
		d.add(f)
		held := 0
		for _, c := range append(slices.Clone(d.waiting), d.next) {
			if c != nil {
				held += c.bytes
			}
		}
		if len(d.waiting) > 2*n || held > (2*n+1)*(chunkBytes+len(big)) {
			t.Fatalf("after file %d: %d chunks of %d bytes wait", i, len(d.waiting), held)
		}
	}
	d.finish()
	if len(d.waiting) != 0 || d.next != nil {
		t.Fatal("finish left files behind")
	}
}

// A load that cannot read a directory is an error and leaves no decoder
// running.
func TestAFailedLoadStopsItsDecoders(t *testing.T) {
	s := mixedRepo(t)
	c, err := s.repo.CommitObject(s.repo.Head())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	e, err := tree.FindEntry("people")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.Storer().(interface{ DeleteLooseObject(h plumbing.Hash) error }).DeleteLooseObject(e.Hash); err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	for range 20 {
		if _, err := load(s.repo, nil); err == nil || !strings.Contains(err.Error(), "people") {
			t.Fatalf("a load without a directory: %v", err)
		}
	}
	for range 100 {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d goroutines, were %d", runtime.NumGoroutine(), before)
}
