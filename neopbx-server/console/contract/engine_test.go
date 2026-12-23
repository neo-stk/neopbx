package contract

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// A small document with the parts the checks act on: a closed object, a
// list page made from Page, a required header, a date-time.
const testSpec = `{
 "openapi": "3.1.0",
 "paths": {
  "/api/things": {
   "get": {"tags": ["things"], "responses": {
    "200": {"content": {"application/json": {"schema": {"type": "object", "required": ["success", "data"], "additionalProperties": false,
      "properties": {"success": {"const": true}, "data": {"$ref": "#/components/schemas/ThingPage"}}}}}},
    "429": {"$ref": "#/components/responses/Limited"}}},
   "post": {"tags": ["things"], "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}},
    "responses": {"201": {"content": {"application/json": {"schema": {"type": "object"}}}}, "204": {"description": "Nothing"}}}
  },
  "/api/things/{id}": {"get": {"tags": ["things"], "responses": {"200": {"content": {"text/plain": {"schema": {"type": "string"}}}}}}},
  "/api/things/current": {"get": {"tags": ["things"], "responses": {"404": {"description": "None"}}}}
 },
 "components": {
  "responses": {"Limited": {"headers": {"Retry-After": {"required": true, "schema": {"type": "integer"}}},
    "content": {"application/json": {"schema": {"type": "object"}}}}},
  "schemas": {
   "Page": {"type": "object", "required": ["items", "total", "limit", "offset"], "properties": {
     "items": {"type": "array"}, "total": {"type": "integer", "minimum": 0}, "limit": {"type": "integer"}, "offset": {"type": "integer"}}},
   "ThingPage": {"allOf": [{"$ref": "#/components/schemas/Page"}], "properties": {"items": {"items": {"$ref": "#/components/schemas/Thing"}}},
     "unevaluatedProperties": false},
   "Thing": {"type": "object", "required": ["id", "name"], "additionalProperties": false, "properties": {
     "id": {"type": "string", "pattern": "^[0-9]+$"}, "name": {"type": "string", "minLength": 1},
     "kind": {"enum": ["desk", "app"]}, "seen_at": {"type": ["string", "null"], "format": "date-time"}}}
  }
 }
}`

func testSpecDoc(t *testing.T) *Spec {
	t.Helper()
	s, err := LoadSpec([]byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func decode(t *testing.T, text string) any {
	t.Helper()
	v, err := decodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func answerProblems(t *testing.T, s *Spec, a AnswerCheck) []string {
	t.Helper()
	if a.HasHeader == nil {
		a.HasHeader = func(string) bool { return false }
	}
	_, problems := s.CheckAnswer(a)
	return problems
}

func TestSchemaCheckTakesAnAnswerThatFollowsItsSchema(t *testing.T) {
	s := testSpecDoc(t)
	body := `{"success": true, "data": {"items": [{"id": "7", "name": "Desk", "kind": "desk", "seen_at": "2026-12-05T14:03:05.123Z"},
		{"id": "8", "name": "App", "seen_at": null}], "total": 2, "limit": 50, "offset": 0}}`
	got := answerProblems(t, s, AnswerCheck{Method: "GET", Path: "/api/things", Status: 200, MediaType: "application/json", Body: decode(t, body), HasBody: true})
	if len(got) != 0 {
		t.Errorf("a good answer: %v", got)
	}
}

func TestSchemaCheckFindsWhatDepartsFromTheSchema(t *testing.T) {
	s := testSpecDoc(t)
	for _, tc := range []struct{ name, body, want string }{
		{"a member the schema lacks", `{"success": true, "data": {"items": [{"id": "7", "name": "Desk", "colour": "red"}], "total": 1, "limit": 1, "offset": 0}}`,
			`data.items[0].colour: the schema has no member "colour"`},
		{"a member next to the page's", `{"success": true, "data": {"items": [], "total": 0, "limit": 1, "offset": 0, "more": true}}`,
			`data.more: the schema has no member "more" (unevaluatedProperties is false)`},
		{"a required member missing", `{"success": true, "data": {"items": [{"id": "7"}], "total": 1, "limit": 1, "offset": 0}}`,
			`data.items[0]: the required member "name" is missing`},
		{"a page without its total", `{"success": true, "data": {"items": [], "limit": 1, "offset": 0}}`,
			`data: the required member "total" is missing`},
		{"an id sent as a number", `{"success": true, "data": {"items": [{"id": 7, "name": "Desk"}], "total": 1, "limit": 1, "offset": 0}}`,
			`data.items[0].id: number 7, the schema says "string"`},
		{"a time in another form", `{"success": true, "data": {"items": [{"id": "7", "name": "Desk", "seen_at": "2026-12-05 14:03:05"}], "total": 1, "limit": 1, "offset": 0}}`,
			`data.items[0].seen_at: "2026-12-05 14:03:05" is not an API time`},
		{"a time without milliseconds", `{"success": true, "data": {"items": [{"id": "7", "name": "Desk", "seen_at": "2026-12-05T14:03:05Z"}], "total": 1, "limit": 1, "offset": 0}}`,
			`is not an API time`},
		{"a value outside the enum", `{"success": true, "data": {"items": [{"id": "7", "name": "Desk", "kind": "fax"}], "total": 1, "limit": 1, "offset": 0}}`,
			`data.items[0].kind: "fax" is not one of ["desk","app"]`},
		{"an id against its pattern", `{"success": true, "data": {"items": [{"id": "x7", "name": "Desk"}], "total": 1, "limit": 1, "offset": 0}}`,
			`does not match the pattern`},
		{"a total below its minimum", `{"success": true, "data": {"items": [], "total": -1, "limit": 1, "offset": 0}}`,
			`data.total: -1 is below the minimum 0`},
		{"an empty name", `{"success": true, "data": {"items": [{"id": "7", "name": ""}], "total": 1, "limit": 1, "offset": 0}}`,
			`at least 1`},
		{"the envelope's const", `{"success": false, "data": {"items": [], "total": 0, "limit": 1, "offset": 0}}`,
			`success: false, the schema says it is true`},
	} {
		got := strings.Join(answerProblems(t, s, AnswerCheck{Method: "GET", Path: "/api/things", Status: 200, MediaType: "application/json", Body: decode(t, tc.body), HasBody: true}), "\n")
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: problems %q, want one with %q", tc.name, got, tc.want)
		}
	}
}

func TestSchemaCheckFindsStatusHeaderAndMediaTypeProblems(t *testing.T) {
	s := testSpecDoc(t)
	for _, tc := range []struct {
		name string
		a    AnswerCheck
		want string
	}{
		{"an unlisted status", AnswerCheck{Method: "GET", Path: "/api/things", Status: 500, MediaType: "application/json"}, "status 500 is not among the responses of GET /api/things (200, 429)"},
		{"no operation", AnswerCheck{Method: "DELETE", Path: "/api/things", Status: 200}, "openapi.json has no operation for DELETE /api/things"},
		{"a required header missing", AnswerCheck{Method: "GET", Path: "/api/things", Status: 429, MediaType: "application/json", Body: map[string]any{}, HasBody: true}, "header Retry-After is missing"},
		{"another media type", AnswerCheck{Method: "GET", Path: "/api/things/7", Status: 200, MediaType: "text/html"}, `media type "text/html" is not among the content types`},
		{"a body where none is described", AnswerCheck{Method: "POST", Path: "/api/things", Status: 204, MediaType: "application/json"}, "but response 204 of POST /api/things has no content"},
		{"no body where a schema is", AnswerCheck{Method: "POST", Path: "/api/things", Status: 201, MediaType: "application/json"}, "no JSON body"},
	} {
		got := strings.Join(answerProblems(t, s, tc.a), "\n")
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: problems %q, want %q", tc.name, got, tc.want)
		}
	}
	ok := AnswerCheck{Method: "GET", Path: "/api/things", Status: 429, MediaType: "application/json", Body: map[string]any{}, HasBody: true,
		HasHeader: func(name string) bool { return name == "Retry-After" }}
	if got := answerProblems(t, s, ok); len(got) != 0 {
		t.Errorf("a 429 with Retry-After: %v", got)
	}
	// HEAD is answered by GET and has no body to check
	if got := answerProblems(t, s, AnswerCheck{Method: http.MethodHead, Path: "/api/things/7", Status: 200}); len(got) != 0 {
		t.Errorf("HEAD: %v", got)
	}
}

func TestSchemaCheckPicksTheMostLiteralPath(t *testing.T) {
	s := testSpecDoc(t)
	if o := s.Find("GET", "/api/things/current"); o == nil || o.Path != "/api/things/current" {
		t.Errorf("/api/things/current goes to %v", o)
	}
	if o := s.Find("GET", "/api/things/7"); o == nil || o.Path != "/api/things/{id}" {
		t.Errorf("/api/things/7 goes to %v", o)
	}
}

func TestSchemaCheckOfRequestBodies(t *testing.T) {
	s := testSpecDoc(t)
	if got := s.CheckRequestBody("POST", "/api/things", decode(t, `{"id": "1", "name": "Desk"}`)); len(got) != 0 {
		t.Errorf("a good body: %v", got)
	}
	got := strings.Join(s.CheckRequestBody("POST", "/api/things", decode(t, `{"id": "1", "nmae": "Desk"}`)), "\n")
	if !strings.Contains(got, `the required member "name" is missing`) || !strings.Contains(got, `no member "nmae"`) {
		t.Errorf("a misspelt member: %q", got)
	}
	if got := s.CheckRequestBody("GET", "/api/things", map[string]any{}); len(got) != 1 || !strings.Contains(got[0], "takes no request body") {
		t.Errorf("a body to a route without one: %v", got)
	}
}

// A golden's placeholders stand for values of the right form, and the
// values at its marks are not checked; a placeholder still has to be a
// string where the schema wants one.
func TestSchemaCheckOfAGolden(t *testing.T) {
	s := testSpecDoc(t)
	check := func(body string, marks ...string) string {
		return strings.Join(answerProblems(t, s, AnswerCheck{Method: "GET", Path: "/api/things", Status: 200, MediaType: "application/json",
			Body: decode(t, body), HasBody: true, Golden: true, Marks: marks}), "\n")
	}
	if got := check(`{"success": true, "data": {"items": [{"id": "<id>", "name": "Desk", "kind": "desk", "seen_at": "<time>"}], "total": 1, "limit": 1, "offset": 0}}`); got != "" {
		t.Errorf("placeholders: %s", got)
	}
	if got := check(`{"success": true, "data": {"items": [{"id": "<id>", "name": "Desk", "seen_at": "<token>"}], "total": 1, "limit": 1, "offset": 0}}`); !strings.Contains(got, "stands where the schema has a date-time") {
		t.Errorf("a token where a time goes: %q", got)
	}
	if got := check(`{"success": true, "data": {}}`, "data"); got != "" {
		t.Errorf("a marked value: %s", got)
	}
	if got := check(`{"success": true, "data": {"items": [{"id": 0, "name": "Desk"}], "total": 1, "limit": 1, "offset": 0}}`); !strings.Contains(got, `number 0, the schema says "string"`) {
		t.Errorf("a number where an id goes: %q", got)
	}
}

func TestPlaceholdersForIDsTimesAndTokens(t *testing.T) {
	a := Answer{Body: Body{Kind: BodyJSON, JSON: json.RawMessage(`{"data": {
		"id": "17", "department_id": "3", "member_ids": ["17", "4"], "count": 5, "number_id": 9,
		"created_at": "2026-12-05T14:03:05.123Z", "said_at": "2026-12-05 14:03",
		"token": "npt_aaaaaaaaaaaaaaaaaaaa", "csrf_token": "0000000000000000", "secret": "AAAAAAAAAAAAAAAAAAAA",
		"otpauth_uri": "otpauth://totp/x?secret=AAAAAAAAAAAAAAAAAAAA&issuer=NeoPBX",
		"url": "http://127.0.0.1:5/set-password#bbbbbbbbbbbbbbbbbbbb", "recovery_codes": ["abcd-efgh-1234", "short"],
		"name": "17", "via_token": "API token", "label": "Your API token"}}`)}}
	got := placeheld(a, variables{"user": "17", "other": json.Number("3")})
	var v map[string]map[string]any
	if err := json.Unmarshal(got.Body.JSON, &v); err != nil {
		t.Fatal(err)
	}
	d := v["data"]
	want := map[string]any{
		"id": "{user}", "department_id": "<id>", "member_ids": []any{"{user}", "<id>"}, "count": float64(5), "number_id": float64(9),
		"created_at": "<time>", "said_at": "2026-12-05 14:03",
		"token": "npt_<token>", "csrf_token": "<token>", "secret": "<token>",
		"otpauth_uri": "otpauth://totp/x?secret=<token>&issuer=NeoPBX",
		"url":         "http://127.0.0.1:5/set-password#<token>", "recovery_codes": []any{"<token>", "<token>"},
		"name": "17", "via_token": "API token", "label": "Your API token",
	}
	for key, w := range want {
		if g, _ := json.Marshal(d[key]); string(g) != string(mustJSON(t, w)) {
			t.Errorf("%s: %s, want %s", key, g, mustJSON(t, w))
		}
	}
}

func TestOnlyTheLocalUpdateSourcePortVaries(t *testing.T) {
	for _, check := range []struct{ name, address, want string }{
		{"NEOPBX_UPDATE_SOURCE", "http://<client-ip>:23456", "http://<client-ip>:<port>"},
		{"NEOPBX_UPDATE_SOURCE", "http://<client-ip>:31234", "http://<client-ip>:<port>"},
		{"NEOPBX_UPDATE_SOURCE", "http://<client-ip>:9", "http://<client-ip>:9"},
		{"NEOPBX_UPDATE_SOURCE", "https://<client-ip>:23456", "https://<client-ip>:23456"},
		{"NEOPBX_UPDATE_SOURCE", "http://example.org:23456", "http://example.org:23456"},
		{"NEOPBX_UPDATE_SOURCE", "http://<client-ip>:23456/other", "http://<client-ip>:23456/other"},
		{"NEOPBX_PUBLIC_URL", "http://<client-ip>:23456", "http://<client-ip>:23456"},
	} {
		item := map[string]any{"name": check.name, "value": check.address}
		withPlaceholders(item, nil)
		if item["value"] != check.want {
			t.Errorf("%s %s: got %v, want %s", check.name, check.address, item["value"], check.want)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCompareSeesEveryKindOfDifference(t *testing.T) {
	want := GoldenAnswer{Status: 200, Headers: map[string][]string{"content-type": {"application/json"}}, Body: Body{Kind: BodyJSON,
		JSON: json.RawMessage(`{"a": 1, "b": "x", "list": [1, 2], "free": "v", "sample": [{"n": "<id>"}], "set": ["p", "q"]}`)},
		Volatile: []string{"free", "sample[#]", AnyOrder + "set"}}
	same := Answer{Status: 200, Headers: map[string][]string{"content-type": {"application/json"}}, Body: Body{Kind: BodyJSON,
		JSON: json.RawMessage(`{"a": 1.0, "b": "x", "list": [1, 2], "free": "other", "sample": [{"n": "<id>"}, {"n": "<id>"}], "set": ["q", "p"]}`)}}
	if d := CompareAnswers(want, same); len(d) != 0 {
		t.Errorf("the same answer: %v", d)
	}
	differ := Answer{Status: 201, Headers: map[string][]string{"content-type": {"text/plain"}}, Body: Body{Kind: BodyJSON,
		JSON: json.RawMessage(`{"a": "1", "list": [1], "free": 5, "sample": [{"n": "<id>", "m": 1}], "set": ["p", "r"], "new": true}`)}}
	text := ""
	for _, d := range CompareAnswers(want, differ) {
		text += d.String() + "\n"
	}
	for _, w := range []string{"status: expected 200, got 201", "header content-type", `body a: type`, `missing key "b"`, "body list: array length",
		"body free: type", `unexpected key "m"`, "missing element (in any order)", `unexpected key "new"`} {
		if !strings.Contains(text, w) {
			t.Errorf("differences %q lack %q", text, w)
		}
	}
}

func TestRecordingMasksMarksAndGroupsRoles(t *testing.T) {
	rec := recording{ID: "x", Answers: map[Role]Answer{
		"owner":   {Status: 200, Body: Body{Kind: BodyJSON, JSON: json.RawMessage(`{"n": 3, "items": [1, 2, 3]}`)}},
		"manager": {Status: 200, Body: Body{Kind: BodyJSON, JSON: json.RawMessage(`{"n": 4, "items": [1]}`)}},
		SignedOut: {Status: 401, Body: Body{Kind: BodyEmpty}},
	}, Volatile: []string{"n", "items[#]"}}
	g, err := rec.build()
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Answers) != 2 || len(g.Answers[0].Roles) != 1 || g.Answers[0].Roles[0] != SignedOut ||
		len(g.Answers[1].Roles) != 2 || g.Answers[1].Roles[0] != "manager" {
		t.Fatalf("answers %+v", g.Answers)
	}
	if string(g.Answers[1].Body.JSON) != `{"items":[1],"n":0}` {
		t.Errorf("masked body %s", g.Answers[1].Body.JSON)
	}
}

func TestCoverageNeedsACaseOrAReason(t *testing.T) {
	routes := []Route{{ID: "GET /api/a", Method: "GET", Path: "/api/a"}, {ID: "GET /api/a/{id}", Method: "GET", Path: "/api/a/{id}"},
		{ID: "GET /api/a/current", Method: "GET", Path: "/api/a/current"}, {ID: "POST /api/b", Method: "POST", Path: "/api/b"}}
	saved, savedSkips := caseExclusions, matrixSkips
	defer func() { caseExclusions, matrixSkips = saved, savedSkips }()
	caseExclusions, matrixSkips = []Exclusion{{"POST /api/b", "it sends mail"}}, nil
	groups := []*CaseGroup{{Name: "a", Cases: []Case{{Method: "GET", Path: "/api/a/{thing}"}, {Method: "GET", Path: "/api/a"}}}}
	cov := CoverageOf(routes, groups)
	if len(cov.NoCase) != 1 || cov.NoCase[0] != "GET /api/a/current" || len(cov.Problems) != 0 {
		t.Errorf("coverage %+v", cov)
	}
	groups[0].Cases = append(groups[0].Cases, Case{Method: "GET", Path: "/api/a/current"}, Case{Method: "POST", Path: "/api/b"})
	caseExclusions = append(caseExclusions, Exclusion{"GET /api/gone", "old"}, Exclusion{"GET /api/a", ""})
	cov = CoverageOf(routes, groups)
	got := strings.Join(cov.Problems, "\n")
	for _, w := range []string{`leaves out "POST /api/b", but a case covers it`, `names "GET /api/gone", which openapi.json does not have`, `leaves out "GET /api/a" without a reason`} {
		if !strings.Contains(got, w) {
			t.Errorf("problems %q lack %q", got, w)
		}
	}
}

func TestRoutesComeFromTheOpenAPIFile(t *testing.T) {
	routes, err := LoadRoutes(nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, r := range routes {
		found[r.ID] = r.Group
	}
	if found["GET /api/users/{id}"] != "users" || found["POST /api/auth/login"] != "auth" {
		t.Errorf("routes %v", found)
	}
	if s := routeSlug("GET", "/api/users/{id}/sessions/{session_id}"); s != "GET_api_users__id_sessions__session_id" {
		t.Errorf("slug %q", s)
	}
	if got := FillPath("/api/users/{id}/x", func(string) string { return "a b" }); got != "/api/users/a%20b/x" {
		t.Errorf("FillPath %q", got)
	}
	if plan := PlanMatrix(routes); len(planProblems(routes, plan)) != 0 {
		t.Errorf("plan problems %v", planProblems(routes, plan))
	}
}

func TestSettingsReadTheEnvironment(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, err := LoadSettings(env(nil)); err == nil || !strings.Contains(err.Error(), "CONTRACT_URL") {
		t.Errorf("no address: %v", err)
	}
	if _, err := LoadSettings(env(map[string]string{"CONTRACT_URL": "http://h:1", "CONTRACT_SECRETS_DIR": "/s", "CONTRACT_REWRITE": "x"})); err == nil {
		t.Error("CONTRACT_REWRITE without CONTRACT_RECORD")
	}
	for _, part := range []string{"0/4", "5/4", "x"} {
		if _, err := LoadSettings(env(map[string]string{"CONTRACT_URL": "http://h:1", "CONTRACT_SECRETS_DIR": "/s", "CONTRACT_RESET": "x", "CONTRACT_PART": part})); err == nil {
			t.Errorf("CONTRACT_PART %s", part)
		}
	}
	s, err := LoadSettings(env(map[string]string{"CONTRACT_URL": "http://h:1/", "CONTRACT_SECRETS_DIR": "/s", "CONTRACT_RECORD": "1", "CONTRACT_REWRITE": "cases/users/.*"}))
	if err != nil {
		t.Fatal(err)
	}
	if !s.writes("cases/users/list") || s.writes("cases/users") || s.writes("matrix/users/GET_api_users") || s.BaseURL.String() != "http://h:1" {
		t.Errorf("settings %+v", s)
	}
}

// A route that comes or goes changes no other route's HEAD request (#830):
// the pick is by route, not by position.
func TestTheHeadSampleDoesNotMoveWhenARouteIsAdded(t *testing.T) {
	routes, err := LoadRoutes(nil)
	if err != nil {
		t.Fatal(err)
	}
	heads := func(plan MatrixPlan) map[string]bool {
		ids := map[string]bool{}
		for _, e := range plan.Reads {
			if e.Method == http.MethodHead {
				ids[e.ID] = true
			}
		}
		return ids
	}
	before := heads(PlanMatrix(routes))
	if n := len(before); n < 10 {
		t.Fatalf("only %d HEAD requests in the matrix", n)
	}
	for i := 0; i < 40; i++ {
		added := Route{ID: "GET /api/zz-added-" + strconv.Itoa(i), Method: http.MethodGet, Path: "/api/zz-added-" + strconv.Itoa(i), Group: "users"}
		withNew := append([]Route{added}, routes...)
		after := heads(PlanMatrix(withNew))
		delete(after, "HEAD /api/zz-added-"+strconv.Itoa(i))
		if len(after) != len(before) {
			t.Fatalf("adding %s changed the HEAD sample from %d to %d requests", added.ID, len(before), len(after))
		}
		for id := range before {
			if !after[id] {
				t.Fatalf("adding %s dropped %s from the HEAD sample", added.ID, id)
			}
		}
	}
}
