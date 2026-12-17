package pdimport

import (
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// apply is what the writer does with a plan, records written to YAML and
// read back as the store does.
func apply(d sales.Dataset, r Result) sales.Dataset {
	d.CRM.Config.Pipelines = upsert(d.CRM.Config.Pipelines, r.Pipelines, func(x sales.Pipeline) string { return x.ID })
	d.CRM.Config.Fields = upsert(d.CRM.Config.Fields, r.Fields, func(x sales.FieldDef) string { return string(x.Entity) + "/" + x.Key })
	d.Companies = upsert(d.Companies, r.Companies, func(x sales.Company) string { return x.ID })
	d.People = upsert(d.People, r.People, func(x sales.Person) string { return x.ID })
	d.CRM.Deals = roundTrip(upsert(d.CRM.Deals, r.Deals, func(x sales.Deal) string { return x.ID }),
		func(x sales.Deal) string { return x.ID }, func(x *sales.Deal, id string) { x.ID = id })
	d.CRM.Activities = roundTrip(upsert(d.CRM.Activities, r.Activities, func(x sales.Activity) string { return x.ID }),
		func(x sales.Activity) string { return x.ID }, func(x *sales.Activity, id string) { x.ID = id })
	d.CRM.Notes = roundTrip(upsert(d.CRM.Notes, r.Notes, func(x sales.Note) string { return x.ID }),
		func(x sales.Note) string { return x.ID }, func(x *sales.Note, id string) { x.ID = id })
	d.CRM.Mail = roundTrip(upsert(d.CRM.Mail, r.Mail, func(x sales.MailThread) string { return x.ID }),
		func(x sales.MailThread) string { return x.ID }, func(x *sales.MailThread, id string) { x.ID = id })
	d.CRM.Files = roundTrip(upsert(d.CRM.Files, r.Files, func(x sales.File) string { return x.ID }),
		func(x sales.File) string { return x.ID }, func(x *sales.File, id string) { x.ID = id })
	if r.Duplicates != nil {
		d.CRM.Duplicates = append([]sales.Duplicate(nil), *r.Duplicates...)
	}
	return d
}

func upsert[T any](have, add []T, key func(T) string) []T {
	out := append([]T(nil), have...)
	at := map[string]int{}
	for i, x := range out {
		at[key(x)] = i
	}
	for _, x := range add {
		if i, ok := at[key(x)]; ok {
			out[i] = x
			continue
		}
		at[key(x)] = len(out)
		out = append(out, x)
	}
	return out
}

// roundTrip writes the records to YAML and reads them back, as the store
// keeps them; the id lives in the file name.
func roundTrip[T any](xs []T, id func(T) string, setID func(*T, string)) []T {
	out := make([]T, len(xs))
	for i, x := range xs {
		b, err := yaml.Marshal(x)
		if err != nil {
			panic(err)
		}
		var y T
		if err := yaml.Unmarshal(b, &y); err != nil {
			panic(err)
		}
		setID(&y, id(x))
		out[i] = y
	}
	return out
}

func TestRoundTripKeepsIDs(t *testing.T) {
	ds := roundTrip([]sales.Deal{{ID: "x", Title: "t"}}, func(x sales.Deal) string { return x.ID }, func(x *sales.Deal, id string) { x.ID = id })
	if ds[0].ID != "x" || ds[0].Title != "t" {
		t.Fatal(ds)
	}
}
