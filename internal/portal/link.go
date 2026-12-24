package portal

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/portal"
)

// The states of the link to a face.
const (
	linkStarting = "starting" // nothing was compared since the server started
	linkOK       = "ok"
	linkFailing  = "failing" // the last attempts failed; it is tried again
	linkStopped  = "stopped" // the two sides disagree and a person must decide
)

// staleAfter is how long a portal lets guests in without a complete
// reconciliation.
const staleAfter = 15 * time.Minute

// The codes the portal refuses a delivery with.
const (
	codeOtherBase = "otherBase"
	codeRevoked   = "revoked"
)

// LinkState is how the link to a face stands, for employees.
type LinkState struct {
	Face portal.Face `json:"face"`
	// Address is the one guests open.
	Address string `json:"address"`
	State   string `json:"state"`
	// CompletedAt is the last complete reconciliation since the server
	// started.
	CompletedAt string `json:"completed_at,omitempty"`
	// Unavailable is set when it is so long ago that the portal lets nobody
	// in.
	Unavailable bool `json:"unavailable"`
	// Error is the last failure in technical words.
	Error string `json:"error,omitempty"`
	// Difference is what a stopped link waits for a decision about.
	Difference *Difference `json:"difference,omitempty"`
	// Refused are the records the portal did not take the last time. The
	// others are delivered.
	Refused []Refusal `json:"refused,omitempty"`
}

// Refusal is a record the portal did not take.
type Refusal struct {
	// Kind is organization or member, Name whose record it is.
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	Reason       string `json:"reason"`
}

// The effects of confirming a difference on one person.
const (
	effectStaysClosed = "stays_closed" // open in the CRM, closed at the portal: it is closed in the CRM too
	effectLosesAccess = "loses_access" // open at the portal, closed or unknown in the CRM
	effectNewTerm     = "new_term"     // the portal has a later version of the term
	effectGetsAccess  = "gets_access"  // open in the CRM, unknown at the portal
)

// Difference is what the CRM and a portal disagree about, usually after one
// of them came back from a backup.
type Difference struct {
	// ID names this very difference: a decision is accepted only for the
	// one the person read.
	ID    string           `json:"id"`
	Items []DifferenceItem `json:"items"`

	mark, base string
	revision   int64
}

// DifferenceItem is one membership and what confirming does to it.
type DifferenceItem struct {
	Membership   string `json:"membership"`
	Effect       string `json:"effect"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Organization string `json:"organization"`

	version int64
}

// errStopped is a link that waits for a person's decision.
var errStopped = errors.New("the CRM and the portal disagree, and a person must decide")

// errMoved is a delivery that was overtaken by a newer change.
var errMoved = errors.New("the records changed during the reconciliation")

// link is the running connection to one face.
type link struct {
	face portal.Face
	conf LinkConfig
	c    *client
	// turn lets one reconciliation run at a time.
	turn chan struct{}
	// kick asks for a reconciliation soon.
	kick chan struct{}

	mu        sync.Mutex
	state     LinkState
	completed time.Time
	delivered string // the digest of what was delivered last
}

func newLink(f portal.Face, conf LinkConfig) (*link, error) {
	c, err := newClient(conf)
	if err != nil {
		return nil, err
	}
	return &link{
		face: f, conf: conf, c: c, turn: make(chan struct{}, 1), kick: make(chan struct{}, 1),
		state: LinkState{Face: f, Address: conf.PublicURL, State: linkStarting},
	}, nil
}

func (l *link) ask() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

func (l *link) snapshot(now time.Time) LinkState {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.state
	s.Unavailable = s.State != linkStarting && now.Sub(l.completed) > staleAfter
	return s
}

func (l *link) deliveredDigest() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.delivered
}

// reconcile brings one face up to the records. An error says why it is not.
func (m *Module) reconcile(ctx context.Context, l *link) error {
	select {
	case l.turn <- struct{}{}:
		defer func() { <-l.turn }()
	case <-ctx.Done():
		return fmt.Errorf("the reconciliation did not get its turn: %w", ctx.Err())
	}
	var x outcome
	err := errMoved
	for range 3 {
		if x, err = m.compare(ctx, l); !errors.Is(err, errMoved) {
			break
		}
	}
	now := m.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state.Difference, l.state.Refused, l.state.Error = x.diff, x.refused, ""
	switch {
	case err == nil:
		l.state.State, l.state.CompletedAt, l.completed, l.delivered = linkOK, stamp(now), now, x.sum
	case errors.Is(err, errStopped):
		l.state.State = linkStopped
	default:
		l.state.State, l.state.Error = linkFailing, err.Error()
	}
	return err
}

// outcome is what a reconciliation found and did.
type outcome struct {
	diff    *Difference
	sum     string // the digest of what was delivered
	refused []Refusal
}

// maxAhead is how far the portal's version of an access may be ahead of the
// CRM's. It is ahead after a restore, by the changes made since the backup.
// A higher number is not one the CRM gave: whoever holds the portal could
// otherwise push the version to the end of its range, where nothing can
// close the access any more.
const maxAhead = 1000

// possible refuses a version the CRM cannot have given.
func possible(d portal.Data, id string, version int64) error {
	x := d.Member(id)
	if version < 1 || x != nil && version-maxAhead > x.Version {
		return fmt.Errorf("the portal reports version %d of the access %s, which the CRM never gave it; its data is damaged or was tampered with", version, id)
	}
	return nil
}

// compare is one reconciliation: closed accesses first, since they must not
// wait for anything else, then the whole set.
func (m *Module) compare(ctx context.Context, l *link) (outcome, error) {
	st, err := l.c.status(ctx)
	if err != nil {
		return outcome{}, err
	}
	if st.Face != string(l.face) || st.App != "crm" {
		return outcome{}, fmt.Errorf("the address belongs to the %s face for %s, not to the %s face for the CRM", st.Face, st.App, l.face)
	}
	refusedClosings, err := m.closeAtPortal(ctx, l)
	if err != nil {
		return outcome{}, err
	}
	d, err := m.repo.load()
	if err != nil {
		return outcome{}, err
	}
	at, err := l.c.standing(ctx)
	if err != nil {
		return outcome{}, err
	}
	members, err := l.c.members(ctx)
	if err != nil {
		return outcome{}, err
	}
	for _, h := range members {
		if err := possible(d, h.Key, h.Version); err != nil {
			return outcome{}, err
		}
	}
	if !d.Links[l.face].Knows(at.Mark) {
		return m.stopped(ctx, l, d, at, members)
	}
	want, err := desired(m.crm, d, l.face, m.Now())
	if err != nil {
		return outcome{}, err
	}
	orgs, err := l.c.organizations(ctx)
	if err != nil {
		return outcome{}, err
	}
	mark := d.Links[l.face].Current()
	x := plan(want, orgs, members)
	x.Base, x.Mark, x.Revision = at.Mark, mark.ID, mark.Revision
	answer, err := l.c.deliver(ctx, x)
	if err != nil {
		now, lerr := m.repo.load()
		if lerr == nil && (now.Links[l.face].Current() != mark || refusedWith(err, codeOtherBase)) {
			return outcome{}, errMoved
		}
		if refusedWith(err, codeRevoked) {
			return m.stopped(ctx, l, d, at, members)
		}
		return outcome{}, err
	}
	out := outcome{sum: digest(want, kindOrganization) + digest(want, kindMember), refused: m.refusals(d, answer)}
	if len(out.refused) > 0 {
		m.log.Warn("portal: some records were not taken; the others were delivered", "face", l.face, "records", len(out.refused))
	}
	// The portal now holds the wanted accesses and no other, so a closing it
	// did not take as a call has been carried out by the delivery.
	return out, errors.Join(m.noteClosed(l.face, refusedClosings), m.noteJoined(l.face, members))
}

// refusals names the records the portal did not take, for employees.
func (m *Module) refusals(d portal.Data, answer delivered) []Refusal {
	var out []Refusal
	for _, r := range answer.Refused {
		x := Refusal{Kind: r.Kind, Reason: r.Reason}
		space := r.Key
		if a := d.Member(r.Key); r.Kind == kindMember && a != nil {
			space, x.Name = a.SpaceID, a.Email
			if p, err := m.crm.Person(a.PersonID); err == nil {
				x.Name = cmp.Or(line(p.Name), a.Email)
			}
		}
		if s := d.Space(space); s != nil {
			if c, err := m.crm.Company(s.CompanyID); err == nil {
				x.Organization = line(c.Name)
			}
		}
		out = append(out, x)
	}
	return out
}

// plan is what must change at the portal to hold exactly want.
func plan(want []projection, orgs, members []held) delivery {
	x := delivery{Put: []projection{}, Remove: []removal{}, Expect: map[string]string{
		kindOrganization: digest(want, kindOrganization), kindMember: digest(want, kindMember),
	}}
	have := map[string]held{}
	for _, h := range orgs {
		have[kindOrganization+h.Key] = h
	}
	for _, h := range members {
		have[kindMember+h.Key] = h
	}
	wanted := map[string]bool{}
	for _, p := range want {
		wanted[p.Kind+p.Key] = true
		if h, ok := have[p.Kind+p.Key]; !ok || h.Hash != p.Hash || h.Version != p.Version {
			x.Put = append(x.Put, p)
		}
	}
	// Members leave before their organization does.
	for _, set := range []struct {
		kind string
		list []held
	}{{kindMember, members}, {kindOrganization, orgs}} {
		for _, h := range set.list {
			if !wanted[set.kind+h.Key] {
				x.Remove = append(x.Remove, removal{Kind: set.kind, Key: h.Key, Version: h.Version})
			}
		}
	}
	return x
}

// closeAtPortal tells the portal of every closed access it has not
// confirmed yet, and notes the confirmations. It works while a link is
// stopped too: closing is always safe. One closing the portal does not take
// keeps none of the others waiting; the ones it refused are returned.
func (m *Module) closeAtPortal(ctx context.Context, l *link) ([]string, error) {
	d, err := m.repo.load()
	if err != nil {
		return nil, err
	}
	var done, refused []string
	var failed []error
	for _, x := range d.Members {
		if s := d.Space(x.SpaceID); s == nil || s.Face != l.face || x.State != portal.MemberRevoked || x.ConfirmedAt != "" {
			continue
		}
		err := l.c.revoke(ctx, revocation{Membership: x.ID, Version: max(1, x.Version)})
		if err == nil {
			done = append(done, x.ID)
			continue
		}
		var reply *replyError
		if errors.As(err, &reply) && reply.Status == http.StatusUnprocessableEntity {
			refused = append(refused, x.ID)
			continue
		}
		failed = append(failed, err)
		if reply == nil {
			break // nobody answers, and the next call would only wait too
		}
	}
	return refused, errors.Join(append(failed, m.noteClosed(l.face, done))...)
}

// noteClosed records that the portal closed the accesses, and finishes the
// spaces that waited for it.
func (m *Module) noteClosed(f portal.Face, ids []string) error {
	now := m.Now()
	settle := func(d *portal.Data) bool {
		some := false
		for i := range d.Members {
			if x := &d.Members[i]; x.State == portal.MemberRevoked && x.ConfirmedAt == "" && slices.Contains(ids, x.ID) {
				x.ConfirmedAt, some = stamp(now), true
			}
		}
		for i := range d.Spaces {
			s := &d.Spaces[i]
			waits := slices.ContainsFunc(d.Members, func(x portal.Membership) bool { return x.SpaceID == s.ID && x.ConfirmedAt == "" })
			if s.Face == f && s.State == portal.SpaceClosing && !waits {
				s.State, some = portal.SpaceClosed, true
			}
		}
		return some
	}
	d, err := m.repo.load()
	if err != nil {
		return err
	}
	if c := d.Clone(); !settle(&c) {
		return nil
	}
	return m.repo.update(actorModule, "the "+string(f)+" portal confirmed the closing", now, func(d *portal.Data) error {
		settle(d)
		return nil
	})
}

// noteJoined records the first sign-ins the portal reports.
func (m *Module) noteJoined(f portal.Face, members []held) error {
	note := func(d *portal.Data) bool {
		some := false
		for _, h := range members {
			if x := d.Member(h.Key); x != nil && h.JoinedAt != "" && x.State == portal.MemberInvited {
				x.JoinedAt, x.State, some = h.JoinedAt, portal.MemberActive, true
				x.Bump()
			}
		}
		return some
	}
	d, err := m.repo.load()
	if err != nil {
		return err
	}
	if c := d.Clone(); !note(&c) {
		return nil
	}
	return m.repo.update(actorModule, "a guest of the "+string(f)+" portal signed in for the first time", m.Now(), func(d *portal.Data) error {
		note(d)
		return nil
	})
}

// stopped works out what the two sides disagree about. The portal stays as
// it is until a person confirms.
func (m *Module) stopped(ctx context.Context, l *link, d portal.Data, at standing, members []held) (outcome, error) {
	closed, err := l.c.revocations(ctx)
	if err != nil {
		return outcome{}, err
	}
	now := m.Now()
	diff := &Difference{Items: []DifferenceItem{}, mark: at.Mark, base: d.Links[l.face].Current().ID, revision: at.Revision}
	add := func(id, effect string, version int64) error {
		it := DifferenceItem{Membership: id, Effect: effect, version: version}
		if x := d.Member(id); x != nil {
			it.Email = x.Email
			if p, err := m.crm.Person(x.PersonID); err == nil {
				it.Name = p.Name
			}
			if s := d.Space(x.SpaceID); s != nil {
				if c, err := m.crm.Company(s.CompanyID); err == nil {
					it.Organization = c.Name
				}
			}
		} else {
			rec, err := l.c.member(ctx, id)
			if err != nil {
				return err
			}
			it.Name, it.Email = rec.Name, rec.Email
		}
		diff.Items = append(diff.Items, it)
		return nil
	}
	seen := map[string]bool{}
	for _, h := range members {
		seen[h.Key] = true
		x := d.Member(h.Key)
		var err error
		switch {
		case x == nil || !x.Live(now):
			err = add(h.Key, effectLosesAccess, h.Version)
		case h.Version > x.Version:
			err = add(h.Key, effectNewTerm, h.Version)
		}
		if err != nil {
			return outcome{}, err
		}
	}
	for _, r := range closed {
		if err := possible(d, r.Membership, r.Version); err != nil {
			return outcome{}, err
		}
		if x := d.Member(r.Membership); x != nil && x.Live(now) && r.Version >= x.Version && !seen[x.ID] {
			seen[x.ID] = true
			if err := add(x.ID, effectStaysClosed, r.Version); err != nil {
				return outcome{}, err
			}
		}
	}
	for _, x := range d.Members {
		if s := d.Space(x.SpaceID); s != nil && s.Face == l.face && x.Live(now) && !seen[x.ID] {
			if err := add(x.ID, effectGetsAccess, x.Version); err != nil {
				return outcome{}, err
			}
		}
	}
	slices.SortFunc(diff.Items, func(a, b DifferenceItem) int {
		return compareStrings(a.Effect, b.Effect, a.Organization, b.Organization, a.Name, b.Name, a.Membership, b.Membership)
	})
	raw, err := json.Marshal([]any{diff.mark, diff.base, diff.Items})
	if err != nil {
		return outcome{}, fmt.Errorf("difference: %w", err)
	}
	sum := sha256.Sum256(raw)
	diff.ID = hex.EncodeToString(sum[:8])
	return outcome{diff: diff}, errStopped
}

// Confirm applies a person's decision about a difference: whatever is
// closed on either side stays closed, and otherwise the CRM's records hold.
func (m *Module) Confirm(ctx context.Context, actor string, f portal.Face, id string) (LinkState, error) {
	l := m.links[f]
	if l == nil {
		return LinkState{}, notConnected(f)
	}
	// Compared anew, so the decision is about the present.
	if err := m.reconcile(ctx, l); !errors.Is(err, errStopped) {
		if err != nil {
			return LinkState{}, unreachable(err)
		}
		return l.snapshot(m.Now()), nil
	}
	diff := l.snapshot(m.Now()).Difference
	if diff == nil || diff.ID != id {
		return LinkState{}, &Error{Status: 409, Code: "differenceChanged", Detail: "The difference has changed since you opened it. Read it again before you confirm."}
	}
	now := m.Now()
	err := m.repo.update(actor, "confirm the difference with the "+string(f)+" portal", now, func(d *portal.Data) error {
		for _, it := range diff.Items {
			x := d.Member(it.Membership)
			if x == nil {
				continue
			}
			switch it.Effect {
			case effectStaysClosed:
				x.Revoke(actor, portal.ReasonRestored, now)
				x.Version, x.ConfirmedAt = max(x.Version, it.version), stamp(now)
			case effectNewTerm:
				x.Version = max(x.Version, it.version+1)
			}
		}
		k := d.Links[f]
		k.Add(portal.Mark{Revision: max(k.Current().Revision, diff.revision), ID: diff.mark})
		d.Links[f] = k
		return nil
	})
	if err != nil {
		return LinkState{}, err
	}
	if err := m.reconcile(ctx, l); err != nil {
		return l.snapshot(m.Now()), nil //nolint:nilerr // the state says what is wrong, and the loop tries again
	}
	return l.snapshot(m.Now()), nil
}
