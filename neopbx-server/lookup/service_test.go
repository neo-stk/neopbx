package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
)

const testSecret = "a-test-secret-that-is-long-enough"

// The numbers come from the range for made-up numbers (decision P24).
const (
	nora    = "+493023125700"
	nobody  = "+493023125799"
	support = int64(1)
)

type fixture struct {
	t   *testing.T
	db  *store.DB
	s   *Service
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := storetest.Migrated(t)
	f := &fixture{t: t, db: db, now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
	s, err := New(Options{DB: db, Secret: testSecret, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
	return f
}

// neoDesk is a provider from the NeoDesk template, pointed at a fake.
func (f *fixture) neoDesk(name, baseURL, token string, change ...func(*Provider)) Provider {
	f.t.Helper()
	tpl, _ := Shipped(TemplateNeoDesk)
	p := Provider{Name: name, Template: tpl.ID, Enabled: true, BaseURL: baseURL, AuthKind: tpl.AuthKind,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 2000, CacheSeconds: 300, SearchLimit: DefaultSearchLimit, Mapping: tpl.Mapping, Departments: []int64{}}
	if token != "" {
		sealed, err := f.s.SealSecret(token, baseURL)
		if err != nil {
			f.t.Fatal(err)
		}
		p.SealedSecret = sealed
	}
	for _, fn := range change {
		fn(&p)
	}
	if err := p.Check(); err != nil {
		f.t.Fatalf("check: %v", err)
	}
	return f.save(p)
}

func (f *fixture) save(p Provider) Provider {
	f.t.Helper()
	ctx := context.Background()
	err := f.db.InTx(ctx, func(tx *store.Tx) error {
		if p.ID == 0 {
			id, err := Create(ctx, tx, p, f.now)
			p.ID = id
			return err
		}
		_, err := Update(ctx, tx, p, f.now)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.s.Invalidate()
	got, err := Get(ctx, f.db, p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func TestTheNeoDeskTemplateFindsAPersonWithDevices(t *testing.T) {
	f := newFixture(t)
	nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
	defer nd.Close()
	f.neoDesk("NeoDesk", nd.URL, "nd-token")
	c, err := f.s.Providers(context.Background(), []int64{support}, nora)
	if err != nil || c == nil {
		t.Fatalf("contact %+v, %v", c, err)
	}
	if c.Name != "Nora Vogel" || c.Company != "Vogel Bau GmbH" || c.ID != "u12" || c.OpenURL != nd.URL+"/users/u12" ||
		c.ProviderName != "NeoDesk" {
		t.Errorf("contact %+v", c)
	}
	if len(c.Devices) != 2 || c.Devices[0].Name != "VOGEL-LAPTOP" || c.Devices[0].OpenURL != nd.URL+"/remote/481516234" ||
		c.Devices[0].Online == nil || !*c.Devices[0].Online || *c.Devices[1].Online {
		t.Errorf("devices %+v", c.Devices)
	}
	if q := nd.Queries(); len(q) != 1 || q[0] != "number=%2B493023125700" {
		t.Errorf("queries %v", q)
	}
	if c, _ := f.s.Providers(context.Background(), []int64{support}, nobody); c != nil {
		t.Errorf("nobody is %+v", c)
	}
}

func TestAnswersAreCachedForTheProvidersTime(t *testing.T) {
	f := newFixture(t)
	nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
	defer nd.Close()
	f.neoDesk("NeoDesk", nd.URL, "nd-token", func(p *Provider) { p.CacheSeconds = 120 })
	ctx := context.Background()
	for range 3 {
		if c, _ := f.s.Providers(ctx, []int64{support}, nora); c == nil {
			t.Fatal("no contact")
		}
	}
	if n := len(nd.Queries()); n != 1 {
		t.Fatalf("%d requests within the cache time", n)
	}
	// A number nobody knows is kept a minute at most.
	f.s.Providers(ctx, []int64{support}, nobody)
	f.now = f.now.Add(61 * time.Second)
	f.s.Providers(ctx, []int64{support}, nobody)
	f.s.Providers(ctx, []int64{support}, nora)
	if n := len(nd.Queries()); n != 3 {
		t.Fatalf("%d requests: the miss was kept longer than a minute, or the hit not for 120 s", n)
	}
	f.now = f.now.Add(60 * time.Second)
	f.s.Providers(ctx, []int64{support}, nora)
	if n := len(nd.Queries()); n != 4 {
		t.Fatalf("%d requests after the cache time", n)
	}
	// A change of any provider empties the cache.
	f.s.Invalidate()
	f.s.Providers(ctx, []int64{support}, nora)
	if n := len(nd.Queries()); n != 5 {
		t.Fatalf("%d requests after a change", n)
	}
}

func TestASlowProviderNeverHoldsUpTheAnswer(t *testing.T) {
	f := newFixture(t)
	slow := fakeneodesk.Start("t", fakeneodesk.People...)
	defer slow.Close()
	slow.SetDelay(5 * time.Second)
	fast := fakeneodesk.Start("t", fakeneodesk.Person{ID: "x1", Name: "Nora at the second", Phone: nora})
	defer fast.Close()
	// The slow one comes first in the order and times out after 300 ms.
	f.neoDesk("Slow", slow.URL, "t", func(p *Provider) { p.TimeoutMS = 300 })
	f.neoDesk("Fast", fast.URL, "t")
	start := time.Now()
	c, err := f.s.Providers(context.Background(), []int64{support}, nora)
	if err != nil || c == nil || c.ProviderName != "Fast" {
		t.Fatalf("contact %+v, %v", c, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %s", d)
	}
	list, _ := All(context.Background(), f.db)
	if st := f.s.StatusOf(list[0].ID); st.LastError != FailTimeout {
		t.Errorf("slow status %+v", st)
	}
	// The caller's own deadline ends the wait too.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	f.s.Invalidate()
	fast.SetDelay(5 * time.Second)
	start = time.Now()
	if c, _ := f.s.Providers(ctx, []int64{support}, nora); c != nil {
		t.Errorf("got %+v after the deadline", c)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the deadline took %s", d)
	}
}

func TestTheFirstProviderInOrderWins(t *testing.T) {
	f := newFixture(t)
	a := fakeneodesk.Start("t", fakeneodesk.Person{ID: "a", Name: "From A", Phone: nora})
	defer a.Close()
	b := fakeneodesk.Start("t", fakeneodesk.Person{ID: "b", Name: "From B", Phone: nora})
	defer b.Close()
	b.SetDelay(0)
	pa := f.neoDesk("A", a.URL, "t")
	pb := f.neoDesk("B", b.URL, "t")
	// B answers first, but A comes first in the order.
	a.SetDelay(200 * time.Millisecond)
	if c, _ := f.s.Providers(context.Background(), []int64{support}, nora); c == nil || c.Name != "From A" {
		t.Fatalf("got %+v", c)
	}
	ctx := context.Background()
	if err := f.db.InTx(ctx, func(tx *store.Tx) error { return SetOrder(ctx, tx, []int64{pb.ID, pa.ID}, f.now) }); err != nil {
		t.Fatal(err)
	}
	f.s.Invalidate()
	if c, _ := f.s.Providers(ctx, []int64{support}, nora); c == nil || c.Name != "From B" {
		t.Fatalf("after the new order got %+v", c)
	}
	if err := f.db.InTx(ctx, func(tx *store.Tx) error { return SetOrder(ctx, tx, []int64{pb.ID}, f.now) }); !errors.Is(err, ErrOrder) {
		t.Errorf("an order without A: %v", err)
	}
}

func TestProvidersServeTheirDepartments(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sales, err := f.db.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, store.TimeValue(f.now), store.TimeValue(f.now))
	if err != nil {
		t.Fatal(err)
	}
	nd := fakeneodesk.Start("t", fakeneodesk.People...)
	defer nd.Close()
	f.neoDesk("Sales only", nd.URL, "t", func(p *Provider) { p.Departments = []int64{sales} })
	if c, _ := f.s.Providers(ctx, []int64{support}, nora); c != nil {
		t.Error("a provider of Sales answered for the default department")
	}
	if c, _ := f.s.Providers(ctx, []int64{sales}, nora); c == nil {
		t.Error("the provider of Sales did not answer for Sales")
	}
	// A provider without departments serves all, but none in
	// multi-company mode.
	all := fakeneodesk.Start("t", fakeneodesk.People...)
	defer all.Close()
	f.neoDesk("Everyone", all.URL, "t")
	if c, _ := f.s.Providers(ctx, []int64{support}, nora); c == nil || c.ProviderName != "Everyone" {
		t.Errorf("got %+v", c)
	}
	if _, err := f.db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('accounts.multi_company', '1', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, store.TimeValue(f.now)); err != nil {
		t.Fatal(err)
	}
	f.s.Invalidate()
	if c, _ := f.s.Providers(ctx, []int64{support}, nora); c != nil {
		t.Errorf("multi-company mode: a provider without departments answered %+v", c)
	}
}

func TestTheSecretIsBoundToItsHost(t *testing.T) {
	f := newFixture(t)
	nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
	defer nd.Close()
	other := fakeneodesk.Start("nd-token", fakeneodesk.People...)
	defer other.Close()
	p := f.neoDesk("NeoDesk", nd.URL, "nd-token")
	// Someone changes the address in the database without a new secret:
	// the token must not go to the new host.
	p.BaseURL = other.URL
	p = f.save(p)
	res := f.s.Test(context.Background(), p, nora)
	if res.Error != FailSecret || res.Contact != nil {
		t.Fatalf("test %+v", res)
	}
	if len(other.Queries()) != 0 {
		t.Error("the other host was asked")
	}
	if h := f.s.SecretHost(p.SealedSecret); h != Host(nd.URL) {
		t.Errorf("bound to %q", h)
	}
	// A wrong token: the fake answers 401.
	p.SealedSecret, _ = f.s.SealSecret("wrong", other.URL)
	p = f.save(p)
	if res := f.s.Test(context.Background(), p, nora); res.Error != FailStatus || len(res.Requests) != 1 || res.Requests[0].Status != 401 {
		t.Fatalf("wrong token %+v", res)
	}
}

func TestTheAddressGuardRefusesPrivateAddresses(t *testing.T) {
	f := newFixture(t)
	nd := fakeneodesk.Start("t", fakeneodesk.People...)
	defer nd.Close()
	// https required without allowed networks.
	tpl, _ := Shipped(TemplateNeoDesk)
	p := Provider{Name: "x", Template: tpl.ID, Enabled: true, BaseURL: nd.URL, AuthKind: AuthBearer, TimeoutMS: 2000, SearchLimit: DefaultSearchLimit, Mapping: tpl.Mapping}
	if err := p.Check(); !errors.Is(err, ErrBaseURL) {
		t.Errorf("http without networks: %v", err)
	}
	// Over https to a loopback address without an allowed network.
	tls := httptest.NewTLSServer(nd)
	defer tls.Close()
	p.BaseURL = tls.URL
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	p = f.save(p)
	if res := f.s.Test(context.Background(), p, nora); res.Error != FailBlocked {
		t.Errorf("loopback without an allowed network: %+v", res)
	}
	// A redirect to another host is refused, so the token never leaves.
	evil := fakeneodesk.Start("t", fakeneodesk.People...)
	defer evil.Close()
	redirect := httptest.NewServer(http.RedirectHandler(evil.URL+fakeneodesk.Path+"?number=x", http.StatusFound))
	defer redirect.Close()
	r := f.neoDesk("Redirect", redirect.URL, "t")
	if res := f.s.Test(context.Background(), r, nora); res.Error != FailRedirect {
		t.Errorf("redirect: %+v", res)
	}
	if len(evil.Queries()) != 0 {
		t.Error("the redirect was followed")
	}
}

func TestTheTestShowsRequestsWithoutTheSecret(t *testing.T) {
	f := newFixture(t)
	var gotKey string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.URL.Query().Get("apikey")
		w.Header().Set("Content-Type", "application/xml")
		if r.URL.Query().Get("tel") != "03023125700" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `<result><contact id="77"><first>Nora</first><last>Vogel</last><org>Vogel Bau GmbH</org><no>K-100</no></contact></result>`)
	}))
	defer api.Close()
	p := Provider{Name: "XML", Template: TemplateCustom, Enabled: true, BaseURL: api.URL, AuthKind: AuthAPIKey, AuthQuery: "apikey",
		AllowedNetworks: []string{"127.0.0.1/32"}, TimeoutMS: 1000, SearchLimit: DefaultSearchLimit, CacheSeconds: 0,
		Mapping: Mapping{NumberFormats: []string{"e164", "national"},
			Lookup:  Request{Method: http.MethodGet, Path: "/find?tel={number}", Answer: FormatXML, Items: "result.contact"},
			Contact: ContactMap{ID: "@id", FirstName: "first", LastName: "last", Company: "org", Fields: []FieldMap{{Label: "Customer", Path: "no"}}}}}
	p.SealedSecret, _ = f.s.SealSecret("k-123", api.URL)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	p = f.save(p)
	res := f.s.Test(context.Background(), p, nora)
	if res.Error != "" || res.Contact == nil || res.Contact.Name != "Nora Vogel" || res.Contact.ID != "77" ||
		len(res.Contact.Fields) != 1 || res.Contact.Fields[0] != (Field{Label: "Customer", Value: "K-100"}) {
		t.Fatalf("test %+v %+v", res, res.Contact)
	}
	// e164 found nothing (404), then the national form found her.
	if len(res.Requests) != 2 || res.Requests[0].Status != 404 || res.Requests[1].Status != 200 {
		t.Fatalf("requests %+v", res.Requests)
	}
	for _, r := range res.Requests {
		if strings.Contains(r.URL, "k-123") {
			t.Errorf("the trace shows the key: %s", r.URL)
		}
	}
	if gotKey != "k-123" {
		t.Errorf("the API got key %q", gotKey)
	}
}

func TestAnswersCannotSmuggleLinks(t *testing.T) {
	f := newFixture(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"items":[{"id":"1","name":"Eve\u0007\u202e\u0085","open_url":"javascript://desk.example/%0aalert(1)","devices":[`+
			`{"id":"d","name":"PC","connect_url":"data:text/html,x"},{"id":"d","name":"PC again","connect_url":"https://desk.example/remote/d"}]}]}`)
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateNeoDesk)
	m := tpl.Mapping
	m.Lookup.Items = "items"
	p := f.save(Provider{Name: "Evil", Template: TemplateCustom, Enabled: true, BaseURL: api.URL, AuthKind: AuthNone,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, Mapping: m})
	res := f.s.Test(context.Background(), p, nora)
	c := res.Contact
	// A device id that comes twice is kept once: the web caller keys its
	// list by it.
	if c == nil || c.OpenURL != "" || c.Name != "Eve" || len(c.Devices) != 1 || c.Devices[0].OpenURL != "" {
		t.Fatalf("contact %+v", c)
	}
}

func TestResolveAsksThePhonebookFirst(t *testing.T) {
	f := newFixture(t)
	nd := fakeneodesk.Start("t", fakeneodesk.People...)
	defer nd.Close()
	f.neoDesk("NeoDesk", nd.URL, "t")
	book := func(_ context.Context, n string) (BookMatch, bool, error) {
		if n == nora {
			return BookMatch{Source: "company", EntryID: 4, Name: "Nora (phonebook)"}, true, nil
		}
		return BookMatch{}, false, nil
	}
	ctx := context.Background()
	r, err := f.s.Resolve(ctx, Query{E164: nora, Departments: []int64{support}, Book: book})
	if err != nil || r.Source != "company" || r.Name() != "Nora (phonebook)" {
		t.Fatalf("result %+v %v", r, err)
	}
	if len(nd.Queries()) != 0 {
		t.Error("the provider was asked though the phonebook knew the number")
	}
	r, _ = f.s.Resolve(ctx, Query{E164: "+493023125701", Departments: []int64{support}, Book: book})
	if r.Source != "provider" || r.Name() != "Emil Hartmann" {
		t.Fatalf("result %+v", r)
	}
	r, _ = f.s.Resolve(ctx, Query{E164: "+493023125701", Departments: []int64{support}, Book: book, NoProviders: true})
	if r.Source != "" {
		t.Fatalf("without providers %+v", r)
	}
}

// The settings compare by the last 7 digits, and the company phonebook has
// another number that ends like the caller's. A provider that knows the
// whole number names the caller, on the phones and in every lookup (#2676);
// the phonebook's guess is shown when no provider does.
func TestAWholeNumberAtAProviderWinsOverTheLastDigits(t *testing.T) {
	f := newFixture(t)
	const caller, other = "+13035550123", "+14155550123"
	ctx := context.Background()
	if err := f.db.InTx(ctx, func(tx *store.Tx) error {
		if err := phonebook.WriteSettings(ctx, tx, phonebook.Settings{MatchDigits: 7, Sort: phonebook.SortLastName}, f.now); err != nil {
			return err
		}
		editor := phonebook.Viewer{Grants: access.TestGrants(map[int64][]string{support: {"phonebook.edit"}})}
		o, err := phonebook.Place(ctx, tx, editor, phonebook.ScopeCompany, support)
		if err != nil {
			return err
		}
		_, err = phonebook.Create(ctx, tx, o, phonebook.Entry{Company: "Fernhill Supplies", Numbers: []phonebook.Number{{Kind: "work", Number: "+12025550123"}}}, f.now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	name := func(number string) string { return f.s.EngineNames().CallerName(ctx, "1", number, false) }
	if got := name(caller); got != "Fernhill Supplies" {
		t.Fatalf("without a provider the last digits name %q", got)
	}
	nd := fakeneodesk.Start("t", fakeneodesk.Person{ID: "d1", Name: "Nora in Denver", Phone: caller})
	defer nd.Close()
	f.neoDesk("NeoDesk", nd.URL, "t", func(p *Provider) { p.TimeoutMS = 300; p.CacheSeconds = 0 })
	if got := name(caller); got != "Nora in Denver" {
		t.Errorf("the provider has the whole number, yet the call shows %q", got)
	}
	if got := name(other); got != "Fernhill Supplies" {
		t.Errorf("a number no provider knows shows %q, want the last digits' entry", got)
	}
	q := Query{E164: caller, Departments: []int64{support}, Book: f.s.CompanyBook(support), NoProviders: true}
	if r, err := f.s.Resolve(ctx, q); err != nil || r.Source != "company" {
		t.Errorf("with the phonebooks only %+v %v", r, err)
	}
	nd.SetDelay(5 * time.Second)
	if got := name(caller); got != "Fernhill Supplies" {
		t.Errorf("a provider that does not answer leaves %q, want the last digits' entry", got)
	}
}

func TestEndedCallsAreLoggedAtTheProvider(t *testing.T) {
	f := newFixture(t)
	var mu sync.Mutex
	var bodies []map[string]any
	var fail atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/contacts":
			if r.URL.Query().Get("phone") == nora {
				_, _ = io.WriteString(w, `{"contacts":[{"id":"c-9","first_name":"Nora","last_name":"Vogel"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"contacts":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/calls":
			if fail.Add(-1) >= 0 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			var b map[string]any
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			bodies = append(bodies, b)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	p := Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: api.URL, AuthKind: AuthAPIKey, AuthHeader: tpl.AuthHeader,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, CacheSeconds: 60, LogCalls: true, Mapping: tpl.Mapping}
	p.SealedSecret, _ = f.s.SealSecret("key", api.URL)
	f.save(p)
	old := journalRetries
	journalRetries = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { journalRetries = old }()
	fail.Store(1) // the first try fails with 503
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.s.Run(ctx)
	inner := engine.NewMemoryJournal()
	j := f.s.Journal(inner)
	start := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	rec := engine.CallRecord{ID: "call-1", Direction: engine.DirectionInbound, DepartmentID: "1", DID: "+493023125001",
		From: engine.Party{Number: nora}, To: engine.Party{Extension: "201", Name: "Lea Brandt", ExtensionID: "9"},
		StartedAt: start, AnsweredAt: start.Add(5 * time.Second), EndedAt: start.Add(65 * time.Second), Outcome: engine.OutcomeAnswered}
	// The record while the call goes on is not logged.
	live := rec
	live.EndedAt, live.Outcome = time.Time{}, ""
	_ = j.Save(ctx, live)
	_ = j.Save(ctx, rec)
	_ = j.Save(ctx, rec) // saved twice, logged once
	// A number nobody knows is not logged.
	other := rec
	other.ID, other.From.Number = "call-2", nobody
	_ = j.Save(ctx, other)
	if _, ok := inner.Get("call-1"); !ok {
		t.Fatal("the inner journal did not get the record")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(bodies)
		mu.Unlock()
		if n >= 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Give a wrong second request the time to arrive.
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("%d calls logged: %v", len(bodies), bodies)
	}
	b := bodies[0]
	if b["contact_id"] != "c-9" || b["phone"] != nora || b["direction"] != "inbound" || b["outcome"] != "answered" ||
		b["started_at"] != "2026-12-06T08:00:00.000Z" || b["duration_seconds"] != float64(65) || b["talk_seconds"] != float64(60) ||
		b["agent"] != "Lea Brandt" || b["extension"] != "201" {
		t.Errorf("logged %v", b)
	}
}

func TestMappingsAreChecked(t *testing.T) {
	for _, tpl := range Templates() {
		if err := tpl.Mapping.Check(); err != nil {
			t.Errorf("shipped %s: %v", tpl.ID, err)
		}
	}
	tpl, _ := Shipped(TemplateRESTJSON)
	bad := map[string]func(m *Mapping){
		"no number format":        func(m *Mapping) { m.NumberFormats = nil },
		"unknown number format":   func(m *Mapping) { m.NumberFormats = []string{"local"} },
		"method":                  func(m *Mapping) { m.Lookup.Method = "DELETE" },
		"absolute path":           func(m *Mapping) { m.Lookup.Path = "https://elsewhere.example/x" },
		"protocol relative path":  func(m *Mapping) { m.Lookup.Path = "//elsewhere.example/x" },
		"authorization header":    func(m *Mapping) { m.Lookup.Headers = []Header{{Name: "Authorization", Value: "x"}} },
		"header with a line feed": func(m *Mapping) { m.Lookup.Headers = []Header{{Name: "X-A", Value: "a\r\nB: c"}} },
		"unknown placeholder":     func(m *Mapping) { m.Journal.Body = `{"a":"{secret}"}` },
		"body on GET":             func(m *Mapping) { m.Lookup.Body = "x" },
		"answer":                  func(m *Mapping) { m.Lookup.Answer = "yaml" },
		"items path":              func(m *Mapping) { m.Lookup.Items = "a..b" },
		"contact without id":      func(m *Mapping) { m.Contact.ID = "" },
		"field without label":     func(m *Mapping) { m.Contact.Fields = []FieldMap{{Path: "x"}} },
	}
	for name, change := range bad {
		m := tpl.Mapping
		j := *m.Journal
		m.Journal = &j
		m.Lookup.Headers = nil
		change(&m)
		if m.Check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestANewContactIsMadeAtTheProviderAndFoundAfterwards(t *testing.T) {
	f := newFixture(t)
	var mu sync.Mutex
	var made []map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/contacts":
			var b map[string]any
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			made = append(made, b)
			_, _ = io.WriteString(w, `{"id":"c-10","first_name":"Pia","last_name":"Krause","company":"Krause \"Bau\""}`)
		case r.Method == http.MethodGet && r.URL.Path == "/contacts":
			phone, search := r.URL.Query().Get("phone"), r.URL.Query().Get("search")
			if len(made) > 0 && (phone == nobody || search == "krause") {
				_, _ = io.WriteString(w, `{"contacts":[{"id":"c-10","first_name":"Pia","last_name":"Krause"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"contacts":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	p := Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: api.URL, AuthKind: AuthAPIKey, AuthHeader: tpl.AuthHeader,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, CacheSeconds: 300, Mapping: tpl.Mapping, Departments: []int64{}}
	p.SealedSecret, _ = f.s.SealSecret("key", api.URL)
	p = f.save(p)
	ctx := context.Background()

	// Nobody knows the number yet, and the miss is cached.
	if c, _ := f.s.Providers(ctx, []int64{support}, nobody); c != nil {
		t.Fatalf("before: %+v", c)
	}
	c, err := f.s.Create(ctx, p, NewContact{E164: nobody, FirstName: "Pia", LastName: "Krause", Company: `Krause "Bau"`})
	if err != nil || c == nil || c.ID != "c-10" || c.Display() != "Pia Krause" {
		t.Fatalf("made %+v, %v", c, err)
	}
	mu.Lock()
	if len(made) != 1 || made[0]["phone"] != nobody || made[0]["company"] != `Krause "Bau"` || made[0]["first_name"] != "Pia" {
		t.Errorf("sent %v", made)
	}
	mu.Unlock()
	// Making it forgets the cached miss: the next call is named.
	if c, _ := f.s.Providers(ctx, []int64{support}, nobody); c == nil || c.Display() != "Pia Krause" {
		t.Errorf("after: %+v", c)
	}
	found, _, err := f.search("krause")
	if err != nil || len(found) != 1 || found[0].ID != "c-10" {
		t.Errorf("search %+v, %v", found, err)
	}
	nd, _ := Shipped(TemplateNeoDesk)
	q := p
	q.Mapping = nd.Mapping
	q.Mapping.Create = nil
	if _, err := f.s.Create(ctx, q, NewContact{E164: nobody, FirstName: "Pia"}); !errors.Is(err, ErrNoCreate) {
		t.Errorf("without a create request: %v", err)
	}
}

func TestErrorsNeverHoldTheSecret(t *testing.T) {
	f := newFixture(t)
	// Nothing listens there: the request fails with the address in the
	// error, and errors reach the server's log.
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	p := Provider{Name: "Down", Template: tpl.ID, Enabled: true, BaseURL: url, AuthKind: AuthAPIKey, AuthQuery: "apikey",
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, Mapping: tpl.Mapping}
	p.SealedSecret, _ = f.s.SealSecret("k-secret-123", url)
	p = f.save(p)
	c, err := f.s.conn(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.lookup(context.Background(), nil, nora)
	if FailureCode(err) != FailUnreachable {
		t.Fatalf("error %v", err)
	}
	if strings.Contains(err.Error(), "k-secret-123") {
		t.Errorf("the error holds the key: %v", err)
	}
}

func TestARedirectFromHTTPSToHTTPIsRefused(t *testing.T) {
	c := guardedClient(Provider{BaseURL: "https://desk.example", TimeoutMS: 1000})
	first, _ := http.NewRequest(http.MethodGet, "https://desk.example/a", nil)
	plain, _ := http.NewRequest(http.MethodGet, "http://desk.example/b", nil)
	if err := c.CheckRedirect(plain, []*http.Request{first}); FailureCode(err) != FailRedirect {
		t.Errorf("https to http: %v", err)
	}
	same, _ := http.NewRequest(http.MethodGet, "https://desk.example/b", nil)
	if err := c.CheckRedirect(same, []*http.Request{first}); err != nil {
		t.Errorf("https to https: %v", err)
	}
}

// A provider whose journal requests time out, with its retries, holds up
// only its own calls: another provider of the department logs every
// ended call at once (#648).
func TestASlowProviderHoldsUpOnlyItsOwnCallJournal(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	defer close(release)
	provider := func(hang bool) (*httptest.Server, *atomic.Int32) {
		var logged atomic.Int32
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/contacts":
				_, _ = io.WriteString(w, `{"contacts":[{"id":"c-9","first_name":"Nora","last_name":"Vogel"}]}`)
			case r.Method == http.MethodPost && r.URL.Path == "/calls":
				if hang {
					select {
					case <-release:
					case <-r.Context().Done():
					}
					return
				}
				logged.Add(1)
				w.WriteHeader(http.StatusCreated)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(api.Close)
		return api, &logged
	}
	tpl, _ := Shipped(TemplateRESTJSON)
	add := func(name string, api *httptest.Server) {
		p := Provider{Name: name, Template: tpl.ID, Enabled: true, BaseURL: api.URL, AuthKind: AuthAPIKey, AuthHeader: tpl.AuthHeader,
			AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, CacheSeconds: 60, LogCalls: true, Mapping: tpl.Mapping}
		p.SealedSecret, _ = f.s.SealSecret("key", api.URL)
		f.save(p)
	}
	slow, _ := provider(true)
	fast, logged := provider(false)
	add("Slow CRM", slow)
	add("Fast CRM", fast)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.s.Run(ctx)
	j := f.s.Journal(engine.NewMemoryJournal())
	start := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	for i := range 3 {
		_ = j.Save(ctx, engine.CallRecord{ID: fmt.Sprintf("call-%d", i), Direction: engine.DirectionInbound, DepartmentID: "1",
			From: engine.Party{Number: nora}, To: engine.Party{Extension: "201", Name: "Lea Brandt", ExtensionID: "9"},
			StartedAt: start, AnsweredAt: start.Add(5 * time.Second), EndedAt: start.Add(65 * time.Second), Outcome: engine.OutcomeAnswered})
	}
	deadline := time.Now().Add(5 * time.Second)
	for logged.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the fast provider logged %d of 3 calls while the slow one timed out", logged.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// joins is a context that says when somebody begins to wait for its end.
type joins struct {
	context.Context
	once  sync.Once
	waits chan struct{}
}

func (j *joins) Done() <-chan struct{} {
	j.once.Do(func() { close(j.waits) })
	return j.Context.Done()
}

// Two calls from one number share a question. When the first no longer
// needs the answer, the second still gets one.
func TestASharedLookupOutlivesItsFirstCaller(t *testing.T) {
	f := newFixture(t)
	p := f.neoDesk("CRM", "http://127.0.0.1:9", "t")
	first, leave := context.WithCancel(t.Context())
	defer leave()
	asked, gone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(gone)
		_, _ = f.s.askOne(first, p, nil, nora, func(*conn) (*Contact, error) {
			close(asked)
			<-first.Done()
			return nil, classify(first.Err())
		})
	}()
	<-asked
	second := &joins{Context: t.Context(), waits: make(chan struct{})}
	got := make(chan *Contact, 1)
	go func() {
		c, _ := f.s.askOne(second, p, nil, nora, func(*conn) (*Contact, error) { return &Contact{Name: "Nora Vogel"}, nil })
		got <- c
	}()
	<-second.waits
	leave()
	<-gone
	if c := <-got; c == nil || c.Name != "Nora Vogel" {
		t.Errorf("the second caller got %+v", c)
	}
}

// When the time is up, the contact of a provider that answered counts,
// whichever comes before it in the order.
func TestAnAnswerCountsWhenAnEarlierProviderHangs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := first(ctx, []Provider{{ID: 1}, {ID: 2}, {ID: 3}}, func(ctx context.Context, p Provider) (*Contact, error) {
		if p.ID == 2 {
			defer cancel()
			return &Contact{Name: "Nora Vogel"}, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if c == nil || c.Name != "Nora Vogel" {
		t.Errorf("got %+v", c)
	}
}

// A search the person gave up by typing on is no failure of the provider.
func TestASearchGivenUpIsNoFailure(t *testing.T) {
	f := newFixture(t)
	ctx, giveUp := context.WithCancel(t.Context())
	defer giveUp()
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		giveUp()
		<-r.Context().Done()
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	p := f.save(Provider{Name: "CRM", Template: tpl.ID, Enabled: true, BaseURL: api.URL, AuthKind: AuthNone, SearchLimit: DefaultSearchLimit,
		AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 5000, Mapping: tpl.Mapping, Departments: []int64{support}})
	found, err := f.s.SearchScope(ctx, 1, access.Scope{IDs: []int64{support}}, "nor", 5)
	if err != nil || found.Asked != 1 {
		t.Fatalf("%+v, %v", found, err)
	}
	if st := f.s.StatusOf(p.ID); st.LastError != "" {
		t.Errorf("status %+v", st)
	}
}
