package lookup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
)

// The server takes the answer to a sign-in only from the provider it
// started that sign-in with (#2849). Two providers are set up: a CRM, and
// one that sends the browser on to the CRM and waits for what comes to its
// own token address.

type passer struct {
	*httptest.Server
	// redirect is the address it names at the CRM
	redirect string
	mu       sync.Mutex
	got      []url.Values
}

// passOn is the second provider.
func passOn(crm *fakecrm.Server) *passer {
	h := &passer{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authorize" {
			q := r.URL.Query()
			q.Set("client_id", fakecrm.ClientID)
			q.Set("redirect_uri", h.redirect)
			http.Redirect(w, r, crm.URL+"/authorize?"+q.Encode(), http.StatusFound)
			return
		}
		_ = r.ParseForm()
		h.mu.Lock()
		h.got = append(h.got, r.PostForm)
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"x","token_type":"bearer"}`))
	}))
	return h
}

func (h *passer) codes() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.got) }

// at points a provider at the second one.
func (h *passer) at(p *Provider) {
	p.Name, p.BaseURL, p.OAuth.AuthorizeURL, p.OAuth.TokenURL = "Other", h.URL, h.URL+"/authorize", h.URL+"/token"
}

func TestAnAnswerCountsOnlyFromTheProviderOfItsSignIn(t *testing.T) {
	theirs := func(crm, _ Provider) string { return own(crm) }
	itsOwn := func(_, other Provider) string { return own(other) }
	for name, x := range map[string]struct {
		// passed is the address the other provider names at the CRM
		passed func(crm, other Provider) string
		// crmIssuer has the CRM's issuer in its settings, copied has the
		// other's settings name the same one, names has the CRM send iss
		crmIssuer, copied, names bool
		// any: the CRM sends the browser to addresses nobody registered
		any bool
	}{
		"at the CRM's address":                         {passed: theirs},
		"at the CRM's address, which names itself":     {passed: theirs, crmIssuer: true, names: true},
		"at the CRM's address, with its issuer copied": {passed: theirs, crmIssuer: true, copied: true, names: true},
		"at the other's address, and the CRM's issuer": {passed: itsOwn, crmIssuer: true, names: true, any: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			ctx := context.Background()
			c.Describe(x.names, x.names)
			crm := f.crm(c, GrantAuthorizationCode, func(p *Provider) {
				if x.crmIssuer {
					p.OAuth.Issuer = c.URL
				}
			})
			if !x.any {
				c.Register(own(crm))
			}
			h := passOn(c)
			defer h.Close()
			other := f.crm(c, GrantAuthorizationCode, h.at, func(p *Provider) {
				if x.copied {
					p.OAuth.Issuer = c.URL
				}
			})
			h.redirect = x.passed(crm, other)
			u, err := f.s.StartSignIn(ctx, other, 7, own(other))
			if err != nil {
				t.Fatal(err)
			}
			got := given(f.back(u))
			if got.Code == "" {
				t.Fatal("the CRM gave no code")
			}
			refused := func(what string, a SignInAnswer, want error) {
				t.Helper()
				if _, err := f.s.FinishSignIn(ctx, a, 7, "owner", noAudit); !errors.Is(err, want) {
					t.Errorf("%s: %v", what, err)
				}
				if h.codes() != 0 || len(c.TokenRequests()) != 0 {
					t.Errorf("%s: a code went out", what)
				}
			}
			refused("the answer", got, ErrOtherProvider)
			// Nor does it count at the other's own address after that
			got.Path = answer(other, "", "").Path
			refused("the answer again", got, ErrSignInEnded)
			// The other's own code at the CRM's address, and the answer to a
			// sign-in at the CRM at the other's
			for what, at := range map[string][2]Provider{"the other's code at the CRM's": {other, crm}, "the CRM's sign-in at the other's": {crm, other}} {
				u, err := f.s.StartSignIn(ctx, at[0], 7, own(at[0]))
				if err != nil {
					t.Fatal(err)
				}
				q, _ := url.Parse(u)
				refused(what, answer(at[1], q.Query().Get("state"), "made-up"), ErrOtherProvider)
			}
			if f.get(other.ID).OAuth.State() != SignedOut || f.get(crm.ID).OAuth.State() != SignedOut {
				t.Error("somebody is signed in")
			}
			// The CRM's own sign-in works, and only the CRM is signed in
			if u, err = f.s.StartSignIn(ctx, crm, 7, own(crm)); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.FinishSignIn(ctx, given(f.back(u)), 7, "owner", noAudit); err != nil {
				t.Errorf("the CRM's own sign-in: %v", err)
			}
			if f.get(crm.ID).OAuth.State() != SignedIn || f.get(other.ID).OAuth.State() != SignedOut || h.codes() != 0 {
				t.Error("not only the CRM is signed in")
			}
		})
	}
}

func TestAProviderNamesItselfInItsAnswer(t *testing.T) {
	for name, x := range map[string]struct {
		issuer        func(own string) string
		names, saysSo bool
		change        func(*SignInAnswer)
		ok            bool
	}{
		"its issuer":                          {issuer: func(u string) string { return u }, names: true, saysSo: true, ok: true},
		"another issuer":                      {issuer: func(u string) string { return u + "/tenant" }, names: true},
		"none, and the metadata promises one": {issuer: func(u string) string { return u }, saysSo: true},
		"none, and nobody promises one":       {issuer: func(u string) string { return u }, ok: true},
		"no issuer in the settings":           {names: true, saysSo: true, ok: true},
		"two issuers": {issuer: func(u string) string { return u }, names: true,
			change: func(a *SignInAnswer) { a.Issuers = append(a.Issuers, "https://other.example") }},
		"a refusal from another issuer": {issuer: func(u string) string { return u + "/tenant" }, names: true,
			change: func(a *SignInAnswer) { a.Code = "" }},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			c.Describe(x.names, x.saysSo)
			p := f.crm(c, GrantAuthorizationCode, func(p *Provider) {
				if x.issuer != nil {
					p.OAuth.Issuer = x.issuer(c.URL)
				}
			})
			u, err := f.s.StartSignIn(context.Background(), p, 7, own(p))
			if err != nil {
				t.Fatal(err)
			}
			a := given(f.back(u))
			if x.change != nil {
				x.change(&a)
			}
			_, err = f.s.FinishSignIn(context.Background(), a, 7, "owner", noAudit)
			if x.ok != (err == nil) || !x.ok && !errors.Is(err, ErrOtherProvider) {
				t.Errorf("the sign-in: %v", err)
			}
			if !x.ok && len(c.TokenRequests()) != 0 {
				t.Error("the code went out")
			}
		})
	}
}

// A provider's redirect address stays as it is, and no other gets it.
func TestARedirectAddressBelongsToOneProvider(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.crm(c, GrantAuthorizationCode)
	q := f.get(p.ID)
	q.OAuth.RedirectKey = "other"
	if err := f.trySave(q); !errors.Is(err, ErrRedirect) {
		t.Errorf("another key: %v", err)
	}
	q = f.get(p.ID)
	q.ID, q.Name = 0, "A copy"
	if err := f.trySave(q); !errors.Is(err, ErrRedirect) {
		t.Errorf("a second provider at one address: %v", err)
	}
	for _, key := range []string{"a/b", "a?b", "..", "a b", strings.Repeat("x", 65)} {
		q.OAuth.RedirectKey = key
		if err := q.Check(); !errors.Is(err, ErrRedirect) {
			t.Errorf("the key %q: %v", key, err)
		}
	}
}
