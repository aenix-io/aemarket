// Command importcheck plans an import of CSV files into an empty dataset
// and prints what would be created: a dry run without a server.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	sales "github.com/aenix-io/aemarket/pkg/sales"
)

func main() {
	d := sales.Dataset{}
	n := 0
	newID := func() string { n++; return fmt.Sprintf("id%05d", n) }
	for _, path := range os.Args[1:] {
		b, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		format, cs, ps, err := sales.ParseCSV(string(b))
		if err != nil {
			fmt.Fprintln(os.Stderr, path, err)
			os.Exit(1)
		}
		plan := sales.PlanImport(d, format, cs, ps, sales.ImportOptions{Segment: sales.SegmentDream100, By: "check", NewID: newID})
		skips := map[string]int{}
		for _, r := range plan.Rows {
			if r.Action == "skip" {
				skips[r.Reason]++
			}
		}
		fmt.Printf("%s: %s created %+v updated %+v skipped %d %v\n", path, format, plan.Created, plan.Updated, plan.Skipped, skips)
		d = apply(d, plan)
	}
	segs := map[sales.Segment]int{}
	for _, c := range d.Companies {
		segs[c.Segment]++
	}
	fmt.Printf("total: %d companies %v, %d people\n", len(d.Companies), segs, len(d.People))
}

func apply(d sales.Dataset, p sales.ImportPlan) sales.Dataset {
	for _, c := range p.Companies {
		replaced := false
		for i := range d.Companies {
			if d.Companies[i].ID == c.ID {
				d.Companies[i], replaced = c, true
			}
		}
		if !replaced {
			d.Companies = append(d.Companies, c)
		}
	}
	for _, x := range p.People {
		replaced := false
		for i := range d.People {
			if d.People[i].ID == x.ID {
				d.People[i], replaced = x, true
			}
		}
		if !replaced {
			d.People = append(d.People, x)
		}
	}
	return d
}
