package lookup

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
)

func (f *fixture) trySave(p Provider) error {
	return f.db.InTx(context.Background(), func(tx *store.Tx) error {
		if p.ID == 0 {
			_, err := Create(context.Background(), tx, p, f.now)
			return err
		}
		_, err := Update(context.Background(), tx, p, f.now)
		return err
	})
}

// ends runs a change that ends a sign-in and tells the provider.
func (f *fixture) ends(change func(ctx context.Context, tx *store.Tx) (Ended, error)) string {
	f.t.Helper()
	ctx := context.Background()
	var e Ended
	if err := f.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		e, err = change(ctx, tx)
		return err
	}); err != nil {
		f.t.Fatal(err)
	}
	f.s.Invalidate()
	return f.s.Revoke(ctx, e)
}

func (f *fixture) signOut(p Provider) string {
	return f.ends(func(ctx context.Context, tx *store.Tx) (Ended, error) { return SignOut(ctx, tx, p.ID) })
}

func withRevocation(p *Provider) {
	p.OAuth.RevokeURL = p.OAuth.TokenURL[:len(p.OAuth.TokenURL)-len("/token")] + "/revoke"
}

func TestEverythingThatEndsASignInTellsTheProvider(t *testing.T) {
	update := func(change func(*Provider)) func(*fixture, Provider) string {
		return func(f *fixture, p Provider) string {
			return f.ends(func(ctx context.Context, tx *store.Tx) (Ended, error) {
				o := *p.OAuth
				p.OAuth = &o
				change(&p)
				return Update(ctx, tx, p, f.now)
			})
		}
	}
	for name, x := range map[string]struct {
		end  func(*fixture, Provider) string
		want string
	}{
		"sign out": {(*fixture).signOut, Revoked},
		"delete": {func(f *fixture, p Provider) string {
			return f.ends(func(ctx context.Context, tx *store.Tx) (Ended, error) { return Delete(ctx, tx, p.ID) })
		}, Revoked},
		"another kind of sign-in": {update(func(p *Provider) { p.AuthKind, p.OAuth, p.SealedSecret = AuthNone, nil, "" }), Revoked},
		"another client":          {update(func(p *Provider) { p.OAuth.ClientID = "other" }), Revoked},
		"another token host": {update(func(p *Provider) {
			p.OAuth.TokenURL, p.OAuth.RevokeURL, p.SealedSecret = "https://crm.example.com/token", "", ""
		}), Revoked},
		"another name": {update(func(p *Provider) { p.Name = "Customers" }), RevokeNone},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			p := f.signIn(f.crm(c, GrantAuthorizationCode, withRevocation))
			if got := x.end(f, p); got != x.want {
				t.Errorf("%q, want %q", got, x.want)
			}
			got := c.Revocations()
			if x.want == RevokeNone {
				if len(got) != 0 || c.Open() != 2 {
					t.Errorf("revoked %v", got)
				}
				return
			}
			if len(got) != 2 || got[0].Get("token_type_hint") != "refresh_token" || got[1].Get("token_type_hint") != "access_token" || c.Open() != 0 {
				t.Errorf("%d tokens work on after %v", c.Open(), got)
			}
		})
	}
}

func TestASignOutForgetsTheTokensWhateverTheProviderSays(t *testing.T) {
	for name, x := range map[string]struct {
		crm    func(*fakecrm.Server)
		change func(*Provider)
		want   string
		// asked is how many requests the revocation address got
		asked int
	}{
		"the metadata names the address": {crm: func(c *fakecrm.Server) { c.Describe(false, false) },
			change: func(p *Provider) {
				withRevocation(p)
				p.OAuth.Issuer, p.OAuth.RevokeURL = origin(p.OAuth.RevokeURL), ""
			}, want: Revoked, asked: 2},
		"nothing names one":            {want: RevokeNoAddress},
		"an issuer without metadata":   {change: func(p *Provider) { p.OAuth.Issuer = origin(p.OAuth.TokenURL) }, want: RevokeFailed},
		"the provider is out of order": {crm: func(c *fakecrm.Server) { c.AnswerRevocations(http.StatusServiceUnavailable) }, change: withRevocation, want: RevokeFailed, asked: 2},
		"a redirect":                   {crm: func(c *fakecrm.Server) { c.AnswerRevocations(http.StatusTemporaryRedirect) }, change: withRevocation, want: RevokeFailed, asked: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			if x.crm != nil {
				x.crm(c)
			}
			p := f.crm(c, GrantAuthorizationCode, func(p *Provider) {
				if x.change != nil {
					x.change(p)
				}
			})
			p = f.signIn(p)
			if got := f.who(pia); got != "Pia Krause" {
				t.Fatalf("signed in: %q", got)
			}
			lookups := c.Lookups()
			if got := f.signOut(p); got != x.want || len(c.Revocations()) != x.asked || c.Lookups() != lookups {
				t.Errorf("%q after %d requests, want %q after %d", got, len(c.Revocations()), x.want, x.asked)
			}
			if o := f.get(p.ID).OAuth; o.State() != SignedOut || o.SealedTokens != "" {
				t.Errorf("the tokens are still there: %+v", o)
			}
			f.s.oauthMu.Lock()
			if st := f.s.oauth[p.ID]; st != nil {
				t.Errorf("the tokens are still in memory: revision %d", st.revision)
			}
			f.s.oauthMu.Unlock()
			if got := f.who(pia); got != "" {
				t.Errorf("a lookup still finds %q", got)
			}
			if got := f.signOut(p); got != RevokeNone {
				t.Errorf("the second time: %q", got)
			}
		})
	}
}

// The client's secret and the refresh token go to the host of the token
// address only, through the address check.
func TestARevocationGoesOnlyToTheHostOfTheTokenAddress(t *testing.T) {
	f, c, other := newFixture(t), fakecrm.Start(fakecrm.Pia), fakecrm.Start()
	defer c.Close()
	defer other.Close()
	p := f.crm(c, GrantAuthorizationCode)
	for _, raw := range []string{other.URL + "/revoke", "ftp://x", "/revoke"} {
		q := *p.OAuth
		q.RevokeURL = raw
		if err := q.check(true); !errors.Is(err, ErrOAuthRevoke) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// Metadata that names another host's address does not count
	other.Describe(false, false)
	p.OAuth.Issuer = other.URL
	p = f.signIn(f.save(p))
	if got := f.signOut(p); got != RevokeNoAddress || len(other.Revocations()) != 0 {
		t.Errorf("%q, the other host got %v", got, other.Revocations())
	}
	// Nor is a private address reached that the provider may not be at
	p = f.get(p.ID)
	p.OAuth.Issuer = ""
	withRevocation(&p)
	p = f.signIn(f.save(p))
	e := Ended{provider: p, sealed: p.OAuth.SealedTokens}
	e.provider.AllowedNetworks = nil
	if got := f.s.Revoke(context.Background(), e); got != RevokeFailed || len(c.Revocations()) != 0 {
		t.Errorf("%q without the network, %d requests", got, len(c.Revocations()))
	}
}

// A renewal the provider answers after the sign-out leaves no tokens there.
func TestTokensThatComeAfterASignOutAreEndedToo(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.signIn(f.crm(c, GrantAuthorizationCode, withRevocation))
	f.now = f.now.Add(2 * time.Hour)
	c.DelayTokens(300 * time.Millisecond)
	f.s.keepSignedIn(context.Background())
	until(t, "the renewal to start", func() bool { return len(c.TokenRequests()) == 2 })
	// The provider ends nothing now, so the renewal goes through
	c.AnswerRevocations(http.StatusServiceUnavailable)
	if got := f.signOut(p); got != RevokeFailed {
		t.Fatalf("the sign-out: %q", got)
	}
	c.AnswerRevocations(0)
	until(t, "the end of the late tokens", func() bool { return len(c.Revocations()) == 4 })
	last := c.Revocations()[2].Get("token")
	if first := c.Revocations()[0].Get("token"); last == first {
		t.Errorf("the late tokens were not the ones ended: %q", last)
	}
	if o := f.get(p.ID).OAuth; o.State() != SignedOut {
		t.Errorf("signed in again: %+v", o)
	}
}
