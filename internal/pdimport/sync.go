package pdimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// A re-run of the import never overwrites a change made in aemarket. Every
// record the import writes carries a PipedriveSync: the hash of the record
// as written and the hash of the Pipedrive object it was made from. On the
// next run a record is brought up to date only while it still hashes to
// what the import wrote; otherwise aemarket's version stays, and when
// Pipedrive changed the object as well the record is reported as changed
// in both.

func hashOf(v any) string {
	b, err := yaml.Marshal(v)
	if err != nil {
		b = []byte(fmt.Sprintf("%#v", v))
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

// sourceHash is the hash of the Pipedrive objects a record is made from.
func sourceHash(vs ...any) string {
	b, err := json.Marshal(vs)
	if err != nil {
		b = []byte(fmt.Sprintf("%#v", vs))
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

func dealHash(x sales.Deal) string         { x.PipedriveSync = nil; return hashOf(x) }
func activityHash(x sales.Activity) string { x.PipedriveSync = nil; return hashOf(x) }
func noteHash(x sales.Note) string         { x.PipedriveSync = nil; return hashOf(x) }
func threadHash(x sales.MailThread) string { x.PipedriveSync = nil; return hashOf(x) }
func fileHash(x sales.File) string         { x.PipedriveSync = nil; return hashOf(x) }

// pipelineHash leaves the kind out: only aemarket sets it, and a pipeline
// marked as a call for papers must still get its new stages.
func pipelineHash(x sales.Pipeline) string {
	x.PipedriveSync, x.Kind = nil, ""
	return hashOf(x)
}
func stamped(written, src string) *sales.PipedriveSync {
	return &sales.PipedriveSync{Written: written, Source: src}
}

// The kinds of record HistoryKey names.
const (
	syncDeal     = "deals"
	syncActivity = "activities"
	syncNote     = "notes"
	syncMail     = "mail"
	syncFile     = "files"
)

// HistoryKey is the key Options.LastWritten files a record under, from
// its path in the data repository: "deals/<id>" and the like; ok is false
// for a path the import's sync does not cover.
func HistoryKey(p string) (string, bool) {
	if !strings.HasSuffix(p, ".yaml") {
		return "", false
	}
	top := strings.SplitN(p, "/", 2)[0]
	switch top {
	case syncDeal, syncActivity, syncNote, syncMail, syncFile:
		return top + "/" + strings.TrimSuffix(path.Base(p), ".yaml"), true
	}
	return "", false
}

// RecordHash is the hash an import compares a record with, for a record
// file read from the repository's history (a path HistoryKey covers).
func RecordHash(p string, raw []byte) (string, error) {
	key, ok := HistoryKey(p)
	if !ok {
		return "", fmt.Errorf("%s: not an imported record", p)
	}
	kind := strings.SplitN(key, "/", 2)[0]
	var h string
	var err error
	switch kind {
	case syncDeal:
		var x sales.Deal
		err = yamlsafe.Unmarshal(raw, &x)
		h = dealHash(x)
	case syncActivity:
		var x sales.Activity
		err = yamlsafe.Unmarshal(raw, &x)
		h = activityHash(x)
	case syncNote:
		var x sales.Note
		err = yamlsafe.Unmarshal(raw, &x)
		h = noteHash(x)
	case syncMail:
		var x sales.MailThread
		err = yamlsafe.Unmarshal(raw, &x)
		h = threadHash(x)
	case syncFile:
		var x sales.File
		err = yamlsafe.Unmarshal(raw, &x)
		h = fileHash(x)
	}
	return h, err
}

// changedInAemarket reports a record aemarket changed since the import
// last wrote it: its hash is no longer the one written. A record with no
// hash and no history is the import's own.
func (pl *planner) changedInAemarket(key string, s *sales.PipedriveSync, current string) bool {
	last := pl.o.LastWritten[key]
	if s != nil {
		last = s.Written
	}
	return last != "" && current != last
}

// kept handles a record aemarket changed: it stays as it is, and when
// Pipedrive changed the object too (or which side changed cannot be told)
// and the import would write something else, it is a conflict.
func (pl *planner) kept(kind, id, pdID, name string, s *sales.PipedriveSync, src string, differs bool) {
	pl.keep(kind)
	if differs && (s == nil || s.Source != src) {
		pl.rep.Conflicts = append(pl.rep.Conflicts, Conflict{Kind: kind, ID: id, PipedriveID: pdID, Name: name})
	}
}

// ownSide gathers our own addresses and domains: the options', the
// Pipedrive users', the mailboxes' and the campaign settings' domains. A
// free mail domain is never a domain of ours, only its exact address.
func (pl *planner) ownSide() {
	doms := map[string]bool{}
	addAddr := func(a string) {
		e, ok := sales.NormalizeEmail(a)
		if !ok {
			return
		}
		pl.own[e] = true
		if d := sales.EmailDomain(e); d != "" && !sales.IsFreeMailDomain(d) {
			doms[d] = true
		}
	}
	addDom := func(d string) {
		if d = sales.NormalizeDomain(d); d != "" && !sales.IsFreeMailDomain(d) {
			doms[d] = true
		}
	}
	for _, a := range pl.o.OwnAddresses {
		addAddr(a)
	}
	for _, d := range pl.o.OwnDomains {
		addDom(d)
	}
	for _, u := range pl.d.Users {
		addAddr(u.Email)
	}
	for _, m := range pl.ex.Mailboxes {
		addAddr(m.Email)
	}
	cs := pl.ex.Settings.Campaigns.Normalized()
	addDom(cs.MainDomain)
	addDom(cs.SendingDomain)
	for d := range doms {
		pl.ownDomains = append(pl.ownDomains, d)
	}
	sort.Strings(pl.ownDomains)
}

// ours reports an address of our own side.
func (pl *planner) ours(addr string) bool {
	e, ok := sales.NormalizeEmail(addr)
	if !ok {
		return false
	}
	if pl.own[e] {
		return true
	}
	d := sales.EmailDomain(e)
	for _, x := range pl.ownDomains {
		if d == x || strings.HasSuffix(d, "."+x) {
			return true
		}
	}
	return false
}

// duplicate records a pair kept apart, once.
func (pl *planner) duplicate(x sales.Duplicate) {
	x.Source, x.At = "pipedrive", pl.o.Now
	for _, d := range pl.ex.CRM.Duplicates {
		if d.Kind == x.Kind && d.ID == x.ID && d.OfID == x.OfID {
			return
		}
	}
	for _, d := range pl.dups {
		if d.Kind == x.Kind && d.ID == x.ID && d.OfID == x.OfID {
			return
		}
	}
	pl.dups = append(pl.dups, x)
}

// duplicates puts the pairs found into the list on record: the ones there
// stay as they are, with what a person decided about them.
func (pl *planner) duplicates() {
	pl.rep.Duplicates = pl.dups
	if len(pl.dups) == 0 {
		return
	}
	all := append(append([]sales.Duplicate(nil), pl.ex.CRM.Duplicates...), pl.dups...)
	pl.res.Duplicates = &all
}
