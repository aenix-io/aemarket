package sales

// The records of v3: playbooks and their templates, the sequence state per
// company, the drafts waiting for approval, the mailboxes we send from and
// the credits enrichment spent. Design: docs/design/sales.md, "v3".

// Condition is a step's `when` or `unless`: every field set must hold;
// Any holds when one of its conditions does, All when each does.
type Condition struct {
	StageAtLeast PersonStage `yaml:"stage_at_least,omitempty" json:"stage_at_least,omitempty"`
	Replied      *bool       `yaml:"replied,omitempty" json:"replied,omitempty"`
	// NoReplyAfter is a duration ("10d", "2w") since our latest email to
	// the current person without an answer.
	NoReplyAfter string      `yaml:"no_reply_after,omitempty" json:"no_reply_after,omitempty"`
	Bounced      *bool       `yaml:"bounced,omitempty" json:"bounced,omitempty"`
	PersonLeft   *bool       `yaml:"person_left,omitempty" json:"person_left,omitempty"`
	Any          []Condition `yaml:"any,omitempty" json:"any,omitempty"`
	All          []Condition `yaml:"all,omitempty" json:"all,omitempty"`
	// The conditions of graph playbooks (version 2). Connected: the person
	// is a LinkedIn connection at all; Accepted: they accepted a request
	// since they entered the sequence; OpenedProfile: they opened our
	// profile since then.
	Connected     *bool `yaml:"connected,omitempty" json:"connected,omitempty"`
	Accepted      *bool `yaml:"accepted,omitempty" json:"accepted,omitempty"`
	OpenedProfile *bool `yaml:"opened_profile,omitempty" json:"opened_profile,omitempty"`
	// NoChangeAfter is a duration since the person reached the current
	// step: nothing else happened for that long.
	NoChangeAfter string `yaml:"no_change_after,omitempty" json:"no_change_after,omitempty"`
	// Signal is the least relevance (1–3) of a company signal dated after
	// the person entered the sequence.
	Signal int        `yaml:"signal,omitempty" json:"signal,omitempty"`
	Not    *Condition `yaml:"not,omitempty" json:"not,omitempty"`
}

// The kinds of a step.
const (
	StepEmail        = "email"
	StepLinkedInTask = "linkedin_task"
	StepWait         = "wait"
	StepNote         = "note"
	StepSwitch       = "switch"
)

// Step is one step of a playbook. Exactly one of Send, Wait and Switch is
// set; Send is email, linkedin_task or note.
type Step struct {
	ID       string `yaml:"id" json:"id"`
	Send     string `yaml:"send,omitempty" json:"send,omitempty"`
	To       string `yaml:"to,omitempty" json:"to,omitempty"`
	Template string `yaml:"template,omitempty" json:"template,omitempty"`
	Wait     string `yaml:"wait,omitempty" json:"wait,omitempty"`
	Switch   string `yaml:"switch,omitempty" json:"switch,omitempty"`
	// When holds the step until it is true; Unless skips it when true.
	When   *Condition `yaml:"when,omitempty" json:"when,omitempty"`
	Unless *Condition `yaml:"unless,omitempty" json:"unless,omitempty"`
	// Auto sends the step's unedited fills without the approval queue,
	// within the mailbox caps — only when its template is approved.
	Auto bool `yaml:"auto,omitempty" json:"auto,omitempty"`
	// Task is a LinkedIn task's text; Touch the kind its done-button logs
	// (message by default).
	Task  string    `yaml:"task,omitempty" json:"task,omitempty"`
	Touch TouchKind `yaml:"touch,omitempty" json:"touch,omitempty"`
	Note  string    `yaml:"note,omitempty" json:"note,omitempty"`

	// The keys of graph playbooks (version 2). A step is one of linkedin,
	// email, task (call, meeting or other: Task names the kind there),
	// wait, branch, goto or switch.
	LinkedIn string `yaml:"linkedin,omitempty" json:"linkedin,omitempty"`
	// Email is the template; Variants split the people evenly between
	// several templates, which then go instead of it (A/B); Thread names
	// an earlier email step whose thread this one replies in.
	Email    string   `yaml:"email,omitempty" json:"email,omitempty"`
	Variants []string `yaml:"variants,omitempty" json:"variants,omitempty"`
	Thread   string   `yaml:"thread,omitempty" json:"thread,omitempty"`
	// Branch takes the first arm whose condition holds and waits while
	// none does.
	Branch []BranchArm `yaml:"branch,omitempty" json:"branch,omitempty"`
	// Goto jumps; Next is where the step leads instead of the step after
	// it: a step id, end (the person is done) or switch (the next person
	// takes their place).
	Goto string `yaml:"goto,omitempty" json:"goto,omitempty"`
	Next string `yaml:"next,omitempty" json:"next,omitempty"`
	// After holds the step this long after the person reached it.
	After string `yaml:"after,omitempty" json:"after,omitempty"`
}

// BranchArm is one way out of a branch.
type BranchArm struct {
	When Condition `yaml:"when" json:"when"`
	Goto string    `yaml:"goto" json:"goto"`
}

// The kinds of graph steps besides wait and switch.
const (
	StepLinkedIn = "linkedin"
	StepTask     = "task"
	StepBranch   = "branch"
	StepGoto     = "goto"
)

// The special targets of goto, next and a branch arm.
const (
	TargetEnd    = "end"
	TargetSwitch = "switch"
)

// The LinkedIn actions of a graph step.
const (
	LinkedInViewProfile = "view_profile"
	LinkedInCommentPost = "comment_post"
	LinkedInConnect     = "connect"
	LinkedInMessage     = "message"
	LinkedInInMail      = "inmail"
)

// LinkedInActions lists them in the order a person meets them.
var LinkedInActions = []string{LinkedInViewProfile, LinkedInCommentPost, LinkedInConnect, LinkedInMessage, LinkedInInMail}

// The kinds of a graph task step.
const (
	TaskCall    = "call"
	TaskMeeting = "meeting"
	TaskOther   = "other"
)

// GraphKind is what a step of a graph playbook does.
func (s Step) GraphKind() string {
	switch {
	case s.LinkedIn != "":
		return StepLinkedIn
	case s.Email != "" || len(s.Variants) > 0:
		return StepEmail
	case len(s.Branch) > 0:
		return StepBranch
	case s.Goto != "":
		return StepGoto
	case s.Wait != "":
		return StepWait
	case s.Switch != "":
		return StepSwitch
	case s.Task != "":
		return StepTask
	case s.Send == StepNote:
		return StepNote
	}
	return ""
}

// PeopleRule is how a graph playbook chooses the people it works at once.
type PeopleRule struct {
	// Roles order the candidates as a linear playbook's roles do.
	Roles []Role `yaml:"roles,omitempty" json:"roles,omitempty"`
	// MaxParallel is how many people are worked at the same time (1 when
	// unset); Stagger how much later each next person starts.
	MaxParallel int    `yaml:"max_parallel,omitempty" json:"max_parallel,omitempty"`
	Stagger     string `yaml:"stagger,omitempty" json:"stagger,omitempty"`
	// MinSeniority leaves out people of a known level below it.
	MinSeniority Seniority `yaml:"min_seniority,omitempty" json:"min_seniority,omitempty"`
}

// Schedule is when a graph playbook acts: on the days named, within the
// window of the person's local time; MailboxCap lowers each mailbox's
// daily cap for this playbook's email.
type Schedule struct {
	Days       []string `yaml:"days,omitempty" json:"days,omitempty"`
	Window     string   `yaml:"window,omitempty" json:"window,omitempty"`
	MailboxCap int      `yaml:"mailbox_cap,omitempty" json:"mailbox_cap,omitempty"`
}

// AccountReaction is what a graph playbook does when something happens at
// the company: stop everyone, hand over with a deal, restart on news.
type AccountReaction struct {
	StopAll          *bool  `yaml:"stop_all,omitempty" json:"stop_all,omitempty"`
	CreateDeal       bool   `yaml:"create_deal,omitempty" json:"create_deal,omitempty"`
	RelevanceAtLeast int    `yaml:"relevance_at_least,omitempty" json:"relevance_at_least,omitempty"`
	RestartAt        string `yaml:"restart_at,omitempty" json:"restart_at,omitempty"`
	Reason           string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// AccountReactions are a graph playbook's `on_account`.
type AccountReactions struct {
	Replied *AccountReaction `yaml:"replied,omitempty" json:"replied,omitempty"`
	Meeting *AccountReaction `yaml:"meeting,omitempty" json:"meeting,omitempty"`
	Signal  *AccountReaction `yaml:"signal,omitempty" json:"signal,omitempty"`
}

// Kind is what the step does.
func (s Step) Kind() string {
	switch {
	case s.Wait != "":
		return StepWait
	case s.Switch != "":
		return StepSwitch
	case s.Send == StepLinkedInTask, s.Send == StepNote:
		return s.Send
	}
	return StepEmail
}

// Reaction is what a playbook does on a reply, a meeting or a signal.
type Reaction struct {
	Stop             bool   `yaml:"stop,omitempty" json:"stop,omitempty"`
	Log              string `yaml:"log,omitempty" json:"log,omitempty"`
	RelevanceAtLeast int    `yaml:"relevance_at_least,omitempty" json:"relevance_at_least,omitempty"`
	RestartAt        string `yaml:"restart_at,omitempty" json:"restart_at,omitempty"`
	Reason           string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// Reactions are a playbook's `on`.
type Reactions struct {
	Replied *Reaction `yaml:"replied,omitempty" json:"replied,omitempty"`
	Meeting *Reaction `yaml:"meeting,omitempty" json:"meeting,omitempty"`
	Signal  *Reaction `yaml:"signal,omitempty" json:"signal,omitempty"`
}

// AppliesTo is which companies a playbook enrols: a segment, and a tier
// when set. Manual turns enrolment off: companies are started by hand.
type AppliesTo struct {
	Segment Segment `yaml:"segment,omitempty" json:"segment,omitempty"`
	Tier    int     `yaml:"tier,omitempty" json:"tier,omitempty"`
	Manual  bool    `yaml:"manual,omitempty" json:"manual,omitempty"`
}

// Playbook is an account sequence: the people we work through at a
// company, in order of roles, and the steps with each.
type Playbook struct {
	ID        string    `yaml:"-" json:"id"`
	Name      string    `yaml:"name" json:"name"`
	AppliesTo AppliesTo `yaml:"applies_to" json:"applies_to"`
	Roles     []Role    `yaml:"roles,omitempty" json:"roles"`
	Steps     []Step    `yaml:"steps" json:"steps"`
	On        Reactions `yaml:"on,omitempty" json:"on"`
	// Version 2 is a graph playbook; one with people, schedule,
	// on_account or a graph step key is one without saying so.
	Version   int               `yaml:"version,omitempty" json:"version,omitempty"`
	People    *PeopleRule       `yaml:"people,omitempty" json:"people,omitempty"`
	Schedule  *Schedule         `yaml:"schedule,omitempty" json:"schedule,omitempty"`
	OnAccount *AccountReactions `yaml:"on_account,omitempty" json:"on_account,omitempty"`
	Extra     map[string]any    `yaml:",inline" json:"-"`
}

// IsGraph reports a graph playbook (version 2): several people at once,
// each with their own position in a graph of steps.
func (pb Playbook) IsGraph() bool {
	if pb.Version >= 2 || pb.People != nil || pb.Schedule != nil || pb.OnAccount != nil {
		return true
	}
	for _, s := range pb.Steps {
		if s.LinkedIn != "" || s.Email != "" || len(s.Variants) > 0 || len(s.Branch) > 0 || s.Goto != "" || s.Next != "" ||
			s.After != "" || s.Thread != "" {
			return true
		}
	}
	return false
}

// Template is an approved text with placeholders, kept as
// templates/<id>.md: YAML front matter (subject, approval) and the body.
type Template struct {
	ID         string `yaml:"-" json:"id"`
	Subject    string `yaml:"subject" json:"subject"`
	ApprovedBy string `yaml:"approved_by,omitempty" json:"approved_by,omitempty"`
	ApprovedAt string `yaml:"approved_at,omitempty" json:"approved_at,omitempty"`
	Body       string `yaml:"-" json:"body"`
}

// Approved reports a template someone approved since its last edit.
func (t Template) Approved() bool { return t.ApprovedBy != "" && t.ApprovedAt != "" }

// The states of a sequence.
const (
	SeqActive  = "active"
	SeqPaused  = "paused"
	SeqStopped = "stopped"
	SeqDone    = "done"
)

// SeqEvent is one decision of a sequence, with its reason in words.
type SeqEvent struct {
	At       string `yaml:"at" json:"at"`
	Kind     string `yaml:"kind" json:"kind"`
	Step     string `yaml:"step,omitempty" json:"step,omitempty"`
	PersonID string `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	DraftID  string `yaml:"draft_id,omitempty" json:"draft_id,omitempty"`
	Reason   string `yaml:"reason,omitempty" json:"reason,omitempty"`
	By       string `yaml:"by,omitempty" json:"by,omitempty"`
}

// Sequence is the state of one company's sequence
// (sequences/<company-id>.yaml).
type Sequence struct {
	CompanyID string `yaml:"-" json:"company_id"`
	Playbook  string `yaml:"playbook" json:"playbook"`
	PersonID  string `yaml:"person_id,omitempty" json:"person_id,omitempty"`
	Step      string `yaml:"step,omitempty" json:"step,omitempty"`
	// StepSince is the day the current step became current.
	StepSince string `yaml:"step_since,omitempty" json:"step_since,omitempty"`
	Status    string `yaml:"status" json:"status"`
	// StatusReason says why a sequence stopped, paused or finished.
	StatusReason string `yaml:"status_reason,omitempty" json:"status_reason,omitempty"`
	StartedAt    string `yaml:"started_at,omitempty" json:"started_at,omitempty"`
	// Round counts the person switches and restarts; a draft belongs to
	// the round it was made in. RoundSince is when the round began.
	Round      int    `yaml:"round,omitempty" json:"round"`
	RoundSince string `yaml:"round_since,omitempty" json:"round_since,omitempty"`
	// RestartedAt is the day of the latest restart on a signal.
	RestartedAt string `yaml:"restarted_at,omitempty" json:"restarted_at,omitempty"`
	// LastSentAt is our latest email to the current person.
	LastSentAt string `yaml:"last_sent_at,omitempty" json:"last_sent_at,omitempty"`
	// Tried are the people worked through before; Declined answered no;
	// Bounced had an address that bounced.
	Tried    []string   `yaml:"tried,omitempty" json:"tried,omitempty"`
	Declined []string   `yaml:"declined,omitempty" json:"declined,omitempty"`
	Bounced  []string   `yaml:"bounced,omitempty" json:"bounced,omitempty"`
	History  []SeqEvent `yaml:"history,omitempty" json:"history"`
	// People are the positions of a graph playbook's people, in the order
	// they were chosen; PersonID and Step then name the first one active.
	People []SeqPerson    `yaml:"people,omitempty" json:"people,omitempty"`
	Extra  map[string]any `yaml:",inline" json:"-"`
}

// The states of a person in a graph sequence.
const (
	PersonScheduled = "scheduled" // chosen, starts on StartAt
	PersonActive    = "active"
	PersonDone      = "done"     // reached the end
	PersonSwitched  = "switched" // a switch: the next person takes the place
	PersonStopped   = "stopped"  // the account's answer stopped everyone
	PersonBounced   = "bounced"
	PersonLeft      = "left"
	PersonDeclined  = "declined"
)

// SeqPerson is one person's position in a graph sequence.
type SeqPerson struct {
	PersonID string `yaml:"person_id" json:"person_id"`
	Status   string `yaml:"status" json:"status"`
	Reason   string `yaml:"reason,omitempty" json:"reason,omitempty"`
	// StartAt is the day the person starts (the stagger); StartedAt the
	// day they did.
	StartAt   string `yaml:"start_at,omitempty" json:"start_at,omitempty"`
	StartedAt string `yaml:"started_at,omitempty" json:"started_at,omitempty"`
	Step      string `yaml:"step,omitempty" json:"step,omitempty"`
	StepSince string `yaml:"step_since,omitempty" json:"step_since,omitempty"`
	// Visit counts the steps the person entered: an email step entered
	// again in a loop makes a new draft.
	Visit int `yaml:"visit,omitempty" json:"visit"`
	// LastSentAt is our latest email to the person.
	LastSentAt string `yaml:"last_sent_at,omitempty" json:"last_sent_at,omitempty"`
	// Variants are the A/B templates the person got, by step.
	Variants map[string]string `yaml:"variants,omitempty" json:"variants,omitempty"`
	// DoneStep and DoneVisit mark a manual step done by its button.
	DoneStep  string `yaml:"done_step,omitempty" json:"done_step,omitempty"`
	DoneVisit int    `yaml:"done_visit,omitempty" json:"done_visit,omitempty"`
}

// Live reports a person still in the work: scheduled or active.
func (p SeqPerson) Live() bool { return p.Status == PersonScheduled || p.Status == PersonActive }

// The states of a draft.
const (
	DraftWaiting  = "waiting"  // in the approval queue
	DraftApproved = "approved" // approved, goes when the mailbox's cap allows
	DraftSent     = "sent"
	DraftSkipped  = "skipped"
	DraftFailed   = "failed"
	// DraftSending is a draft handed to the mailbox right now: recorded
	// before the mailbox gets it, so a crash never sends it twice. One
	// left behind by a stopped server becomes failed with the reason, and
	// is sent again only when the owner approves it again.
	DraftSending = "sending"
)

// Draft is an email a sequence step made (drafts/<id>.yaml): the template
// filled for the person, perhaps a personal paragraph Claude proposed,
// waiting for the owner's approval.
type Draft struct {
	ID        string `yaml:"-" json:"id"`
	CompanyID string `yaml:"company_id" json:"company_id"`
	PersonID  string `yaml:"person_id" json:"person_id"`
	Playbook  string `yaml:"playbook" json:"playbook"`
	Step      string `yaml:"step" json:"step"`
	Round     int    `yaml:"round,omitempty" json:"round"`
	// Visit is the person's step visit in a graph sequence; Variant the
	// A/B template the person got.
	Visit    int    `yaml:"visit,omitempty" json:"visit,omitempty"`
	Variant  string `yaml:"variant,omitempty" json:"variant,omitempty"`
	Template string `yaml:"template" json:"template"`
	To       string `yaml:"to" json:"to"`
	Subject  string `yaml:"subject" json:"subject"`
	Body     string `yaml:"body" json:"body"`
	// Personal is the paragraph written for this person (Claude's
	// proposal or the owner's), placed where {{personal}} stands.
	Personal string `yaml:"personal,omitempty" json:"personal,omitempty"`
	// Missing are placeholders the person's record could not fill.
	Missing []string `yaml:"missing,omitempty" json:"missing,omitempty"`
	// Auto: the step sends unedited fills without approval.
	Auto bool `yaml:"auto,omitempty" json:"auto,omitempty"`
	// Edited: the text differs from the template's fill.
	Edited    bool   `yaml:"edited,omitempty" json:"edited,omitempty"`
	Status    string `yaml:"status" json:"status"`
	MailboxID string `yaml:"mailbox_id,omitempty" json:"mailbox_id,omitempty"`
	// ThreadOf is the Gmail thread a follow-up continues.
	ThreadOf  string `yaml:"thread_of,omitempty" json:"thread_of,omitempty"`
	ThreadID  string `yaml:"thread_id,omitempty" json:"thread_id,omitempty"`
	MessageID string `yaml:"message_id,omitempty" json:"message_id,omitempty"`
	CreatedAt string `yaml:"created_at" json:"created_at"`
	DecidedBy string `yaml:"decided_by,omitempty" json:"decided_by,omitempty"`
	DecidedAt string `yaml:"decided_at,omitempty" json:"decided_at,omitempty"`
	SentAt    string `yaml:"sent_at,omitempty" json:"sent_at,omitempty"`
	// Reply is how the person answered: reply, negative, out_of_office
	// or bounce.
	Reply   string         `yaml:"reply,omitempty" json:"reply,omitempty"`
	ReplyAt string         `yaml:"reply_at,omitempty" json:"reply_at,omitempty"`
	Error   string         `yaml:"error,omitempty" json:"error,omitempty"`
	Extra   map[string]any `yaml:",inline" json:"-"`
}

// Open reports a draft still on its way: waiting or approved.
func (d Draft) Open() bool { return d.Status == DraftWaiting || d.Status == DraftApproved }

// Mailbox is one of our Google Workspace mailboxes (mailboxes/<id>.yaml).
// Token is the refresh token sealed with AEMARKET_SECRET_KEY: it never
// leaves the server, in JSON or anywhere else.
type Mailbox struct {
	ID       string `yaml:"-" json:"id"`
	Email    string `yaml:"email" json:"email"`
	Name     string `yaml:"name,omitempty" json:"name,omitempty"`
	Provider string `yaml:"provider" json:"provider"`
	Token    string `yaml:"token,omitempty" json:"-"`
	// DailyCap overrides the settings' cap for this mailbox; 0 is the
	// settings'.
	DailyCap    int    `yaml:"daily_cap,omitempty" json:"daily_cap,omitempty"`
	Paused      bool   `yaml:"paused,omitempty" json:"paused"`
	ConnectedAt string `yaml:"connected_at" json:"connected_at"`
	ConnectedBy string `yaml:"connected_by,omitempty" json:"connected_by,omitempty"`
	// Cursor is where reply detection read up to (Gmail's history id) as of
	// the last commit; the executor's state file has it since.
	Cursor string `yaml:"cursor,omitempty" json:"-"`
	// Warm-up: the account at the warm-up service, its state and score.
	// WarmupAt and HealthAt are when the check last found a change.
	WarmupID    string   `yaml:"warmup_id,omitempty" json:"warmup_id,omitempty"`
	WarmupState string   `yaml:"warmup_state,omitempty" json:"warmup_state,omitempty"`
	WarmupScore *float64 `yaml:"warmup_score,omitempty" json:"warmup_score,omitempty"`
	WarmupAt    string   `yaml:"warmup_at,omitempty" json:"warmup_at,omitempty"`
	HealthError string   `yaml:"health_error,omitempty" json:"health_error,omitempty"`
	HealthAt    string   `yaml:"health_at,omitempty" json:"health_at,omitempty"`
	// Owner is the login whose mailbox it is: only they write from it in
	// the CRM. Empty on a mailbox connected before owners: ConnectedBy.
	Owner string `yaml:"owner,omitempty" json:"owner,omitempty"`
	// Scopes are the OAuth scopes the mailbox granted; empty on a mailbox
	// connected before they were recorded.
	Scopes []string `yaml:"scopes,omitempty" json:"scopes,omitempty"`
	// ShareThreads is the mailbox's default for the threads synced from
	// it: shared with the team, or private to the owner (the default).
	ShareThreads bool           `yaml:"share_threads,omitempty" json:"share_threads"`
	Extra        map[string]any `yaml:",inline" json:"-"`
}

// Credit is one spend of enrichment credits (credits/<yyyy>/<mm>/<id>.yaml).
type Credit struct {
	ID      string         `yaml:"-" json:"id"`
	At      string         `yaml:"at" json:"at"`
	Source  string         `yaml:"source" json:"source"`
	What    string         `yaml:"what" json:"what"`
	Credits int            `yaml:"credits" json:"credits"`
	By      string         `yaml:"by,omitempty" json:"by,omitempty"`
	Extra   map[string]any `yaml:",inline" json:"-"`
}

// Provenance says where an enriched field came from.
type Provenance struct {
	Source string `yaml:"source" json:"source"`
	At     string `yaml:"at" json:"at"`
}

// MailSettings are the sending rules.
type MailSettings struct {
	// DailyCap is a warmed mailbox's emails per day.
	DailyCap int `yaml:"daily_cap" json:"daily_cap"`
	// A new mailbox ramps: RampStart a day on its first day, RampPerDay
	// more each day after, up to DailyCap.
	RampStart  int `yaml:"ramp_start" json:"ramp_start"`
	RampPerDay int `yaml:"ramp_per_day" json:"ramp_per_day"`
	// WarmupFloor is the warm-up score a mailbox needs to send (0–100);
	// a mailbox without a score is not held back.
	WarmupFloor float64 `yaml:"warmup_floor" json:"warmup_floor"`
	// SenderName fills {{sender_name}}.
	SenderName string `yaml:"sender_name,omitempty" json:"sender_name,omitempty"`
}

// EnrichmentSettings are the credit budget and the Clay routines.
type EnrichmentSettings struct {
	// MonthlyCredits is the budget per calendar month; 0 is none allowed.
	MonthlyCredits int `yaml:"monthly_credits" json:"monthly_credits"`
	// ClayPeopleRoutine and ClayCompanyRoutine are the Clay routines the
	// enricher runs.
	ClayPeopleRoutine  string `yaml:"clay_people_routine,omitempty" json:"clay_people_routine,omitempty"`
	ClayCompanyRoutine string `yaml:"clay_company_routine,omitempty" json:"clay_company_routine,omitempty"`
}
