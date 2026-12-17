package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// The connected accounts of the Content section (Content → Channels,
// admins only). The tokens go to the secret store; the data repository
// keeps only the account's description and a reference.

// AccountView is an account with its state now.
type AccountView struct {
	pub.Account
	StateNow pub.AccountState `json:"state_now"`
	// ExpiresInDays is the days left, when the access expires.
	ExpiresInDays *int `json:"expires_in_days,omitempty"`
}

func (s *Service) viewAccount(a pub.Account) AccountView {
	now := s.Now()
	out := AccountView{Account: a, StateNow: a.StateAt(now)}
	if t, err := time.Parse(time.RFC3339, a.ExpiresAt); err == nil {
		d := int(t.Sub(now).Hours() / 24)
		if d < 0 {
			d = 0
		}
		out.ExpiresInDays = &d
	}
	return out
}

// ContentAccounts lists the connected accounts.
func (s *Service) ContentAccounts() []AccountView {
	out := []AccountView{}
	for _, a := range s.store.Publishing().Accounts {
		out = append(out, s.viewAccount(a))
	}
	return out
}

// SecretsWhere names where the credentials are kept.
func (s *Service) SecretsWhere() string {
	if s.Publish.Secrets == nil {
		return ""
	}
	return s.Publish.Secrets.Where()
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ConnectAccount starts an OAuth sign-in for a destination: the address of
// the destination's consent page. accountID renews an account (reconnect);
// instance is a Mastodon server.
func (s *Service) ConnectAccount(ctx context.Context, actor string, d pub.Destination, redirect, instance, accountID string) (string, error) {
	if s.Publish.Registry == nil || s.Publish.Secrets == nil {
		return "", errNoRegistry
	}
	o, ok := s.Publish.Registry.OAuth[d]
	if !ok {
		return "", errf(http.StatusPreconditionFailed, "noOAuth", "%s accounts cannot be connected on this server yet. An administrator needs to set up the sign-in for it.", d)
	}
	instance = strings.TrimRight(strings.TrimSpace(instance), "/")
	if d == pub.DestMastodon {
		if instance == "" {
			return "", invalid("Enter the address of your Mastodon server, such as https://mastodon.social.")
		}
		if !strings.HasPrefix(instance, "https://") {
			instance = "https://" + strings.TrimPrefix(instance, "http://")
		}
	}
	state, err := randomToken(24)
	if err != nil {
		return "", err
	}
	verifier, err := randomToken(48)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	u, err := o.AuthURL(ctx, state, redirect, challenge, instance)
	if err != nil {
		return "", failed(http.StatusBadGateway, "connectFailed", "The site did not accept the connection. Try again; if it keeps failing, tell an administrator.", err)
	}
	now := s.Now()
	s.publishSt.mu.Lock()
	if s.publishSt.oauth == nil {
		s.publishSt.oauth = map[string]contentOAuth{}
	}
	for k, v := range s.publishSt.oauth {
		if now.After(v.expires) {
			delete(s.publishSt.oauth, k)
		}
	}
	s.publishSt.oauth[state] = contentOAuth{actor: actor, destination: d, redirect: redirect, verifier: verifier, instance: instance,
		accountID: accountID, expires: now.Add(15 * time.Minute)}
	s.publishSt.mu.Unlock()
	return u, nil
}

// FinishAccount completes an OAuth sign-in: the code is traded for
// credentials, which go to the secret store, and the account is filed (an
// account of the same destination and remote id is renewed).
func (s *Service) FinishAccount(ctx context.Context, actor string, d pub.Destination, state, code string) (AccountView, error) {
	s.publishSt.mu.Lock()
	st, ok := s.publishSt.oauth[state]
	delete(s.publishSt.oauth, state)
	s.publishSt.mu.Unlock()
	if !ok || s.Now().After(st.expires) || st.actor != actor || st.destination != d {
		return AccountView{}, errf(http.StatusBadRequest, "oauthState", "This sign-in has expired or was started by someone else. Start it again from Content, Channels.")
	}
	o, ok := s.Publish.Registry.OAuth[d]
	if !ok {
		return AccountView{}, errNoRegistry
	}
	cred, id, err := o.Exchange(ctx, code, st.redirect, st.verifier, st.instance)
	if err != nil {
		return AccountView{}, failed(http.StatusBadGateway, "connectFailed", "The site did not accept the connection. Try again; if it keeps failing, tell an administrator.", err)
	}
	return s.fileAccount(ctx, actor, d, st.accountID, cred, id)
}

// ConnectToken connects an account from pasted fields (an app password, a
// bot token, an API key, a GitHub token).
func (s *Service) ConnectToken(ctx context.Context, actor string, d pub.Destination, values map[string]string) (AccountView, error) {
	if s.Publish.Registry == nil || s.Publish.Secrets == nil {
		return AccountView{}, errNoRegistry
	}
	t, ok := s.Publish.Registry.Tokens[d]
	if !ok {
		return AccountView{}, errf(http.StatusPreconditionFailed, "noTokenConnect", "%s is not connected with a pasted key", d)
	}
	info, _ := pub.Info(d)
	clean := map[string]string{}
	for _, f := range info.TokenFields {
		if v := strings.TrimSpace(values[f.Key]); v != "" {
			clean[f.Key] = v
		}
	}
	for k, v := range values {
		if _, known := clean[k]; !known && strings.TrimSpace(v) != "" && len(info.TokenFields) == 0 {
			clean[k] = strings.TrimSpace(v)
		}
	}
	cred, id, err := t.Connect(ctx, clean)
	if err != nil {
		return AccountView{}, failed(http.StatusBadGateway, "connectFailed", "The site did not accept the connection. Try again; if it keeps failing, tell an administrator.", err)
	}
	accountID := ""
	if r := strings.TrimSpace(values["account_id"]); r != "" {
		accountID = r
	}
	return s.fileAccount(ctx, actor, d, accountID, cred, id)
}

var refJunk = regexp.MustCompile(`[^a-z0-9-]+`)

// fileAccount stores the credentials and files the account.
func (s *Service) fileAccount(ctx context.Context, actor string, d pub.Destination, renew string, cred content.Credentials, id content.Identity) (AccountView, error) {
	p := s.store.Publishing()
	accts := append([]pub.Account(nil), p.Accounts...)
	idx := -1
	for i, a := range accts {
		if (renew != "" && a.ID == renew) || (renew == "" && a.Destination == d && id.RemoteID != "" && a.RemoteID == id.RemoteID) {
			idx = i
		}
	}
	now := s.Now()
	var a pub.Account
	if idx >= 0 {
		a = accts[idx]
	} else {
		a = pub.Account{ID: newID(now), Destination: d}
	}
	if a.SecretRef == "" {
		a.SecretRef = refJunk.ReplaceAllString(strings.ToLower(string(d)+"-"+a.ID), "-")
	}
	if err := s.Publish.Secrets.Put(ctx, a.SecretRef, cred); err != nil {
		return AccountView{}, failed(http.StatusInternalServerError, "secretWrite", "The account's sign-in could not be saved on the server. Try again; if it keeps failing, tell an administrator.", fmt.Errorf("the credentials could not be stored in %s: %w", s.Publish.Secrets.Where(), err))
	}
	if id.Name != "" {
		a.Name = id.Name
	}
	if a.Name == "" {
		a.Name = id.Handle
	}
	if a.Name == "" {
		info, _ := pub.Info(d)
		a.Name = info.Label
	}
	a.Handle, a.URL, a.RemoteID, a.Instance = id.Handle, id.URL, id.RemoteID, id.Instance
	if id.MaxCharacters > 0 {
		a.MaxCharacters = id.MaxCharacters
	}
	if len(id.Scopes) > 0 {
		a.Scopes = id.Scopes
	}
	a.ConnectedBy, a.ConnectedAt = actor, now.UTC().Format(time.RFC3339)
	a.ExpiresAt = ""
	if exp := content.Expiry(cred); !exp.IsZero() {
		a.ExpiresAt = exp.UTC().Format(time.RFC3339)
	}
	a.State, a.StateNote, a.Notified = pub.AccountOK, "", ""
	a.State = a.StateAt(now)
	if idx >= 0 {
		accts[idx] = a
	} else {
		accts = append(accts, a)
	}
	if err := s.store.Apply(actor, fmt.Sprintf("content: connect the %s account %s", d, a.Name), store.Change{Publish: store.PublishChange{Accounts: &accts}}); err != nil {
		return AccountView{}, err
	}
	return s.viewAccount(a), nil
}

// ConnectBrowser files an account published to through the browser and
// queues its login: the owner logs in once through the browser view.
func (s *Service) ConnectBrowser(actor string, d pub.Destination, name string) (AccountView, error) {
	info, ok := pub.Info(d)
	if !ok || info.Auth != pub.AuthBrowser {
		return AccountView{}, invalid("%s is not published to through the browser", d)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = info.Label
	}
	p := s.store.Publishing()
	now := s.Now()
	a := pub.Account{ID: newID(now), Destination: d, Name: name, ConnectedBy: actor, ConnectedAt: now.UTC().Format(time.RFC3339), State: pub.AccountLogin}
	accts := append(append([]pub.Account(nil), p.Accounts...), a)
	if err := s.store.Apply(actor, fmt.Sprintf("content: add the %s browser account %s", d, name), store.Change{Publish: store.PublishChange{Accounts: &accts}}); err != nil {
		return AccountView{}, err
	}
	if _, err := s.LoginJob(actor, a.ID); err != nil {
		return s.viewAccount(a), err
	}
	p = s.store.Publishing()
	if x, ok := findAccount(p.Accounts, a.ID); ok {
		a = x
	}
	return s.viewAccount(a), nil
}

// AccountInput is an account's editable fields.
type AccountInput struct {
	Name    *string     `json:"name,omitempty"`
	Slots   *[]pub.Slot `json:"slots,omitempty"`
	Premium *bool       `json:"premium,omitempty"`
}

var slotTime = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// UpdateAccount edits an account's name, posting slots or X Premium.
func (s *Service) UpdateAccount(actor, id string, in AccountInput) (AccountView, error) {
	p := s.store.Publishing()
	accts := append([]pub.Account(nil), p.Accounts...)
	for i := range accts {
		if accts[i].ID != id {
			continue
		}
		a := &accts[i]
		if in.Name != nil {
			if n := strings.TrimSpace(*in.Name); n != "" {
				a.Name = n
			}
		}
		if in.Slots != nil {
			for _, sl := range *in.Slots {
				if sl.Weekday < 0 || sl.Weekday > 6 || !slotTime.MatchString(sl.Time) {
					return AccountView{}, invalid("A posting time needs a day of the week and a time of day.")
				}
			}
			a.Slots = append([]pub.Slot(nil), (*in.Slots)...)
		}
		if in.Premium != nil {
			a.Premium = *in.Premium
		}
		if err := s.store.Apply(actor, "content: edit the account "+a.Name, store.Change{Publish: store.PublishChange{Accounts: &accts}}); err != nil {
			return AccountView{}, err
		}
		return s.viewAccount(*a), nil
	}
	return AccountView{}, contentNotFound("account", id)
}

// DeleteAccount removes an account and its credentials; its posts keep
// the account id and wait for another account.
func (s *Service) DeleteAccount(ctx context.Context, actor, id string) error {
	p := s.store.Publishing()
	var keep []pub.Account
	var gone *pub.Account
	for _, a := range p.Accounts {
		if a.ID == id {
			x := a
			gone = &x
			continue
		}
		keep = append(keep, a)
	}
	if gone == nil {
		return contentNotFound("account", id)
	}
	if gone.SecretRef != "" && s.Publish.Secrets != nil {
		if err := s.Publish.Secrets.Delete(ctx, gone.SecretRef); err != nil {
			return failed(http.StatusInternalServerError, "secretWrite", "The account's sign-in could not be removed from the server. Try again; if it keeps failing, tell an administrator.", fmt.Errorf("the credentials could not be removed from %s: %w", s.Publish.Secrets.Where(), err))
		}
	}
	if keep == nil {
		keep = []pub.Account{}
	}
	return s.store.Apply(actor, "content: remove the account "+gone.Name, store.Change{Publish: store.PublishChange{Accounts: &keep}})
}

// RefreshAccount renews an account's token now.
func (s *Service) RefreshAccount(ctx context.Context, actor, id string) (AccountView, error) {
	if s.Publish.Registry == nil || s.Publish.Secrets == nil {
		return AccountView{}, errNoRegistry
	}
	p := s.store.Publishing()
	accts := append([]pub.Account(nil), p.Accounts...)
	for i := range accts {
		a := &accts[i]
		if a.ID != id {
			continue
		}
		f, ok := s.Publish.Registry.Refreshers[a.Destination]
		if !ok {
			return AccountView{}, invalid("%s sign-ins cannot be renewed from here. Connect the account again instead.", a.Destination)
		}
		cred, err := s.Publish.Secrets.Get(ctx, a.SecretRef)
		if err != nil {
			return AccountView{}, errf(http.StatusPreconditionFailed, "noCredentials", "%v", err)
		}
		fresh, err := f.Refresh(ctx, *a, cred)
		if err != nil {
			if fl, ok := content.AsFailure(err); ok && fl.Expired {
				a.State, a.StateNote = pub.AccountExpired, fl.Message
				_ = s.store.Apply(actor, "content: the account "+a.Name+" expired", store.Change{Publish: store.PublishChange{Accounts: &accts}})
				return s.viewAccount(*a), errf(http.StatusConflict, "expired", "%s refused to renew the sign-in. Connect the account again.", a.Name)
			}
			return AccountView{}, failed(http.StatusBadGateway, "refreshFailed", "The site did not renew the account's sign-in. Try again later or connect the account again.", err)
		}
		if err := s.Publish.Secrets.Put(ctx, a.SecretRef, fresh); err != nil {
			return AccountView{}, err
		}
		if exp := content.Expiry(fresh); !exp.IsZero() {
			a.ExpiresAt = exp.UTC().Format(time.RFC3339)
		}
		a.State, a.StateNote, a.Notified = pub.AccountOK, "", ""
		a.State = a.StateAt(s.Now())
		if err := s.store.Apply(actor, "content: renew the account "+a.Name, store.Change{Publish: store.PublishChange{Accounts: &accts}}); err != nil {
			return AccountView{}, err
		}
		return s.viewAccount(*a), nil
	}
	return AccountView{}, contentNotFound("account", id)
}

// Connectable are the destinations this server can connect an account of:
// a sign-in client, a key form, the browser, or nothing needed.
func (s *Service) Connectable() []pub.Destination {
	out := []pub.Destination{}
	for _, d := range pub.Destinations {
		switch d.Auth {
		case pub.AuthBrowser:
			if s.Publish.BrowserViewURL != "" || s.Publish.BrowserToken != "" {
				out = append(out, d.ID)
			}
			continue
		case pub.AuthNone:
			out = append(out, d.ID)
			continue
		}
		if s.Publish.Registry == nil {
			continue
		}
		if _, ok := s.Publish.Registry.OAuth[d.ID]; ok {
			out = append(out, d.ID)
		} else if _, ok := s.Publish.Registry.Tokens[d.ID]; ok {
			out = append(out, d.ID)
		}
	}
	return out
}
