package service

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Concurrent edits (docs/design/crm.md, "Concurrent edits").
//
// Every edit of a record is a read-modify-write under the store's write
// lock (store.UpdateTx), so two edits of different fields never undo each
// other. An edit may also name the version of the record it was made on
// (If-Match or base_version). When the record changed since, the edit is
// replayed on the record at that version to see which fields it changes;
// fields someone else changed meanwhile to another value make it a
// conflict, answered with 409 recordChanged and the current record.

// ConflictError is the answer to an edit made on an older version of a
// record whose fields it changes were changed by someone else meanwhile.
type ConflictError struct {
	Kind string
	ID   string
	// By is the login of whoever changed the record last; "" if unknown.
	By string
	// Fields are the record's fields both edits changed, as YAML keys.
	Fields []string
	// Version and Current are the record as it is now.
	Version string
	Current any
}

func (e *ConflictError) Error() string {
	who := e.By
	if who == "" {
		who = "Someone"
	}
	return fmt.Sprintf("%s changed this %s after you opened it. Reload to see their version, or keep yours.", who, e.Kind)
}

// Status is the HTTP status of a conflict.
func (e *ConflictError) Status() int { return http.StatusConflict }

// AsConflict unwraps a ConflictError.
func AsConflict(err error) (*ConflictError, bool) {
	var c *ConflictError
	ok := errors.As(err, &c)
	return c, ok
}

// recordEdit is one edit of a record of type T.
type recordEdit[T any] struct {
	Kind string
	ID   string
	// Base is the version the edit was made on; "" skips the check.
	Base string
	// Find reads the record from the data.
	Find func(d model.Dataset, id string) (T, error)
	// Apply changes x and returns the write carrying it (and anything else
	// the edit changes) with the commit summary. It may run twice, once on
	// the record at Base and once on the current one, so it changes nothing
	// but x and its result.
	Apply func(d model.Dataset, x *T) (store.Change, string, error)
	// View is the record as the API shows it, for a conflict's body.
	View func(d model.Dataset, x T) any
}

// ignoredKeys change on every edit and never make a conflict.
var ignoredKeys = map[string]bool{"updated_at": true, "updated_by": true}

// editRecord runs an edit as one read-modify-write and returns the record
// as written and the data it was read from.
func editRecord[T any](s *Service, actor string, e recordEdit[T]) (T, model.Dataset, error) {
	var out T
	var data model.Dataset
	err := s.store.UpdateTx(actor, "edit "+e.Kind, func(tx *store.Tx) (store.Change, error) {
		d := *tx.Data
		cur, err := e.Find(d, e.ID)
		if err != nil {
			return store.Change{}, err
		}
		if e.Base != "" && e.Base != store.Version(cur) {
			if err := checkMerge(tx, d, e, cur); err != nil {
				return store.Change{}, err
			}
		}
		x := cur
		ch, summary, err := e.Apply(d, &x)
		if err != nil {
			return store.Change{}, err
		}
		tx.Summary = summary
		out, data = x, d
		return ch, nil
	})
	return out, data, err
}

// checkMerge replays the edit on the record at its base version and
// refuses it when a field it changes was changed by someone else to
// another value.
func checkMerge[T any](tx *store.Tx, d model.Dataset, e recordEdit[T], cur T) error {
	conflict := func(fields []string) error {
		ce := &ConflictError{Kind: e.Kind, ID: e.ID, By: changedBy(tx, e.Kind, e.ID, fields), Fields: fields, Version: store.Version(cur), Current: cur}
		if e.View != nil {
			ce.Current = e.View(d, cur)
		}
		return ce
	}
	raw, ok := tx.At(e.Base)
	if !ok {
		// The version is not one this store wrote: nothing to merge on.
		return conflict(nil)
	}
	var base T
	if err := yamlsafe.Unmarshal(raw, &base); err != nil {
		return conflict(nil)
	}
	setID(&base, e.ID)
	mine := base
	if !replays(d, e, &mine) {
		// The edit does not apply to the old record; judge it on the
		// current one alone.
		return nil
	}
	b, m, c := fieldMap(base), fieldMap(mine), fieldMap(cur)
	var clash []string
	for k := range union(b, m) {
		if ignoredKeys[k] || equal(m[k], b[k]) {
			continue // this edit leaves k alone
		}
		if equal(c[k], b[k]) || equal(c[k], m[k]) {
			continue // nobody else changed k, or they made the same change
		}
		clash = append(clash, k)
	}
	if len(clash) == 0 {
		return nil
	}
	sort.Strings(clash)
	return conflict(clash)
}

// changedBy is who last changed any of the fields: the newest commit whose
// version differs from the one before it in one of them; the last to
// change the record at all when the fields are not known.
func changedBy(tx *store.Tx, kind, id string, fields []string) string {
	hist := tx.History(kind, id)
	if len(hist) == 0 {
		return ""
	}
	if len(fields) == 0 {
		return hist[0].Actor
	}
	maps := func(v string) map[string]any {
		raw, ok := tx.At(v)
		if !ok {
			return nil
		}
		var m map[string]any
		if yamlsafe.Unmarshal(raw, &m) != nil {
			return nil
		}
		return flatFields(m)
	}
	newer := maps(hist[0].Version)
	for i, h := range hist {
		var older map[string]any
		if i+1 < len(hist) {
			older = maps(hist[i+1].Version)
		}
		for _, f := range fields {
			if !equal(newer[f], older[f]) {
				return h.Actor
			}
		}
		newer = older
	}
	return hist[0].Actor
}

// setID sets the ID field, which the YAML leaves out.
func setID(x any, id string) {
	v := reflect.ValueOf(x).Elem()
	if v.Kind() != reflect.Struct {
		return
	}
	if f := v.FieldByName("ID"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
		f.SetString(id)
	}
}

// fieldMap is a record's YAML keys and values; the custom field values
// under "fields" count one by one, as "fields.<key>".
func fieldMap(x any) map[string]any {
	raw, err := yamlsafe.Encode(x)
	if err != nil {
		return nil
	}
	var m map[string]any
	if yamlsafe.Unmarshal(raw, &m) != nil {
		return nil
	}
	return flatFields(m)
}

// flatFields spreads the custom field values under "fields" into keys of
// their own.
func flatFields(m map[string]any) map[string]any {
	if f, ok := m["fields"].(map[string]any); ok {
		delete(m, "fields")
		for k, v := range f {
			m["fields."+k] = v
		}
	}
	return m
}

func union(a, b map[string]any) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

func equal(a, b any) bool { return reflect.DeepEqual(a, b) }

// BaseVersion is the version an edit names: the If-Match header (quotes
// and a weak prefix dropped) or base_version in the body.
func BaseVersion(ifMatch, body string) string {
	v := strings.TrimSpace(ifMatch)
	v = strings.TrimPrefix(v, "W/")
	v = strings.Trim(v, `"`)
	if v == "" || v == "*" {
		v = strings.TrimSpace(body)
	}
	return v
}

// replays reports whether the edit applies to rec (the record at its base
// version), leaving the edited record in rec.
func replays[T any](d model.Dataset, e recordEdit[T], rec *T) bool {
	_, _, err := e.Apply(d, rec)
	return err == nil
}
