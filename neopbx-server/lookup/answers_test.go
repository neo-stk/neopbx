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
	mu  sync.Mutex
	got []url.Values
}

// passOn is the second provider. redirect is the address it names at the
// CRM.
func passOn(crm *fakecrm.Server, redirect string) *passer {
	h := &passer{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authorize" {
			q := r.URL.Query()
			q.Set("client_id", fakecrm.ClientID)
			q.Set("redirect_uri", redirect)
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

// old makes a provider one from before providers had their own address.
func (f *fixture) old(p Provider) Provider {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), `UPDATE lookup_provider_oauth SET old_redirect = 1 WHERE provider_id = ?`, p.ID); err != nil {
		f.t.Fatal(err)
	}
	return f.get(p.ID)
}

func TestAnAnswerCountsOnlyFromTheProviderOfItsSignIn(t *testing.T) {
	for name, x := range map[string]struct {
		// oldCRM and oldOther still have the shared address
		oldCRM, oldOther bool
		// issuer is what the settings of both say; names has the CRM send iss
		crmIssuer, otherIssuer, names bool
	}{
		"each with its own address":                {},
		"the CRM still with the shared one":        {oldCRM: true},
		"the other still with the shared one":      {oldOther: true},
		"both shared, the other's issuer is known": {oldCRM: true, oldOther: true, otherIssuer: true, names: true},
		"both shared, the CRM's issuer is known":   {oldCRM: true, oldOther: true, crmIssuer: true, names: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			ctx := context.Background()
			crm := f.crm(c, GrantAuthorizationCode, func(p *Provider) {
				if x.crmIssuer {
					p.OAuth.Issuer = c.URL
				}
			})
			address := own(crm)
			if x.oldCRM {
				crm, address = f.old(crm), callback
			}
			c.Register(address)
			if x.names {
				c.Describe(true, true)
			}
			h := passOn(c, address)
			defer h.Close()
			other := f.crm(c, GrantAuthorizationCode, h.at, func(p *Provider) {
				if x.otherIssuer {
					p.OAuth.Issuer = h.URL
				}
			})
			mine := own(other)
			if x.oldOther {
				other, mine = f.old(other), callback
			}
			u, err := f.s.StartSignIn(ctx, other, 7, mine)
			if err != nil {
				t.Fatal(err)
			}
			got := given(f.back(u))
			if got.Code == "" {
				t.Fatal("the CRM gave no code")
			}
			if _, err := f.s.FinishSignIn(ctx, got, 7, "owner", noAudit); !errors.Is(err, ErrOtherProvider) {
				t.Errorf("the answer: %v", err)
			}
			if h.codes() != 0 {
				t.Error("the other provider got the CRM's code")
			}
			if f.get(other.ID).OAuth.State() != SignedOut || f.get(crm.ID).OAuth.State() != SignedOut {
				t.Error("somebody is signed in")
			}
			// The same answer at the other's own address does not count either
			got.Path = strings.TrimPrefix(mine, "https://pbx.example.com")
			if _, err := f.s.FinishSignIn(ctx, got, 7, "owner", noAudit); !errors.Is(err, ErrSignInEnded) || h.codes() != 0 {
				t.Errorf("the answer again: %v", err)
			}
			// The CRM's own sign-in works
			u, err = f.s.StartSignIn(ctx, crm, 7, address)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.FinishSignIn(ctx, given(f.back(u)), 7, "owner", noAudit); err != nil {
				t.Errorf("the CRM's own sign-in: %v", err)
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

// A provider from before keeps the shared address until an admin says that
// its own is registered, and what was started before that still ends well.
func TestTheSharedAddressEndsWhenAnAdminSaysSo(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	ctx := context.Background()
	p := f.old(f.crm(c, GrantAuthorizationCode))
	u, err := f.s.StartSignIn(ctx, p, 7, callback)
	if err != nil {
		t.Fatal(err)
	}
	p.OAuth.OldRedirect = false
	p = f.save(p)
	if _, err := f.s.FinishSignIn(ctx, given(f.back(u)), 7, "owner", noAudit); err != nil {
		t.Errorf("a sign-in from before the change: %v", err)
	}
	for name, change := range map[string]func(*OAuth){"back to the shared one": func(o *OAuth) { o.OldRedirect = true },
		"another key": func(o *OAuth) { o.RedirectKey = "other" }} {
		q := f.get(p.ID)
		change(q.OAuth)
		if err := f.trySave(q); !errors.Is(err, ErrRedirect) {
			t.Errorf("%s: %v", name, err)
		}
	}
	q := f.get(p.ID)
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
