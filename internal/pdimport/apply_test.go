package pdimport

import "github.com/aenix-io/aemarket/pkg/sales"

// apply writes a plan into a dataset the way the store would: upserts by
// id (pipelines by id, fields by entity and key).
func apply(d sales.Dataset, r Result) sales.Dataset {
	d.CRM.Config.Pipelines = upsert(d.CRM.Config.Pipelines, r.Pipelines, func(x sales.Pipeline) string { return x.ID })
	d.CRM.Config.Fields = upsert(d.CRM.Config.Fields, r.Fields, func(x sales.FieldDef) string { return string(x.Entity) + "/" + x.Key })
	d.Companies = upsert(d.Companies, r.Companies, func(x sales.Company) string { return x.ID })
	d.People = upsert(d.People, r.People, func(x sales.Person) string { return x.ID })
	d.CRM.Deals = upsert(d.CRM.Deals, r.Deals, func(x sales.Deal) string { return x.ID })
	d.CRM.Activities = upsert(d.CRM.Activities, r.Activities, func(x sales.Activity) string { return x.ID })
	d.CRM.Notes = upsert(d.CRM.Notes, r.Notes, func(x sales.Note) string { return x.ID })
	d.CRM.Mail = upsert(d.CRM.Mail, r.Mail, func(x sales.MailThread) string { return x.ID })
	d.CRM.Files = upsert(d.CRM.Files, r.Files, func(x sales.File) string { return x.ID })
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
