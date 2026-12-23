package lookup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Provider is a lookup provider: where it is, how the server signs in to
// it, which departments use it and its mapping.
type Provider struct {
	ID int64
	// Name is what people see next to a contact it found.
	Name string
	// Template is the shipped template it started from, or custom.
	Template string
	Enabled  bool
	// Position orders the providers: the lowest that finds a contact wins.
	Position int
	// BaseURL is the provider's address; every request goes to its host.
	BaseURL string
	// AuthKind is none, api_key, bearer, basic or oauth2. AuthHeader names
	// the header of an API key, AuthQuery the query parameter instead, and
	// AuthUsername the user of basic authentication.
	AuthKind     string
	AuthHeader   string
	AuthQuery    string
	AuthUsername string
	// SealedSecret is the API key, token, password or OAuth 2 client secret
	// with the host it is bound to, sealed with the server's key ("" for
	// none). It is used only while SecretURL names that host.
	SealedSecret string
	// OAuth is the OAuth 2 sign-in, nil for every other AuthKind.
	OAuth *OAuth
	// AllowedNetworks are the private networks the provider may be in.
	AllowedNetworks []string
	// Departments use the provider; none means every department outside
	// multi-company mode and none in it.
	Departments []int64
	// TimeoutMS limits each request; CacheSeconds keeps an answer.
	TimeoutMS    int
	CacheSeconds int
	// SearchLimit is how many searches one person may make in an hour.
	SearchLimit int
	// LogCalls sends the journal request when a call ends.
	LogCalls bool
	// SendSentiment gives the journal request the mood score of a recorded
	// call (score.go, #2844). The mapping must name {call.sentiment}.
	SendSentiment bool
	Mapping       Mapping
	CreatedAt     httpx.Time
	UpdatedAt     httpx.Time
}

// Limits of a provider's settings.
const (
	MinTimeoutMS        = 200
	MaxTimeoutMS        = 10000
	DefaultTimeoutMS    = 2000
	MaxCacheSeconds     = 3600
	DefaultCacheSeconds = 300
	// missSeconds keeps a number nobody knows at most this long.
	missSeconds = 60
)

// The checks of a provider's settings.
var (
	ErrName     = errors.New("lookup: the name is empty or too long")
	ErrBaseURL  = errors.New("lookup: the address must be an https URL (http only with allowed networks)")
	ErrAuth     = errors.New("lookup: the authentication is incomplete")
	ErrNetworks = errors.New("lookup: an allowed network does not read")
	ErrSearches = errors.New("lookup: the searches per person and hour are out of range")
	ErrLimits   = errors.New("lookup: timeout or cache time out of range")
	ErrTemplate = errors.New("lookup: unknown template")
	// ErrScoreUnmapped is a provider that is to get the mood scores of calls
	// while its call request names none.
	ErrScoreUnmapped = errors.New("lookup: the call request does not name {call.sentiment}")
	// ErrSecretHost is a change of the provider's host without a new
	// secret: the stored one belongs to the old host.
	ErrSecretHost = errors.New("lookup: the secret belongs to another host")
)

// Check refuses settings that do not hold together.
func (p Provider) Check() error {
	name := strings.TrimSpace(p.Name)
	if name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n\t") {
		return ErrName
	}
	if p.Template != TemplateCustom {
		if _, ok := Shipped(p.Template); !ok {
			return ErrTemplate
		}
	}
	nets, err := ssrfguard.ParseNetworks(p.AllowedNetworks)
	if err != nil || len(p.AllowedNetworks) > 20 {
		return ErrNetworks
	}
	u, err := ssrfguard.CheckURL(p.BaseURL, len(nets) > 0)
	if err != nil || u.RawQuery != "" || len(p.BaseURL) > 500 {
		return ErrBaseURL
	}
	switch p.AuthKind {
	case AuthNone:
	case AuthBearer:
	case AuthOAuth2:
		if p.OAuth == nil {
			return ErrOAuthClient
		}
		if err := p.OAuth.check(len(nets) > 0); err != nil {
			return err
		}
		if p.OAuth.Grant == GrantClientCredentials && p.SealedSecret == "" {
			return ErrOAuthClient
		}
	case AuthBasic:
		if p.AuthUsername == "" || strings.Contains(p.AuthUsername, ":") || len(p.AuthUsername) > 200 {
			return ErrAuth
		}
	case AuthAPIKey:
		if (p.AuthHeader == "") == (p.AuthQuery == "") {
			return ErrAuth
		}
		if p.AuthHeader != "" && (!headerName(p.AuthHeader) || forbiddenHeaders[strings.ToLower(p.AuthHeader)]) {
			return ErrAuth
		}
		if p.AuthQuery != "" && !validName(p.AuthQuery) {
			return ErrAuth
		}
	default:
		return ErrAuth
	}
	if p.TimeoutMS < MinTimeoutMS || p.TimeoutMS > MaxTimeoutMS || p.CacheSeconds < 0 || p.CacheSeconds > MaxCacheSeconds {
		return ErrLimits
	}
	if p.SearchLimit < MinSearchLimit || p.SearchLimit > MaxSearchLimit {
		return ErrSearches
	}
	if err := p.Mapping.Check(); err != nil {
		return err
	}
	if p.SendSentiment && (p.Mapping.Journal == nil || !p.Mapping.Journal.names(scoreVar)) {
		return ErrScoreUnmapped
	}
	return nil
}

// Host is the host the provider's requests go to, with its port, in lower
// case: the host its secret is bound to.
func Host(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// bindSecret is the plain text that is sealed: the host and the secret.
func bindSecret(host, secret string) string { return host + "\n" + secret }

// openSecret takes the secret out of its sealed form when it belongs to
// host.
func openSecret(plain, host string) (string, error) {
	h, secret, ok := strings.Cut(plain, "\n")
	if !ok || h != host {
		return "", ErrSecretHost
	}
	return secret, nil
}

// Contact is what a provider knows about a number.
type Contact struct {
	ProviderID   int64
	ProviderName string
	ID           string
	Name         string
	Company      string
	Email        string
	OpenURL      string
	// Numbers are the contact's phone numbers in E.164.
	Numbers []string
	Fields  []Field
	Devices []Device
}

// Field is one more value of a contact.
type Field struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Device is a contact's computer with a link that opens it, such as a
// NeoDesk remote session.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Online is nil when the provider does not say.
	Online  *bool  `json:"online"`
	OpenURL string `json:"open_url"`
}

// Display is the name a phone shows: the contact's name, else its
// company.
func (c Contact) Display() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Company
}

// Trace is one request as the test function shows it: never the secret.
type Trace struct {
	Method     string `json:"method"`
	URL        string `json:"url"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error"`
}

// Failure codes of a request, as the API and the status of a provider
// name them.
const (
	FailTimeout     = "timeout"
	FailBlocked     = "address_refused"
	FailUnreachable = "unreachable"
	FailStatus      = "bad_status"
	FailAnswer      = "answer_invalid"
	FailTooLarge    = "answer_too_large"
	FailSecret      = "secret_host"
	FailRedirect    = "redirect_refused"
	// FailSignInNeeded: nobody signed in at the provider yet;
	// FailSignInRefused: the provider refused to renew the sign-in.
	FailSignInNeeded  = "sign_in_needed"
	FailSignInRefused = "sign_in_refused"
)

// Failure is a failed request with its code.
type Failure struct {
	Code   string
	Status int
	Err    error
}

func (f *Failure) Error() string {
	if f.Status != 0 {
		return fmt.Sprintf("lookup: %s (HTTP %d)", f.Code, f.Status)
	}
	return fmt.Sprintf("lookup: %s: %v", f.Code, f.Err)
}

func (f *Failure) Unwrap() error { return f.Err }

// FailureCode names a lookup error for people and programs.
func FailureCode(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Code
	}
	if err != nil {
		return FailUnreachable
	}
	return ""
}

// conn is a provider ready to be asked: its address, secret and client.
type conn struct {
	p      Provider
	base   *url.URL
	secret string
	client *http.Client
	// token is Service.accessToken for OAuth 2.
	token func(ctx context.Context, p Provider, rejected string) (string, *Trace, error)
	// plan reads the numbers in a contact; nil keeps them out.
	plan *numbering.Plan
	// traces collects the requests when set.
	traces *[]Trace
}

// open prepares a provider for requests. open opens the sealed secret.
func connect(p Provider, open func(string) (string, error), client func(Provider) *http.Client) (*conn, error) {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"))
	if err != nil || base.Host == "" {
		return nil, &Failure{Code: FailUnreachable, Err: ErrBaseURL}
	}
	c := &conn{p: p, base: base, client: client(p)}
	if p.SealedSecret != "" && p.AuthKind != AuthNone && p.AuthKind != AuthOAuth2 {
		plain, err := open(p.SealedSecret)
		if err != nil {
			return nil, &Failure{Code: FailSecret, Err: err}
		}
		if c.secret, err = openSecret(plain, strings.ToLower(base.Host)); err != nil {
			return nil, &Failure{Code: FailSecret, Err: err}
		}
	}
	return c, nil
}

// guardedClient is the HTTP client of a provider: every connection goes
// through the address check with the provider's allowed networks, and a
// redirect never leaves the provider's host, because an API key header
// would go with it.
func guardedClient(p Provider) *http.Client {
	nets, _ := ssrfguard.ParseNetworks(p.AllowedNetworks)
	timeout := time.Duration(p.TimeoutMS) * time.Millisecond
	c := ssrfguard.Policy{Allowed: nets}.HTTPClient(timeout)
	host := Host(p.BaseURL)
	next := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if strings.ToLower(req.URL.Host) != host {
			return &Failure{Code: FailRedirect, Err: errors.New("lookup: a redirect to another host")}
		}
		// Nor from https to http, which would send the secret in clear.
		if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return &Failure{Code: FailRedirect, Err: errors.New("lookup: a redirect from https to http")}
		}
		return next(req, via)
	}
	return c
}

// do sends one request with vars and reads the answer. A 404 is "nothing
// found": nil without an error. With OAuth 2 it carries the current access
// token, and when the provider refuses that (401) it is sent once more
// with a new one.
func (c *conn) do(ctx context.Context, r Request, vars Vars) (any, error) {
	if c.p.AuthKind != AuthOAuth2 {
		v, _, err := c.once(ctx, r, vars, c.secret)
		return v, err
	}
	token, err := c.accessToken(ctx, "")
	if err != nil {
		return nil, err
	}
	v, status, err := c.once(ctx, r, vars, token)
	if status == http.StatusUnauthorized {
		next, nextErr := c.accessToken(ctx, token)
		if nextErr != nil {
			return nil, nextErr
		}
		if next != token {
			v, _, err = c.once(ctx, r, vars, next)
		}
	}
	return v, err
}

func (c *conn) accessToken(ctx context.Context, rejected string) (string, error) {
	token, tr, err := c.token(ctx, c.p, rejected)
	if tr != nil && tr.URL != "" && c.traces != nil {
		*c.traces = append(*c.traces, *tr)
	}
	return token, err
}

// once sends the request with the secret or token and answers the HTTP
// status too.
func (c *conn) once(ctx context.Context, r Request, vars Vars, secret string) (any, int, error) {
	target := c.base.String() + expandTarget(r.Path, vars)
	u, err := url.Parse(target)
	if err != nil || !strings.EqualFold(u.Host, c.base.Host) {
		return nil, 0, &Failure{Code: FailUnreachable, Err: ErrRequestPath}
	}
	shown := u.String()
	if c.p.AuthKind == AuthAPIKey && c.p.AuthQuery != "" && secret != "" {
		q := u.Query()
		q.Set(c.p.AuthQuery, secret)
		u.RawQuery = q.Encode()
	}
	var body io.Reader
	if r.Method != http.MethodGet && r.Body != "" {
		body = strings.NewReader(expand(r.Body, vars, bodyEscaping(r.ContentType)))
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), body)
	if err != nil {
		return nil, 0, &Failure{Code: FailUnreachable, Err: err}
	}
	req.Header.Set("User-Agent", "NeoPBX lookup")
	if r.Answer == FormatXML {
		req.Header.Set("Accept", "application/xml, text/xml")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if body != nil && r.ContentType != "" {
		req.Header.Set("Content-Type", r.ContentType)
	}
	for _, h := range r.Headers {
		req.Header.Set(h.Name, expand(h.Value, vars, escapeHeader))
	}
	if secret != "" {
		switch c.p.AuthKind {
		case AuthBearer, AuthOAuth2:
			req.Header.Set("Authorization", "Bearer "+secret)
		case AuthBasic:
			req.SetBasicAuth(c.p.AuthUsername, secret)
		case AuthAPIKey:
			if c.p.AuthHeader != "" {
				req.Header.Set(c.p.AuthHeader, secret)
			}
		}
	}
	start := time.Now()
	v, status, err := c.send(req, r.Answer)
	if c.traces != nil {
		t := Trace{Method: r.Method, URL: shown, Status: status, DurationMS: time.Since(start).Milliseconds()}
		if err != nil {
			t.Error = FailureCode(err)
		}
		*c.traces = append(*c.traces, t)
	}
	return v, status, err
}

func (c *conn) send(req *http.Request, format string) (any, int, error) {
	res, err := c.client.Do(req)
	if err != nil {
		return nil, 0, classify(err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil, res.StatusCode, nil
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil, res.StatusCode, &Failure{Code: FailStatus, Status: res.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxAnswerBytes+1))
	if err != nil {
		return nil, res.StatusCode, classify(err)
	}
	if len(raw) > MaxAnswerBytes {
		return nil, res.StatusCode, &Failure{Code: FailTooLarge, Err: errors.New("lookup: the answer is larger than 1 MiB")}
	}
	v, err := decode(raw, format)
	if err != nil {
		return nil, res.StatusCode, &Failure{Code: FailAnswer, Err: err}
	}
	return v, res.StatusCode, nil
}

// classify names a transport error. The request's URL is left out of the
// error, because it may hold an API key in its query and errors reach the
// server's log.
func classify(err error) error {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	if errors.Is(err, ssrfguard.ErrBlocked) {
		return &Failure{Code: FailBlocked, Err: err}
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return &Failure{Code: FailTimeout, Err: err}
	}
	return &Failure{Code: FailUnreachable, Err: err}
}

// numberVars are the values of a number in one format.
func numberVars(plan *numbering.Plan, e164, format string) Vars {
	n := e164
	if plan != nil && strings.HasPrefix(e164, "+") {
		n = plan.Format(e164, numbering.Format(format))
	}
	return Vars{"number": n, "number_e164": e164, "number_digits": strings.TrimPrefix(e164, "+")}
}

// lookup asks the provider who has a number, in each of its number
// formats in turn, and reads the first contact of the first answer that
// has one.
func (c *conn) lookup(ctx context.Context, plan *numbering.Plan, e164 string) (*Contact, error) {
	tried := map[string]bool{}
	for _, f := range c.p.Mapping.NumberFormats {
		vars := numberVars(plan, e164, f)
		if tried[vars["number"]] {
			continue
		}
		tried[vars["number"]] = true
		v, err := c.do(ctx, c.p.Mapping.Lookup, vars)
		if err != nil {
			return nil, err
		}
		if items := list(v, c.p.Mapping.Lookup.Items); len(items) > 0 {
			for _, it := range items {
				if ct, ok := c.read(it); ok {
					return &ct, nil
				}
			}
		}
	}
	return nil, nil
}

// lookupEmail asks the provider who has an e-mail address, and reads the
// first contact of the answer.
func (c *conn) lookupEmail(ctx context.Context, address string) (*Contact, error) {
	r := c.p.Mapping.LookupEmail
	if r == nil {
		return nil, nil
	}
	v, err := c.do(ctx, *r, Vars{"email": address})
	if err != nil {
		return nil, err
	}
	for _, it := range list(v, r.Items) {
		if ct, ok := c.read(it); ok {
			return &ct, nil
		}
	}
	return nil, nil
}

// search finds the contacts that match a text, at most limit.
func (c *conn) search(ctx context.Context, query string, limit int) ([]Contact, error) {
	r := c.p.Mapping.Search
	if r == nil {
		return nil, nil
	}
	v, err := c.do(ctx, *r, Vars{"query": query})
	if err != nil {
		return nil, err
	}
	var out []Contact
	seen := map[string]bool{}
	for _, it := range list(v, r.Items) {
		// A contact the answer repeats is shown once: pages key the list by
		// its id.
		if ct, ok := c.read(it); ok && !seen[ct.ID] {
			seen[ct.ID] = true
			out = append(out, ct)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

// read reads one contact out of an element of an answer. A contact needs
// an id and a name or company.
func (c *conn) read(v any) (Contact, bool) {
	m := c.p.Mapping.Contact
	ct := Contact{ProviderID: c.p.ID, ProviderName: c.p.Name, ID: clip(PickText(v, m.ID), 201)}
	ct.Name = clip(PickText(v, m.Name), 120)
	if ct.Name == "" {
		ct.Name = clip(strings.TrimSpace(PickText(v, m.FirstName)+" "+PickText(v, m.LastName)), 120)
	}
	ct.Company = clip(PickText(v, m.Company), 120)
	ct.Email = clip(PickText(v, m.Email), 200)
	for _, path := range m.Numbers {
		if n := c.number(PickText(v, path)); n != "" && !slices.Contains(ct.Numbers, n) {
			ct.Numbers = append(ct.Numbers, n)
		}
	}
	if ct.ID == "" || (ct.Name == "" && ct.Company == "") || len(ct.ID) > 200 {
		return Contact{}, false
	}
	if m.OpenURL != "" {
		ct.OpenURL = webURL(PickText(v, m.OpenURL))
	} else if m.OpenURLTemplate != "" {
		// {base_url} goes in as it is; the contact's id is escaped for
		// where it stands.
		raw := strings.ReplaceAll(m.OpenURLTemplate, "{base_url}", c.base.String())
		ct.OpenURL = webURL(expandTarget(raw, Vars{"contact.id": ct.ID}))
	}
	for _, f := range m.Fields {
		if val := clip(PickText(v, f.Path), 200); val != "" {
			ct.Fields = append(ct.Fields, Field{Label: f.Label, Value: val})
		}
	}
	if d := m.Devices; d != nil {
		seen := map[string]bool{}
		for _, it := range list(v, d.Items) {
			dev := Device{ID: clip(PickText(it, d.ID), 100), Name: clip(PickText(it, d.Name), 120)}
			// A device id the answer repeats is shown once: pages key the
			// list by it.
			if dev.ID == "" || dev.Name == "" || seen[dev.ID] {
				continue
			}
			seen[dev.ID] = true
			if d.Online != "" {
				if raw := Pick(it, d.Online); raw != nil {
					on := truthy(text(raw))
					dev.Online = &on
				}
			}
			if d.OpenURL != "" {
				dev.OpenURL = webURL(PickText(it, d.OpenURL))
			}
			ct.Devices = append(ct.Devices, dev)
			if len(ct.Devices) == 20 {
				break
			}
		}
	}
	return ct, true
}

// number reads a phone number as the provider writes it into E.164, "" when
// it is none of the outside world.
func (c *conn) number(raw string) string {
	raw = strings.TrimSpace(raw)
	if c.plan == nil || raw == "" || len(raw) > 40 {
		return ""
	}
	n, err := c.plan.Dialled(raw, "")
	if err != nil || !strings.HasPrefix(n, "+") {
		return ""
	}
	return n
}

func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "online", "on":
		return true
	}
	return false
}

// clip cuts a text a provider sent to n characters and drops control
// characters and the marks that turn the direction of text, which could
// make a name on a phone or a page read as another.
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
