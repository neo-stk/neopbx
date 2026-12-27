package pbxcli

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The MCP server over HTTP: POST /api/mcp serves the same tools as `neopbx
// mcp` (issue #47), for agents that reach the server over the network.
// Each POST carries one JSON-RPC message and gets its answer as JSON; the
// server keeps no session, so it speaks the modern revision, where every
// request names its version and the client's capabilities, and the
// person's yes comes back with a signed requestState. A client of the
// handshake revisions may send initialize and then its requests; it gets
// no tool that needs the person's yes, because the server cannot ask in
// the middle of a POST.
//
// A tool runs as a request of the same API token against the server
// itself, through the whole request pipeline, so the token's permissions,
// its read-only setting, the allow list and the rate limits hold as for
// any other request. What the endpoint offers is set in its address, as
// the flags of `neopbx mcp` set it: ?writes=1, &exec=1, &secrets=1,
// &agent_confirm=1, &groups=a,b and &compact=1. Without them it offers
// only the commands that read.

// MCPHTTPOptions configure the endpoint.
type MCPHTTPOptions struct {
	// Table is the command table; nil loads the embedded one.
	Table *Table
	// Version is the server's version, for serverInfo.
	Version string
	// Server answers the tools' requests: the console's whole handler.
	// It is read at each call, so it may be set after the endpoint is
	// made.
	Server func() http.Handler
}

// MCPHTTP is the endpoint's handler.
type MCPHTTP struct {
	o   MCPHTTPOptions
	key []byte
}

// NewMCPHTTP makes the endpoint. Its requestState key lives as long as
// the process.
func NewMCPHTTP(o MCPHTTPOptions) (*MCPHTTP, error) {
	if o.Table == nil {
		t, err := Load()
		if err != nil {
			return nil, err
		}
		o.Table = t
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return &MCPHTTP{o: o, key: key}, nil
}

// HeaderProtocolVersion is the header a client of the modern revision
// sends with each request.
const HeaderProtocolVersion = "MCP-Protocol-Version"

// supportedVersions are the revisions the endpoint answers.
func supportedVersions() []string { return append([]string{mcpModern}, mcpLegacy...) }

// mcpHTTPError answers a refusal before any JSON-RPC message was read.
func mcpHTTPError(w http.ResponseWriter, status int, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(mcpResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &mcpError{Code: code, Message: msg}})
}

// Serve answers one POST. token is the request's API token.
func (m *MCPHTTP) Serve(w http.ResponseWriter, r *http.Request, token string) {
	if v := r.Header.Get(HeaderProtocolVersion); v != "" && !slices.Contains(supportedVersions(), v) {
		mcpHTTPError(w, http.StatusBadRequest, errUnsupportedVersion, "Unsupported protocol version "+v+"; this server speaks "+strings.Join(supportedVersions(), ", "))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		mcpHTTPError(w, http.StatusBadRequest, -32700, "parse error")
		return
	}
	body = bytes.TrimSpace(body)
	var msg mcpMessage
	if len(body) == 0 || body[0] != '{' || json.Unmarshal(body, &msg) != nil || msg.JSONRPC != "2.0" {
		mcpHTTPError(w, http.StatusBadRequest, -32700, "parse error: send one JSON-RPC 2.0 message per POST")
		return
	}
	if v := r.Header.Get(HeaderProtocolVersion); v != "" {
		if version, _, modern, _ := modernMeta(msg.Params); modern && version != v {
			mcpHTTPError(w, http.StatusBadRequest, -32602, "the MCP-Protocol-Version header and _meta name different versions")
			return
		}
	}
	if msg.Method == "" {
		// an answer to a question of the server: the endpoint never asks
		w.WriteHeader(http.StatusAccepted)
		return
	}
	s := m.server(r, token)
	var out bytes.Buffer
	s.enc = json.NewEncoder(&out)
	s.enc.SetEscapeHTML(false)
	s.answer(body)
	if out.Len() == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out.Bytes())
}

// server is a server for one request, with what its address offers.
func (m *MCPHTTP) server(r *http.Request, token string) *mcpServer {
	q := r.URL.Query()
	on := func(name string) bool { v := q.Get(name); return v == "1" || v == "true" }
	writes := on("writes")
	s := &mcpServer{
		table: m.o.Table, writes: writes, exec: writes && on("exec"), secrets: on("secrets"), compact: on("compact"),
		agentConfirms: writes && on("agent_confirm"), groups: map[string]bool{}, tools: map[string]*Command{},
		version: m.o.Version, stateKey: m.key, now: time.Now, http: true,
		conn: &conn{url: "http://neopbx.local", token: token, tokenSource: "the request",
			client:    &http.Client{Transport: &inProcess{outer: r, server: m.o.Server}, Timeout: 60 * time.Second},
			userAgent: "neopbx-mcp-http/" + m.o.Version},
	}
	for _, g := range strings.Split(q.Get("groups"), ",") {
		if g = strings.TrimSpace(g); g != "" && m.o.Table.HasGroup(g) {
			s.groups[g] = true
		}
	}
	for _, cmd := range m.o.Table.Commands {
		if s.offered(cmd) {
			s.tools[toolName(cmd)] = cmd
		}
	}
	return s
}

// inProcess hands a tool's request to the server's own handler, as if it
// came from the same client as the MCP request.
type inProcess struct {
	outer  *http.Request
	server func() http.Handler
}

func (t *inProcess) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := req.Clone(t.outer.Context())
	inner.RemoteAddr = t.outer.RemoteAddr
	inner.Host = t.outer.Host
	inner.TLS = t.outer.TLS
	inner.RequestURI = req.URL.RequestURI()
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Real-Ip", "Accept-Language"} {
		// Every line of each header, in order
		if v := t.outer.Header.Values(h); len(v) > 0 {
			inner.Header[h] = slices.Clone(v)
		}
	}
	rec := &recorder{header: http.Header{}, status: http.StatusOK}
	t.server().ServeHTTP(rec, inner)
	return &http.Response{StatusCode: rec.status, Status: http.StatusText(rec.status), Header: rec.header,
		Body: io.NopCloser(bytes.NewReader(rec.body.Bytes())), ContentLength: int64(rec.body.Len()), Request: req,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

// recorder keeps an answer in memory.
type recorder struct {
	header http.Header
	status int
	wrote  bool
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(status int) {
	if !r.wrote {
		r.status, r.wrote = status, true
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.body.Write(b)
}
