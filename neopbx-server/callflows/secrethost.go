package callflows

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/callflows/expr"
)

// A flow's secret goes to one host only, the one it was saved for
// (#587): a request that would carry it anywhere else is refused before
// it is sent, a redirect to another host is not followed, and changing
// the host of a request in the draft clears the secrets it names. So a
// person who may edit a flow can use its secrets but cannot send them to
// a host of their own.

// ErrSecretHost is a secret saved without a host the draft can name.
var ErrSecretHost = &Problem{400, "call_flow_secret_host"}

func init() { Refusals = append(Refusals, ErrSecretHost) }

var reHostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// NormalizeHost reads a host as a secret is bound to it: a name or an
// address, with a port unless it is 80 or 443, in lower case.
func NormalizeHost(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 260 || strings.ContainsAny(s, "/?#@ \t") {
		return "", false
	}
	host, port := s, ""
	if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host == "" {
		return "", false
	}
	if ip := net.ParseIP(host); ip == nil && !reHostName.MatchString(host) {
		return "", false
	}
	if port == "80" || port == "443" {
		port = ""
	}
	if port == "" {
		if strings.Contains(host, ":") {
			return "[" + host + "]", true
		}
		return host, true
	}
	return net.JoinHostPort(host, port), true
}

// HostOf is the host of a URL as NormalizeHost writes it, "" for none.
func HostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	h, _ := NormalizeHost(u.Host)
	return h
}

// StaticHost is the host of a request's URL template when the template
// fixes it: the text before the first expression holds the scheme, the
// host and the start of the path. "" when an expression decides it.
func StaticHost(tpl string) string {
	head, _, dynamic := strings.Cut(tpl, "{{")
	if dynamic {
		_, rest, ok := strings.Cut(head, "://")
		if !ok || !strings.ContainsAny(rest, "/?#") {
			return ""
		}
	}
	return HostOf(head)
}

// requestUse is one HTTP request node: the host its URL fixes and the
// secrets it names.
type requestUse struct {
	host    string
	secrets []string
}

// requestUses lists the HTTP request nodes of a document by node id.
// Nodes whose settings do not read are left out: they cannot run.
func requestUses(d Document) map[string]requestUse {
	out := map[string]requestUse{}
	for _, n := range d.Nodes {
		if n.Type != TypeHTTP {
			continue
		}
		var cfg HTTPConfig
		if len(n.Config) == 0 || json.Unmarshal(n.Config, &cfg) != nil {
			continue
		}
		srcs := []string{cfg.URL, cfg.Body}
		for _, h := range cfg.Headers {
			srcs = append(srcs, h.Value)
		}
		var names []string
		for _, src := range srcs {
			if t, err := expr.ParseTemplate(src, true); err == nil {
				for _, s := range t.Secrets() {
					if !slices.Contains(names, s) {
						names = append(names, s)
					}
				}
			}
		}
		out[n.ID] = requestUse{host: StaticHost(cfg.URL), secrets: names}
	}
	return out
}

// SecretHostIn is the host a secret is bound to when it is saved
// without one: the host every request of the draft that names it fixes.
// ErrSecretHost when no request names it, one leaves the host to an
// expression, or two name different hosts.
func SecretHostIn(d Document, name string) (string, error) {
	host := ""
	for _, u := range requestUses(d) {
		if !slices.Contains(u.secrets, name) {
			continue
		}
		if u.host == "" || (host != "" && host != u.host) {
			return "", ErrSecretHost
		}
		host = u.host
	}
	if host == "" {
		return "", ErrSecretHost
	}
	return host, nil
}

// movedSecrets lists the secrets a request names whose host the new
// draft changed, with the host each request goes to now ("" when an
// expression decides it).
func movedSecrets(before, after Document) map[string]string {
	old := requestUses(before)
	out := map[string]string{}
	for id, u := range requestUses(after) {
		o, ok := old[id]
		if !ok || o.host == u.host {
			continue
		}
		for _, s := range append(slices.Clone(o.secrets), u.secrets...) {
			out[s] = u.host
		}
	}
	return out
}
