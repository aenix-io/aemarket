package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/statefile"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The operations status: what an admin must know without reading logs —
// whether the clone is pushed, whether campaign sending is paused, files
// of the data repository that do not decode, damage to the repository, form submissions waiting in
// the queue, mailboxes to sign in again, and how old the latest backup is
// (reported by the backup job through POST /hooks/backup). The UI shows a
// banner to admins when anything is red. /healthz stays a liveness probe.

// OpsDeps are the operations settings.
type OpsDeps struct {
	// Token authenticates the backup job's reports (AEMARKET_OPS_TOKEN);
	// empty switches the route off.
	Token string
	// Admins are the logins that are admins whatever the policy says
	// (AEMARKET_ADMINS); the policy's admins are added.
	Admins []string
}

// The states of a status item.
const (
	StatusOK   = "ok"
	StatusWarn = "warn"
	StatusRed  = "red"
)

// StatusItem is one line of the status.
type StatusItem struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	At     string `json:"at,omitempty"`
	// Files are the data files the item is about.
	Files []string `json:"files,omitempty"`
}

// Status is GET /api/status.
type Status struct {
	Red   bool         `json:"red"`
	Items []StatusItem `json:"items"`
}

// BackupReport is what the backup job posts.
type BackupReport struct {
	Status     string `json:"status"` // ok or failed
	Step       string `json:"step,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Commits    int    `json:"commits,omitempty"`
	Files      int    `json:"files,omitempty"`
	NewFiles   int    `json:"new_files,omitempty"`
	FilesBytes int64  `json:"files_bytes,omitempty"`
	At         string `json:"at,omitempty"`
}

// backupState is the backup file on the data volume: the latest report
// and the latest success.
type backupState struct {
	Last   BackupReport `json:"last"`
	LastOK BackupReport `json:"last_ok"`
}

// backupMaxAge is the age past which the latest good backup counts as
// missing: the job runs daily.
const backupMaxAge = 36 * time.Hour

// pushMaxLag is how long the clone may be out of step before it is red.
const pushMaxLag = 15 * time.Minute

type opsState struct {
	mu sync.Mutex
	// inStepAt is when the clone was last seen in step with the remote;
	// failingSince when the current failure began.
	inStepAt, failingSince time.Time
	// campaignErr is the latest failed sending round, campaignErrAt when.
	campaignErr   string
	campaignErrAt time.Time
	// prunedAt is when the expired undo entries were last removed.
	prunedAt time.Time
}

// noteSync samples the store's sync state.
func (s *Service) noteSync() {
	now := s.Now()
	err := s.store.Err()
	st := &s.ops
	st.mu.Lock()
	defer st.mu.Unlock()
	if err == nil {
		st.inStepAt, st.failingSince = now, time.Time{}
	} else if st.failingSince.IsZero() {
		st.failingSince = now
	}
}

// noteCampaignRound records the outcome of a sending round.
func (s *Service) noteCampaignRound(err error) {
	st := &s.ops
	st.mu.Lock()
	defer st.mu.Unlock()
	if err == nil {
		st.campaignErr, st.campaignErrAt = "", time.Time{}
		return
	}
	st.campaignErr, st.campaignErrAt = err.Error(), s.Now()
}

// RunStatus samples the sync state every interval until ctx ends, so the
// status knows since when the clone is out of step.
func (s *Service) RunStatus(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.noteSync()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) backupPath() string {
	if s.StateDir == "" {
		return ""
	}
	return filepath.Join(s.StateDir, "backup.json")
}

func (s *Service) readBackup() (backupState, error) {
	var b backupState
	p := s.backupPath()
	if p == "" {
		return b, nil
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	return b, json.Unmarshal(raw, &b)
}

// ReportBackup records the backup job's report; a failure notifies every
// admin.
func (s *Service) ReportBackup(in BackupReport) error {
	in.Status = strings.TrimSpace(in.Status)
	if in.Status != "ok" && in.Status != "failed" {
		return invalid("status is ok or failed")
	}
	if s.backupPath() == "" {
		return &Error{Status: http.StatusServiceUnavailable, Code: "noStateDir", Detail: "The server has no place to keep this history. Ask an administrator to set it up.", Debug: "the server runs without a state directory (--data)"}
	}
	in.At = s.stamp()
	b, err := s.readBackup()
	if err != nil {
		slog.Warn("status: the previous backup report does not read; starting over", "err", err)
	}
	b.Last = in
	if in.Status == "ok" {
		b.LastOK = in
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if err := statefile.Write(s.backupPath(), raw); err != nil {
		return err
	}
	if in.Status == "ok" {
		slog.Info("backup: the job reports a good backup", "commit", in.Commit, "files", in.Files, "new_files", in.NewFiles)
		return nil
	}
	slog.Error("BACKUP FAILED: the backup job reports a failure", "step", in.Step, "detail", in.Detail)
	now := s.Now()
	body := "The daily backup of the data repository and the files failed"
	if in.Step != "" {
		body += " at the step " + in.Step
	}
	body += "."
	if in.Detail != "" {
		body += "\n\n" + in.Detail
	}
	body += "\n\nThe job runs again tomorrow; run backup.sh by hand on the VM to retry now."
	var ns []model.Notification
	for _, login := range s.adminLogins() {
		ns = append(ns, model.Notification{ID: newID(now), Login: login, Kind: model.NotifySystem, At: now.UTC().Format(time.RFC3339),
			Subject: "The backup failed", Body: body})
	}
	if len(ns) == 0 {
		return nil
	}
	return s.store.Apply(RemindActor, "backup failed: notify the admins", storeNotifications(ns))
}

// adminLogins are the admins: AEMARKET_ADMINS and the policy's.
func (s *Service) adminLogins() []string {
	seen := map[string]bool{}
	var out []string
	add := func(l string) {
		l = strings.TrimSpace(l)
		if l != "" && !seen[strings.ToLower(l)] {
			seen[strings.ToLower(l)] = true
			out = append(out, l)
		}
	}
	for _, a := range s.Ops.Admins {
		add(a)
	}
	if p, err := s.store.Policy(); err == nil {
		for _, a := range p.Admins {
			add(a)
		}
	}
	sort.Strings(out)
	return out
}

// OpsStatus is the status for admins.
func (s *Service) OpsStatus() Status {
	s.noteSync()
	now := s.Now()
	var out Status
	add := func(it StatusItem) {
		if it.State == StatusRed {
			out.Red = true
		}
		out.Items = append(out.Items, it)
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	st := &s.ops
	st.mu.Lock()
	inStep, failing, cErr, cAt := st.inStepAt, st.failingSince, st.campaignErr, st.campaignErrAt
	st.mu.Unlock()

	// The push.
	if err := s.store.Err(); err == nil {
		add(StatusItem{Key: "push", Title: "Data pushed", State: StatusOK, Detail: "The clone is in step with the data repository.", At: stamp(inStep)})
	} else {
		state := StatusWarn
		if !failing.IsZero() && now.Sub(failing) > pushMaxLag {
			state = StatusRed
		}
		detail := "Pushing to the data repository fails: " + err.Error() + ". The changes stay in the clone and the push is retried every minute."
		if !inStep.IsZero() {
			detail += " Last in step " + humanAgo(now.Sub(inStep)) + "."
		}
		add(StatusItem{Key: "push", Title: "Data not pushed", State: state, Detail: detail, At: stamp(failing)})
	}

	// Campaign sending.
	d := s.store.Data()
	sending := 0
	for _, c := range d.CRM.Campaigns {
		if c.Status == model.CampaignSending || c.Status == model.CampaignScheduled {
			sending++
		}
	}
	switch held := d.Settings.Campaigns.State; {
	case held.Held():
		add(StatusItem{Key: "sending", Title: "Campaign sending on hold", State: StatusRed,
			Detail: "Sending is on hold because " + held.HeldReason + ". No campaign email goes out until an admin resumes sending on the Deliverability screen.",
			At:     held.HeldAt})
	case cErr != "" && sending > 0:
		add(StatusItem{Key: "sending", Title: "Campaign sending paused", State: StatusRed,
			Detail: fmt.Sprintf("%d campaigns wait to send, and the last sending round failed: %s", sending, cErr), At: stamp(cAt)})
	case cErr != "":
		add(StatusItem{Key: "sending", Title: "Campaign sending", State: StatusWarn, Detail: "The last sending round failed: " + cErr, At: stamp(cAt)})
	default:
		add(StatusItem{Key: "sending", Title: "Campaign sending", State: StatusOK, Detail: "Nothing holds campaign sending."})
	}

	for _, it := range s.fileStatus() {
		add(it)
	}
	add(s.repositoryStatus())

	// The forms queue.
	if n := s.QueuedSubmissions(); n > 0 {
		add(StatusItem{Key: "forms_queue", Title: "Form submissions waiting", State: StatusRed,
			Detail: fmt.Sprintf("%d form submissions are kept on the server because the data could not be written; they are applied as soon as writing works.", n)})
	}

	// Mailboxes.
	var reconsent []string
	for _, m := range d.Mailboxes {
		if model.MailboxNeedsReconsent(m) {
			reconsent = append(reconsent, m.Email)
		}
	}
	if len(reconsent) > 0 {
		add(StatusItem{Key: "mailboxes", Title: "Mailboxes to sign in again", State: StatusWarn,
			Detail: "These mailboxes must be signed in again to sync and send: " + strings.Join(reconsent, ", ") + "."})
	}

	// The backup.
	b, err := s.readBackup()
	switch {
	case err != nil:
		add(StatusItem{Key: "backup", Title: "Backup", State: StatusRed, Detail: "The backup report does not read: " + err.Error()})
	case b.Last.Status == "failed":
		detail := "The latest backup failed"
		if b.Last.Step != "" {
			detail += " at the step " + b.Last.Step
		}
		if b.Last.Detail != "" {
			detail += ": " + b.Last.Detail
		}
		detail += "."
		if t, ok := parseStamp(b.LastOK.At); ok {
			detail += " The latest good one is " + humanAgo(now.Sub(t)) + " old."
		}
		add(StatusItem{Key: "backup", Title: "Backup failed", State: StatusRed, Detail: detail, At: b.Last.At})
	default:
		t, ok := parseStamp(b.LastOK.At)
		switch {
		case !ok:
			add(StatusItem{Key: "backup", Title: "No backup reported", State: StatusRed,
				Detail: "The backup job has not reported a backup to this server yet."})
		case now.Sub(t) > backupMaxAge:
			add(StatusItem{Key: "backup", Title: "Backup too old", State: StatusRed,
				Detail: "The latest good backup is " + humanAgo(now.Sub(t)) + " old; the job runs daily.", At: b.LastOK.At})
		default:
			add(StatusItem{Key: "backup", Title: "Backup", State: StatusOK,
				Detail: fmt.Sprintf("The latest backup is %s old: %d commits, %d files.", humanAgo(now.Sub(t)), b.LastOK.Commits, b.LastOK.Files), At: b.LastOK.At})
		}
	}
	return out
}

// fileStatus are the lines of the data files that do not decode and of
// those read repaired.
func (s *Service) fileStatus() []StatusItem {
	var out []StatusItem
	broken, damaged := s.store.BrokenFiles(), s.store.DamagedFiles()
	if len(broken) > 0 {
		paths := make([]string, 0, len(broken))
		for _, b := range broken {
			paths = append(paths, b.Path)
		}
		sort.Strings(paths)
		out = append(out, StatusItem{Key: "unreadable", State: StatusRed, Files: paths,
			Title: fmt.Sprintf("%s not read: %s", countOf(len(paths), "data file does", "data files do"), fileNames(paths)),
			Detail: fmt.Sprintf("%s missing from the CRM, and cannot be changed, until the files are fixed in the data repository: %s.",
				countOf(len(paths), "record is", "records are"), strings.Join(paths, ", "))})
	} else {
		out = append(out, StatusItem{Key: "unreadable", Title: "Data files", State: StatusOK, Detail: "Every file of the data repository reads."})
	}
	if len(damaged) > 0 {
		sort.Strings(damaged)
		out = append(out, StatusItem{Key: "damaged", Title: "Data files to repair", State: StatusWarn, Files: damaged,
			Detail: fmt.Sprintf("%s written wrong by an earlier version. The CRM shows them complete, and each is put right when it is next changed. To repair all of them in the data repository, run aemarket data repair on a clone of it.",
				countOf(len(damaged), "file was", "files were"))})
	}
	return out
}

// repositoryStatus is the line about the objects of the git repositories: a
// clone repaired after damage, and holes in the history.
func (s *Service) repositoryStatus() StatusItem {
	const key = "repository"
	h := s.store.DB().Health()
	if h.Degraded() {
		return StatusItem{Key: key, Title: "Data repository damaged", State: StatusRed, Detail: strings.Join(h.Problems(), " ")}
	}
	it := StatusItem{Key: key, Title: "Data repository", State: StatusOK, Detail: "The history has not been checked for damage yet since the start."}
	if !h.CheckedAt.IsZero() {
		it.Detail, it.At = "The whole history reads.", h.CheckedAt.UTC().Format(time.RFC3339)
	}
	return it
}

// fileNames names a few files of a list.
func fileNames(paths []string) string {
	const shown = 3
	if len(paths) <= shown {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:shown], ", "), len(paths)-shown)
}

func storeNotifications(ns []model.Notification) store.Change {
	return store.Change{CRM: store.CRMChange{Notifications: ns}}
}

func parseStamp(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

// humanAgo says a duration the way a person would.
func humanAgo(d time.Duration) string {
	switch {
	case d < 2*time.Minute:
		return "a minute"
	case d < 2*time.Hour:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}
