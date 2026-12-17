package pdimport

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Text is the report for the person running the import: what is written
// per kind, how companies and people were matched, where every field
// goes, the fields left behind, the lost reasons, what is still missing
// from the dump, and the checks against the dump's totals.
func (r Result) Text() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("Pipedrive import plan")
	p("")
	p("%-14s %8s %8s %10s %8s %6s", "", "create", "update", "unchanged", "skip", "kept")
	for _, k := range Kinds {
		c := r.Counts[k]
		p("%-14s %8d %8d %10d %8d %6d", k, c.Created, c.Updated, c.Unchanged, c.Skipped, c.Kept)
	}
	p("(kept: changed in aemarket since the last import, left as aemarket has it)")
	p("blobs to copy: %d (%s)", len(r.Blobs), size(r.Blobs))
	p("")
	p("Companies matched: %s", tally(r.Report.CompaniesMatched, "pipedrive_id", "domain", "kept apart"))
	p("People matched: %s", tally(r.Report.PeopleMatched, "pipedrive_id", "email", "kept apart"))
	if len(r.Report.Duplicates) > 0 {
		p("Possible duplicates, kept as separate records for review (crm/duplicates.yaml):")
		for _, d := range r.Report.Duplicates {
			p("  %-7s %q (Pipedrive %d, %s) may be %q (%s): same %s %s", d.Kind, d.Name, d.PipedriveID, d.ID, d.OfName, d.OfID, d.Reason, d.Value)
		}
	}
	if len(r.Report.Conflicts) > 0 {
		p("Changed in both aemarket and Pipedrive, kept aemarket's:")
		for _, c := range r.Report.Conflicts {
			p("  %-14s %s (Pipedrive %s) %q", c.Kind, c.ID, c.PipedriveID, c.Name)
		}
	}
	p("")
	p("Fields:")
	for _, f := range r.Report.Fields {
		target := f.Key
		switch {
		case f.Builtin:
			target = "built-in " + f.Key
		case f.Adopted:
			target += " (" + string(f.Type) + ", existing definition)"
		default:
			target += " (" + string(f.Type) + ")"
		}
		p("  %-8s %q -> %s, %d values", f.Entity, f.Label, target, f.Values)
	}
	if len(r.Report.SkippedFields) > 0 {
		p("Skipped fields:")
		for _, f := range r.Report.SkippedFields {
			p("  %-8s %q: %s", f.Entity, f.Label, f.Reason)
		}
	}
	if len(r.Report.UnknownTypes) > 0 {
		p("Field types imported as text: %s", tally(r.Report.UnknownTypes))
	}
	p("")
	p("Lost reasons: %s", tally(r.Report.LostReasons))
	if len(r.Report.UnmappedLostReasons) > 0 {
		p("Lost reasons mapped to Other (the text stays in the lost note):")
		for _, k := range sortedKeys(r.Report.UnmappedLostReasons) {
			p("  %3d  %s", r.Report.UnmappedLostReasons[k], k)
		}
	}
	if len(r.Report.CustomActivityTypes) > 0 {
		p("Custom activity types imported as tasks: %s", tally(r.Report.CustomActivityTypes))
	}
	p("Inline mail images pointed at stored files: %d", r.Report.InlineImages)
	if r.Report.DraftOnlyThreads > 0 {
		p("Mail threads skipped as unsent drafts only: %d", r.Report.DraftOnlyThreads)
	}
	if r.Report.ThreadsNoMessages > 0 {
		p("Mail threads whose messages are not in the dump yet: %d", r.Report.ThreadsNoMessages)
	}
	if len(r.Report.UnreadableMail) > 0 {
		p("Mail files that do not parse (still downloading?): %d", len(r.Report.UnreadableMail))
	}
	if r.Report.FilesNoBytes > 0 {
		p("Files whose bytes are not in the dump yet: %d", r.Report.FilesNoBytes)
	}
	for _, k := range slices.Sorted(maps.Keys(r.Targets)) {
		p("New %s deals start at pipeline %s, stage %s.", k, r.Targets[k].PipelineID, r.Targets[k].StageID)
	}
	for _, n := range r.Report.Notes {
		p("%s", n)
	}
	p("")
	p("Checks against the dump:")
	for _, c := range r.Checks {
		mark := "ok"
		if !c.OK {
			mark = "MISMATCH"
		}
		p("  %-26s %-8s dump: %s; plan: %s", c.Name, mark, c.Want, c.Got)
	}
	return b.String()
}

func size(bs []BlobCopy) string {
	var n int64
	for _, b := range bs {
		n += b.Size
	}
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

// tally lists the counts, the named keys first in their order, then the
// rest by count.
func tally(m map[string]int, order ...string) string {
	var parts []string
	seen := map[string]bool{}
	for _, k := range order {
		seen[k] = true
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	for _, k := range sortedKeys(m) {
		if !seen[k] {
			parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
