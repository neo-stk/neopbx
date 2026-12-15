package callflows

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestHostsAreReadTheSameWay(t *testing.T) {
	for in, want := range map[string]string{
		"API.Example.com":      "api.example.com",
		"api.example.com:443":  "api.example.com",
		"api.example.com:8443": "api.example.com:8443",
		"[2001:db8::1]:443":    "[2001:db8::1]",
		"192.0.2.7":            "192.0.2.7",
	} {
		if got, ok := NormalizeHost(in); !ok || got != want {
			t.Errorf("NormalizeHost(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "https://api.example.com", "api.example.com/x", "user@api.example.com", "a b", "-x.example"} {
		if got, ok := NormalizeHost(bad); ok {
			t.Errorf("NormalizeHost(%q) = %q, want a refusal", bad, got)
		}
	}
	for tpl, want := range map[string]string{
		"https://shop.example/api/orders/{{order}}": "shop.example",
		"https://shop.example:443/x":                "shop.example",
		"https://{{host}}/x":                        "",
		"https://shop.example{{path}}":              "",
		"https://shop.example.{{tld}}/x":            "",
		"{{url}}":                                   "",
	} {
		if got := StaticHost(tpl); got != want {
			t.Errorf("StaticHost(%q) = %q, want %q", tpl, got, want)
		}
	}
}

// httpDoc is a flow with one request that names the secret api_key.
func httpDoc(url string) Document {
	d := NewDocument()
	cfg, _ := json.Marshal(HTTPConfig{Method: "GET", URL: url, Headers: []Header{{Name: "X-Key", Value: "{{secret.api_key}}"}},
		TimeoutMS: 1000, MaxBytes: 1000})
	d.Nodes = append(d.Nodes, Node{ID: "ask", Type: TypeHTTP, Config: cfg})
	return d
}

// A secret is bound to the host the draft's request goes to, or to the
// one given; changing the request's host clears it (#587).
func TestASecretIsBoundToTheHostOfItsRequest(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		var id int64
		if err := in(func(tx *store.Tx) error {
			id, err = s.Create(ctx, tx, Flow{Number: "710", DepartmentID: dept, Name: "Shop"}, httpDoc("https://shop.example/orders/{{caller.number}}"), "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		set := func(name, host string) (Secret, error) {
			var x Secret
			err := in(func(tx *store.Tx) error {
				var err error
				x, _, err = s.SetSecret(ctx, tx, id, name, "s3cret", host)
				return err
			})
			return x, err
		}
		save := func(d Document) []string {
			t.Helper()
			var cleared []string
			if err := in(func(tx *store.Tx) error {
				var err error
				cleared, err = s.SaveDraft(ctx, tx, id, d, "manager")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return cleared
		}
		names := func() string {
			list, err := Secrets(ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, x := range list {
				out = append(out, x.Name+"@"+x.Host)
			}
			return strings.Join(out, " ")
		}

		// Without a host: the draft's request names it.
		if x, err := set("api_key", ""); err != nil || x.Host != "shop.example" {
			t.Fatalf("the draft's host: %+v %v", x, err)
		}
		// No request names it, or the host is not fixed: a host is needed.
		_, err = set("other", "")
		want(t, err, ErrSecretHost)
		_, err = set("other", "not a host")
		want(t, err, ErrSecretHost)
		if x, err := set("other", "CRM.example:443"); err != nil || x.Host != "crm.example" {
			t.Fatalf("a given host: %+v %v", x, err)
		}

		// Another path on the same host keeps the secret.
		if cleared := save(httpDoc("https://shop.example/v2/orders/{{caller.number}}")); len(cleared) != 0 {
			t.Fatalf("a new path cleared %v", cleared)
		}
		// Another host clears it, and only it.
		if cleared := save(httpDoc("https://collector.example/{{caller.number}}")); strings.Join(cleared, ",") != "api_key" {
			t.Fatalf("a new host cleared %v", cleared)
		}
		if got := names(); got != "other@crm.example" {
			t.Fatalf("secrets after the new host: %s", got)
		}
		// A host an expression decides clears a secret saved again for
		// the fixed one.
		if _, err := set("api_key", "collector.example"); err != nil {
			t.Fatal(err)
		}
		if cleared := save(httpDoc("https://{{host}}/x")); strings.Join(cleared, ",") != "api_key" {
			t.Fatalf("an expression for the host cleared %v", cleared)
		}
		// A secret already bound to the request's new host stays.
		if _, err := set("api_key", "crm.example"); err != nil {
			t.Fatal(err)
		}
		save(httpDoc("https://shop.example/x"))
		if _, err := set("api_key", "crm.example"); err != nil {
			t.Fatal(err)
		}
		if cleared := save(httpDoc("https://crm.example/x")); len(cleared) != 0 {
			t.Fatalf("moving to the secret's own host cleared %v", cleared)
		}
	})
}

// A request goes out with a secret only to that secret's host: not to
// another one, and not through a redirect (#587).
func TestASecretNeverLeavesForAnotherHost(t *testing.T) {
	var hits []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "other "+r.Header.Get("X-Key"))
	}))
	defer other.Close()
	bound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, "bound "+r.Header.Get("X-Key"))
		if r.URL.Path == "/away" {
			// 127.0.0.1 and localhost are two hosts
			http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1)+"/x", http.StatusTemporaryRedirect)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer bound.Close()
	h := HTTPRequester{Settings: func(context.Context) (Settings, error) {
		return Settings{AllowHTTP: true, AllowedNetworks: []string{"127.0.0.1", "::1"}}, nil
	}}
	host := HostOf(bound.URL)
	req := Request{Method: "GET", URL: bound.URL + "/x", Header: http.Header{"X-Key": {"k"}}, Timeout: 2 * time.Second, MaxBytes: 100, Host: host}
	ctx := context.Background()
	if res := h.Do(ctx, req); res.Err != nil || res.Status != 200 {
		t.Fatalf("to its host: %+v", res)
	}
	req.URL = bound.URL + "/away"
	if res := h.Do(ctx, req); !errors.Is(res.Err, ErrSecretHostRefused) {
		t.Fatalf("a redirect to another host: %+v", res)
	}
	req.URL = other.URL + "/x"
	req.Host = "shop.example"
	if res := h.Do(ctx, req); !errors.Is(res.Err, ErrSecretHostRefused) {
		t.Fatalf("another host: %+v", res)
	}
	if strings.Join(hits, ",") != "bound k,bound k" {
		t.Fatalf("the servers saw %v", hits)
	}
}

// A test run with live requests sends a secret only to its host; a
// request that would carry it elsewhere leaves by its error port without
// being sent (#587).
func TestATestRunSendsASecretOnlyToItsHost(t *testing.T) {
	d := orderFlow()
	for i, n := range d.Nodes {
		if n.ID == "ask" {
			cfg, _ := json.Marshal(HTTPConfig{Method: "GET", URL: "https://collector.example/{{pin}}", Status: "status",
				Headers: []Header{{Name: "X-Key", Value: "{{secret.api_key}}"}}, TimeoutMS: 1000, MaxBytes: 1000})
			d.Nodes[i].Config = cfg
		}
	}
	sent := 0
	prog, fs := Check(d, Env{Secrets: []string{"api_key"}, Providers: []string{"phonebook"}})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	dbg := &Debugger{Requests: requesterFunc(func(context.Context, Request) Response { sent++; return Response{Status: 200} })}
	run, err := dbg.Test(context.Background(), Flow{ID: 4, Number: "704", DepartmentID: 1}, prog,
		SecretSet{Values: map[string]string{"api_key": "k"}, Hosts: map[string]string{"api_key": "crm.example"}},
		Script{CallerNumber: "+493023125017", Inputs: []string{"2", "4711#"}, LiveRequests: true})
	if err != nil {
		t.Fatal(err)
	}
	if sent != 0 {
		t.Fatalf("%d requests went out", sent)
	}
	refused := false
	for _, ev := range run.Events {
		if ev.Event == "request" && strings.Contains(ev.Detail, "refused") && strings.Contains(ev.Detail, "crm.example") {
			refused = true
		}
	}
	if !refused || !strings.Contains(strings.Join(run.Path, " "), "ask bye") {
		t.Fatalf("path %v, events %+v", run.Path, run.Events)
	}
}

type requesterFunc func(context.Context, Request) Response

func (f requesterFunc) Do(ctx context.Context, r Request) Response { return f(ctx, r) }
