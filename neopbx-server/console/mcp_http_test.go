package console

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// mcpCall posts one JSON-RPC message to the MCP endpoint.
func mcpCall(c *client, query string, msg map[string]any, headers map[string]string) answer {
	c.t.Helper()
	for k, v := range headers {
		c.headers[k] = v
	}
	defer func() {
		for k := range headers {
			delete(c.headers, k)
		}
	}()
	return c.do("POST", "/api/mcp"+query, msg)
}

func modern(method string, params map[string]any) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	return map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
}

func toolNames(t *testing.T, a answer) map[string]bool {
	t.Helper()
	res, _ := a.body["result"].(map[string]any)
	list, _ := res["tools"].([]any)
	out := map[string]bool{}
	for _, it := range list {
		out[it.(map[string]any)["name"].(string)] = true
	}
	if len(out) == 0 {
		t.Fatalf("no tools: %s", a.raw)
	}
	return out
}

// The MCP endpoint serves the command table's tools to API tokens: only
// reads by default, writes when its address asks for them, and every
// tool runs with the token's own permissions.
func TestMCPOverHTTP(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		if a := mcpCall(owner, "", modern("tools/list", nil), nil); a.status != 403 || a.code() != "mcp_token_required" {
			t.Fatalf("a session uses the endpoint: %d %s", a.status, a.raw)
		}
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "agent", "permissions": []string{"extension.view"}}).want(t, 201, "token").data()["token"].(string)
		agent := s.client("192.0.2.70")
		agent.bearer = tok

		tools := toolNames(t, mcpCall(agent, "", modern("tools/list", nil), nil).want(t, 200, "list"))
		if !tools["server_health"] || !tools["webhooks_list"] || tools["webhooks_update"] || tools["extensions_delete"] {
			t.Errorf("default tools: %v", tools)
		}
		writes := toolNames(t, mcpCall(agent, "?writes=1&groups=webhooks", modern("tools/list", nil), nil).want(t, 200, "writes"))
		if !writes["webhooks_update"] || writes["server_health"] || writes["webhooks_test"] {
			t.Errorf("writes in the webhooks group: %v", writes)
		}

		call := mcpCall(agent, "", modern("tools/call", map[string]any{"name": "extensions_list", "arguments": map[string]any{}}), nil).want(t, 200, "call")
		res := call.body["result"].(map[string]any)
		text := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if res["isError"] != false || !strings.Contains(text, `"items"`) {
			t.Fatalf("extensions_list: %s", call.raw)
		}
		denied := mcpCall(agent, "", modern("tools/call", map[string]any{"name": "webhooks_list", "arguments": map[string]any{}}), nil).want(t, 200, "denied")
		res = denied.body["result"].(map[string]any)
		text = res["content"].([]any)[0].(map[string]any)["text"].(string)
		if res["isError"] != true || !strings.Contains(text, "HTTP 403") {
			t.Fatalf("a tool past the token's permissions: %s", denied.raw)
		}

		// A read-only token reaches the endpoint and its reading tools; a tool
		// that writes is still refused, because each tool's request passes the
		// token's checks again.
		roTok := owner.do("POST", "/api/tokens", map[string]any{"name": "reader", "permissions": []string{"extension.view", "extension.edit"},
			"read_only": true}).want(t, 201, "token").data()["token"].(string)
		reader := s.client("192.0.2.71")
		reader.bearer = roTok
		roTools := toolNames(t, mcpCall(reader, "", modern("tools/list", nil), nil).want(t, 200, "list"))
		if !roTools["extensions_list"] {
			t.Fatalf("tools of a read-only token: %v", roTools)
		}
		roCall := mcpCall(reader, "", modern("tools/call", map[string]any{"name": "extensions_list", "arguments": map[string]any{}}), nil).want(t, 200, "read")
		if res := roCall.body["result"].(map[string]any); res["isError"] != false {
			t.Fatalf("a reading tool: %s", roCall.raw)
		}
		write := mcpCall(reader, "?writes=1", modern("tools/call", map[string]any{"name": "extensions_create",
			"arguments": map[string]any{"number": "290", "name": "Agent test"}}), nil).want(t, 200, "write")
		res = write.body["result"].(map[string]any)
		text = res["content"].([]any)[0].(map[string]any)["text"].(string)
		if res["isError"] != true || !strings.Contains(text, "HTTP 403") {
			t.Fatalf("a writing tool with a read-only token: %s", write.raw)
		}
		if a := reader.do("POST", "/api/webhooks", map[string]any{"name": "x"}); a.status != 403 || a.code() != "token_read_only" {
			t.Errorf("another write with a read-only token: %d %s", a.status, a.raw)
		}

		plain := map[string]any{"jsonrpc": "2.0", "id": 9, "method": "tools/list"}
		if a := mcpCall(agent, "", plain, map[string]string{"MCP-Protocol-Version": "2024-01-01"}); a.status != 400 {
			t.Errorf("an unknown version header: %d %s", a.status, a.raw)
		}
		if a := agent.send("POST", "/api/mcp", json.RawMessage(`[1,2]`), ""); a.status != 400 {
			t.Errorf("no JSON-RPC message: %d %s", a.status, a.raw)
		}
		note := map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}
		if a := mcpCall(agent, "", note, nil); a.status != 202 || len(a.raw) != 0 {
			t.Errorf("a notification: %d %s", a.status, a.raw)
		}
		legacy := mcpCall(agent, "", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "initialize",
			"params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"elicitation": map[string]any{}}}}, nil).want(t, 200, "initialize")
		if v := legacy.body["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
			t.Errorf("initialize: %s", legacy.raw)
		}
		later := mcpCall(agent, "?writes=1", map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"}, nil).want(t, 200, "legacy list")
		names := toolNames(t, later)
		if names["webhooks_delete"] || !names["webhooks_update"] {
			t.Errorf("a legacy client over HTTP gets tools that ask first: %v", names)
		}
	})
}
