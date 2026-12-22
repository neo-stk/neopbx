package contract

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// eventsPath is the console's socket (docs/live-events.md). It is no route
// of openapi.json, so no golden holds it.
const eventsPath = "/ws/console-events"

// RunSockets opens the console's socket as every role and checks who gets
// it, that a change reaches the person it is about, and that an extension's
// presence reaches whoever the presence list shows it to. It runs after the
// cases, on their server.
func RunSockets(t *testing.T) {
	s := suiteFor(t)
	for _, role := range AllRoles {
		t.Run(string(role), func(t *testing.T) {
			sess := s.session(t, role)
			if _, status := s.openEvents(t, sess, "https://elsewhere.example"); status != http.StatusForbidden {
				t.Errorf("opened by a page of another origin: status %d, want 403", status)
			}
			conn, status := s.openEvents(t, sess, s.Settings.BaseURL.String())
			if role == SignedOut {
				if status != http.StatusUnauthorized {
					t.Errorf("without a session: status %d, want 401", status)
				}
				return
			}
			if status != http.StatusSwitchingProtocols {
				t.Fatalf("status %d, want 101", status)
			}
			own, _, err := s.Client.fetchJSON(sess, "/api/me/status")
			if err != nil {
				t.Fatal(err)
			}
			data, _ := own["data"].(map[string]any)
			extension, _ := data["extension_id"].(string)
			if extension == "" {
				t.Fatalf("%s has no extension", role.Account())
			}
			// Back first, so that the second write is a change whatever the
			// cases left
			for _, status := range []string{"available", "away"} {
				body, _ := json.Marshal(map[string]any{"status": status})
				if a := sess.Do(Request{Method: http.MethodPut, Path: "/api/extensions/" + extension + "/status", Body: body, ContentType: "application/json"}); a.Status != http.StatusOK {
					t.Fatalf("set the status: %d", a.Status)
				}
			}
			waitForStatus(t, conn, extension)
			body := []byte(`{"status":"available"}`)
			sess.Do(Request{Method: http.MethodPut, Path: "/api/extensions/" + extension + "/status", Body: body, ContentType: "application/json"})
			s.checkPresenceAudience(t, role, sess)
		})
	}
}

// checkPresenceAudience changes, as the owner, the status of an extension
// of each department and checks that the role's socket gets
// extension.presence of exactly those its GET /api/presence shows.
func (s *Suite) checkPresenceAudience(t *testing.T, role Role, sess *Session) {
	t.Helper()
	owner := s.session(t, "owner")
	list := func(who *Session) []map[string]any {
		t.Helper()
		var out []map[string]any
		for {
			body, status, err := s.Client.fetchJSON(who, "/api/presence?limit=500&offset="+strconv.Itoa(len(out)))
			if err != nil || status != http.StatusOK {
				t.Fatalf("GET /api/presence: %d, %v", status, err)
			}
			data, _ := body["data"].(map[string]any)
			items, _ := data["items"].([]any)
			for _, raw := range items {
				if m, ok := raw.(map[string]any); ok {
					out = append(out, m)
				}
			}
			if total, _ := data["total"].(float64); len(items) == 0 || len(out) >= int(total) {
				return out
			}
		}
	}
	text := func(m map[string]any, key string) string { v, _ := m[key].(string); return v }
	shown := map[string]bool{}
	for _, m := range list(sess) {
		shown[text(m, "extension_id")] = true
	}
	want, all, departments := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range list(owner) {
		id, dept := text(m, "extension_id"), text(m, "department_id")
		if departments[dept] || text(m, "status") != "available" {
			continue
		}
		departments[dept], all[id] = true, true
		if shown[id] {
			want[id] = true
		}
	}
	if len(all) < 2 {
		t.Fatalf("extensions of only %d departments to change", len(all))
	}
	conn, status := s.openEvents(t, sess, s.Settings.BaseURL.String())
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("status %d, want 101", status)
	}
	set := func(status string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"status": status})
		for id := range all {
			if a := owner.Do(Request{Method: http.MethodPut, Path: "/api/extensions/" + id + "/status", Body: body, ContentType: "application/json"}); a.Status != http.StatusOK {
				t.Fatalf("the owner sets the status of extension %s: %d", id, a.Status)
			}
		}
	}
	set("away")
	defer set("available")
	got := map[string]bool{}
	// What should come has 10 seconds, what should not one more
	deadline := time.Now().Add(10 * time.Second)
	for {
		if len(got) >= len(want) && time.Until(deadline) > time.Second {
			deadline = time.Now().Add(time.Second)
		}
		ctx, cancel := context.WithDeadline(t.Context(), deadline)
		_, data, err := conn.Read(ctx)
		cancel()
		if err != nil {
			break
		}
		for _, raw := range messagesOf(t, data) {
			var m struct {
				Type      string         `json:"type"`
				Extension map[string]any `json:"extension"`
			}
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("a message that is no JSON object: %v", err)
			}
			if id := text(m.Extension, "id"); m.Type == "extension.presence" && all[id] && text(m.Extension, "status") == "away" {
				got[id] = true
			}
		}
	}
	for id := range all {
		if got[id] != want[id] {
			t.Errorf("%s: extension.presence of extension %s arrived: %v, GET /api/presence shows it: %v", role, id, got[id], want[id])
		}
	}
}

// messagesOf are the messages of a frame, none for resync.
func messagesOf(t *testing.T, data []byte) []json.RawMessage {
	t.Helper()
	var frame struct {
		Type   string            `json:"type"`
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(data, &frame); err != nil {
		t.Fatalf("a frame that is no JSON object: %v", err)
	}
	switch frame.Type {
	case "resync":
		return nil
	case "batch":
		return frame.Events
	}
	return []json.RawMessage{data}
}

// openEvents opens the socket with the session's cookies as a page of
// origin does, and returns the answer's status.
func (s *Suite) openEvents(t *testing.T, sess *Session, origin string) (*websocket.Conn, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), s.Settings.Timeout)
	defer cancel()
	req, err := http.NewRequest(http.MethodGet, s.Settings.BaseURL.String()+eventsPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess.setHeaders(req, Request{Header: http.Header{"Origin": {origin}}}, nil)
	req.Header.Del("Accept-Encoding")
	conn, res, err := websocket.Dial(ctx, req.URL.String(), &websocket.DialOptions{HTTPHeader: req.Header})
	if res == nil {
		t.Fatalf("no answer from %s: %v", eventsPath, err)
	}
	if err == nil {
		conn.SetReadLimit(1 << 20)
		t.Cleanup(func() { _ = conn.CloseNow() })
	}
	return conn, res.StatusCode
}

// waitForStatus reads frames until the extension's status is away. Every
// message on the way has a type and a time in the API's form.
func waitForStatus(t *testing.T, conn *websocket.Conn, extension string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no extension.status on the socket: %v", err)
		}
		for _, raw := range messagesOf(t, data) {
			var m struct {
				Type   string         `json:"type"`
				At     string         `json:"at"`
				Status map[string]any `json:"status"`
			}
			if err := json.Unmarshal(raw, &m); err != nil || m.Type == "" {
				t.Errorf("a message without a type: %v", err)
			}
			if _, err := time.Parse("2006-01-02T15:04:05.000Z", m.At); err != nil {
				t.Errorf("%s: at is %q, want RFC 3339 UTC with milliseconds", m.Type, m.At)
			}
			if m.Type == "extension.status" && m.Status["extension_id"] == extension && m.Status["status"] == "away" {
				return
			}
		}
	}
}

// RunLimits meets the rate limits of a server that has low ones
// (contract.sh limits): the refusal of an address and that of a person,
// held against openapi.json, which requires Retry-After.
func RunLimits(t *testing.T) {
	s := suiteFor(t)
	for _, c := range []struct {
		role      Role
		path, who string
	}{
		{"owner", "/api/me", "person"},
		{SignedOut, "/api/auth/state", "address"},
	} {
		t.Run(c.who, func(t *testing.T) {
			sess := s.session(t, c.role)
			var answer Answer
			for range 100 {
				if answer = sess.Do(Request{Method: http.MethodGet, Path: c.path}); answer.Status != http.StatusOK {
					break
				}
			}
			if answer.Status != http.StatusTooManyRequests || answer.raw == nil {
				t.Fatalf("status %d after 100 requests, want 429: does the server have low limits?", answer.Status)
			}
			s.checkSchema(t, http.MethodGet, c.path, answer)
			if wait, err := strconv.Atoi(answer.raw.header.Get("Retry-After")); err != nil || wait < 1 || wait > 60 {
				t.Errorf("Retry-After is %q, want the seconds until the minute ends", answer.raw.header.Get("Retry-After"))
			}
			var body struct {
				Success   bool   `json:"success"`
				Error     string `json:"error"`
				Code      string `json:"code"`
				LimitedBy string `json:"limited_by"`
			}
			if err := json.Unmarshal(answer.raw.body, &body); err != nil || body.Success || strings.TrimSpace(body.Error) == "" ||
				body.Code != "rate_limited" || body.LimitedBy != c.who {
				t.Errorf("the refusal is %+v, %v", body, err)
			}
		})
	}
}
