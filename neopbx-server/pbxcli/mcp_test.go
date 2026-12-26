package pbxcli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/clientaddr"
)

// A tool's request comes from the same client as the request that carries it.
func TestAToolCallKeepsTheClientsAddress(t *testing.T) {
	outer := httptest.NewRequest("POST", "/api/mcp", nil)
	outer.RemoteAddr = "10.0.0.1:4711"
	outer.Header.Add("X-Forwarded-For", "198.51.100.9")
	outer.Header.Add("X-Forwarded-For", "192.0.2.70")
	got := ""
	rt := &inProcess{outer: outer, server: func() http.Handler {
		return http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = clientaddr.Rightmost(r.RemoteAddr, clientaddr.Forwarded(r.Header), func(_ string, hop int) bool { return hop == 0 })
		})
	}}
	if _, err := rt.RoundTrip(httptest.NewRequest("GET", "http://neopbx.local/api/health", nil)); err != nil || got != "192.0.2.70" {
		t.Errorf("the tool call came from %q, %v", got, err)
	}
}

// mcpSession runs `neopbx mcp` on the test table with the messages given
// and returns the answers by id.
func mcpSession(t *testing.T, env map[string]string, flags []string, messages ...string) (map[string]map[string]any, string) {
	t.Helper()
	return mcpSessionOn(t, testTable(t), env, flags, messages...)
}

func mcpSessionOn(t *testing.T, tab *Table, env map[string]string, flags []string, messages ...string) (map[string]map[string]any, string) {
	t.Helper()
	in := strings.Join(messages, "\n") + "\n"
	code, out, stderr := cliRun{table: tab, env: env, stdin: in}.run(t, append([]string{"mcp"}, flags...)...)
	if code != 0 {
		t.Fatalf("mcp: %d %s", code, stderr)
	}
	answers := map[string]map[string]any{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var a map[string]any
		if err := json.Unmarshal(sc.Bytes(), &a); err != nil {
			t.Fatalf("not JSON on stdout: %q", sc.Text())
		}
		if a["jsonrpc"] != "2.0" {
			t.Errorf("no jsonrpc 2.0: %s", sc.Text())
		}
		answers[fmt.Sprint(a["id"])] = a
	}
	return answers, out
}

// modernMetaJSON is the _meta every modern request carries; asks adds the
// elicitation capability.
func modernMetaJSON(asks bool) string {
	caps := `{}`
	if asks {
		caps = `{"elicitation":{}}`
	}
	return `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":` + caps + `}`
}

// modern is a request of the modern era with params (a JSON object's
// members, without braces).
func modern(id int, method, params string, asks bool) string {
	if params != "" {
		params += ","
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{%s%s}}`, id, method, params, modernMetaJSON(asks))
}

func modernCall(id int, tool, args string, asks bool) string {
	return modern(id, "tools/call", fmt.Sprintf(`"name":%q,"arguments":%s`, tool, args), asks)
}

func legacyCall(id int, tool string, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, tool, args)
}

const legacyInit = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
const legacyInitAsking = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"elicitation":{}},"clientInfo":{"name":"test","version":"1"}}}`

func tools(a map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	result, _ := a["result"].(map[string]any)
	list, _ := result["tools"].([]any)
	for _, item := range list {
		tool, _ := item.(map[string]any)
		out[tool["name"].(string)] = tool
	}
	return out
}

func result(a map[string]any) map[string]any {
	r, _ := a["result"].(map[string]any)
	return r
}

func resultText(a map[string]any) (string, bool) {
	r := result(a)
	content, _ := r["content"].([]any)
	if len(content) == 0 {
		return "", false
	}
	first, _ := content[0].(map[string]any)
	isError, _ := r["isError"].(bool)
	return first["text"].(string), isError
}

func errorCode(a map[string]any) float64 {
	e, _ := a["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

// The modern era has no handshake: server/discover names the versions,
// every request carries its version and capabilities, every result its
// resultType and the server's identity. A version the server does not
// speak and a request without capabilities are refused as the
// specification says.
func TestMCPModernRequestsWithoutAHandshake(t *testing.T) {
	f := newFake(t)
	answers, out := mcpSession(t, envFor(f), nil,
		modern(1, "server/discover", "", false),
		modern(2, "tools/list", "", false),
		modernCall(3, "extensions_get", `{"id":"x1"}`, false),
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/list"}`,
		modern(7, "nope", "", false),
		modernCall(8, "no_such_tool", `{}`, false),
		modern(9, "ping", "", false),
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{}}`,
	)
	if len(answers) != 9 {
		t.Errorf("%d answers (a notification gets none):\n%s", len(answers), out)
	}
	d := result(answers["1"])
	if d["resultType"] != "complete" || fmt.Sprint(d["supportedVersions"]) != "[2026-07-28 2025-11-25 2025-06-18 2025-03-26]" {
		t.Errorf("server/discover: %v", d)
	}
	meta, _ := d["_meta"].(map[string]any)
	if info, _ := meta["io.modelcontextprotocol/serverInfo"].(map[string]any); info["name"] != "neopbx" {
		t.Errorf("serverInfo: %v", d["_meta"])
	}
	if caps, _ := d["capabilities"].(map[string]any); caps["tools"] == nil {
		t.Errorf("capabilities: %v", d)
	}
	if list := tools(answers["2"]); len(list) == 0 || result(answers["2"])["resultType"] != "complete" {
		t.Errorf("tools/list: %v", answers["2"])
	}
	if text, isErr := resultText(answers["3"]); isErr || !strings.Contains(text, `"name": "Front desk"`) || result(answers["3"])["resultType"] != "complete" {
		t.Errorf("tools/call: %q %v", text, isErr)
	}
	e, _ := answers["4"]["error"].(map[string]any)
	data, _ := e["data"].(map[string]any)
	if e["code"] != float64(-32022) || data["requested"] != "1900-01-01" || !strings.Contains(fmt.Sprint(data["supported"]), "2026-07-28") {
		t.Errorf("an unsupported version: %v", answers["4"])
	}
	for _, id := range []string{"5", "6", "8"} {
		if errorCode(answers[id]) != -32602 {
			t.Errorf("request %s: %v", id, answers[id])
		}
	}
	if errorCode(answers["7"]) != -32601 {
		t.Errorf("an unknown method: %v", answers["7"])
	}
	if result(answers["9"])["resultType"] != "complete" {
		t.Errorf("ping: %v", answers["9"])
	}
	if got := f.seen(); len(got) != 1 || got[0] != "GET /api/extensions/x1" || f.reqs[0].Header.Get("Authorization") != "Bearer "+testToken {
		t.Errorf("requests %v", got)
	}
}

// The legacy era opens with initialize; then the same tools work.
func TestMCPLegacyHandshake(t *testing.T) {
	f := newFake(t)
	answers, out := mcpSession(t, envFor(f), nil, legacyInit, `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":2,"method":"nope"}`,
		legacyCall(3, "extensions_get", `{"id":"x1"}`))
	if len(answers) != 4 {
		t.Errorf("%d answers: %s", len(answers), out)
	}
	init := result(answers["0"])
	if init["protocolVersion"] != "2025-11-25" || init["resultType"] != nil {
		t.Errorf("initialize: %v", init)
	}
	if info, _ := init["serverInfo"].(map[string]any); info["name"] != "neopbx" || info["version"] != "test" {
		t.Errorf("serverInfo: %v", init)
	}
	if errorCode(answers["2"]) != -32601 {
		t.Errorf("unknown method: %v", answers["2"])
	}
	if len(tools(answers["1"])) == 0 {
		t.Errorf("tools/list: %v", answers["1"])
	}
	if text, isErr := resultText(answers["3"]); isErr || !strings.Contains(text, "Front desk") {
		t.Errorf("tools/call: %q", text)
	}
	// A version it does not know gets the newest legacy one
	answers, _ = mcpSession(t, envFor(f), nil, strings.Replace(legacyInit, "2025-11-25", "2024-01-01", 1))
	if result(answers["0"])["protocolVersion"] != "2025-11-25" {
		t.Errorf("initialize with an unknown version: %v", answers["0"])
	}
}

// Read only by default: only the commands that read are tools, but not
// those whose answer holds secrets; each says what it needs.
func TestMCPReadsOnlyByDefault(t *testing.T) {
	tab := testTable(t)
	f := newFake(t)
	answers, out := mcpSession(t, envFor(f), nil, modern(1, "tools/list", "", true))
	list := tools(answers["1"])
	reads := 0
	for _, c := range tab.Commands {
		tool, offered := list[toolName(c)]
		if c.ReadOnly() && c.Upload == "" && !c.Secrets {
			reads++
			if !offered {
				t.Errorf("%s is not offered", c.Name)
				continue
			}
			ann, _ := tool["annotations"].(map[string]any)
			if ann["readOnlyHint"] != true || !strings.Contains(tool["description"].(string), "Needs ") {
				t.Errorf("%s: %v", c.Name, tool)
			}
		} else if offered {
			t.Errorf("%s writes or shows secrets but is offered without --allow-writes or --allow-secrets", c.Name)
		}
	}
	if len(list) != reads {
		t.Errorf("%d tools, %d commands that read", len(list), reads)
	}
	schema, _ := list["extensions_list"]["inputSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	if props["limit"] == nil || props["offset"] == nil || props["all"] == nil {
		t.Errorf("a list tool without limit, offset and all: %v", props)
	}
	if strings.Contains(out, testSecret) {
		t.Error("the token is in the output")
	}
	// A write the server does not offer is an unknown tool
	answers, _ = mcpSession(t, envFor(f), nil, modernCall(1, "users_rename", `{"id":"u1","name":"Ann"}`, true))
	if errorCode(answers["1"]) != -32602 || len(f.reqs) != 0 {
		t.Errorf("a write in read-only mode: %v, %d requests", answers["1"], len(f.reqs))
	}
	// The real table's tools are all reads and say what they need
	answers, _ = mcpSessionOn(t, mustLoad(t), envFor(f), nil, modern(1, "tools/list", "", false))
	if len(tools(answers["1"])) == 0 {
		t.Error("the real table offers no tool")
	}
}

// A list tool pages like the command line: limit, offset and all.
func TestMCPListToolsPage(t *testing.T) {
	f := newFake(t)
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Query().Get("offset") == "1" {
			return 200, `{"success":true,"data":{"items":[{"id":"e2"}],"total":2,"limit":1,"offset":1}}`
		}
		return 200, `{"success":true,"data":{"items":[{"id":"e1"}],"total":2,"limit":1,"offset":0}}`
	}
	answers, _ := mcpSession(t, envFor(f), nil,
		modernCall(1, "extensions_list", `{"limit":1,"offset":1,"status":"away"}`, false),
		modernCall(2, "extensions_list", `{"all":true}`, false),
		modernCall(3, "extensions_list", `{"limit":0}`, false))
	if got := strings.Join(f.seen(), " "); got != "GET /api/extensions?limit=1&offset=1&status=away GET /api/extensions GET /api/extensions?offset=1" {
		t.Errorf("requests %s", got)
	}
	if text, _ := resultText(answers["2"]); !strings.Contains(text, `"e1"`) || !strings.Contains(text, `"e2"`) {
		t.Errorf("all pages: %s", text)
	}
	if _, isErr := resultText(answers["3"]); !isErr {
		t.Errorf("limit 0: %v", answers["3"])
	}
}

// With --allow-writes and --allow-agent-confirm, a client that cannot ask
// the person gets the tools that ask first with a confirm argument, which
// must be true.
func TestMCPWritesNeedTheFlagAndConfirmation(t *testing.T) {
	f := newFake(t)
	f.answer = func(r *http.Request) (int, string) {
		if r.URL.Path == "/api/extensions/missing" {
			return 404, `{"success":false,"error":"Diese Nebenstelle gibt es nicht.","code":"extension_not_found"}`
		}
		return 200, `{"success":true}`
	}
	answers, _ := mcpSession(t, envFor(f), []string{"--allow-writes", "--allow-agent-confirm"},
		modern(1, "tools/list", "", false),
		modernCall(2, "extensions_delete", `{"id":"x1"}`, false),
		modernCall(3, "extensions_delete", `{"id":"x1","confirm":true}`, false),
		modernCall(4, "extensions_get", `{"id":"missing"}`, false),
		modernCall(5, "extensions_update", `{"id":"x1","name":"Front desk","ring-seconds":20,"body":{"pinned":true}}`, false),
		modernCall(6, "users_create", `{"username":"eve","role":"admin","password":"x"}`, false),
	)
	list := tools(answers["1"])
	del := list["extensions_delete"]
	ann, _ := del["annotations"].(map[string]any)
	schema, _ := del["inputSchema"].(map[string]any)
	if ann["destructiveHint"] != true || ann["readOnlyHint"] != false || !strings.Contains(fmt.Sprint(schema["required"]), "confirm") {
		t.Errorf("extensions_delete: %v", del)
	}
	if _, ok := list["extensions_call"]; ok {
		t.Error("a command that runs something is offered without --allow-exec")
	}
	if _, ok := list["extensions_credentials"]; ok {
		t.Error("a command that shows secrets is offered without --allow-secrets")
	}
	if text, isErr := resultText(answers["2"]); !isErr || !strings.Contains(text, "confirm: true") {
		t.Errorf("delete without confirm: %q", text)
	}
	if text, isErr := resultText(answers["4"]); !isErr || text != "HTTP 404: Diese Nebenstelle gibt es nicht. (extension_not_found)" {
		t.Errorf("not found: %q", text)
	}
	if text, isErr := resultText(answers["6"]); !isErr || !strings.Contains(text, "confirm: true") {
		t.Errorf("changing who may do what without confirm: %q", text)
	}
	var seen []string
	for i, r := range f.reqs {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Method == "PATCH" && f.body[i] != `{"name":"Front desk","pinned":true,"ring_seconds":20}` {
			t.Errorf("update body %s", f.body[i])
		}
	}
	if strings.Join(seen, ",") != "DELETE /api/extensions/x1,GET /api/extensions/missing,PATCH /api/extensions/x1" {
		t.Errorf("requests %v", seen)
	}
	for _, flags := range [][]string{{"--allow-exec"}, {"--allow-agent-confirm"}} {
		if code, _, stderr := runTest(t, envFor(f), "", append([]string{"mcp"}, flags...)...); code != ExitUsage || !strings.Contains(stderr, "--allow-writes") {
			t.Errorf("%v alone: %d %s", flags, code, stderr)
		}
	}
}

// mcpTestServer is an MCP server in the test's process, so a test can
// carry a requestState from one call into the next.
type mcpTestServer struct {
	s *mcpServer
}

func newMCPTestServer(t *testing.T, f *fakeServer, writes bool) *mcpTestServer {
	t.Helper()
	o := &options{url: f.srv.URL, token: testToken}
	c, err := connect(o, &Env{Getenv: func(string) string { return "" }, Version: "test"}, true)
	if err != nil {
		t.Fatal(err)
	}
	s := &mcpServer{table: testTable(t), conn: c, writes: writes, groups: map[string]bool{}, tools: map[string]*Command{},
		version: "test", stateKey: []byte("a key for the tests, 32 bytes.."), now: time.Now}
	for _, cmd := range s.table.Commands {
		if s.offered(cmd) {
			s.tools[toolName(cmd)] = cmd
		}
	}
	return &mcpTestServer{s: s}
}

// callRaw calls extensions_delete as a modern client that can ask the
// person, with the answers and the state given.
func (m *mcpTestServer) callRaw(t *testing.T, args string, responses map[string]string, state string) (map[string]any, *mcpError) {
	t.Helper()
	params := map[string]any{"name": "extensions_delete", "arguments": json.RawMessage(args)}
	if responses != nil {
		r := map[string]json.RawMessage{}
		for k, v := range responses {
			r[k] = json.RawMessage(v)
		}
		params["inputResponses"] = r
	}
	if state != "" {
		params["requestState"] = state
	}
	raw, _ := json.Marshal(params)
	return m.s.handle(mcpRequest{method: "tools/call", params: raw, modern: true, asks: true})
}

func isErrorResult(r map[string]any, text string) bool {
	content, _ := r["content"].([]map[string]any)
	isErr, _ := r["isError"].(bool)
	return isErr && len(content) == 1 && strings.Contains(fmt.Sprint(content[0]["text"]), text)
}

// A modern client that can ask the person gets the question as an
// input_required result; the tool runs when the same call comes back with
// the person's yes and the requestState. A no, a forged, expired or
// foreign state and a state for other arguments run nothing.
func TestMCPModernClientsAskThePerson(t *testing.T) {
	f := newFake(t)
	answers, _ := mcpSession(t, envFor(f), []string{"--allow-writes"},
		modern(1, "tools/list", "", true),
		modernCall(2, "extensions_delete", `{"id":"x1","confirm":true}`, true),
	)
	if del := tools(answers["1"])["extensions_delete"]; del == nil || strings.Contains(fmt.Sprint(del["inputSchema"]), "confirm") {
		t.Errorf("a client that asks gets the tool without confirm: %v", del)
	}
	ir := result(answers["2"])
	requests, _ := ir["inputRequests"].(map[string]any)
	q, _ := requests["confirm"].(map[string]any)
	params, _ := q["params"].(map[string]any)
	foreign, _ := ir["requestState"].(string)
	if ir["resultType"] != "input_required" || q["method"] != "elicitation/create" || params["mode"] != "form" ||
		!strings.Contains(fmt.Sprint(params["message"]), "neopbx extensions delete x1") || foreign == "" {
		t.Fatalf("no question before the delete: %v", ir)
	}
	if len(f.reqs) != 0 {
		t.Fatalf("the agent's confirm: true ran the delete: %v", f.seen())
	}

	accept := `{"action":"accept","content":{"confirm":true}}`
	srv := newMCPTestServer(t, f, true)
	if _, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{"confirm": accept}, foreign); err == nil || err.Code != -32602 {
		t.Errorf("the state of another process: %v", err)
	}
	ask, err := srv.callRaw(t, `{"id":"x1"}`, nil, "")
	st, _ := ask["requestState"].(string)
	if err != nil || ask["resultType"] != "input_required" || st == "" {
		t.Fatalf("no question: %v %v", ask, err)
	}
	payload, sig, _ := strings.Cut(st, ".")
	forged := payload + "x." + sig
	if r, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{"confirm": `{"action":"decline"}`}, st); err != nil || !isErrorResult(r, "declined") {
		t.Errorf("a declined delete: %v %v", r, err)
	}
	if r, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{"confirm": `{"action":"accept","content":{"confirm":false}}`}, st); err != nil || !isErrorResult(r, "declined") {
		t.Errorf("an accepted no: %v %v", r, err)
	}
	if _, err := srv.callRaw(t, `{"id":"x2"}`, map[string]string{"confirm": accept}, st); err == nil || err.Code != -32602 {
		t.Errorf("the state of x1 for x2: %v", err)
	}
	if _, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{"confirm": accept}, forged); err == nil || err.Code != -32602 {
		t.Errorf("a forged state: %v", err)
	}
	if r, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{}, st); err != nil || r["resultType"] != "input_required" {
		t.Errorf("a retry without the answer asks again: %v %v", r, err)
	}
	if len(f.reqs) != 0 {
		t.Fatalf("something ran before the yes: %v", f.seen())
	}
	if r, err := srv.callRaw(t, `{"id":"x1","confirm":true}`, map[string]string{"confirm": accept}, st); err != nil || r["isError"] != false {
		t.Errorf("an accepted delete: %v %v", r, err)
	}
	if got := f.seen(); len(got) != 1 || got[0] != "DELETE /api/extensions/x1" {
		t.Errorf("requests %v", got)
	}
	srv.s.now = func() time.Time { return time.Now().Add(stateTTL + time.Minute) }
	if _, err := srv.callRaw(t, `{"id":"x1"}`, map[string]string{"confirm": accept}, st); err == nil || err.Code != -32602 {
		t.Errorf("an expired state: %v", err)
	}
}

// A legacy client that can ask the person gets elicitation/create from
// the server in the middle of the call; only an accepted yes runs it.
func TestMCPLegacyClientsAskThePerson(t *testing.T) {
	f := newFake(t)
	answers, out := mcpSession(t, envFor(f), []string{"--allow-writes"}, legacyInitAsking,
		legacyCall(1, "extensions_delete", `{"id":"x1","confirm":true}`),
		`{"jsonrpc":"2.0","id":"elicit-1","result":{"action":"decline"}}`,
		legacyCall(2, "extensions_delete", `{"id":"x2"}`),
		`{"jsonrpc":"2.0","id":"elicit-2","result":{"action":"accept","content":{"confirm":true}}}`,
		legacyCall(3, "extensions_get", `{"id":"x3"}`),
	)
	ask := answers["elicit-1"]
	params, _ := ask["params"].(map[string]any)
	if ask["method"] != "elicitation/create" || !strings.Contains(fmt.Sprint(params["message"]), "extensions delete x1") || params["mode"] != nil {
		t.Fatalf("no question to the person before the delete:\n%s", out)
	}
	if text, isErr := resultText(answers["1"]); !isErr || !strings.Contains(text, "declined") {
		t.Errorf("a declined delete: %q %v", text, isErr)
	}
	if _, isErr := resultText(answers["2"]); isErr {
		t.Errorf("an accepted delete: %v", answers["2"])
	}
	if _, asked := answers["elicit-3"]; asked {
		t.Error("a read asked the person")
	}
	if got := strings.Join(f.seen(), ","); got != "DELETE /api/extensions/x2,GET /api/extensions/x3" {
		t.Errorf("requests %v", got)
	}
}

// A client that cannot ask the person would let the agent give the yes
// itself: without --allow-agent-confirm the tools that ask first are not
// offered and are refused, confirm or not, in both modes; an ordinary
// write still runs.
func TestMCPRefusesToolsThatAskFirstWhenTheClientCannotAsk(t *testing.T) {
	f := newFake(t)
	answers, _ := mcpSession(t, envFor(f), []string{"--allow-writes", "--allow-exec"},
		modern(0, "server/discover", "", false),
		modern(1, "tools/list", "", false),
		modernCall(2, "extensions_delete", `{"id":"x1","confirm":true}`, false),
		modernCall(3, "users_create", `{"username":"eve","role":"admin","password":"x","confirm":true}`, false),
		modernCall(4, "users_rename", `{"id":"u1","name":"Eve"}`, false),
		modernCall(5, "extensions_call", `{"id":"x1","to":"201","confirm":true}`, false))
	list := tools(answers["1"])
	for _, name := range []string{"extensions_delete", "users_create", "extensions_call"} {
		if _, ok := list[name]; ok {
			t.Errorf("%s is offered to a client that cannot ask the person", name)
		}
	}
	if _, ok := list["users_rename"]; !ok {
		t.Error("an ordinary write is not offered")
	}
	for _, id := range []string{"2", "3", "5"} {
		if text, isErr := resultText(answers[id]); !isErr || !strings.Contains(text, "cannot ask the person") || !strings.Contains(text, "--allow-agent-confirm") {
			t.Errorf("call %s with the agent's confirm: %q", id, text)
		}
	}
	if text, isErr := resultText(answers["4"]); isErr {
		t.Errorf("an ordinary write: %q", text)
	}
	if ins := fmt.Sprint(result(answers["0"])["instructions"]); !strings.Contains(ins, "are not offered") || strings.Contains(ins, "confirm: true") {
		t.Errorf("instructions: %s", ins)
	}
	// The compact mode neither lists nor runs them
	answers, _ = mcpSession(t, envFor(f), []string{"--allow-writes", "--compact"},
		modernCall(1, "neopbx_commands", `{"group":"extensions"}`, false),
		modernCall(2, "neopbx_run", `{"command":"extensions delete","args":["x1"],"confirm":true}`, false))
	if text, _ := resultText(answers["1"]); strings.Contains(text, "extensions delete:") || !strings.Contains(text, "extensions update:") {
		t.Errorf("compact extensions commands: %q", text)
	}
	if text, isErr := resultText(answers["2"]); !isErr {
		t.Errorf("compact delete with the agent's confirm: %q", text)
	}
	if got := strings.Join(f.seen(), ","); got != "POST /api/users/u1/rename" {
		t.Errorf("requests %v", got)
	}
}

// Commands that run something need --allow-exec on top of --allow-writes,
// those whose answer holds secrets --allow-secrets.
func TestMCPExecAndSecretsNeedTheirOwnFlags(t *testing.T) {
	f := newFake(t)
	list := func(flags ...string) map[string]map[string]any {
		answers, _ := mcpSession(t, envFor(f), flags, modern(1, "tools/list", "", true))
		return tools(answers["1"])
	}
	if _, ok := list("--allow-writes")["extensions_call"]; ok {
		t.Error("extensions_call is offered without --allow-exec")
	}
	call, ok := list("--allow-writes", "--allow-exec")["extensions_call"]
	if ann, _ := call["annotations"].(map[string]any); !ok || ann["destructiveHint"] != true {
		t.Errorf("extensions_call with --allow-exec: %v", call)
	}
	if _, ok := list()["extensions_credentials"]; ok {
		t.Error("extensions_credentials is offered without --allow-secrets")
	}
	if _, ok := list("--allow-secrets")["extensions_credentials"]; !ok {
		t.Error("extensions_credentials is not offered with --allow-secrets")
	}
}

func TestMCPGroupsAndCompactMode(t *testing.T) {
	f := newFake(t)
	answers, _ := mcpSession(t, envFor(f), []string{"--groups", "users,server"}, modern(1, "tools/list", "", false))
	for name := range tools(answers["1"]) {
		if !strings.HasPrefix(name, "users_") && !strings.HasPrefix(name, "server_") {
			t.Errorf("--groups users,server offers %s", name)
		}
	}
	answers, _ = mcpSession(t, envFor(f), []string{"--compact"}, modern(1, "tools/list", "", false),
		modernCall(2, "neopbx_commands", `{}`, false), modernCall(3, "neopbx_commands", `{"group":"extensions"}`, false),
		modernCall(4, "neopbx_run", `{"command":"extensions list","flags":{"status":"away"}}`, false),
		modernCall(5, "neopbx_run", `{"command":"extensions delete","args":["x1"],"confirm":true}`, false))
	if list := tools(answers["1"]); len(list) != 2 {
		t.Errorf("compact tools: %v", list)
	}
	if text, _ := resultText(answers["2"]); !strings.Contains(text, "extensions:") {
		t.Errorf("groups: %q", text)
	}
	if text, _ := resultText(answers["3"]); !strings.Contains(text, "extensions list:") || strings.Contains(text, "extensions delete:") {
		t.Errorf("extensions commands (read only): %q", text)
	}
	if text, isErr := resultText(answers["5"]); !isErr || !strings.Contains(text, "no command") {
		t.Errorf("a write in read-only compact mode: %q", text)
	}
	if len(f.reqs) != 1 || f.reqs[0].URL.Query().Get("status") != "away" {
		t.Errorf("requests: %v", f.seen())
	}
}

func TestMCPNeedsAToken(t *testing.T) {
	if code, _, stderr := runTest(t, map[string]string{EnvURL: "https://pbx.example.com"}, "", "mcp"); code != ExitAuth || !strings.Contains(stderr, "no API token") {
		t.Errorf("mcp without a token: %d %s", code, stderr)
	}
	if code, _, _ := runTest(t, map[string]string{EnvURL: "https://pbx.example.com", EnvToken: testToken}, "", "mcp", "--groups", "nope"); code != ExitUsage {
		t.Errorf("unknown group: %d", code)
	}
}

// What a tool does not take is refused before anything runs, as on the
// command line: an argument too many, a misspelled flag.
func TestMCPRefusesInputTheCommandDoesNotTake(t *testing.T) {
	f := newFake(t)
	flags := []string{"--allow-writes", "--allow-agent-confirm"}
	refused := func(answers map[string]map[string]any, want map[string]string) {
		t.Helper()
		for id, name := range want {
			if text, isErr := resultText(answers[id]); !isErr || !strings.Contains(text, name) {
				t.Errorf("%s: %q, want a refusal that names %s", id, text, name)
			}
		}
		if len(f.reqs) != 0 {
			t.Errorf("requests: %v", f.seen())
		}
	}
	answers, _ := mcpSession(t, envFor(f), flags,
		modernCall(1, "extensions_list", `{"statuss":"away"}`, false),
		modernCall(2, "extensions_update", `{"id":"x1","ring_seconds":20}`, false),
		modernCall(3, "extensions_update", `{"id":"x1","body":"{}"}`, false),
		modernCall(4, "extensions_list", `{"all":"true"}`, false))
	refused(answers, map[string]string{"1": "statuss", "2": "ring_seconds", "3": "body", "4": "all"})
	answers, _ = mcpSession(t, envFor(f), append(flags, "--compact"),
		modernCall(1, "neopbx_run", `{"command":"extensions delete","args":["x1","x2"],"confirm":true}`, false),
		modernCall(2, "neopbx_run", `{"command":"extensions list","flags":{"statuss":"away"}}`, false),
		modernCall(3, "neopbx_run", `{"command":"extensions list","limit":5}`, false),
		modernCall(4, "neopbx_run", `{"command":"extensions delete","args":["x1"],"flags":{"id":"x2"},"confirm":true}`, false))
	refused(answers, map[string]string{"1": "extensions delete", "2": "statuss", "3": "limit", "4": "id is given twice"})
}

// A chat message's text is the flag body: the tool asks for text and takes
// no object there. A flag that takes JSON takes a list as it is.
func TestMCPKeepsAFlagNamedBody(t *testing.T) {
	f := newFake(t)
	answers, _ := mcpSessionOn(t, mustLoad(t), envFor(f), []string{"--allow-writes"}, modern(1, "tools/list", "", false),
		modernCall(2, "chat_send", `{"id":"7","body":{"text":"Hello"}}`, false),
		modernCall(3, "chat_send", `{"id":"7","body":"Hello"}`, false),
		modernCall(4, "phonebook_update", `{"id":"7","numbers":[{"kind":"work","number":"+493023125000"}]}`, false))
	schema, _ := tools(answers["1"])["chat_send"]["inputSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	if body, _ := props["body"].(map[string]any); body["type"] != "string" {
		t.Errorf("chat_send's body in the schema: %v", body)
	}
	if text, isErr := resultText(answers["2"]); !isErr {
		t.Errorf("an object as the message: %q", text)
	}
	if want := []string{`{"body":"Hello"}`, `{"numbers":[{"kind":"work","number":"+493023125000"}]}`}; !slices.Equal(f.body, want) {
		t.Errorf("sent %q, want %q", f.body, want)
	}
}
