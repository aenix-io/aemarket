package service

import (
	"gopkg.in/yaml.v3"

	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Data subject requests (GDPR articles 15, 17 and 20): an admin exports
// everything held about a person, or erases the person. Erasing deletes
// the person and their personal data where it is structured (submissions,
// campaign recipients, sequence drafts, the links of notes, activities,
// deals, mail threads and files, the address in suppressions) and adds a
// hashed suppression, so a later import or form cannot make them mailable
// again. The data repository's git history still holds the old versions:
// `aemarket gdpr purge` rewrites it (docs/design/crm.md, "Data subject
// requests").

// PersonExport is the JSON part of a person's export.
type PersonExport struct {
	ExportedAt   string                 `json:"exported_at"`
	Person       model.Person           `json:"person"`
	Company      string                 `json:"company,omitempty"`
	Touches      []model.Touch          `json:"touches"`
	Signals      []model.Signal         `json:"signals"`
	Submissions  []model.Submission     `json:"submissions"`
	Campaigns    []model.PersonCampaign `json:"campaigns"`
	Suppressions []model.Suppression    `json:"suppressions"`
	Drafts       []model.Draft          `json:"drafts"`
	Notes        []model.Note           `json:"notes"`
	Activities   []model.Activity       `json:"activities"`
	Deals        []model.Deal           `json:"deals"`
	MailThreads  []model.MailThread     `json:"mail_threads"`
	Files        []model.File           `json:"files"`
}

// personExport gathers what is held about a person.
func (s *Service) personExport(d model.Dataset, p model.Person) PersonExport {
	e, _ := model.NormalizeEmail(p.Email)
	x := PersonExport{ExportedAt: s.stamp(), Person: p, Touches: []model.Touch{}, Signals: []model.Signal{}, Submissions: []model.Submission{},
		Campaigns: []model.PersonCampaign{}, Suppressions: []model.Suppression{}, Drafts: []model.Draft{}, Notes: []model.Note{},
		Activities: []model.Activity{}, Deals: []model.Deal{}, MailThreads: []model.MailThread{}, Files: []model.File{}}
	if c, ok := findCompany(d, p.CompanyID); ok {
		x.Company = c.Name
	}
	for _, t := range d.Touches {
		if t.PersonID == p.ID {
			x.Touches = append(x.Touches, t)
		}
	}
	for _, sg := range d.Signals {
		if sg.PersonID == p.ID {
			x.Signals = append(x.Signals, sg)
		}
	}
	for _, sb := range d.CRM.Submissions {
		if submissionOf(sb, p.ID, e) {
			x.Submissions = append(x.Submissions, sb)
		}
	}
	x.Campaigns = append(x.Campaigns, model.CampaignsOf(d.CRM.Campaigns, map[string]bool{p.ID: true})[p.ID]...)
	for _, sp := range d.CRM.Suppressions {
		if e != "" && sp.Matches(e) {
			x.Suppressions = append(x.Suppressions, sp)
		}
	}
	for _, dr := range d.Drafts {
		if dr.PersonID == p.ID || (e != "" && strings.EqualFold(dr.To, e)) {
			x.Drafts = append(x.Drafts, dr)
		}
	}
	for _, n := range d.CRM.Notes {
		if slices.Contains(n.PersonIDs, p.ID) {
			x.Notes = append(x.Notes, n)
		}
	}
	for _, a := range d.CRM.Activities {
		if slices.Contains(a.PersonIDs, p.ID) {
			x.Activities = append(x.Activities, a)
		}
	}
	for _, dl := range d.CRM.Deals {
		if slices.Contains(dl.PersonIDs, p.ID) || dl.PrimaryPersonID == p.ID {
			x.Deals = append(x.Deals, dl)
		}
	}
	for _, t := range d.CRM.Mail {
		if threadOf(t, p.ID, e) {
			x.MailThreads = append(x.MailThreads, t)
		}
	}
	for _, f := range d.CRM.Files {
		if slices.Contains(f.PersonIDs, p.ID) {
			x.Files = append(x.Files, f)
		}
	}
	return x
}

func submissionOf(sb model.Submission, personID, email string) bool {
	if sb.PersonID == personID && personID != "" {
		return true
	}
	if email == "" {
		return false
	}
	for _, v := range sb.Answers {
		if str, ok := v.(string); ok && strings.EqualFold(strings.TrimSpace(str), email) {
			return true
		}
	}
	return false
}

func threadOf(t model.MailThread, personID, email string) bool {
	if slices.Contains(t.PersonIDs, personID) {
		return true
	}
	if email == "" {
		return false
	}
	for _, a := range t.Participants {
		if strings.EqualFold(strings.TrimSpace(a), email) {
			return true
		}
	}
	return false
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ExportPerson is a person's data as a zip: person.json with every record
// that names them, and their files under files/.
func (s *Service) ExportPerson(actor, id string) ([]byte, string, error) {
	d := s.store.Data()
	p, err := s.person(d, id)
	if err != nil {
		return nil, "", err
	}
	x := s.personExport(d, p)
	// The export is recorded in the audit log before the file is built;
	// it names the person's id, not their name or address.
	if _, err := s.RecordAudit(actor, model.AuditExport, "person", 1, "data subject request: the data of person "+p.ID); err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("person.json")
	if err != nil {
		return nil, "", err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(x); err != nil {
		return nil, "", err
	}
	for _, f := range x.Files {
		if s.Files == nil || f.SHA256 == "" || !s.Files.Has(f.SHA256) {
			continue
		}
		r, err := s.Files.Open(f.SHA256)
		if err != nil {
			continue
		}
		fw, err := zw.Create(path.Join("files", f.ID+"-"+unsafeName.ReplaceAllString(f.Name, "_")))
		if err == nil {
			_, err = io.Copy(fw, r)
		}
		_ = r.Close()
		if err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	name := "person-" + unsafeName.ReplaceAllString(p.ID, "_") + ".zip"
	return buf.Bytes(), name, nil
}

// EraseInput confirms an erasure and says why (the request's reference).
type EraseInput struct {
	Reason  string `json:"reason"`
	Confirm bool   `json:"confirm"`
}

// EraseResult counts what an erasure removed or unlinked.
type EraseResult struct {
	PersonID    string `json:"person_id"`
	Touches     int    `json:"touches"`
	Submissions int    `json:"submissions"`
	Recipients  int    `json:"recipients"`
	Notes       int    `json:"notes"`
	Activities  int    `json:"activities"`
	Deals       int    `json:"deals"`
	Threads     int    `json:"threads"`
	Drafts      int    `json:"drafts"`
	Files       int    `json:"files"`
	Undo        int    `json:"undo"`
}

// undoHolds reports a reversible change whose records name the person:
// their id or their address anywhere in what it would restore.
func undoHolds(u model.UndoEntry, personID, email string) bool {
	b, err := yaml.Marshal(struct {
		Before model.RecordSet `yaml:"before"`
		After  model.RecordSet `yaml:"after"`
	}{u.Before, u.After})
	if err != nil {
		return true
	}
	text := strings.ToLower(string(b))
	return u.RecordID == personID || strings.Contains(text, strings.ToLower(personID)) || (email != "" && strings.Contains(text, strings.ToLower(email)))
}

const erasedMark = "[erased]"

// ErasePerson erases a person on a data subject request, in one commit
// whose message names only the person's id and the reason.
func (s *Service) ErasePerson(actor, id string, in EraseInput) (EraseResult, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || !in.Confirm {
		return EraseResult{}, invalid("Give the request's reference as the reason and confirm the erasure, because it cannot be undone.")
	}
	d := s.store.Data()
	p, err := s.person(d, id)
	if err != nil {
		return EraseResult{}, err
	}
	e, _ := model.NormalizeEmail(p.Email)
	res := EraseResult{PersonID: p.ID}
	ch := store.Change{DeletePeople: []string{p.ID}}
	for _, t := range d.Touches {
		if t.PersonID == p.ID {
			ch.DeleteTouches = append(ch.DeleteTouches, t.ID)
			res.Touches++
		}
	}
	for _, x := range d.Signals {
		if x.PersonID == p.ID {
			x.PersonID, x.PersonName = "", erasedMark
			ch.Signals = append(ch.Signals, x)
		}
	}
	for _, sb := range d.CRM.Submissions {
		if submissionOf(sb, p.ID, e) {
			ch.CRM.DeleteSubmissions = append(ch.CRM.DeleteSubmissions, sb.ID)
			res.Submissions++
		}
	}
	if e != "" {
		placeholder := "erased-" + model.HashEmail(e)[:16] + "@erased.invalid"
		for _, c := range d.CRM.Campaigns {
			for _, r := range c.Recipients {
				if strings.EqualFold(r.Email, e) {
					r.Email, r.PersonID, r.Error = placeholder, "", ""
					ch.CRM.CampaignResults = append(ch.CRM.CampaignResults, store.CampaignResults{CampaignID: c.ID,
						Results: []model.RecipientResult{r}, Remove: []string{e}})
					res.Recipients++
				}
			}
		}
	}
	for _, dr := range d.Drafts {
		if dr.PersonID == p.ID || (e != "" && strings.EqualFold(dr.To, e)) {
			ch.DeleteDrafts = append(ch.DeleteDrafts, dr.ID)
			res.Drafts++
		}
	}
	scrub := func(text string) string {
		if e == "" {
			return text
		}
		return regexp.MustCompile(`(?i)`+regexp.QuoteMeta(e)).ReplaceAllString(text, erasedMark)
	}
	without := func(ids []string) []string {
		return slices.DeleteFunc(append([]string(nil), ids...), func(x string) bool { return x == p.ID })
	}
	for _, n := range d.CRM.Notes {
		if !slices.Contains(n.PersonIDs, p.ID) {
			continue
		}
		res.Notes++
		if len(n.PersonIDs) == 1 && n.DealID == "" && n.CompanyID == "" {
			ch.CRM.DeleteNotes = append(ch.CRM.DeleteNotes, n.ID)
			continue
		}
		n.PersonIDs, n.Body = without(n.PersonIDs), scrub(n.Body)
		ch.CRM.Notes = append(ch.CRM.Notes, n)
	}
	for _, a := range d.CRM.Activities {
		if !slices.Contains(a.PersonIDs, p.ID) {
			continue
		}
		res.Activities++
		if len(a.PersonIDs) == 1 && a.DealID == "" && a.CompanyID == "" {
			ch.CRM.DeleteActivities = append(ch.CRM.DeleteActivities, a.ID)
			continue
		}
		a.PersonIDs, a.Note = without(a.PersonIDs), scrub(a.Note)
		ch.CRM.Activities = append(ch.CRM.Activities, a)
	}
	for _, dl := range d.CRM.Deals {
		if !slices.Contains(dl.PersonIDs, p.ID) && dl.PrimaryPersonID != p.ID {
			continue
		}
		res.Deals++
		dl.PersonIDs = without(dl.PersonIDs)
		if dl.PrimaryPersonID == p.ID {
			dl.PrimaryPersonID = ""
			if len(dl.PersonIDs) > 0 {
				dl.PrimaryPersonID = dl.PersonIDs[0]
			}
		}
		ch.CRM.Deals = append(ch.CRM.Deals, dl)
	}
	// Every thread is read here, the private ones included: the erasure
	// works on the stored data, not on what the admin may see.
	for _, t := range d.CRM.Mail {
		if !threadOf(t, p.ID, e) {
			continue
		}
		res.Threads++
		others := without(t.PersonIDs)
		if len(others) == 0 && t.DealID == "" && t.CompanyID == "" {
			ch.CRM.DeleteMail = append(ch.CRM.DeleteMail, t.ID)
			continue
		}
		t.PersonIDs = others
		t.Participants = scrubList(t.Participants, e)
		msgs := append([]model.MailMessage(nil), t.Messages...)
		for i := range msgs {
			m := &msgs[i]
			if strings.EqualFold(strings.TrimSpace(m.From), e) || strings.Contains(strings.ToLower(m.From), "<"+e+">") {
				m.From = erasedMark
			}
			m.To, m.Cc, m.Bcc = scrubList(m.To, e), scrubList(m.Cc, e), scrubList(m.Bcc, e)
			m.Subject, m.BodyText, m.BodyHTML = scrub(m.Subject), scrub(m.BodyText), scrub(m.BodyHTML)
		}
		t.Messages = msgs
		ch.CRM.Mail = append(ch.CRM.Mail, t)
	}
	for _, f := range d.CRM.Files {
		if !slices.Contains(f.PersonIDs, p.ID) {
			continue
		}
		res.Files++
		if len(f.PersonIDs) == 1 && f.DealID == "" && f.CompanyID == "" && f.ThreadID == "" {
			ch.CRM.DeleteFiles = append(ch.CRM.DeleteFiles, f.ID)
			continue
		}
		f.PersonIDs = without(f.PersonIDs)
		ch.CRM.Files = append(ch.CRM.Files, f)
	}
	// The suppression list keeps no address of the person: their entries
	// become hashes, and an erased entry makes sure nothing mails them.
	if e != "" {
		h := model.HashEmail(e)
		erased := model.Suppression{Hash: h, Reason: model.SuppressErased, At: s.stamp(), Source: "erase:" + p.ID}
		ch.CRM.EditSuppressions = func(cur []model.Suppression) []model.Suppression {
			for i := range cur {
				if strings.EqualFold(cur[i].Email, e) {
					cur[i].Email, cur[i].Hash, cur[i].Note = "", h, ""
				}
			}
			cur, _ = model.AddSuppression(cur, erased)
			return cur
		}
	}
	// Reversible changes that hold the person (the Trash, the undo list)
	// go: an erased person cannot be restored.
	for _, u := range d.CRM.Undo {
		if undoHolds(u, p.ID, e) {
			ch.CRM.DeleteUndo = append(ch.CRM.DeleteUndo, u.ID)
			res.Undo++
		}
	}
	// The erasure goes into the audit log in the same commit.
	ch.CRM.Audit = append(ch.CRM.Audit, model.AuditEvent{ID: newID(s.Now()), At: s.stamp(), Actor: actor, Kind: model.AuditErase,
		What: "person", Count: 1, Detail: trimTo(fmt.Sprintf("data subject request: person %s erased (%s)", p.ID, reason), 500)})
	if err := s.store.Apply(actor, fmt.Sprintf("erase person %s on a data subject request: %s", p.ID, reason), ch); err != nil {
		return res, err
	}
	return res, nil
}

// scrubList replaces an address in a list of addresses (plain or with a
// name) with the erased mark.
func scrubList(xs []string, email string) []string {
	if email == "" || len(xs) == 0 {
		return xs
	}
	out := make([]string, len(xs))
	for i, x := range xs {
		l := strings.ToLower(x)
		if strings.TrimSpace(l) == email || strings.Contains(l, "<"+email+">") {
			out[i] = erasedMark
			continue
		}
		out[i] = x
	}
	return out
}
