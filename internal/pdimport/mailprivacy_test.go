package pdimport

import "testing"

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
