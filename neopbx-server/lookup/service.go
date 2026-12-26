// Package lookup asks other systems who a phone number belongs to: lookup
// providers, REST APIs described by a template (template.go), with
// NeoDesk as the first shipped one. It merges their answers with the
// phonebooks in one place (Service.Resolve), which the call engine, the
// web caller, the call log and the phones' caller name use, caches them
// for a short time, and sends each provider that wants it a record of
// every call when it ends (journal.go). docs/lookup.md describes it.
package lookup

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// SealPurpose is the purpose of the key provider secrets are sealed with.
const SealPurpose = "lookup provider secret"

// TokenSealPurpose is the purpose of the key OAuth 2 tokens are sealed
// with.
const TokenSealPurpose = "lookup provider tokens"

// Options make a Service.
type Options struct {
	DB *store.DB
	// Secret is the server's secret; the provider secrets are sealed with
	// a key made from it.
	Secret string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Client makes a provider's HTTP client; nil uses the address guard
	// (guardedClient). Tests set their own.
	Client func(Provider) *http.Client
	Log    *slog.Logger
}

// Service is the lookup providers of one server.
type Service struct {
	db     *store.DB
	sealer *auth.Sealer
	now    func() time.Time
	client func(Provider) *http.Client
	log    *slog.Logger

	mu        sync.Mutex
	providers []Provider
	loaded    bool
	loadedAt  time.Time
	multi     bool
	gen       uint64
	cache     map[cacheKey]cacheEntry
	inflight  map[cacheKey]*flight
	status    map[int64]*Status

	journal chan journalJob
	logged  map[string]bool
	order   []string
	// queues are the providers' own queues of calls to log, by provider
	// id, each with its own worker while Run runs (journal.go).
	queues map[int64]chan providerJob

	// scores gives the mood scores of calls (SetScores); scoreEvery is how
	// often Run looks whether the ones it waits for are there.
	scores     atomic.Pointer[Scores]
	scoreEvery time.Duration

	tokenSealer *auth.Sealer
	// oauth holds the OAuth 2 tokens by provider id, under oauthMu.
	oauthMu sync.Mutex
	oauth   map[int64]*oauthState

	// searches counts who searched which provider how often, under mu.
	searches map[searchKey]*searchCount
}

type cacheKey struct {
	provider int64
	number   string
}

type cacheEntry struct {
	contact *Contact
	until   time.Time
}

type flight struct {
	done    chan struct{}
	contact *Contact
	err     error
	// left is a request whose own caller stopped waiting: it says nothing
	// to the others who wait for it.
	left bool
}

// MaxCacheEntries bounds the cache; the oldest half goes when it is full.
const MaxCacheEntries = 20000

// Status is what a provider did lately, kept in memory.
type Status struct {
	LastLookupAt      httpx.Time
	LastError         string
	LastErrorAt       httpx.Time
	LastJournalAt     httpx.Time
	LastJournalError  string
	LastJournalFailAt httpx.Time
}

// New makes the service.
func New(o Options) (*Service, error) {
	sealer, err := auth.NewSealerFor(o.Secret, SealPurpose)
	if err != nil {
		return nil, err
	}
	tokenSealer, err := auth.NewSealerFor(o.Secret, TokenSealPurpose)
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Client == nil {
		o.Client = guardedClient
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{
		db: o.DB, sealer: sealer, now: o.Now, client: o.Client, log: o.Log,
		cache: map[cacheKey]cacheEntry{}, inflight: map[cacheKey]*flight{}, status: map[int64]*Status{},
		journal: make(chan journalJob, 1000), logged: map[string]bool{}, scoreEvery: 10 * time.Second,
		tokenSealer: tokenSealer, oauth: map[int64]*oauthState{},
		searches: map[searchKey]*searchCount{},
	}, nil
}

// SealSecret seals a provider's secret bound to the host of baseURL.
func (s *Service) SealSecret(secret, baseURL string) (string, error) {
	return s.sealer.Seal(bindSecret(Host(baseURL), secret))
}

// SecretHost returns the host a sealed secret is bound to, "" when it
// does not open.
func (s *Service) SecretHost(sealed string) string {
	plain, err := s.sealer.Open(sealed)
	if err != nil {
		return ""
	}
	h, _, _ := strings.Cut(plain, "\n")
	return h
}

// Invalidate forgets the providers and every cached answer, after a
// provider changed.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.loaded = false
	s.gen++
	clear(s.cache)
	s.mu.Unlock()
}

// all returns the providers and whether multi-company mode is on, read
// once after each change.
func (s *Service) all(ctx context.Context) ([]Provider, bool, error) {
	s.mu.Lock()
	// A change through the routes invalidates at once; multi-company
	// mode is read again at least once a minute.
	if s.loaded && s.now().Sub(s.loadedAt) < time.Minute {
		list, multi := s.providers, s.multi
		s.mu.Unlock()
		return list, multi, nil
	}
	gen := s.gen
	s.mu.Unlock()
	list, err := All(ctx, s.db)
	if err != nil {
		return nil, false, err
	}
	multi, err := access.MultiCompany(ctx, s.db)
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	if s.gen == gen {
		s.providers, s.multi, s.loaded, s.loadedAt = list, multi, true, s.now()
	}
	s.mu.Unlock()
	return list, multi, nil
}

// AppliesTo reports whether a provider serves a department: one it lists,
// or any outside multi-company mode when it lists none.
func AppliesTo(p Provider, department int64, multiCompany bool) bool {
	if len(p.Departments) == 0 {
		return !multiCompany
	}
	return slices.Contains(p.Departments, department)
}

// For lists the providers that are on and serve one of the departments,
// in their order.
func (s *Service) For(ctx context.Context, departments []int64) ([]Provider, error) {
	return s.ForScope(ctx, access.Scope{IDs: departments})
}

// ForScope lists the enabled providers that serve any department in scope,
// in their order. A system-wide scope (scope.All) reaches every enabled
// provider that serves at least one department (in multi-company mode, an
// unassigned provider still serves none).
func (s *Service) ForScope(ctx context.Context, scope access.Scope) ([]Provider, error) {
	if scope.None() {
		return nil, nil
	}
	list, multi, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	var out []Provider
	for _, p := range list {
		if !p.Enabled {
			continue
		}
		if scope.All {
			if len(p.Departments) > 0 || !multi {
				out = append(out, p)
			}
			continue
		}
		for _, d := range scope.IDs {
			if AppliesTo(p, d, multi) {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

// StatusOf returns what a provider did lately.
func (s *Service) StatusOf(id int64) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.status[id]; st != nil {
		return *st
	}
	return Status{}
}

// note keeps how a request of ctx to a provider went. One that was given up,
// because another provider made it unnecessary or the person typed on, says
// nothing about the provider.
func (s *Service) note(ctx context.Context, id int64, err error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status[id]
	if st == nil {
		st = &Status{}
		s.status[id] = st
	}
	now := httpx.TimeOf(s.now())
	st.LastLookupAt = now
	if err != nil {
		st.LastError, st.LastErrorAt = FailureCode(err), now
	} else {
		st.LastError = ""
	}
}

func (s *Service) conn(p Provider, plan *numbering.Plan) (*conn, error) {
	c, err := connect(p, s.sealer.Open, s.client)
	if err != nil {
		return nil, err
	}
	c.token, c.plan = s.accessToken, plan
	return c, nil
}

// plan is the server's number plan, for the number formats.
func (s *Service) plan(ctx context.Context) *numbering.Plan {
	p, err := calling.Plan(ctx, s.db)
	if err != nil {
		return nil
	}
	return p
}

// lookupOne asks one provider, from the cache when it answered lately.
// Lookups of the same number at the same time share one request.
func (s *Service) lookupOne(ctx context.Context, p Provider, plan *numbering.Plan, e164 string) (*Contact, error) {
	return s.askOne(ctx, p, plan, e164, func(c *conn) (*Contact, error) { return c.lookup(ctx, plan, e164) })
}

// askOne is one question to a provider, known in the cache by key: a number
// or an e-mail address.
func (s *Service) askOne(ctx context.Context, p Provider, plan *numbering.Plan, question string, ask func(*conn) (*Contact, error)) (*Contact, error) {
	key := cacheKey{p.ID, question}
	s.mu.Lock()
	if e, ok := s.cache[key]; ok && s.now().Before(e.until) {
		s.mu.Unlock()
		return e.contact, nil
	}
	if f, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-f.done:
			if f.left && ctx.Err() == nil {
				return s.askOne(ctx, p, plan, question, ask)
			}
			return f.contact, f.err
		case <-ctx.Done():
			return nil, &Failure{Code: FailTimeout, Err: ctx.Err()}
		}
	}
	f := &flight{done: make(chan struct{})}
	s.inflight[key] = f
	gen := s.gen
	s.mu.Unlock()

	c, err := s.conn(p, plan)
	var contact *Contact
	if err == nil {
		contact, err = ask(c)
	}
	s.note(ctx, p.ID, err)
	s.mu.Lock()
	delete(s.inflight, key)
	if err == nil && gen == s.gen && p.CacheSeconds > 0 {
		ttl := time.Duration(p.CacheSeconds) * time.Second
		if contact == nil {
			ttl = min(ttl, missSeconds*time.Second)
		}
		if len(s.cache) >= MaxCacheEntries {
			s.trimCache()
		}
		s.cache[key] = cacheEntry{contact: contact, until: s.now().Add(ttl)}
	}
	s.mu.Unlock()
	f.contact, f.err, f.left = contact, err, err != nil && ctx.Err() != nil
	close(f.done)
	return contact, err
}

// trimCache drops what ran out, and when that is not enough the entries
// that run out first, down to half the limit. Callers hold mu.
func (s *Service) trimCache() {
	now := s.now()
	for k, e := range s.cache {
		if !now.Before(e.until) {
			delete(s.cache, k)
		}
	}
	if len(s.cache) < MaxCacheEntries/2 {
		return
	}
	type kv struct {
		k cacheKey
		t time.Time
	}
	all := make([]kv, 0, len(s.cache))
	for k, e := range s.cache {
		all = append(all, kv{k, e.until})
	}
	slices.SortFunc(all, func(a, b kv) int { return a.t.Compare(b.t) })
	for _, x := range all[:len(all)-MaxCacheEntries/2] {
		delete(s.cache, x.k)
	}
}

// Providers asks the providers of the departments who has a number
// (E.164), all at once, and returns the contact of the first in their
// order that knows it. A provider that fails or is slow counts as not
// knowing it; ctx bounds the wait. No provider is asked about a help line
// (docs/lookup.md).
func (s *Service) Providers(ctx context.Context, departments []int64, e164 string) (*Contact, error) {
	list, err := s.For(ctx, departments)
	if err != nil || len(list) == 0 || !strings.HasPrefix(e164, "+") {
		return nil, err
	}
	if help, err := calling.CheckHelpLine(ctx, s.db, e164); err != nil || help {
		return nil, err
	}
	plan := s.plan(ctx)
	return first(ctx, list, func(ctx context.Context, p Provider) (*Contact, error) { return s.lookupOne(ctx, p, plan, e164) }), nil
}

// ByEmail asks the providers of the departments who has an e-mail address,
// as Providers does for a number (#2842). Only those whose mapping has a
// lookup by address get it, and only an address that reads as one.
func (s *Service) ByEmail(ctx context.Context, departments []int64, address string) (*Contact, error) {
	address = strings.TrimSpace(address)
	if !validAddress(address) {
		return nil, nil
	}
	all, err := s.For(ctx, departments)
	if err != nil {
		return nil, err
	}
	var list []Provider
	for _, p := range all {
		if p.Mapping.LookupEmail != nil {
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	plan := s.plan(ctx)
	return first(ctx, list, func(ctx context.Context, p Provider) (*Contact, error) {
		return s.askOne(ctx, p, plan, strings.ToLower(address), func(c *conn) (*Contact, error) { return c.lookupEmail(ctx, address) })
	}), nil
}

// validAddress reports whether a text is one plain e-mail address.
func validAddress(address string) bool {
	a, err := mail.ParseAddress(address)
	return err == nil && a.Address == address && len(address) <= 254
}

// first asks every provider at once and returns the contact of the first in
// their order that has one, nil when none has. When ctx ends, those that have
// not answered count as not knowing. No question outlives it.
func first(ctx context.Context, list []Provider, ask func(context.Context, Provider) (*Contact, error)) *Contact {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		contact *Contact
		done    chan struct{}
	}
	answers := make([]answer, len(list))
	for i, p := range list {
		answers[i].done = make(chan struct{})
		go func() {
			defer close(answers[i].done)
			answers[i].contact, _ = ask(ctx, p)
		}()
	}
	for i := range answers {
		select {
		case <-answers[i].done:
		case <-ctx.Done():
			// The lookups see the end too; one behind this may have its
			// answer already.
			<-answers[i].done
		}
		if c := answers[i].contact; c != nil {
			cancel()
			for j := i + 1; j < len(answers); j++ {
				<-answers[j].done
			}
			return c
		}
	}
	return nil
}

// BookMatch is a phonebook entry that has the number.
type BookMatch struct {
	// Source is personal or company.
	Source  string
	EntryID int64
	Name    string
	Company string
	// Kind is the number's kind in the entry: work, mobile, ...
	Kind string
	// LastDigits: only the last digits of the number are the entry's, so a
	// provider that has the whole number comes first.
	LastDigits bool
}

// Query asks who has a number.
type Query struct {
	// E164 is the number.
	E164 string
	// Departments are whose providers apply.
	Departments []int64
	// Book finds the number in the phonebooks the asker sees; nil skips
	// them.
	Book func(ctx context.Context, e164 string) (BookMatch, bool, error)
	// NoProviders asks the phonebooks only.
	NoProviders bool
}

// Result is who has a number: a phonebook entry, a provider's contact, or
// nobody (Source "").
type Result struct {
	// Source is personal, company, provider or "".
	Source  string
	Book    *BookMatch
	Contact *Contact
}

// Name is the name to show: the entry's or contact's name, else its
// company.
func (r Result) Name() string {
	switch {
	case r.Book != nil:
		if r.Book.Name != "" {
			return r.Book.Name
		}
		return r.Book.Company
	case r.Contact != nil:
		return r.Contact.Display()
	}
	return ""
}

// Resolve is the one place a number gets its name: the phonebooks first,
// then the providers in their order, then a phonebook entry that has only
// the number's last digits. The call engine, the web caller's
// lookup and so the call log and the phones' display all go through it.
func (s *Service) Resolve(ctx context.Context, q Query) (Result, error) {
	var digits Result
	if q.Book != nil {
		m, found, err := q.Book(ctx, q.E164)
		if err != nil {
			return Result{}, err
		}
		if found {
			digits = Result{Source: m.Source, Book: &m}
			if !m.LastDigits {
				return digits, nil
			}
		}
	}
	if q.NoProviders || s == nil {
		return digits, nil
	}
	c, err := s.Providers(ctx, q.Departments, q.E164)
	if err != nil && digits.Book != nil {
		s.log.Warn("lookup: the providers of a number", "err", err)
		err = nil
	}
	if err != nil || c == nil {
		return digits, err
	}
	return Result{Source: "provider", Contact: c}, nil
}

// TestResult is the answer of the test function: what the provider said
// about a number, and every request it took.
type TestResult struct {
	Contact    *Contact
	Requests   []Trace
	DurationMS int64
	Error      string
}

// Test asks a provider about a number without the cache, and keeps every
// request for the answer. It works on a provider that is off too.
func (s *Service) Test(ctx context.Context, p Provider, e164 string) TestResult {
	return s.test(ctx, p, func(c *conn, plan *numbering.Plan) (*Contact, error) { return c.lookup(ctx, plan, e164) })
}

// ErrNoEmailLookup is a provider whose mapping finds nobody by address.
var ErrNoEmailLookup = errors.New("lookup: the provider has no lookup by e-mail address")

// TestEmail is Test with an e-mail address.
func (s *Service) TestEmail(ctx context.Context, p Provider, address string) (TestResult, error) {
	address = strings.TrimSpace(address)
	if p.Mapping.LookupEmail == nil {
		return TestResult{}, ErrNoEmailLookup
	}
	if !validAddress(address) {
		return TestResult{}, ErrAddress
	}
	return s.test(ctx, p, func(c *conn, _ *numbering.Plan) (*Contact, error) { return c.lookupEmail(ctx, address) }), nil
}

// ErrAddress is a text that is no e-mail address.
var ErrAddress = errors.New("lookup: not an e-mail address")

func (s *Service) test(ctx context.Context, p Provider, ask func(*conn, *numbering.Plan) (*Contact, error)) TestResult {
	start := s.now()
	var out TestResult
	out.Requests = []Trace{}
	plan := s.plan(ctx)
	c, err := s.conn(p, plan)
	if err == nil {
		c.traces = &out.Requests
		out.Contact, err = ask(c, plan)
	}
	s.note(ctx, p.ID, err)
	out.DurationMS = s.now().Sub(start).Milliseconds()
	out.Error = FailureCode(err)
	return out
}

// Found is what a search found.
type Found struct {
	Contacts []Contact
	// Asked is how many providers were searched.
	Asked int
	// Failed are those of them that did not answer.
	Failed []int64
	// Limited were not asked, because the person searched them too often.
	Limited []Limited
}

// SearchScope finds contacts by a text for person at the providers that
// serve scope and can search, at most limit from each.
func (s *Service) SearchScope(ctx context.Context, person int64, scope access.Scope, query string, limit int) (Found, error) {
	served, err := s.ForScope(ctx, scope)
	if err != nil {
		return Found{}, err
	}
	var out Found
	var list []Provider
	for _, p := range served {
		if p.Mapping.Search == nil {
			continue
		}
		if l, ok := s.countSearch(person, p); ok {
			list = append(list, p)
		} else {
			out.Limited = append(out.Limited, l)
		}
	}
	out.Asked = len(list)
	plan := s.plan(ctx)
	results, bad := make([][]Contact, len(list)), make([]bool, len(list))
	var wg sync.WaitGroup
	for i, p := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := s.conn(p, plan)
			if err == nil {
				results[i], err = c.search(ctx, query, limit)
			}
			if err != nil {
				bad[i] = true
				s.note(ctx, p.ID, err)
			}
		}()
	}
	wg.Wait()
	for i, r := range results {
		out.Contacts = append(out.Contacts, r...)
		if bad[i] {
			out.Failed = append(out.Failed, list[i].ID)
		}
	}
	return out, nil
}

// NewContact is what a person gives for a contact made at a provider.
type NewContact struct {
	E164      string
	FirstName string
	LastName  string
	Company   string
	Email     string
}

// ErrNoCreate is a provider whose template cannot make contacts.
var ErrNoCreate = errors.New("lookup: the provider cannot make contacts")

// Create makes a contact at a provider and forgets what the cache knew
// about its number and address.
func (s *Service) Create(ctx context.Context, p Provider, in NewContact) (*Contact, error) {
	r := p.Mapping.Create
	if r == nil {
		return nil, ErrNoCreate
	}
	plan := s.plan(ctx)
	c, err := s.conn(p, plan)
	if err != nil {
		return nil, err
	}
	format := string(numbering.FormatE164)
	if len(p.Mapping.NumberFormats) > 0 {
		format = p.Mapping.NumberFormats[0]
	}
	vars := numberVars(plan, in.E164, format)
	vars["first_name"], vars["last_name"], vars["company"], vars["email"] = in.FirstName, in.LastName, in.Company, in.Email
	v, err := c.do(ctx, *r, vars)
	s.mu.Lock()
	delete(s.cache, cacheKey{p.ID, in.E164})
	delete(s.cache, cacheKey{p.ID, strings.ToLower(strings.TrimSpace(in.Email))})
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, it := range list(v, r.Items) {
		if ct, ok := c.read(it); ok {
			return &ct, nil
		}
	}
	// The provider made it and answered nothing to read: show what was
	// sent.
	return &Contact{ProviderID: p.ID, ProviderName: p.Name, Name: strings.TrimSpace(in.FirstName + " " + in.LastName), Company: in.Company, Email: in.Email}, nil
}
