package pdimport

import "testing"

// A company or person merged in aemarket keeps the merged record's
// Pipedrive id: a later sync updates the survivor and neither recreates
// the merged record nor lists the pair again.
func TestPlanFindsMergedRecordsByTheirPipedriveIDs(t *testing.T) {
	ex := existing()
	ex.Companies[1].PipedriveIDs = []int{2} // Globex GmbH was merged into Globex
	ex.People[1].PipedriveIDs = []int{2}    // Bob Linked was merged into Bob
	r, err := Plan(loadFixture(t), ex, opts())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Companies {
		if c.Name == "Globex GmbH" {
			t.Fatalf("the merged company is created again: %+v", c)
		}
	}
	for _, p := range r.People {
		if p.PipedriveID == 3 && p.CompanyID != "C-GLOBEX" {
			t.Fatalf("Carol works at the survivor: %+v", p)
		}
		if p.Name == "Bob Linked" && p.ID != "P-BOB" {
			t.Fatalf("the merged person is created again: %+v", p)
		}
	}
	for _, d := range r.Report.Duplicates {
		if d.OfID == "C-GLOBEX" || d.OfID == "P-BOB" {
			t.Fatalf("the merged pair is listed again: %+v", d)
		}
	}
	if r.Report.CompaniesMatched["pipedrive_id"] != 1 {
		t.Fatalf("matches %v", r.Report.CompaniesMatched)
	}
}
