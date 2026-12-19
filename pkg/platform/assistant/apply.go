package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Problem is a refused change, with the reasons; the HTTP layer answers it
// with 400 or 403.
type Problem struct {
	Status int
	Detail string
}

func (p *Problem) Error() string { return p.Detail }

func badRequest(format string, a ...any) error {
	return &Problem{Status: 400, Detail: fmt.Sprintf(format, a...)}
}

func forbidden(detail string) error { return &Problem{Status: 403, Detail: detail} }

// change applies one change of the user's space and records it with what
// it replaced.
func (a *Assistant) change(c Caller, byAgent bool, kind, target, summary string, fn func(s *Space) (before any, err error)) (Space, Change, error) {
	var ch Change
	actor := c.Login
	commit := "assistant: " + summary
	s, err := a.cfg.Spaces.Update(c.Login, actor, commit, func(s *Space) error {
		before, err := fn(s)
		if err != nil {
			return err
		}
		ch = Change{ID: newID(), At: stamp(a.cfg.Now()), Summary: summary, Kind: kind, Target: target, Before: before, ByAgent: byAgent}
		s.remember(ch)
		return nil
	})
	if err == nil {
		a.subscribe(c.Login, s)
	}
	return s, ch, err
}

func (a *Assistant) putDashboard(s *Space, d Dashboard, readNames []string) (any, error) {
	if probs := ValidateDashboard(d, readNames); len(probs) > 0 {
		return nil, badRequest("%s", strings.Join(probs, "; "))
	}
	d.Updated = stamp(a.cfg.Now())
	pin := "dashboard:" + d.ID
	has := slices.Contains(s.Prefs.Pinned, pin)
	if d.Pinned && !has {
		s.Prefs.Pinned = append(slices.Clone(s.Prefs.Pinned), pin)
	} else if !d.Pinned && has {
		s.Prefs.Pinned = slices.DeleteFunc(slices.Clone(s.Prefs.Pinned), func(p string) bool { return p == pin })
	}
	i, old := s.dashboard(d.ID)
	if old == nil {
		s.Dashboards = append(s.Dashboards, d)
		return nil, nil
	}
	before := *old
	s.Dashboards[i] = d
	return before, nil
}

func dropDashboard(s *Space, id string) (any, error) {
	i, old := s.dashboard(id)
	if old == nil {
		return nil, ErrNotFound
	}
	before := map[string]any{"dashboard": *old, "index": i, "pinned": slices.Contains(s.Prefs.Pinned, "dashboard:"+id), "landing": s.Prefs.Landing}
	s.Dashboards = slices.Delete(s.Dashboards, i, i+1)
	s.Prefs.Pinned = slices.DeleteFunc(slices.Clone(s.Prefs.Pinned), func(p string) bool { return p == "dashboard:"+id })
	if s.Prefs.Landing == "/my/dashboards/"+id {
		s.Prefs.Landing = ""
	}
	return before, nil
}

// ApplyProposal applies a pending proposal of one of the caller's
// conversations and returns the change it made.
func (a *Assistant) ApplyProposal(ctx context.Context, c Caller, convID, propID string) (Proposal, Change, error) {
	conv, err := a.cfg.Files.Conversation(c.Login, convID)
	if err != nil {
		return Proposal{}, Change{}, err
	}
	i := slices.IndexFunc(conv.Proposals, func(p Proposal) bool { return p.ID == propID })
	if i < 0 {
		return Proposal{}, Change{}, ErrNotFound
	}
	p := conv.Proposals[i]
	if p.Status != "pending" {
		return p, Change{}, conflict("this proposal was already %s", p.Status)
	}
	ch, err := a.applyKind(ctx, c, p)
	if err != nil {
		return p, ch, err
	}
	p.Status, p.ChangeID = "applied", ch.ID
	conv.Proposals[i] = p
	if err := a.cfg.Files.SaveConversation(c.Login, conv); err != nil {
		return p, ch, err
	}
	ch.Undoable = true
	return p, ch, nil
}

// applyKind makes the change a proposal describes, by its kind.
func (a *Assistant) applyKind(ctx context.Context, c Caller, p Proposal) (Change, error) {
	var ch Change
	var err error
	switch {
	case p.Kind == "dashboard":
		var d Dashboard
		if err := json.Unmarshal(p.Payload, &d); err != nil {
			return ch, err
		}
		readNames, err := a.ReadToolNames(ctx, c)
		if err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, "dashboard", d.ID, p.Summary, func(s *Space) (any, error) {
			if _, old := s.dashboard(d.ID); old != nil {
				d.Pinned = d.Pinned || old.Pinned
			}
			return a.putDashboard(s, d, readNames)
		})
		if err != nil {
			return ch, err
		}
	case p.Kind == "delete_dashboard":
		var x struct {
			ID string `json:"dashboard_id"`
		}
		if err := json.Unmarshal(p.Payload, &x); err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, "delete_dashboard", x.ID, p.Summary, func(s *Space) (any, error) { return dropDashboard(s, x.ID) })
		if err != nil {
			return ch, err
		}
	case p.Kind == "prefs":
		var patch PrefsPatch
		if err := json.Unmarshal(p.Payload, &patch); err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, "prefs", "prefs", p.Summary, func(s *Space) (any, error) {
			next := patch.Apply(s.Prefs)
			if probs := ValidatePrefs(next, a.cfg.Product.Catalog, s.Dashboards); len(probs) > 0 {
				return nil, badRequest("%s", strings.Join(probs, "; "))
			}
			before := s.Prefs
			s.Prefs = next
			return before, nil
		})
		if err != nil {
			return ch, err
		}
	case p.Kind == "rule":
		var r Rule
		if err := json.Unmarshal(p.Payload, &r); err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, "rule", r.ID, p.Summary, func(s *Space) (any, error) { return putRule(s, r, a.cfg.Product.Catalog) })
		if err != nil {
			return ch, err
		}
	case p.Kind == "delete_rule":
		var x struct {
			ID string `json:"rule_id"`
		}
		if err := json.Unmarshal(p.Payload, &x); err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, "delete_rule", x.ID, p.Summary, func(s *Space) (any, error) { return dropRule(s, x.ID) })
		if err != nil {
			return ch, err
		}
	case strings.HasPrefix(p.Kind, "action:"):
		act, ok := a.action(strings.TrimPrefix(p.Kind, "action:"))
		if !ok {
			return ch, badRequest("this product no longer has the action %s", p.Kind)
		}
		if act.NeedsWrite && !c.Write {
			return ch, forbidden("this account cannot edit, so it cannot apply this")
		}
		if _, err := act.Summarize(c, p.Payload); err != nil {
			return ch, badRequest("%s", err.Error())
		}
		undo, err := act.Apply(ctx, c, p.Payload)
		if err != nil {
			return ch, err
		}
		_, ch, err = a.change(c, true, p.Kind, "", p.Summary, func(s *Space) (any, error) { return string(undo), nil })
		if err != nil {
			return ch, err
		}
	default:
		return ch, badRequest("unknown proposal kind %q", p.Kind)
	}
	return ch, nil
}

// DiscardProposal marks a pending proposal discarded.
func (a *Assistant) DiscardProposal(c Caller, convID, propID string) (Proposal, error) {
	conv, err := a.cfg.Files.Conversation(c.Login, convID)
	if err != nil {
		return Proposal{}, err
	}
	i := slices.IndexFunc(conv.Proposals, func(p Proposal) bool { return p.ID == propID })
	if i < 0 {
		return Proposal{}, ErrNotFound
	}
	if conv.Proposals[i].Status != "pending" {
		return conv.Proposals[i], conflict("this proposal was already %s", conv.Proposals[i].Status)
	}
	conv.Proposals[i].Status = "discarded"
	return conv.Proposals[i], a.cfg.Files.SaveConversation(c.Login, conv)
}

func (a *Assistant) action(name string) (Action, bool) {
	for _, act := range a.cfg.Product.Actions {
		if act.Name == name {
			return act, true
		}
	}
	return Action{}, false
}

func putRule(s *Space, r Rule, cat Catalog) (any, error) {
	if probs := ValidateRule(r, cat); len(probs) > 0 {
		return nil, badRequest("%s", strings.Join(probs, "; "))
	}
	i := slices.IndexFunc(s.Rules, func(x Rule) bool { return x.ID == r.ID })
	if i < 0 {
		s.Rules = append(s.Rules, r)
		return nil, nil
	}
	before := s.Rules[i]
	s.Rules[i] = r
	return before, nil
}

func dropRule(s *Space, id string) (any, error) {
	i := slices.IndexFunc(s.Rules, func(x Rule) bool { return x.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	before := s.Rules[i]
	s.Rules = slices.Delete(s.Rules, i, i+1)
	return before, nil
}

// Undoable marks the changes that can still be undone: not undone yet and
// the latest of their target (an older change of a dashboard someone
// changed again would bring back a stale state).
func Undoable(changes []Change) []Change {
	out := slices.Clone(changes)
	latest := map[string]int{}
	for i, c := range out {
		if !c.Undone {
			latest[targetKey(c)] = i
		}
	}
	for i := range out {
		out[i].Undoable = !out[i].Undone && latest[targetKey(out[i])] == i
	}
	return out
}

// targetKey groups changes of one thing: a dashboard's creation, change
// and deletion share it, as do a rule's.
func targetKey(c Change) string {
	switch c.Kind {
	case "dashboard", "delete_dashboard", "dashboards_order":
		return "dashboard:" + c.Target
	case "rule", "delete_rule":
		return "rule:" + c.Target
	case "prefs":
		return "prefs"
	}
	return c.Kind + ":" + c.ID
}

// Undo reverts one change of the caller's space.
func (a *Assistant) Undo(ctx context.Context, c Caller, id string) (Space, error) {
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return s, err
	}
	i := slices.IndexFunc(s.Changes, func(x Change) bool { return x.ID == id })
	if i < 0 {
		return s, ErrNotFound
	}
	ch := Undoable(s.Changes)[i]
	if !ch.Undoable {
		return s, conflict("this change can no longer be undone: it was undone already or changed again since")
	}
	if strings.HasPrefix(ch.Kind, "action:") {
		act, ok := a.action(strings.TrimPrefix(ch.Kind, "action:"))
		if !ok || act.Undo == nil {
			return s, badRequest("this action cannot be undone here")
		}
		if act.NeedsWrite && !c.Write {
			return s, forbidden("this account cannot edit, so it cannot undo this")
		}
		undo, _ := ch.Before.(string)
		if err := act.Undo(ctx, c, json.RawMessage(undo)); err != nil {
			return s, err
		}
	}
	s, err = a.cfg.Spaces.Update(c.Login, c.Login, "assistant: undo "+ch.Summary, func(s *Space) error {
		j := slices.IndexFunc(s.Changes, func(x Change) bool { return x.ID == id })
		if j < 0 {
			return ErrNotFound
		}
		if err := revert(s, s.Changes[j]); err != nil {
			return err
		}
		s.Changes[j].Undone = true
		return nil
	})
	if err == nil {
		a.subscribe(c.Login, s)
		s.Changes = Undoable(s.Changes)
	}
	return s, err
}

// revert puts back what a change replaced.
func revert(s *Space, ch Change) error {
	switch ch.Kind {
	case "dashboard":
		k, _ := s.dashboard(ch.Target)
		if ch.Before == nil {
			if k >= 0 {
				s.Dashboards = slices.Delete(s.Dashboards, k, k+1)
			}
			s.Prefs.Pinned = slices.DeleteFunc(slices.Clone(s.Prefs.Pinned), func(p string) bool { return p == "dashboard:"+ch.Target })
			if s.Prefs.Landing == "/my/dashboards/"+ch.Target {
				s.Prefs.Landing = ""
			}
			break
		}
		var d Dashboard
		if err := reshape(ch.Before, &d); err != nil {
			return err
		}
		if k >= 0 {
			s.Dashboards[k] = d
		} else {
			s.Dashboards = append(s.Dashboards, d)
		}
		pin := "dashboard:" + d.ID
		s.Prefs.Pinned = slices.DeleteFunc(slices.Clone(s.Prefs.Pinned), func(p string) bool { return p == pin })
		if d.Pinned {
			s.Prefs.Pinned = append(s.Prefs.Pinned, pin)
		}
	case "delete_dashboard":
		var b struct {
			Dashboard Dashboard `yaml:"dashboard"`
			Index     int       `yaml:"index"`
			Pinned    bool      `yaml:"pinned"`
			Landing   string    `yaml:"landing"`
		}
		if err := reshape(ch.Before, &b); err != nil {
			return err
		}
		at := min(max(b.Index, 0), len(s.Dashboards))
		s.Dashboards = slices.Insert(s.Dashboards, at, b.Dashboard)
		if b.Pinned && !slices.Contains(s.Prefs.Pinned, "dashboard:"+b.Dashboard.ID) {
			s.Prefs.Pinned = append(s.Prefs.Pinned, "dashboard:"+b.Dashboard.ID)
		}
		if b.Landing == "/my/dashboards/"+b.Dashboard.ID && s.Prefs.Landing == "" {
			s.Prefs.Landing = b.Landing
		}
	case "dashboards_order":
		var ids []string
		if err := reshape(ch.Before, &ids); err != nil {
			return err
		}
		s.Dashboards = order(s.Dashboards, ids)
	case "prefs":
		var p Prefs
		if err := reshape(ch.Before, &p); err != nil {
			return err
		}
		s.Prefs = p
	case "rule":
		k := slices.IndexFunc(s.Rules, func(r Rule) bool { return r.ID == ch.Target })
		if ch.Before == nil {
			if k >= 0 {
				s.Rules = slices.Delete(s.Rules, k, k+1)
			}
			break
		}
		var r Rule
		if err := reshape(ch.Before, &r); err != nil {
			return err
		}
		if k >= 0 {
			s.Rules[k] = r
		} else {
			s.Rules = append(s.Rules, r)
		}
	case "delete_rule":
		var r Rule
		if err := reshape(ch.Before, &r); err != nil {
			return err
		}
		s.Rules = append(s.Rules, r)
	default:
		if !strings.HasPrefix(ch.Kind, "action:") {
			return badRequest("unknown change kind %q", ch.Kind)
		}
	}
	return nil
}

func (a *Assistant) subscribe(login string, s Space) {
	if err := a.cfg.Files.Subscribe(login, len(s.Rules) > 0); err != nil {
		a.cfg.Log.Warn("assistant: subscribers", "err", err)
	}
}

// order puts dashboards in the order of ids; the ones not named keep their
// order after them.
func order(ds []Dashboard, ids []string) []Dashboard {
	out := make([]Dashboard, 0, len(ds))
	for _, id := range ids {
		for _, d := range ds {
			if d.ID == id {
				out = append(out, d)
			}
		}
	}
	for _, d := range ds {
		if !slices.Contains(ids, d.ID) {
			out = append(out, d)
		}
	}
	return out
}

// SaveDashboard is the user's own edit of a dashboard (rename, pin,
// widgets removed or reordered).
func (a *Assistant) SaveDashboard(ctx context.Context, c Caller, d Dashboard) (Space, error) {
	readNames, err := a.ReadToolNames(ctx, c)
	if err != nil {
		return Space{}, err
	}
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return s, err
	}
	verb := "change"
	if _, old := s.dashboard(d.ID); old == nil {
		verb = "create"
	} else if d.By == "" {
		d.By = old.By
	}
	s, _, err = a.change(c, false, "dashboard", d.ID, fmt.Sprintf("%s the dashboard “%s”", verb, d.Name), func(s *Space) (any, error) {
		return a.putDashboard(s, d, readNames)
	})
	return s, err
}

// DeleteDashboard is the user's own deletion of a dashboard.
func (a *Assistant) DeleteDashboard(c Caller, id string) (Space, error) {
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return s, err
	}
	_, d := s.dashboard(id)
	if d == nil {
		return s, ErrNotFound
	}
	s, _, err = a.change(c, false, "delete_dashboard", id, fmt.Sprintf("delete the dashboard “%s”", d.Name), func(s *Space) (any, error) { return dropDashboard(s, id) })
	return s, err
}

// OrderDashboards is the user's reordering of their dashboards.
func (a *Assistant) OrderDashboards(c Caller, ids []string) (Space, error) {
	s, _, err := a.change(c, false, "dashboards_order", "", "reorder the dashboards", func(s *Space) (any, error) {
		before := make([]string, 0, len(s.Dashboards))
		for _, d := range s.Dashboards {
			before = append(before, d.ID)
		}
		s.Dashboards = order(s.Dashboards, ids)
		return before, nil
	})
	return s, err
}

// SetPrefs is the user's own edit of their preferences in My settings.
func (a *Assistant) SetPrefs(c Caller, p Prefs, summary string) (Space, error) {
	if summary == "" {
		summary = "change my settings"
	}
	s, _, err := a.change(c, false, "prefs", "prefs", summary, func(s *Space) (any, error) {
		if probs := ValidatePrefs(p, a.cfg.Product.Catalog, s.Dashboards); len(probs) > 0 {
			return nil, badRequest("%s", strings.Join(probs, "; "))
		}
		before := s.Prefs
		s.Prefs = p
		return before, nil
	})
	return s, err
}

// DeleteRule is the user's removal of an alert rule.
func (a *Assistant) DeleteRule(c Caller, id string) (Space, error) {
	s, _, err := a.change(c, false, "delete_rule", id, "stop an alert", func(s *Space) (any, error) { return dropRule(s, id) })
	if errors.Is(err, ErrNotFound) {
		return s, ErrNotFound
	}
	return s, err
}

// Space is the caller's space, with the undoable changes marked.
func (a *Assistant) Space(c Caller) (Space, error) {
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return s, err
	}
	s.Changes = Undoable(s.Changes)
	return s, nil
}

func conflict(format string, args ...any) error {
	return &Problem{Status: 409, Detail: fmt.Sprintf(format, args...)}
}
