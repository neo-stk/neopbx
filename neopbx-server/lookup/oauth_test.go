package lookup

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
)

const pia = "+493023125702"

const callback = "https://pbx.example.com/api/lookup/callback"

// crm is a provider at a fake CRM with OAuth 2.
func (f *fixture) crm(c *fakecrm.Server, grant string, change ...func(*Provider)) Provider {
	f.t.Helper()
	tpl, _ := Shipped(TemplateRESTJSON)
	p := Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: c.URL + "/api", AuthKind: AuthOAuth2,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 2000, SearchLimit: DefaultSearchLimit, Mapping: tpl.Mapping, Departments: []int64{},
		OAuth: &OAuth{Grant: grant, ClientID: fakecrm.ClientID, AuthorizeURL: c.URL + "/authorize", TokenURL: c.URL + "/token",
			Scopes: "contacts.read contacts.write", ClientAuth: ClientAuthBasic}}
	for _, fn := range change {
		fn(&p)
	}
	var err error
	if p.SealedSecret, err = f.s.SealSecret(fakecrm.ClientSecret, p.SecretURL()); err != nil {
		f.t.Fatal(err)
	}
	if err := p.Check(); err != nil {
		f.t.Fatal(err)
	}
	return f.save(p)
}

// code is the state and code the provider sends the browser back with.
func (f *fixture) code(authorizeURL string) (state, code string) {
	f.t.Helper()
	q := f.back(authorizeURL).Query()
	return q.Get("state"), q.Get("code")
}

// back is where the browser ends up when it opens a provider's address.
func (f *fixture) back(authorizeURL string) *url.URL {
	f.t.Helper()
	c := &http.Client{CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.String(), callback) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := c.Get(authorizeURL)
	if err != nil {
		f.t.Fatal(err)
	}
	res.Body.Close()
	loc, err := res.Location()
	if err != nil || !strings.HasPrefix(loc.String(), callback) {
		f.t.Fatalf("sent back to %v %v (%d)", loc, err, res.StatusCode)
	}
	return loc
}

// own is a provider's redirect address, given is what the browser brings
// back from u, and answer the same for a state and a code of its own.
func own(p Provider) string { return callback + "/" + p.OAuth.RedirectKey }

func given(u *url.URL) SignInAnswer {
	q := u.Query()
	return SignInAnswer{State: q.Get("state"), Code: q.Get("code"), Path: u.Path, Issuers: q["iss"]}
}

func answer(p Provider, state, code string) SignInAnswer {
	return SignInAnswer{State: state, Code: code, Path: strings.TrimPrefix(own(p), "https://pbx.example.com")}
}

func (f *fixture) search(q string) ([]Contact, []int64, error) {
	found, err := f.s.SearchScope(context.Background(), 1, access.Scope{IDs: []int64{support}}, q, 10)
	return found.Contacts, found.Failed, err
}

func noAudit(*store.Tx, Provider) error { return nil }

func (f *fixture) signIn(p Provider) Provider {
	f.t.Helper()
	ctx := context.Background()
	u, err := f.s.StartSignIn(ctx, p, 7, own(p))
	if err != nil {
		f.t.Fatal(err)
	}
	state, code := f.code(u)
	if _, err := f.s.FinishSignIn(ctx, answer(p, state, code), 7, "owner", noAudit); err != nil {
		f.t.Fatal(err)
	}
	return f.get(p.ID)
}

func (f *fixture) get(id int64) Provider {
	f.t.Helper()
	p, err := Get(context.Background(), f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) who(number string) string {
	f.t.Helper()
	c, err := f.s.Providers(context.Background(), []int64{support}, number)
	if err != nil {
		f.t.Fatal(err)
	}
	if c == nil {
		return ""
	}
	return c.Name
}

// until waits for something a renewal does in the background.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestClientCredentialsGetATokenOnceForManyLookups(t *testing.T) {
	for _, how := range []string{ClientAuthBasic, ClientAuthBody} {
		t.Run(how, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			c.DelayTokens(50 * time.Millisecond)
			f.crm(c, GrantClientCredentials, func(p *Provider) { p.OAuth.ClientAuth = how })
			var wg sync.WaitGroup
			for _, n := range []string{pia, nora, nobody, pia} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = f.s.Providers(context.Background(), []int64{support}, n)
				}()
			}
			wg.Wait()
			if got := f.who(pia); got != "Pia Krause" {
				t.Errorf("name %q", got)
			}
			forms := c.TokenRequests()
			if len(forms) != 1 || forms[0].Get("scope") != "contacts.read contacts.write" || (forms[0].Get("client_secret") != "") != (how == ClientAuthBody) {
				t.Errorf("token requests %v", forms)
			}
		})
	}
}

func TestASignInBelongsToItsSessionAndWorksOnce(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	ctx := context.Background()
	p := f.crm(c, GrantAuthorizationCode)
	if got := f.who(pia); got != "" || c.Lookups() != 0 {
		t.Fatalf("before the sign-in: %q, %d requests", got, c.Lookups())
	}
	u, err := f.s.StartSignIn(ctx, p, 7, own(p))
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(u)
	if v := q.Query(); v.Get("redirect_uri") != own(p) || v.Get("code_challenge") == "" || v.Get("code_challenge_method") != "S256" ||
		v.Get("scope") != "contacts.read contacts.write" || strings.Contains(u, "secret") {
		t.Errorf("authorization address %s", u)
	}
	state, code := f.code(u)
	// Neither another session nor another state gets it
	for _, x := range []struct {
		state   string
		session int64
	}{{state, 8}, {"made-up", 7}} {
		if _, err := f.s.FinishSignIn(ctx, answer(p, x.state, code), x.session, "eve", noAudit); !errors.Is(err, ErrSignInEnded) {
			t.Errorf("session %d with state %q: %v", x.session, x.state, err)
		}
	}
	if _, err := f.s.FinishSignIn(ctx, answer(p, state, code), 7, "owner", noAudit); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.FinishSignIn(ctx, answer(p, state, code), 7, "owner", noAudit); !errors.Is(err, ErrSignInEnded) {
		t.Errorf("the second time: %v", err)
	}
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("name %q", got)
	}
	p = f.get(p.ID)
	if p.OAuth.State() != SignedIn || p.OAuth.SignedInBy != "owner" || p.OAuth.SignedInAt.IsZero() {
		t.Errorf("sign-in %+v", p.OAuth)
	}
	if strings.Contains(p.OAuth.SealedTokens, "made-up") {
		t.Error("the tokens are stored in clear")
	}
	// One that waited too long, and one from before a change of the client
	late, _ := f.s.StartSignIn(ctx, p, 7, own(p))
	state, code = f.code(late)
	f.now = f.now.Add(SignInLifetime)
	if _, err := f.s.FinishSignIn(ctx, answer(p, state, code), 7, "owner", noAudit); !errors.Is(err, ErrSignInEnded) {
		t.Errorf("too late: %v", err)
	}
	old, _ := f.s.StartSignIn(ctx, p, 7, own(p))
	state, code = f.code(old)
	p.OAuth.Scopes = "contacts.read"
	p = f.save(p)
	if p.OAuth.State() != SignedOut {
		t.Errorf("other scopes keep the sign-in: %+v", p.OAuth)
	}
	if _, err := f.s.FinishSignIn(ctx, answer(p, state, code), 7, "owner", noAudit); !errors.Is(err, ErrSignInEnded) {
		t.Errorf("after a change: %v", err)
	}
}

func TestATokenIsRenewedBeforeItRunsOutWithoutALookupWaiting(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.signIn(f.crm(c, GrantAuthorizationCode))
	f.who(pia)
	// Three minutes before its end the token still works: the lookups take
	// it at once while one renewal runs.
	f.now = f.now.Add(57 * time.Minute)
	c.DelayTokens(300 * time.Millisecond)
	start := time.Now()
	for range 3 {
		if got := f.who(pia); got != "Pia Krause" {
			t.Fatalf("name %q", got)
		}
	}
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Errorf("the lookups waited %v for the renewal", d)
	}
	before := p.OAuth.SealedTokens
	until(t, "the renewed tokens", func() bool { return f.get(p.ID).OAuth.SealedTokens != before })
	if forms := c.TokenRequests(); len(forms) != 2 || forms[1].Get("grant_type") != "refresh_token" {
		t.Fatalf("token requests %v", forms)
	}
	// The refresh token works once at this CRM: a new server goes on with
	// the stored one.
	s, err := New(Options{DB: f.db, Secret: testSecret, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
	f.now = f.now.Add(2 * time.Hour)
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("after a restart: %q", got)
	}
}

func TestARefusedRenewalWaitsForAnAdminAndHoldsNothingUp(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.signIn(f.crm(c, GrantAuthorizationCode))
	c.EndSessions(true)
	f.now = f.now.Add(2 * time.Hour)
	if got := f.who(pia); got != "" {
		t.Fatalf("name %q", got)
	}
	p = f.get(p.ID)
	if p.OAuth.State() != SignInRefused || p.OAuth.Error != "invalid_grant" || p.OAuth.ErrorAt.IsZero() {
		t.Fatalf("sign-in %+v", p.OAuth)
	}
	if st := f.s.StatusOf(p.ID); st.LastError != FailSignInRefused {
		t.Errorf("status %+v", st)
	}
	if names, err := SignInsWaiting(context.Background(), f.db); err != nil || len(names) != 1 || names[0] != "CRM" {
		t.Errorf("waiting %v %v", names, err)
	}
	asked := len(c.TokenRequests())
	f.now = f.now.Add(time.Hour)
	f.who(nobody)
	if n := len(c.TokenRequests()); n != asked {
		t.Errorf("asked again %d times", n-asked)
	}
	f.signIn(p)
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("after the new sign-in %q", got)
	}
	if names, _ := SignInsWaiting(context.Background(), f.db); len(names) != 0 {
		t.Errorf("still waiting %v", names)
	}
}

func TestATokenAddressThatIsDownIsTriedAgainAndIsNoRefusal(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.signIn(f.crm(c, GrantAuthorizationCode))
	f.now = f.now.Add(2 * time.Hour)
	c.AnswerTokens(http.StatusServiceUnavailable, "down")
	f.who(pia)
	f.who(nobody)
	if n := len(c.TokenRequests()); n != 2 {
		t.Errorf("%d token requests, want the sign-in and one renewal", n)
	}
	if p = f.get(p.ID); p.OAuth.State() != SignedIn {
		t.Errorf("sign-in %+v", p.OAuth)
	}
	c.AnswerTokens(0, "")
	f.now = f.now.Add(retryAfter)
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("name %q", got)
	}
}

func TestATokenTheProviderNoLongerTakesIsRenewedOnce(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	c.Lifetime(0) // Some providers never say when a token ends
	f.signIn(f.crm(c, GrantAuthorizationCode))
	f.now = f.now.Add(time.Hour)
	c.EndSessions(false)
	if got := f.who(pia); got != "Pia Krause" {
		t.Fatalf("name %q", got)
	}
	c.EndSessions(false)
	f.who(pia)
	f.who(pia)
	if n := len(c.TokenRequests()); n != 2 {
		t.Errorf("%d token requests, want 2: a token renewed just now is not renewed again", n)
	}
}

func TestASlowTokenAddressHoldsALookupUpNoLongerThanItsTimeout(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	c.DelayTokens(700 * time.Millisecond)
	p := f.crm(c, GrantClientCredentials, func(p *Provider) { p.TimeoutMS = MinTimeoutMS })
	start := time.Now()
	if res := f.s.Test(context.Background(), p, pia); res.Error != FailTimeout {
		t.Errorf("test %+v", res)
	}
	if d := time.Since(start); d > 600*time.Millisecond {
		t.Errorf("the lookup waited %v", d)
	}
	// The renewal went on without it
	until(t, "the token", func() bool { return f.get(p.ID).OAuth.SealedTokens != "" })
}

func TestTokensGoOnlyWhereTheyBelong(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	var log strings.Builder
	f.s.log = slog.New(slog.NewTextHandler(&log, nil))
	// The token address is checked like the provider's own
	p := f.crm(c, GrantClientCredentials)
	p.AllowedNetworks = []string{}
	if err := p.Check(); !errors.Is(err, ErrBaseURL) {
		t.Errorf("http without networks: %v", err)
	}
	tls := httptest.NewTLSServer(c)
	defer tls.Close()
	p.BaseURL, p.OAuth.TokenURL = "https://crm.example.com", c.URL+"/token"
	if err := p.Check(); !errors.Is(err, ErrOAuthURL) {
		t.Errorf("an http token address: %v", err)
	}
	p.OAuth.TokenURL = tls.URL + "/token"
	p.SealedSecret, _ = f.s.SealSecret(fakecrm.ClientSecret, p.SecretURL())
	p = f.save(p)
	if res := f.s.Test(context.Background(), p, pia); res.Error != FailBlocked || len(c.TokenRequests()) != 0 {
		t.Errorf("a loopback token address: %+v", res)
	}
	// A token address that redirects gets no second request
	other := fakecrm.Start()
	defer other.Close()
	p.AllowedNetworks, p.BaseURL, p.OAuth.TokenURL = []string{"127.0.0.0/8"}, c.URL+"/api", c.URL+"/token"
	p.SealedSecret, _ = f.s.SealSecret(fakecrm.ClientSecret, p.SecretURL())
	c.AnswerTokens(http.StatusTemporaryRedirect, other.URL+"/token")
	p = f.save(p)
	if res := f.s.Test(context.Background(), p, pia); res.Error != FailRedirect || len(other.TokenRequests()) != 0 {
		t.Errorf("a redirect: %+v, %v", res, other.TokenRequests())
	}
	c.AnswerTokens(0, "")
	f.now = f.now.Add(retryAfter)
	res := f.s.Test(context.Background(), p, pia)
	if res.Error != "" || len(res.Requests) != 2 || res.Requests[0].URL != c.URL+"/token" {
		t.Fatalf("test %+v", res)
	}
	// Tokens copied to a provider at another host do not open there
	nd := fakeneodesk.Start("t")
	defer nd.Close()
	moved := f.get(p.ID)
	moved.BaseURL = nd.URL
	if _, err := f.s.openTokens(moved); !errors.Is(err, ErrSecretHost) {
		t.Errorf("another host opens the tokens: %v", err)
	}
	// What a provider writes into an error stays out of the log
	c.AnswerTokens(http.StatusBadRequest, `{"error":"made-up-access-1 \n"}`)
	f.now = f.now.Add(2 * time.Hour)
	f.s.Test(context.Background(), p, pia)
	if got := f.get(p.ID).OAuth.Error; got != "refused" {
		t.Errorf("error %q", got)
	}
	if strings.Contains(log.String(), "made-up") {
		t.Errorf("the log holds a secret: %s", log.String())
	}
}

func TestASignInWithoutARefreshTokenRunsOut(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	c.WithoutRefresh()
	p := f.signIn(f.crm(c, GrantAuthorizationCode))
	if got := f.who(pia); got != "Pia Krause" {
		t.Fatalf("name %q", got)
	}
	f.now = f.now.Add(2 * time.Hour)
	f.s.keepSignedIn(context.Background())
	until(t, "the end of the sign-in", func() bool { return f.get(p.ID).OAuth.Error == ErrorExpired })
	if got := f.who(pia); got != "" {
		t.Errorf("name %q", got)
	}
}

func TestARenewalThatIsAnsweredAfterASignOutIsNotKept(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	p := f.signIn(f.crm(c, GrantAuthorizationCode))
	f.now = f.now.Add(2 * time.Hour)
	c.DelayTokens(300 * time.Millisecond)
	f.s.keepSignedIn(context.Background())
	if err := f.db.InTx(context.Background(), func(tx *store.Tx) error {
		_, err := SignOut(context.Background(), tx, p.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.s.Invalidate()
	time.Sleep(500 * time.Millisecond)
	if p = f.get(p.ID); p.OAuth.State() != SignedOut {
		t.Errorf("signed out, yet %+v", p.OAuth)
	}
	if got := f.who(pia); got != "" {
		t.Errorf("name %q", got)
	}
}

func TestAContactHasItsNumbers(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Contact{ID: "1", LastName: "Krause", Phone: "030 23125702"}, fakecrm.Contact{ID: "2", LastName: "Krauser", Phone: "none"})
	defer c.Close()
	f.crm(c, GrantClientCredentials)
	list, failed, err := f.search("kraus")
	if err != nil || len(failed) != 0 || len(list) != 2 || len(list[0].Numbers) != 1 || list[0].Numbers[0] != pia || len(list[1].Numbers) != 0 {
		t.Errorf("found %+v %v", list, err)
	}
	c.EndSessions(false)
	if list, failed, err := f.search("kraus"); err != nil || len(list) != 0 || len(failed) != 1 {
		t.Errorf("a provider that fails: %+v %v %v", list, failed, err)
	}
}

// A provider that changes to another kind of sign-in and back starts anew:
// neither the tokens nor the refusal it had before count for it.
func TestAProviderThatComesBackToOAuthStartsAnew(t *testing.T) {
	for _, grant := range []string{GrantClientCredentials, GrantAuthorizationCode} {
		t.Run(grant, func(t *testing.T) {
			f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
			defer c.Close()
			p := f.crm(c, grant)
			if grant == GrantAuthorizationCode {
				p = f.signIn(p)
			}
			if got := f.who(pia); got != "Pia Krause" {
				t.Fatalf("name %q", got)
			}
			oauth := *p.OAuth
			f.now = f.now.Add(time.Second)
			p.AuthKind, p.OAuth, p.SealedSecret = AuthNone, nil, ""
			p = f.save(p)
			other := fakecrm.Start(fakecrm.Contact{ID: "o1", LastName: "Berg", Phone: pia})
			defer other.Close()
			f.now = f.now.Add(time.Second)
			oauth.AuthorizeURL, oauth.TokenURL = other.URL+"/authorize", other.URL+"/token"
			p.AuthKind, p.OAuth, p.BaseURL = AuthOAuth2, &oauth, other.URL+"/api"
			p.SealedSecret, _ = f.s.SealSecret(fakecrm.ClientSecret, p.SecretURL())
			p = f.save(p)
			if grant == GrantAuthorizationCode {
				if got := f.who(pia); got != "" || other.Lookups() != 0 {
					t.Errorf("before the new sign-in: %q, %d requests", got, other.Lookups())
				}
				// One more code, so its tokens differ from the first CRM's
				u, _ := f.s.StartSignIn(context.Background(), p, 7, own(p))
				f.code(u)
				f.signIn(p)
			}
			if got := f.who(pia); got != "Berg" || other.Lookups() != 1 {
				t.Errorf("name %q after %d requests", got, other.Lookups())
			}
		})
	}
}

func TestAContactTheAnswerRepeatsIsFoundOnce(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia, fakecrm.Pia, fakecrm.Contact{ID: "k8", LastName: "Krauser"})
	defer c.Close()
	f.crm(c, GrantClientCredentials)
	list, _, err := f.search("kraus")
	if err != nil || len(list) != 2 || list[0].ID != "k7" || list[1].ID != "k8" {
		t.Errorf("found %+v %v", list, err)
	}
}

// Who called or was called by a help line is nobody's business, a
// provider's neither (docs/help-lines.md).
func TestTheNumberOfAHelpLineGoesToNoProvider(t *testing.T) {
	f, c := newFixture(t), fakecrm.Start(fakecrm.Pia)
	defer c.Close()
	f.crm(c, GrantClientCredentials)
	if got := f.who("+498001110111"); got != "" || c.Lookups() != 0 {
		t.Errorf("%q after %d requests", got, c.Lookups())
	}
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("another number: %q", got)
	}
	// Nor does a number nobody can check
	asked := c.Lookups()
	if _, err := f.db.Exec(t.Context(), `ALTER TABLE sites RENAME TO sites_away`); err != nil {
		t.Fatal(err)
	}
	if got, err := f.s.Providers(t.Context(), []int64{support}, pia); err == nil || got != nil || c.Lookups() != asked {
		t.Errorf("without the countries: %+v %v after %d requests", got, err, c.Lookups()-asked)
	}
}
