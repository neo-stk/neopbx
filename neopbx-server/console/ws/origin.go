package ws

import (
	"net/http"
	"strings"
)

// OriginPolicy decides which pages may open a socket. A browser sends
// Origin on every upgrade and cookies with it, so a page of another site
// could otherwise use a signed-in person's session.
type OriginPolicy struct {
	// Allowed are origins accepted besides the request's own host
	// (NEOPBX_WS_ALLOWED_ORIGINS), compared exactly.
	Allowed []string
	// Host is the request's host as the client asked for it, counting a
	// trusted proxy's X-Forwarded-Host. nil: r.Host.
	Host func(r *http.Request) string
	// HTTPS reports whether browsers reach this server at that host over
	// https. A page over plain http there is another origin then. nil:
	// whether the request itself came over TLS.
	HTTPS func(r *http.Request, host string) bool
}

// Allow reports whether an upgrade may go on, and when not, why:
//
//	no Origin (an app, not a browser page)   yes
//	Origin https://<host>                    yes, also when the request looks like plain http (a proxy)
//	Origin http://<host>                     yes, unless HTTPS holds
//	Origin in Allowed                        yes
//	any other Origin                         no
func (p OriginPolicy) Allow(r *http.Request) (bool, string) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true, ""
	}
	host := r.Host
	if p.Host != nil {
		host = p.Host(r)
	}
	if host != "" && strings.EqualFold(origin, "https://"+host) {
		return true, ""
	}
	if host != "" && strings.EqualFold(origin, "http://"+host) && !p.https(r, host) {
		return true, ""
	}
	for _, allowed := range p.Allowed {
		if origin == strings.TrimRight(allowed, "/") {
			return true, ""
		}
	}
	return false, "origin " + origin + " is not allowed"
}

func (p OriginPolicy) https(r *http.Request, host string) bool {
	if p.HTTPS == nil {
		return r.TLS != nil
	}
	return p.HTTPS(r, host)
}
