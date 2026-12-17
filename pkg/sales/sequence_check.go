package sales

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// The playbook checker: reads a playbook's YAML as it is typed and says
// every problem with the line it is on. A linear playbook (v3) is checked
// by ValidatePlaybook as before; a graph playbook (version 2) by the graph
// rules: step ids known, every step reachable, no cycle without a wait,
// templates present, conditions sound.

// PlaybookProblem is one problem with the line of the YAML it is on (0
// when the problem is the playbook's as a whole).
type PlaybookProblem struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

func (p PlaybookProblem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("line %d: %s", p.Line, p.Message)
	}
	return p.Message
}

// yamlLines are where a playbook's parts are in its text.
type yamlLines struct {
	top   map[string]int
	steps []int
	keys  []map[string]int
	arms  [][]int
	on    map[string]int
}

func lineMap(m *yaml.Node) map[string]int {
	out := map[string]int{}
	if m == nil || m.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		out[m.Content[i].Value] = m.Content[i].Line
	}
	return out
}

func child(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func findLines(text string) yamlLines {
	var doc yaml.Node
	l := yamlLines{top: map[string]int{}, on: map[string]int{}}
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
		return l
	}
	root := doc.Content[0]
	l.top = lineMap(root)
	for _, k := range []string{"on_account", "on"} {
		for kk, v := range lineMap(child(root, k)) {
			if _, seen := l.on[kk]; !seen {
				l.on[kk] = v
			}
		}
	}
	if steps := child(root, "steps"); steps != nil && steps.Kind == yaml.SequenceNode {
		for _, s := range steps.Content {
			l.steps = append(l.steps, s.Line)
			l.keys = append(l.keys, lineMap(s))
			var arms []int
			if b := child(s, "branch"); b != nil && b.Kind == yaml.SequenceNode {
				for _, a := range b.Content {
					arms = append(arms, a.Line)
				}
			}
			l.arms = append(l.arms, arms)
		}
	}
	return l
}

// stepLine is the line of a step's key, else of the step.
func (l yamlLines) stepLine(i int, key string) int {
	if i < 0 || i >= len(l.steps) {
		return 0
	}
	if n := l.keys[i][key]; n > 0 && key != "" {
		return n
	}
	return l.steps[i]
}

// CheckPlaybookText reads a playbook's YAML strictly and checks it; the
// playbook is nil when the YAML does not read.
func CheckPlaybookText(id, text string, templates map[string]Template) (*Playbook, []PlaybookProblem) {
	var pb Playbook
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&pb); err != nil {
		return nil, []PlaybookProblem{{Message: "the YAML does not read: " + strings.TrimPrefix(err.Error(), "yaml: ")}}
	}
	pb.ID = id
	if len(pb.Extra) > 0 {
		var keys []string
		for k := range pb.Extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines := findLines(text)
		sort.SliceStable(keys, func(i, j int) bool { return lines.top[keys[i]] < lines.top[keys[j]] })
		return nil, []PlaybookProblem{{Line: lines.top[keys[0]], Message: "the YAML does not read: unknown keys " + strings.Join(keys, ", ")}}
	}
	lines := findLines(text)
	if !pb.IsGraph() {
		msg := ValidatePlaybook(pb, templates)
		if msg == "" {
			return &pb, nil
		}
		return &pb, []PlaybookProblem{{Line: linearLine(pb, lines, msg), Message: msg}}
	}
	var out []PlaybookProblem
	for _, p := range ValidateGraph(pb, templates) {
		line := 0
		switch {
		case p.Step >= 0 && p.Arm >= 0 && p.Step < len(lines.arms) && p.Arm < len(lines.arms[p.Step]):
			line = lines.arms[p.Step][p.Arm]
		case p.Step >= 0:
			line = lines.stepLine(p.Step, p.Key)
		case p.On != "":
			line = lines.on[p.On]
		default:
			line = lines.top[p.Key]
		}
		out = append(out, PlaybookProblem{Line: line, Message: p.Message})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return &pb, out
}

var (
	stepNumRe = regexp.MustCompile(`^step (\d+):`)
	stepIDRe  = regexp.MustCompile(`^step "([^"]+)":`)
)

// linearLine finds the line a linear playbook's problem is on.
func linearLine(pb Playbook, l yamlLines, msg string) int {
	if m := stepNumRe.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		return l.stepLine(n-1, "")
	}
	if m := stepIDRe.FindStringSubmatch(msg); m != nil {
		// The last step with the id: a duplicate is reported at its second use.
		at := -1
		for i, s := range pb.Steps {
			if s.ID == m[1] {
				at = i
			}
		}
		return l.stepLine(at, "")
	}
	for _, k := range []string{"name", "applies_to", "roles", "steps"} {
		if strings.HasPrefix(msg, k+":") || strings.Contains(msg, "needs a "+k) || (k == "steps" && strings.Contains(msg, "step")) {
			return l.top[k]
		}
	}
	if strings.HasPrefix(msg, "on.signal") {
		return l.on["signal"]
	}
	return 0
}

// GraphProblem is one problem of a graph playbook: the step (by index, -1
// for the playbook), the key within it, the branch arm (-1 for none) or
// the on_account entry it is about.
type GraphProblem struct {
	Step    int
	Key     string
	Arm     int
	On      string
	Message string
}

var seniorityOK = func(s Seniority) bool {
	for _, x := range Seniorities {
		if x == s {
			return true
		}
	}
	return false
}

// ValidateGraph lists every problem of a graph playbook, in step order.
func ValidateGraph(pb Playbook, templates map[string]Template) []GraphProblem {
	g := &graphChecker{pb: pb, templates: templates}
	g.checkTop()
	if len(pb.Steps) == 0 {
		g.top("steps", "a playbook needs at least one step")
		return g.out
	}
	g.collectIDs()
	for i, s := range pb.Steps {
		g.checkStep(i, s)
	}
	g.checkReactions()
	if len(g.out) > 0 {
		return g.out
	}
	return append(g.out, graphShape(pb, g.ids)...)
}

// graphChecker collects the problems of a graph playbook.
type graphChecker struct {
	pb        Playbook
	templates map[string]Template
	ids       map[string]int
	out       []GraphProblem
}

// top reports a problem of the playbook as a whole.
func (g *graphChecker) top(key, msg string, args ...any) {
	g.out = append(g.out, GraphProblem{Step: -1, Arm: -1, Key: key, Message: fmt.Sprintf(msg, args...)})
}

// target reports a step id, end or switch.
func (g *graphChecker) target(t string) bool {
	_, ok := g.ids[t]
	return ok || t == TargetEnd || t == TargetSwitch
}

// checkTop checks the playbook's name, segment, version, roles, people
// and schedule.
func (g *graphChecker) checkTop() {
	pb, top := g.pb, g.top
	if strings.TrimSpace(pb.Name) == "" {
		top("name", "a playbook needs a name")
	}
	if pb.AppliesTo.Segment != "" && !pb.AppliesTo.Segment.Valid() {
		top("applies_to", "applies_to: unknown segment %q", pb.AppliesTo.Segment)
	}
	if pb.Version != 0 && pb.Version != 2 {
		top("version", "version is 2 for a graph playbook")
	}
	for _, r := range pb.Roles {
		if r == "" || !r.Valid() {
			top("roles", "roles: unknown role %q", r)
		}
	}
	if pb.People != nil {
		for _, r := range pb.People.Roles {
			if r == "" || !r.Valid() {
				top("people", "people.roles: unknown role %q", r)
			}
		}
	}
	if p := pb.People; p != nil {
		if p.MaxParallel < 0 || p.MaxParallel > 10 {
			top("people", "people.max_parallel is 1 to 10")
		}
		if p.Stagger != "" {
			if _, ok := ParseDays(p.Stagger); !ok {
				top("people", "people.stagger is a number of days, like 2d")
			}
		}
		if p.MinSeniority != "" && !seniorityOK(p.MinSeniority) {
			top("people", "people.min_seniority: unknown level %q", p.MinSeniority)
		}
	}
	if sc := pb.Schedule; sc != nil {
		for _, d := range sc.Days {
			if _, ok := weekdayKeys[strings.ToLower(d)]; !ok {
				top("schedule", "schedule.days: %q is not mon, tue, wed, thu, fri, sat or sun", d)
			}
		}
		if sc.Window != "" {
			if _, _, ok := ParseWindow(sc.Window); !ok {
				top("schedule", "schedule.window is like 09:00-17:00")
			}
		}
		if sc.MailboxCap < 0 || sc.MailboxCap > 500 {
			top("schedule", "schedule.mailbox_cap is 0 to 500")
		}
	}
}

// collectIDs indexes the step ids and reports missing and repeated ones.
func (g *graphChecker) collectIDs() {
	pb, out := g.pb, g.out
	ids := map[string]int{}
	for i, s := range pb.Steps {
		if s.ID == "" {
			out = append(out, GraphProblem{Step: i, Arm: -1, Message: fmt.Sprintf("step %d: needs an id", i+1)})
			continue
		}
		if s.ID == TargetEnd || s.ID == TargetSwitch {
			out = append(out, GraphProblem{Step: i, Key: "id", Arm: -1, Message: fmt.Sprintf("step %q: end and switch are targets, not step ids", s.ID)})
		}
		if _, dup := ids[s.ID]; dup {
			out = append(out, GraphProblem{Step: i, Key: "id", Arm: -1, Message: fmt.Sprintf("step %q: the id is used twice", s.ID)})
			continue
		}
		ids[s.ID] = i
	}
	g.ids, g.out = ids, out
}

// checkStep checks one step.
func (g *graphChecker) checkStep(i int, s Step) {
	where := fmt.Sprintf("step %q", s.ID)
	add := func(key, msg string, args ...any) {
		g.out = append(g.out, GraphProblem{Step: i, Key: key, Arm: -1, Message: where + ": " + fmt.Sprintf(msg, args...)})
	}
	kinds := 0
	for _, set := range []bool{s.LinkedIn != "", s.Email != "" || len(s.Variants) > 0, len(s.Branch) > 0, s.Goto != "",
		s.Wait != "", s.Switch != "", s.Task != "", s.Send == StepNote} {
		if set {
			kinds++
		}
	}
	if s.Send != "" && s.Send != StepNote {
		add("send", "a graph playbook uses email:, linkedin: or task: instead of send: %s", s.Send)
		return
	}
	if kinds != 1 {
		add("", "give exactly one of linkedin, email, task, wait, branch, goto or switch")
		return
	}
	g.checkStepKind(i, s, add)
	if s.After != "" {
		if _, ok := ParseDays(s.After); !ok {
			add("after", "after is a number of days, like 2d")
		}
	}
	if s.Next != "" && !g.target(s.Next) {
		add("next", "next %q is not a step, end or switch", s.Next)
	}
	if s.Next != "" && (s.GraphKind() == StepBranch || s.GraphKind() == StepGoto || s.GraphKind() == StepSwitch) {
		add("next", "a %s step does not take next", s.GraphKind())
	}
	if s.Touch != "" && !s.Touch.Valid() {
		add("touch", "unknown touch %q", s.Touch)
	}
	if s.Auto && s.GraphKind() != StepEmail {
		add("auto", "only an email step is sent automatically")
	}
	for key, c := range map[string]*Condition{"when": s.When, "unless": s.Unless} {
		if msg := validCondition(c); msg != "" {
			add(key, "%s", msg)
		}
	}
}

// checkStepKind checks what is particular to the kind of a step.
func (g *graphChecker) checkStepKind(i int, s Step, add func(key, msg string, args ...any)) {
	pb, ids, templates := g.pb, g.ids, g.templates
	where := fmt.Sprintf("step %q", s.ID)
	tpl := func(key, id string) {
		if id == "" {
			return
		}
		if templates != nil {
			if _, ok := templates[id]; !ok {
				add(key, "no template %q", id)
			}
		}
	}
	switch s.GraphKind() {
	case StepLinkedIn:
		ok := false
		for _, a := range LinkedInActions {
			ok = ok || a == s.LinkedIn
		}
		if !ok {
			add("linkedin", "linkedin is %s, not %q", strings.Join(LinkedInActions, ", "), s.LinkedIn)
		}
		tpl("template", s.Template)
	case StepTask:
		if s.Task != TaskCall && s.Task != TaskMeeting && s.Task != TaskOther {
			add("task", "task is call, meeting or other, not %q", s.Task)
		}
		tpl("template", s.Template)
	case StepEmail:
		if len(s.Variants) == 1 {
			add("variants", "variants need at least two templates")
		}
		tpl("email", s.Email)
		for _, v := range s.Variants {
			tpl("variants", v)
		}
		if s.Template != "" {
			add("template", "an email step names its template in email:")
		}
		if s.Thread != "" {
			if j, ok := ids[s.Thread]; !ok {
				add("thread", "thread %q is not a step", s.Thread)
			} else if pb.Steps[j].GraphKind() != StepEmail {
				add("thread", "thread %q is not an email step", s.Thread)
			} else if s.Thread == s.ID {
				add("thread", "an email cannot reply in its own thread")
			}
		}
	case StepWait:
		if _, ok := ParseDays(s.Wait); !ok {
			add("wait", "wait is a number of days, like 5d or 2w")
		}
	case StepSwitch:
		if s.Switch != "next_role" && s.Switch != "next" {
			add("switch", "switch is next_role")
		}
	case StepGoto:
		if !g.target(s.Goto) {
			add("goto", "goto %q is not a step, end or switch", s.Goto)
		}
	case StepBranch:
		for a, arm := range s.Branch {
			armAdd := func(msg string, args ...any) {
				g.out = append(g.out, GraphProblem{Step: i, Key: "branch", Arm: a, Message: fmt.Sprintf("%s, arm %d: ", where, a+1) + fmt.Sprintf(msg, args...)})
			}
			if arm.Goto == "" {
				armAdd("every arm says where to goto")
			} else if !g.target(arm.Goto) {
				armAdd("goto %q is not a step, end or switch", arm.Goto)
			}
			if msg := validCondition(&arm.When); msg != "" {
				armAdd("%s", msg)
			}
		}
	}
}

// checkReactions checks the playbook's reactions to account events.
func (g *graphChecker) checkReactions() {
	pb, ids := g.pb, g.ids
	for _, ev := range []string{"replied", "meeting", "signal"} {
		r := pb.accountReaction(ev)
		if r.RestartAt != "" {
			if _, ok := ids[r.RestartAt]; !ok {
				g.out = append(g.out, GraphProblem{Step: -1, Arm: -1, On: ev, Message: fmt.Sprintf("on_account.%s: restart_at %q is not a step", ev, r.RestartAt)})
			}
		}
		if ev != "signal" && (r.RestartAt != "" || r.RelevanceAtLeast != 0) {
			g.out = append(g.out, GraphProblem{Step: -1, Arm: -1, On: ev, Message: fmt.Sprintf("on_account.%s: restart_at and relevance_at_least belong to signal", ev)})
		}
		if ev != "meeting" && r.CreateDeal {
			g.out = append(g.out, GraphProblem{Step: -1, Arm: -1, On: ev, Message: fmt.Sprintf("on_account.%s: create_deal belongs to meeting", ev)})
		}
	}
}

// edge is a way from one step to another; timed when it is taken only
// after time passes (an arm on no_reply_after or no_change_after).
type edge struct {
	to    int
	timed bool
}

// timedCondition reports a condition that holds only after time passes.
func timedCondition(c Condition) bool {
	if c.NoReplyAfter != "" || c.NoChangeAfter != "" {
		return true
	}
	for _, a := range c.All {
		if timedCondition(a) {
			return true
		}
	}
	if len(c.Any) > 0 {
		for _, a := range c.Any {
			if !timedCondition(a) {
				return false
			}
		}
		return true
	}
	return false
}

// graphEdges are the ways out of each step (end and switch lead nowhere).
func graphEdges(pb Playbook, ids map[string]int) [][]edge {
	out := make([][]edge, len(pb.Steps))
	to := func(t string) int {
		if i, ok := ids[t]; ok {
			return i
		}
		return -1
	}
	for i, s := range pb.Steps {
		var es []edge
		switch s.GraphKind() {
		case StepBranch:
			for _, a := range s.Branch {
				if j := to(a.Goto); j >= 0 {
					es = append(es, edge{j, timedCondition(a.When)})
				}
			}
		case StepGoto:
			if j := to(s.Goto); j >= 0 {
				es = append(es, edge{to: j})
			}
		case StepSwitch:
		default:
			switch {
			case s.Next != "":
				if j := to(s.Next); j >= 0 {
					es = append(es, edge{to: j})
				}
			case i+1 < len(pb.Steps):
				es = append(es, edge{to: i + 1})
			}
		}
		out[i] = es
	}
	return out
}

// graphShape finds the unreachable steps and the cycles without a wait.
func graphShape(pb Playbook, ids map[string]int) []GraphProblem {
	var out []GraphProblem
	edges := graphEdges(pb, ids)
	seen := make([]bool, len(pb.Steps))
	var walk func(int)
	walk = func(i int) {
		if seen[i] {
			return
		}
		seen[i] = true
		for _, e := range edges[i] {
			walk(e.to)
		}
	}
	walk(0)
	if r := pb.accountReaction("signal"); r.RestartAt != "" {
		walk(ids[r.RestartAt])
	}
	for i, s := range pb.Steps {
		if !seen[i] {
			out = append(out, GraphProblem{Step: i, Arm: -1, Message: fmt.Sprintf("step %q: no step leads here", s.ID)})
		}
	}
	// A cycle must wait somewhere: a wait step, a step with after, or a
	// branch arm taken only after time passes. Drop those and look for a
	// cycle in what is left.
	waits := func(i int) bool { return pb.Steps[i].GraphKind() == StepWait || pb.Steps[i].After != "" }
	state := make([]int, len(pb.Steps)) // 0 new, 1 on the path, 2 done
	reported := map[int]bool{}
	var path []int
	var dfs func(int)
	dfs = func(i int) {
		state[i] = 1
		path = append(path, i)
		for _, e := range edges[i] {
			if e.timed || waits(e.to) {
				continue
			}
			switch state[e.to] {
			case 0:
				dfs(e.to)
			case 1:
				var loop []string
				start := 0
				for k, x := range path {
					if x == e.to {
						start = k
					}
				}
				for _, x := range path[start:] {
					loop = append(loop, pb.Steps[x].ID)
				}
				if !reported[e.to] {
					reported[e.to] = true
					out = append(out, GraphProblem{Step: e.to, Arm: -1, Message: fmt.Sprintf("step %q: the loop %s → %s never waits; add a wait, an after or a branch on no_reply_after or no_change_after",
						pb.Steps[e.to].ID, strings.Join(loop, " → "), pb.Steps[e.to].ID)})
				}
			}
		}
		path = path[:len(path)-1]
		state[i] = 2
	}
	for i := range pb.Steps {
		if state[i] == 0 && !waits(i) {
			dfs(i)
		}
	}
	return out
}
