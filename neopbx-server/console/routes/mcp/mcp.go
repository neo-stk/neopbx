// Package mcp is the MCP endpoint over HTTP, POST /api/mcp: the tools of
// the command table for AI agents, signed in with an API token as Bearer
// (pbxcli/mcphttp.go, docs/cli.md).
package mcp

import (
	"net/http"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

// Endpoint is the route with the handler its tools' requests go to, set
// once the console's handler exists.
type Endpoint struct {
	mu     sync.RWMutex
	server http.Handler
	m      *pbxcli.MCPHTTP
	origin ws.OriginPolicy
}

// Register adds POST /api/mcp. Bind gives it the console's handler.
func Register(d *kit.Deps) *Endpoint {
	e := &Endpoint{}
	m, err := pbxcli.NewMCPHTTP(pbxcli.MCPHTTPOptions{Version: d.Version, Server: e.handler})
	if err != nil {
		logging.Logf("mcp", "ERROR: the MCP endpoint is off: %v", err)
		return e
	}
	e.m = m
	if d.Config != nil {
		e.origin = ws.OriginPolicy{Allowed: d.Config.WSAllowedOrigins, Host: d.Config.TrustProxy.Host,
			HTTPS: func(r *http.Request, _ string) bool { return kit.Secure(r) }}
	}
	d.Router.Post("/api/mcp", e.serve, d.RequireAuth)
	return e
}

// Bind sets the handler the tools' requests go to.
func (e *Endpoint) Bind(h http.Handler) {
	e.mu.Lock()
	e.server = h
	e.mu.Unlock()
}

func (e *Endpoint) handler() http.Handler {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.server
}

func (e *Endpoint) serve(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if p == nil || p.Token == nil || !strings.EqualFold(scheme, "bearer") {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.mcp_token_required", "mcp_token_required")
		return
	}
	// a page of another origin must not reach the endpoint (DNS rebinding)
	if ok, _ := e.origin.Allow(r); !ok {
		routeutil.Forbidden(w, r, "")
		return
	}
	if e.handler() == nil {
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.internal", "internal")
		return
	}
	e.m.Serve(w, r, strings.TrimSpace(token))
}
