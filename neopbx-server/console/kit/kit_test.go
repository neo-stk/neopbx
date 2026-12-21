package kit

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
)

func serve(rt *Router, method, target string, prepare func(r *http.Request) *http.Request) *httptest.ResponseRecorder {
	r := Begin(httptest.NewRequest(method, target, nil), httpx.TrustProxy{}, nil)
	if prepare != nil {
		r = prepare(r)
	}
	rec := httptest.NewRecorder()
	if !rt.Serve(rec, r) {
		rec.Code = 0
	}
	return rec
}

func envelope(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func TestRouterMatchesServeMuxPatterns(t *testing.T) {
	rt := NewRouter()
	rt.Get("/api/extensions/{id}", func(w http.ResponseWriter, r *http.Request) { OK(w, r, r.PathValue("id")) })
	rt.Get("/api/extensions/new", func(w http.ResponseWriter, r *http.Request) { OK(w, r, "new") })
	rt.Delete("/api/extensions/{id}", func(w http.ResponseWriter, r *http.Request) { OK(w, r, "deleted") })

	if got := envelope(t, serve(rt, "GET", "/api/extensions/101", nil))["data"]; got != "101" {
		t.Errorf("{id}: %v", got)
	}
	if got := envelope(t, serve(rt, "GET", "/api/extensions/new", nil))["data"]; got != "new" {
		t.Errorf("the more specific pattern lost: %v", got)
	}
	if rec := serve(rt, "HEAD", "/api/extensions/101", nil); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", rec.Code, rec.Body)
	}
	rec := serve(rt, "PUT", "/api/extensions/101", nil)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "DELETE, GET, HEAD" || envelope(t, rec)["code"] != "method_not_allowed" {
		t.Errorf("PUT: %d Allow %q %s", rec.Code, rec.Header().Get("Allow"), rec.Body)
	}
	// The answer names the method and the ones the address takes (#159)
	if got := envelope(t, rec)["error"]; got != "This address does not take PUT. It takes DELETE, GET, HEAD." {
		t.Errorf("405 text: %v", got)
	}
	// DELETE takes /api/extensions/new through {id}, so Allow names it
	rec = serve(rt, "PUT", "/api/extensions/new", nil)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "DELETE, GET, HEAD" {
		t.Errorf("PUT on the more specific path: %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	if rec := serve(rt, "GET", "/api/Extensions/101", nil); rec.Code != 0 {
		t.Errorf("letter case matched: %d", rec.Code)
	}
	if rec := serve(rt, "GET", "/api/nothing", nil); rec.Code != 0 {
		t.Errorf("an unknown path was answered: %d", rec.Code)
	}
}

// Patterns that only overlap across methods are fine: ServeMux takes
// them, and so does the table.
func TestPatternsThatOverlapAcrossMethods(t *testing.T) {
	rt := NewRouter()
	rt.Get("/api/a/{x}", func(w http.ResponseWriter, r *http.Request) { OK(w, r, "get") })
	rt.Post("/api/{y}/b", func(w http.ResponseWriter, r *http.Request) { OK(w, r, "post") })
	if got := envelope(t, serve(rt, "POST", "/api/a/b", nil))["data"]; got != "post" {
		t.Errorf("POST: %v", got)
	}
	if rec := serve(rt, "PUT", "/api/a/b", nil); rec.Header().Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("PUT: %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestRoutesAndFindKnowTheGuards(t *testing.T) {
	d := &Deps{}
	rt := NewRouter()
	h := func(w http.ResponseWriter, r *http.Request) {}
	rt.Post("/api/b", h, d.RequirePermission("b.edit"))
	rt.Get("/api/a", h, d.RequireAuth)
	routes := rt.Routes()
	if len(routes) != 2 || routes[0].Path != "/api/a" || routes[1].Permissions[0] != "b.edit" {
		t.Errorf("routes %+v", routes)
	}
	route, ok := rt.Find(httptest.NewRequest("POST", "/api/b", nil))
	if !ok || route.Method != "POST" || route.Path != "/api/b" {
		t.Errorf("Find: %+v %v", route, ok)
	}
	if _, ok := rt.Find(httptest.NewRequest("GET", "/api/b", nil)); ok {
		t.Error("Find took another method")
	}
}

func TestHandleRefusesOtherMethods(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("OPTIONS was taken as a route method")
		}
	}()
	NewRouter().Handle("OPTIONS", "/api/x", http.NotFoundHandler())
}

func TestGuards(t *testing.T) {
	var lookupErr error
	d := &Deps{Permitted: func(r *http.Request, p string) (bool, error) {
		return Who(r).Role == "admin" && p == "metrics.view", lookupErr
	}}
	rt := NewRouter()
	rt.Get("/api/me", func(w http.ResponseWriter, r *http.Request) { OK(w, r, Who(r).Username) }, d.RequireAuth)
	rt.Get("/api/metrics", func(w http.ResponseWriter, r *http.Request) { OK(w, r, nil) }, d.RequirePermission("metrics.view"))
	as := func(id *Identity) func(r *http.Request) *http.Request {
		return func(r *http.Request) *http.Request { SetIdentity(r, id); return r }
	}
	if rec := serve(rt, "GET", "/api/me", nil); rec.Code != 401 || envelope(t, rec)["code"] != "session_required" {
		t.Errorf("signed out: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, "GET", "/api/me", as(&Identity{Username: "ada"})); rec.Code != 200 || envelope(t, rec)["data"] != "ada" {
		t.Errorf("signed in: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, "GET", "/api/metrics", nil); rec.Code != 401 {
		t.Errorf("permission signed out: %d", rec.Code)
	}
	rec := serve(rt, "GET", "/api/metrics", as(&Identity{Role: "user"}))
	if rec.Code != 403 || envelope(t, rec)["code"] != "permission_denied" || !strings.Contains(rec.Body.String(), "metrics.view") {
		t.Errorf("without the permission: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, "GET", "/api/metrics", as(&Identity{Role: "admin"})); rec.Code != 200 {
		t.Errorf("with the permission: %d", rec.Code)
	}
	lookupErr = errors.New("store down")
	if rec := serve(rt, "GET", "/api/metrics", as(&Identity{Role: "admin"})); rec.Code != 503 {
		t.Errorf("failed lookup: %d", rec.Code)
	}
	// Without a permission service every permission guard refuses
	none := &Deps{}
	rt2 := NewRouter()
	rt2.Get("/api/x", func(w http.ResponseWriter, r *http.Request) { OK(w, r, nil) }, none.RequirePermission("x.view"))
	if rec := serve(rt2, "GET", "/api/x", as(&Identity{Role: "owner"})); rec.Code != 403 {
		t.Errorf("no permission service: %d", rec.Code)
	}
}

func TestAnswers(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/x", nil)
	for _, c := range []struct {
		write  func(w http.ResponseWriter)
		status int
		body   string
	}{
		{func(w http.ResponseWriter) { OK(w, r, nil) }, 200, `{"success":true}`},
		{func(w http.ResponseWriter) { OK(w, r, map[string]int{"n": 1}) }, 200, `{"success":true,"data":{"n":1}}`},
		{func(w http.ResponseWriter) { Created(w, r, 7) }, 201, `{"success":true,"data":7}`},
		{func(w http.ResponseWriter) { Fail(w, r, 400, "No.") }, 400, `{"success":false,"error":"No."}`},
		{func(w http.ResponseWriter) { FailCode(w, r, 409, "Taken.", "taken") }, 409, `{"success":false,"error":"Taken.","code":"taken"}`},
	} {
		rec := httptest.NewRecorder()
		c.write(rec)
		if rec.Code != c.status || rec.Body.String() != c.body {
			t.Errorf("%d %s, want %d %s", rec.Code, rec.Body, c.status, c.body)
		}
	}
}

func TestTUsesTheRequestLanguageWithFallbacks(t *testing.T) {
	b := i18n.New(fstest.MapFS{
		"en.json": {Data: []byte(`{"a":{"hello":"Hello, {name}","only_en":"English"},"n#one":"{count} call","n":"{count} calls"}`)},
		"de.json": {Data: []byte(`{"a":{"hello":"Hallo, {name}"},"n#one":"{count} Anruf","n":"{count} Anrufe"}`)},
	})
	if err := b.Load(); err != nil {
		t.Fatal(err)
	}
	r := Begin(httptest.NewRequest("GET", "/", nil), httpx.TrustProxy{}, b)
	SetLanguage(r, "de")
	if got := T(r, "a.hello", Vars{"name": "Ada"}); got != "Hallo, Ada" {
		t.Errorf("de: %q", got)
	}
	if got := T(r, "a.only_en", nil); got != "English" {
		t.Errorf("fallback: %q", got)
	}
	if got := T(r, "a.missing", nil); got != "a.missing" {
		t.Errorf("missing: %q", got)
	}
	if got := TN(r, "n", 1, nil); got != "1 Anruf" {
		t.Errorf("TN: %q", got)
	}
	if got := text(r, "a.missing", "Built in."); got != "Built in." {
		t.Errorf("text: %q", got)
	}
}

func TestBindAnswers400(t *testing.T) {
	h := middleware.Bodies(1024)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name string `json:"name"`
		}
		if !Bind(w, r, &in) {
			return
		}
		OK(w, r, in.Name)
	}))
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/x", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := post(`{"name":"x"}`); rec.Code != 200 {
		t.Errorf("good: %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"other":1}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"invalid_body"`) {
		t.Errorf("unknown field: %d %s", rec.Code, rec.Body)
	}
}

func TestPageParams(t *testing.T) {
	for _, c := range []struct {
		query         string
		limit, offset int
		ok            bool
	}{
		{"", 50, 0, true},
		{"?limit=10&offset=20", 10, 20, true},
		{"?limit=0", 0, 0, false},
		{"?limit=501", 0, 0, false},
		{"?offset=-1", 0, 0, false},
		{"?limit=x", 0, 0, false},
	} {
		rec := httptest.NewRecorder()
		limit, offset, ok := PageParams(rec, httptest.NewRequest("GET", "/api/x"+c.query, nil), 50, 500)
		if limit != c.limit || offset != c.offset || ok != c.ok {
			t.Errorf("%s: %d %d %v", c.query, limit, offset, ok)
		}
		if !ok && (rec.Code != 400 || !strings.Contains(rec.Body.String(), "invalid_page")) {
			t.Errorf("%s: %d %s", c.query, rec.Code, rec.Body)
		}
	}
	page, _ := json.Marshal(Page[string]{Items: []string{"a"}, Total: 3, Limit: 1, Offset: 0})
	if string(page) != `{"items":["a"],"total":3,"limit":1,"offset":0}` {
		t.Errorf("Page JSON %s", page)
	}
	empty, _ := json.Marshal(Page[string]{Limit: 50})
	if string(empty) != `{"items":[],"total":0,"limit":50,"offset":0}` {
		t.Errorf("empty Page JSON %s, want items []", empty)
	}
	rec := httptest.NewRecorder()
	OK(rec, httptest.NewRequest("GET", "/api/x", nil), Page[int]{Limit: 50})
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("empty Page answer %s, want items []", rec.Body)
	}
}

func TestBeginDropsAForwardedHostNoProxySent(t *testing.T) {
	r := httptest.NewRequest("GET", "http://pbx.example.com/", nil)
	r.Header.Set("X-Forwarded-Host", "evil.example.com")
	r = Begin(r, httpx.TrustProxy{}, nil)
	if Host(r) != "pbx.example.com" || r.Header.Get("X-Forwarded-Host") != "" {
		t.Errorf("host %q", Host(r))
	}
}
