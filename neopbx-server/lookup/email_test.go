package lookup

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A contact is found by e-mail address (#2842): only providers whose mapping
// looks addresses up are asked, only those of the department, with the
// address encoded, and once while the answer is cached.
func TestAContactIsFoundByEmailAddress(t *testing.T) {
	f := newFixture(t)
	at := store.TimeValue(f.now)
	sales, err := f.db.Insert(t.Context(), `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, at, at)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := map[string][]string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path] = append(asked[r.URL.Path], r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("email") == "Pia+1&x=2@crm.example" {
			_, _ = w.Write([]byte(`{"contacts":[{"id":"7","first_name":"Pia","last_name":"Winter","email":"pia@crm.example"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"contacts":[]}`))
	}))
	defer api.Close()
	tpl, _ := Shipped(TemplateRESTJSON)
	add := func(name string, m Mapping, departments ...int64) Provider {
		return f.save(Provider{Name: name, Template: tpl.ID, Enabled: true, BaseURL: api.URL + "/" + name, AuthKind: AuthNone, SearchLimit: DefaultSearchLimit,
			AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 1000, CacheSeconds: 60, Mapping: m, Departments: departments})
	}
	numbersOnly := tpl.Mapping
	numbersOnly.LookupEmail = nil
	plain := add("numbers", numbersOnly)
	add("sales", tpl.Mapping, sales)
	crm := add("crm", tpl.Mapping, support)
	for _, address := range []string{"Pia+1&x=2@crm.example", " pia+1&X=2@crm.example "} {
		c, err := f.s.ByEmail(t.Context(), []int64{support}, address)
		if err != nil || c == nil || c.Name != "Pia Winter" || c.ProviderID != crm.ID {
			t.Fatalf("%q: %+v, %v", address, c, err)
		}
	}
	for _, address := range []string{"", "pia", "a@x.example, b@x.example", "Pia <pia@crm.example>", "pia@crm.example\r\nX: 1"} {
		if c, err := f.s.ByEmail(t.Context(), []int64{support}, address); c != nil || err != nil {
			t.Errorf("%q: %+v, %v", address, c, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || len(asked["/crm/contacts"]) != 1 || asked["/crm/contacts"][0] != "email=Pia%2B1%26x%3D2%40crm.example" {
		t.Errorf("asked %v", asked)
	}
	if _, err := f.s.TestEmail(t.Context(), plain, "pia@crm.example"); !errors.Is(err, ErrNoEmailLookup) {
		t.Errorf("a test at a provider without the lookup: %v", err)
	}
	m := tpl.Mapping
	m.Contact.Email = ""
	if err := m.Check(); !errors.Is(err, ErrEmailUnmapped) {
		t.Errorf("a mapping without the path of the address: %v", err)
	}
	m = tpl.Mapping
	m.LookupEmail = &Request{Method: http.MethodGet, Path: "/contacts?email={number}", Answer: FormatJSON}
	if err := m.Check(); !errors.Is(err, ErrPlaceholder) {
		t.Errorf("a mapping with another value: %v", err)
	}
}
