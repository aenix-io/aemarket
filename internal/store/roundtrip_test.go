package store_test

import (
	"errors"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// bodies are texts yaml.v3 writes wrong in a list.
var bodies = []string{"\n<html>\n  <p>Hi</p>\n</html>\n", "  indented\nthen not\n", "\ttab\nline", "\r\nwindows\r\n", "\n\n\n", "plain\ntext\n"}

func awkwardMail() model.MailThread {
	t := model.MailThread{ID: "01THREADTHREADTHREADTHREAD", Subject: "Offer", MailboxID: "mb1", At: "2026-12-01T10:00:00Z"}
	for _, b := range bodies {
		t.Messages = append(t.Messages, model.MailMessage{From: "anna@acme.com", At: "2026-12-01T10:00:00Z", BodyHTML: b, BodyText: b})
	}
	return t
}

// Records with awkward texts of every kind survive a restart.
func TestAwkwardTextsSurviveARestart(t *testing.T) {
	f := salestest.New(t)
	mail := awkwardMail()
	ch := store.Change{CRM: store.CRMChange{Mail: []model.MailThread{mail}}}
	for i, b := range bodies {
		id := string(rune('a' + i))
		ch.CRM.Notes = append(ch.CRM.Notes, model.Note{ID: "n" + id, Body: b, At: "2026-12-01T10:00:00Z"})
		ch.CRM.Submissions = append(ch.CRM.Submissions, model.Submission{ID: "s" + id, FormID: "f", At: "2026-12-01T10:00:00Z", Status: model.SubmissionNew,
			Answers: map[string]any{"abstract": b, "topics": []any{b}}})
		ch.People = append(ch.People, model.Person{ID: "p" + id, Name: "P" + id, Notes: b, Fields: map[string]any{"bio": b}})
	}
	if err := f.Store.Apply("tim", "awkward", ch); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Data()
	if err := f.Store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	st := salestest.OpenAt(t, f.Remote)
	if b, d := st.BrokenFiles(), st.DamagedFiles(); len(b)+len(d) != 0 {
		t.Fatalf("broken %+v, damaged %v", b, d)
	}
	after := st.Data()
	for i := range bodies {
		if after.CRM.Notes[i].Body != before.CRM.Notes[i].Body || !reflect.DeepEqual(after.CRM.Submissions[i].Answers, before.CRM.Submissions[i].Answers) ||
			after.People[i].Notes != before.People[i].Notes || after.CRM.Mail[0].Messages[i].BodyHTML != bodies[i] {
			t.Errorf("%q changed over a restart", bodies[i])
		}
	}
}

// A file that would not read back never becomes a commit.
func TestAFileThatDoesNotReadIsNotCommitted(t *testing.T) {
	f := salestest.New(t)
	head := f.Store.DB().Repo().Head()
	old, err := yaml.Marshal(awkwardMail())
	if err != nil {
		t.Fatal(err)
	}
	write := []gitstore.FileWrite{{Path: "mail/2026/12/x.yaml", Data: old}}
	if err := f.Store.DB().Commit("tim", "bad", write, nil); !errors.Is(err, yamlsafe.ErrRoundTrip) {
		t.Fatalf("a damaged file is refused: %v", err)
	}
	write[0].Data = []byte("a: [\n")
	if err := f.Store.WriteFiles("tim", "bad", write); err == nil {
		t.Fatal("a file that does not parse is refused")
	}
	if f.Store.DB().Repo().Head() != head {
		t.Fatal("a refused write makes no commit")
	}
	// An old version put back is repaired on the way.
	write[0].Data = old
	if err := f.Store.WriteFiles("tim", "restore", write); err != nil {
		t.Fatal(err)
	}
	if ms := f.Store.Data().CRM.Mail; len(ms) != 1 || ms[0].Messages[0].BodyHTML != bodies[0] || len(f.Store.DamagedFiles()) != 0 {
		t.Fatalf("restored: %+v", ms)
	}
}
