package sales

import (
	"strings"
	"testing"
)

// The playbook of docs/design/crm.md, as typed.
const designGraph = `name: Dream 100 — multithread
applies_to: {segment: dream100, tier: 1}
people:
  roles: [decision_maker, champion, technical]
  max_parallel: 3
  stagger: 2d
  min_seniority: manager
schedule:
  days: [mon, tue, wed, thu]
  window: "09:00-17:00"
  mailbox_cap: 30
steps:
  - id: view
    linkedin: view_profile
  - id: comment
    linkedin: comment_post
    after: 1d
  - id: connect
    linkedin: connect
    after: 2d
    note: "{{personal}}"
  - id: branch_connect
    branch:
      - when: {connected: true}
        goto: li_message
      - when: {no_change_after: 5d}
        goto: email1
  - id: li_message
    linkedin: message
    template: li-intro
    next: end
  - id: email1
    email: intro
    variants: [intro-a, intro-b]
  - id: branch_email
    branch:
      - when: {replied: true}
        goto: end
      - when: {bounced: true}
        goto: switch
      - when: {no_reply_after: 4d}
        goto: email2
  - id: email2
    email: follow-up
    thread: email1
  - id: call
    task: call
    after: 3d
on_account:
  replied: {stop_all: true}
  meeting: {stop_all: true, create_deal: true}
  signal: {relevance_at_least: 3, restart_at: comment}
`

func TestCheckDesignGraph(t *testing.T) {
	pb, problems := CheckPlaybookText("multi", designGraph, graphTemplates())
	if len(problems) != 0 {
		t.Fatalf("the design's playbook is sound: %v", problems)
	}
	if !pb.IsGraph() || pb.People.MaxParallel != 3 || pb.Schedule.MailboxCap != 30 || !pb.OnAccount.Meeting.CreateDeal || len(pb.Steps) != 9 {
		t.Fatalf("read %+v", pb)
	}
}

func TestCheckLinearUnchanged(t *testing.T) {
	text := "name: X\nroles: [champion]\nsteps:\n  - id: intro\n    send: email\n    template: intro\n  - id: w\n    wait: 5d\non:\n  replied: {stop: true}\n"
	if pb, problems := CheckPlaybookText("x", text, seqTemplates()); len(problems) != 0 || pb.IsGraph() {
		t.Fatalf("a v3 playbook still reads and checks: %v", problems)
	}
	text = "name: X\nsteps:\n  - id: intro\n    send: email\n    template: nope\n"
	_, problems := CheckPlaybookText("x", text, seqTemplates())
	if len(problems) != 1 || problems[0].String() != `line 3: step "intro": no template "nope"` {
		t.Fatalf("a v3 problem gets its step's line: %v", problems)
	}
	_, problems = CheckPlaybookText("x", "name: X\nstepz: []\n", nil)
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "does not read") || !strings.HasPrefix(problems[0].String(), "line 2: ") {
		t.Fatalf("unknown keys are refused with their line: %v", problems)
	}
	_, problems = CheckPlaybookText("x", "name: X\nroles: [boss]\nsteps:\n  - id: a\n    wait: 1d\n", nil)
	if len(problems) != 1 || problems[0].Line != 2 {
		t.Fatalf("a top-level problem gets its key's line: %v", problems)
	}
}

func TestCheckGraphProblems(t *testing.T) {
	head := "name: G\nversion: 2\nsteps:\n"
	cases := []struct {
		name  string
		steps string
		want  string // "line N: …" of the first problem
	}{
		{"unknown goto", "  - id: a\n    linkedin: connect\n  - id: b\n    goto: nowhere\n",
			`line 7: step "b": goto "nowhere" is not a step, end or switch`},
		{"unknown branch target", "  - id: a\n    branch:\n      - when: {replied: true}\n        goto: c\n",
			`line 6: step "a", arm 1: goto "c" is not a step, end or switch`},
		{"unknown next", "  - id: a\n    linkedin: connect\n    next: zz\n",
			`line 6: step "a": next "zz" is not a step, end or switch`},
		{"unreachable", "  - id: a\n    linkedin: connect\n    next: end\n  - id: b\n    linkedin: message\n",
			`line 7: step "b": no step leads here`},
		{"a loop that never waits", "  - id: a\n    linkedin: connect\n  - id: b\n    branch:\n      - when: {connected: true}\n        goto: a\n",
			`line 4: step "a": the loop a → b → a never waits`},
		{"missing template", "  - id: a\n    email: nope\n",
			`line 5: step "a": no template "nope"`},
		{"missing variant", "  - id: a\n    variants: [intro-a, nope]\n",
			`line 5: step "a": no template "nope"`},
		{"one variant", "  - id: a\n    variants: [intro-a]\n",
			`line 5: step "a": variants need at least two templates`},
		{"invalid condition", "  - id: a\n    branch:\n      - when: {no_reply_after: soon}\n        goto: end\n",
			`line 6: step "a", arm 1: no_reply_after is a number of days`},
		{"invalid signal relevance", "  - id: a\n    branch:\n      - when: {signal: 5}\n        goto: end\n",
			`line 6: step "a", arm 1: signal is a relevance from 1 to 3`},
		{"an arm without goto", "  - id: a\n    branch:\n      - when: {replied: true}\n",
			`line 6: step "a", arm 1: every arm says where to goto`},
		{"two kinds", "  - id: a\n    linkedin: connect\n    email: intro\n",
			`line 4: step "a": give exactly one of`},
		{"send in a graph", "  - id: a\n    send: email\n    template: intro\n",
			`line 5: step "a": a graph playbook uses email:, linkedin: or task: instead of send: email`},
		{"unknown linkedin action", "  - id: a\n    linkedin: poke\n",
			`line 5: step "a": linkedin is view_profile, comment_post, connect, message, inmail, not "poke"`},
		{"unknown task", "  - id: a\n    task: dance\n",
			`line 5: step "a": task is call, meeting or other, not "dance"`},
		{"thread not an email", "  - id: a\n    linkedin: connect\n  - id: b\n    email: intro\n    thread: a\n",
			`line 8: step "b": thread "a" is not an email step`},
		{"a duplicate id", "  - id: a\n    linkedin: connect\n  - id: a\n    linkedin: message\n",
			`line 6: step "a": the id is used twice`},
		{"a reserved id", "  - id: end\n    linkedin: connect\n",
			`line 4: step "end": end and switch are targets, not step ids`},
		{"bad after", "  - id: a\n    linkedin: connect\n    after: later\n",
			`line 6: step "a": after is a number of days`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, problems := CheckPlaybookText("g", head+c.steps, graphTemplates())
			if len(problems) == 0 || !strings.HasPrefix(problems[0].String(), c.want) {
				t.Fatalf("got %v, want %q", problems, c.want)
			}
		})
	}
}

func TestCheckGraphLoopsThatWait(t *testing.T) {
	head := "name: G\nversion: 2\nsteps:\n"
	for name, steps := range map[string]string{
		"a wait in the loop":  "  - id: a\n    linkedin: connect\n  - id: w\n    wait: 7d\n  - id: b\n    goto: a\n",
		"an after":            "  - id: a\n    linkedin: connect\n    after: 7d\n  - id: b\n    goto: a\n",
		"a branch on silence": "  - id: a\n    email: intro\n  - id: b\n    branch:\n      - when: {no_reply_after: 7d}\n        goto: a\n",
		"any arm all timed":   "  - id: a\n    email: intro\n  - id: b\n    branch:\n      - when: {any: [{no_reply_after: 7d}, {no_change_after: 9d}]}\n        goto: a\n",
	} {
		if _, problems := CheckPlaybookText("g", head+steps, graphTemplates()); len(problems) != 0 {
			t.Errorf("%s: %v", name, problems)
		}
	}
	steps := "  - id: a\n    email: intro\n  - id: b\n    branch:\n      - when: {any: [{no_reply_after: 7d}, {replied: true}]}\n        goto: a\n"
	if _, problems := CheckPlaybookText("g", head+steps, graphTemplates()); len(problems) == 0 {
		t.Error("an arm that may hold at once does not wait")
	}
}

func TestCheckGraphTopLevel(t *testing.T) {
	cases := map[string]string{
		"name: G\nversion: 3\nsteps:\n  - id: a\n    linkedin: connect\n":                                                                              "line 2: version is 2",
		"name: G\npeople:\n  max_parallel: 40\nsteps:\n  - id: a\n    linkedin: connect\n":                                                             "line 2: people.max_parallel is 1 to 10",
		"name: G\npeople:\n  min_seniority: boss\nsteps:\n  - id: a\n    linkedin: connect\n":                                                          `line 2: people.min_seniority: unknown level "boss"`,
		"name: G\npeople:\n  stagger: soon\nsteps:\n  - id: a\n    linkedin: connect\n":                                                                "line 2: people.stagger is a number of days",
		"name: G\nschedule:\n  days: [funday]\nsteps:\n  - id: a\n    linkedin: connect\n":                                                             `line 2: schedule.days: "funday"`,
		"name: G\nschedule:\n  window: noon\nsteps:\n  - id: a\n    linkedin: connect\n":                                                               "line 2: schedule.window is like 09:00-17:00",
		"name: G\non_account:\n  signal: {restart_at: zz}\nsteps:\n  - id: a\n    linkedin: connect\n":                                                 `line 3: on_account.signal: restart_at "zz" is not a step`,
		"name: G\non_account:\n  replied: {create_deal: true}\nsteps:\n  - id: a\n    linkedin: connect\n":                                             "line 3: on_account.replied: create_deal belongs to meeting",
		"name: G\nversion: 2\nsteps: []\n":                                                                                                             "line 3: a playbook needs at least one step",
		"version: 2\nsteps:\n  - id: a\n    linkedin: connect\n":                                                                                       "a playbook needs a name",
		"name: G\non_account:\n  signal: {restart_at: b}\nsteps:\n  - id: a\n    linkedin: connect\n    next: end\n  - id: b\n    linkedin: message\n": "",
	}
	for text, want := range cases {
		_, problems := CheckPlaybookText("g", text, graphTemplates())
		if want == "" {
			if len(problems) != 0 {
				t.Errorf("restart_at makes its step reachable: %v", problems)
			}
			continue
		}
		if len(problems) == 0 || !strings.HasPrefix(problems[0].String(), want) {
			t.Errorf("%q: got %v, want %q", text, problems, want)
		}
	}
}
