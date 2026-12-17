package pdimport

import (
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// TestMailThreadPrivacy: a thread keeps its Pipedrive owner and whether
// Pipedrive shared it; without shared_flag it is private.
func TestMailThreadPrivacy(t *testing.T) {
	d := loadFixture(t)
	for i := range d.MailThreads {
		switch d.MailThreads[i].ID {
		case 101:
			d.MailThreads[i].UserID, d.MailThreads[i].SharedFlag = 2, 0
		case 102:
			d.MailThreads[i].UserID, d.MailThreads[i].SharedFlag = 1, 1
		}
	}
	r, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	got := map[int][2]any{}
	for _, m := range r.Mail {
		got[m.PipedriveID] = [2]any{m.Owner, m.Shared}
	}
	if got[101] != [2]any{"anna", false} || got[102] != [2]any{"tym83", true} {
		t.Fatalf("owners and sharing: %v", got)
	}
}

// TestMailThreadPrivacyOnReimport: a thread an earlier import wrote
// without an owner gets its owner and sharing on the next run, while a
// thread whose sharing someone changed in aemarket keeps that choice.
func TestMailThreadPrivacyOnReimport(t *testing.T) {
	d := loadFixture(t)
	for i := range d.MailThreads {
		switch d.MailThreads[i].ID {
		case 101:
			d.MailThreads[i].UserID, d.MailThreads[i].SharedFlag = 2, 0
		case 102:
			d.MailThreads[i].UserID, d.MailThreads[i].SharedFlag = 1, 0
		}
	}
	first, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	ds := apply(existing(), first)
	// As an import before owners were recorded left them: no owner, and
	// the stamp of what it wrote.
	for i := range ds.CRM.Mail {
		m := &ds.CRM.Mail[i]
		m.Owner, m.Shared = "", false
		m.PipedriveSync = stamped(threadHash(*m), m.PipedriveSync.Source)
		if m.PipedriveID == 102 {
			m.Shared = true // shared by hand in aemarket since
		}
	}
	again, err := Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]sales.MailThread{}
	for _, m := range again.Mail {
		got[m.PipedriveID] = m
	}
	if m, ok := got[101]; !ok || m.Owner != "anna" || m.Shared {
		t.Errorf("thread 101 gets its owner, private: %+v", m)
	}
	if _, ok := got[102]; ok {
		t.Errorf("thread 102 was shared in aemarket and is kept: %+v", got[102])
	}
}
