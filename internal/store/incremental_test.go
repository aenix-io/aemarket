package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"

	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The cache after a write is changed in place of being read again. The test
// here makes random writes to every kind of record and compares the cache
// after each with a load of the whole repository. The kinds are found by
// reflection, so a new one is under the test at once.

func openTemp(t testing.TB) *Store {
	t.Helper()
	remote := filepath.Join(t.TempDir(), "sales.git")
	if _, err := git.PlainInit(remote, true); err != nil {
		t.Fatal(err)
	}
	return openClone(t, filepath.Join(t.TempDir(), "clone"), remote)
}

func openClone(t testing.TB, dir, remote string) *Store {
	t.Helper()
	s, err := Open(context.Background(), dir, gitstore.Remote{URL: remote},
		gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// tree is a value as maps and lists, without what is empty: a list that is
// nil and one of no elements read the same from a file.
func tree(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return tree(v.Elem())
	case reflect.Struct:
		out := map[string]any{}
		for i := range v.NumField() {
			if x := tree(v.Field(i)); x != nil {
				out[v.Type().Field(i).Name] = x
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		for _, k := range v.MapKeys() {
			out[fmt.Sprint(k)] = tree(v.MapIndex(k))
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return nil
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = tree(v.Index(i))
		}
		return out
	}
	if v.IsZero() {
		return nil
	}
	return fmt.Sprint(v)
}

// canon is every record list of a dataset, by kind, as sorted JSON lines:
// a write adds a record at the end, a load sorts.
func canon(t testing.TB, vs ...any) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	var walk func(name string, v reflect.Value)
	walk = func(name string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				walk(name+"."+v.Type().Field(i).Name, v.Field(i))
			}
		case reflect.Slice:
			for i := range v.Len() {
				out[name] = append(out[name], line(t, v.Index(i)))
			}
			sort.Strings(out[name])
		default:
			if l := line(t, v); l != "null" {
				out[name] = []string{l}
			}
		}
	}
	for _, v := range vs {
		walk(reflect.TypeOf(v).Name(), reflect.ValueOf(v))
	}
	return out
}

func line(t testing.TB, v reflect.Value) string {
	t.Helper()
	b, err := json.Marshal(tree(v))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type pathIndex struct{ Paths map[string]string }

func (s *Store) canon(t testing.TB) map[string][]string {
	return canon(t, s.data, s.content, s.publish, s.crmExtra, pathIndex{s.paths})
}

func (l *loaded) canon(t testing.TB) map[string][]string {
	return canon(t, l.data, l.content, l.publish, l.extra, pathIndex{l.paths})
}

func diff(got, want map[string][]string) string {
	names := map[string]bool{}
	for k := range got {
		names[k] = true
	}
	for k := range want {
		names[k] = true
	}
	var out strings.Builder
	for k := range names {
		if !reflect.DeepEqual(got[k], want[k]) {
			fmt.Fprintf(&out, "%s:\n  have %s\n  want %s\n", k, strings.Join(got[k], "\n       "), strings.Join(want[k], "\n       "))
		}
	}
	return out.String()
}

// changer makes random changes over a small set of ids per kind, so that
// creates, edits, deletes and deletes of what is not there all happen.
type changer struct {
	r *rand.Rand
	s *Store
}

const idsPerKind = 6

func (c changer) id(kind string) string {
	return fmt.Sprintf("%s-%d", strings.ToLower(kind), c.r.Intn(idsPerKind))
}

func (c changer) day() string {
	return fmt.Sprintf("2026-%02d-%02dT10:00:00Z", 1+c.r.Intn(12), 1+c.r.Intn(28))
}

// record fills a record of a kind: its id, the day it is filed under or
// ordered by, the record it belongs to, its stage and some text. A record
// put again with another of these is a move.
func (c changer) record(kind string, v reflect.Value) {
	for name, val := range map[string]string{
		"At": c.day(), "CreatedAt": c.day(), "UpdatedAt": c.day(), "Due": c.day()[:10], "Date": c.day()[:10], "ScheduledAt": c.day(),
		"CompanyID": c.id("Companies"), "PersonID": c.id("People"), "DealID": c.id("Deals"), "StageID": c.id("stage"), "PipelineID": c.id("pipeline"),
		"Name": c.id("name"), "Title": c.id("title"), "Subject": c.id("subject"), "Email": c.id("mail") + "@acme.example",
		"Notes": c.id("notes") + "\nsecond line\n", "Note": c.id("note"), "Body": c.id("body") + "\n", "Login": c.id("login"),
	} {
		if f := v.FieldByName(name); f.IsValid() && f.Kind() == reflect.String && c.r.Intn(4) > 0 {
			f.SetString(val)
		}
	}
	id := "ID"
	if !v.FieldByName(id).IsValid() {
		id = "CompanyID" // a sequence is its company's
	}
	v.FieldByName(id).SetString(c.id(kind))
}

// fill puts into the lists of a change, by the names of its fields: X takes
// records, DeleteX ids. some says which kinds take part.
func (c changer) fill(ch reflect.Value, some func() bool, most int) {
	for i := range ch.NumField() {
		f, kind := ch.Field(i), ch.Type().Field(i).Name
		if f.Kind() != reflect.Slice || strings.HasPrefix(kind, "Delete") || !recordType(f.Type().Elem()) || !some() {
			continue
		}
		put := map[string]bool{}
		for range 1 + c.r.Intn(most) {
			x := reflect.New(f.Type().Elem()).Elem()
			c.record(kind, x)
			// The records of one change are distinct: a touch, signal, credit,
			// post or browser job that is new and put twice under two dates
			// makes two files.
			if put[idOf(x)] {
				continue
			}
			put[idOf(x)] = true
			f.Set(reflect.Append(f, x))
		}
		// One change does not put and delete the same record.
		if del := ch.FieldByName("Delete" + kind); del.IsValid() && c.r.Intn(2) == 0 {
			if id := c.id(kind); !put[id] {
				del.Set(reflect.Append(del, reflect.ValueOf(id)))
			}
			if c.r.Intn(3) == 0 {
				f.SetZero() // only the delete
			}
		}
	}
}

func recordType(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	if _, ok := t.FieldByName("ID"); ok {
		return true
	}
	return t == reflect.TypeFor[model.Sequence]()
}

func idOf(v reflect.Value) string {
	if f := v.FieldByName("ID"); f.IsValid() {
		return f.String()
	}
	return v.FieldByName("CompanyID").String()
}

func (c changer) change() Change {
	var ch Change
	some, most := func() bool { return c.r.Intn(12) == 0 }, 1
	if c.r.Intn(4) == 0 { // a batch
		some, most = func() bool { return c.r.Intn(2) == 0 }, 5
	}
	for _, part := range []any{&ch, &ch.CRM, &ch.Publish, &ch.ContentSection} {
		c.fill(reflect.ValueOf(part).Elem(), some, most)
	}
	if some() {
		st := model.DefaultSettings()
		st.StaleDays = 1 + c.r.Intn(30)
		st.FXDates = map[string]string{"EUR": "2026-01-01", "GBP": "2026-01-01", "CHF": "2026-01-01"}
		ch.Settings = &st
	}
	if some() {
		ch.CRM.Pipelines = &[]model.Pipeline{{ID: c.id("pipeline"), Name: c.id("name")}}
	}
	if some() {
		ch.CRM.Duplicates = &[]model.Duplicate{{Kind: "company"}}
	}
	if some() {
		ch.CRM.EditSuppressions = func(xs []model.Suppression) []model.Suppression {
			return append(xs, model.Suppression{Email: c.id("mail") + "@acme.example"})
		}
	}
	deleted := map[string]bool{}
	for _, id := range append(ch.CRM.DeleteCampaigns, ch.ContentSection.DeleteArticles...) {
		deleted[id] = true
	}
	// Recipients and texts belong to a record that is there and stays.
	for _, x := range c.s.data.CRM.Campaigns {
		if deleted[x.ID] || !some() {
			continue
		}
		res := CampaignResults{CampaignID: x.ID}
		for range 1 + c.r.Intn(3) {
			res.Results = append(res.Results, model.RecipientResult{Email: c.id("rcpt") + "@acme.example", PersonID: c.id("People")})
		}
		if gone := c.id("rcpt") + "@acme.example"; c.r.Intn(3) == 0 {
			res.Remove = []string{gone}
		}
		ch.CRM.CampaignResults = append(ch.CRM.CampaignResults, res)
	}
	for _, a := range c.s.content.Articles {
		if deleted[a.ID] || !some() {
			continue
		}
		ch.ContentSection.Texts = append(ch.ContentSection.Texts,
			TextWrite{ArticleID: a.ID, Lang: []string{"en", "ru"}[c.r.Intn(2)], Text: c.id("text") + "\n", Delete: c.r.Intn(4) == 0})
	}
	return ch
}

func TestTheCacheAfterRandomWritesIsWhatALoadReads(t *testing.T) {
	seeds, steps := 3, 40
	// A longer search than every run needs: STORE_TEST_SEEDS=100.
	if n, err := strconv.Atoi(os.Getenv("STORE_TEST_SEEDS")); err == nil {
		seeds = n
	}
	seen := map[string]bool{}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			s := openTemp(t)
			c := changer{r: rand.New(rand.NewSource(int64(seed))), s: s}
			for step := range steps {
				ch := c.change()
				if ch.empty() {
					continue
				}
				// What a reader without a copy still holds (UpdateTx).
				held := s.data
				before := canon(t, held)
				version := s.Version()
				if err := s.Apply("t", fmt.Sprintf("step %d", step), ch); err != nil {
					t.Fatalf("step %d: %v", step, err)
				}
				if s.Version() == version {
					t.Fatalf("step %d: the version stayed at %d", step, version)
				}
				if d := diff(canon(t, held), before); d != "" {
					t.Fatalf("step %d changed the lists read before it:\n%s", step, d)
				}
				l, err := load(s.repo, nil)
				if err != nil {
					t.Fatal(err)
				}
				if len(l.broken) > 0 {
					t.Fatalf("step %d: %+v", step, l.broken)
				}
				got := s.canon(t)
				for k := range got {
					seen[k] = true
				}
				if d := diff(got, l.canon(t)); d != "" {
					t.Fatalf("step %d: the cache is not what a load reads:\n%s", step, d)
				}
				// Go on from a loaded cache now and then: its lists are in
				// another order.
				if c.r.Intn(10) == 0 {
					if err := s.db.Reload(); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
	// Every list of records the cache has was written to.
	for _, v := range []any{model.Dataset{}, model.CRMData{}, ContentData{}, PublishData{}} {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			f := typ.Field(i)
			name := typ.Name() + "." + f.Name
			if typ == reflect.TypeFor[model.CRMData]() {
				name = "Dataset.CRM." + f.Name
			}
			if f.Type.Kind() == reflect.Slice && recordType(f.Type.Elem()) && !seen[name] && f.Name != "Accounts" && f.Name != "Views" && f.Name != "MailTemplates" && f.Name != "Senders" {
				t.Errorf("no write touched %s", name)
			}
		}
	}
}

// upsert on its own, with the cases a change of the service never makes.
func TestUpsert(t *testing.T) {
	type rec struct{ id, v string }
	id := func(r rec) string { return r.id }
	xs := []rec{{"a", "1"}, {"b", "1"}, {"a", "2"}, {"c", "1"}}
	if got := upsert(xs, nil, id, nil); &got[0] != &xs[0] || len(got) != len(xs) {
		t.Error("a change that does not touch the kind rebuilds its list")
	}
	for _, tc := range []struct {
		put  []rec
		drop []string
		want []rec
	}{
		{put: []rec{{"b", "2"}}, want: []rec{{"a", "1"}, {"b", "2"}, {"a", "2"}, {"c", "1"}}},
		{put: []rec{{"a", "3"}}, want: []rec{{"a", "1"}, {"b", "1"}, {"a", "3"}, {"c", "1"}}}, // the later of two
		{put: []rec{{"d", "1"}, {"d", "2"}}, want: append(xs[:4:4], rec{"d", "2"})},
		{drop: []string{"a", "x"}, want: []rec{{"b", "1"}, {"c", "1"}}},
		{put: []rec{{"c", "2"}}, drop: []string{"c"}, want: []rec{{"a", "1"}, {"b", "1"}, {"a", "2"}, {"c", "2"}}},
	} {
		if got := upsert(xs, tc.put, id, tc.drop); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("put %v, drop %v: %v, want %v", tc.put, tc.drop, got, tc.want)
		}
	}
	if xs[1].v != "1" || xs[2].v != "2" {
		t.Error("the list given was changed")
	}
}
