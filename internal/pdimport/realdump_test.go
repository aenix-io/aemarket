package pdimport

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// TestRealDump rehearses the import on a real dump named by PDIMPORT_DUMP
// (never committed): it plans against an empty dataset, then again against
// the first plan's records, and logs only aggregate numbers.
func TestRealDump(t *testing.T) {
	dir := os.Getenv("PDIMPORT_DUMP")
	if dir == "" {
		t.Skip("PDIMPORT_DUMP is not set")
	}
	d, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Plan(d, sales.Dataset{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, k := range Kinds {
		c := r.Counts[k]
		fmt.Fprintf(&b, "%s: create %d, update %d, unchanged %d, skip %d\n", k, c.Created, c.Updated, c.Unchanged, c.Skipped)
	}
	fmt.Fprintf(&b, "blobs %d (%s); inline images rewritten %d; threads without messages %d; files without bytes %d; unreadable mail %d\n",
		len(r.Blobs), size(r.Blobs), r.Report.InlineImages, r.Report.ThreadsNoMessages, r.Report.FilesNoBytes, len(r.Report.UnreadableMail))
	fmt.Fprintf(&b, "companies matched %v; people matched %v\n", r.Report.CompaniesMatched, r.Report.PeopleMatched)
	fmt.Fprintf(&b, "lost reasons %v; distinct texts mapped to Other %d\n", r.Report.LostReasons, len(r.Report.UnmappedLostReasons))
	fmt.Fprintf(&b, "fields kept %d, skipped %d, unknown types %v, custom activity types %v\n",
		len(r.Report.Fields), len(r.Report.SkippedFields), r.Report.UnknownTypes, r.Report.CustomActivityTypes)
	for _, f := range r.Report.Fields {
		if f.Entity == sales.EntityDeal {
			fmt.Fprintf(&b, "  deal field %q -> %s\n", f.Label, f.Key)
		}
	}
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "check %s: ok=%v dump [%s] plan [%s]\n", c.Name, c.OK, c.Want, c.Got)
	}
	t.Log("\n" + b.String())
	if !r.OK() {
		t.Error("a check failed")
	}
	again, err := Plan(d, apply(sales.Dataset{}, r), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if n := again.Writes(); n != 0 {
		t.Errorf("the second plan writes %d records, want 0", n)
	}
}
