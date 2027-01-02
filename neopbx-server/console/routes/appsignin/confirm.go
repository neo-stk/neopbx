package appsignin

import (
	"bytes"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/appsession"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/authn"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/i18n"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/routeutil"
)

// After the provider's answer the person confirms in the browser that the
// install named on the page is theirs (RFC 8252 section 8.6). Only then
// does the code go to the app's return address.
const (
	confirmGrant    = "provider_confirm"
	confirmPath     = "/api/app/sign-in/provider/confirm"
	confirmLifetime = 5 * time.Minute
)

const confirmStyle = returnStyle +
	`.actions{display:flex;flex-wrap:wrap;gap:12px}` +
	`button{min-height:44px;padding:0 20px;border-radius:10px;border:1px solid #141616;font:inherit;font-weight:500;cursor:pointer;background:#fff;color:#141616}` +
	`button.primary{background:#141616;color:#fff}` +
	`button:focus-visible{outline:2px solid #141616;outline-offset:2px}` +
	`button:disabled{opacity:.6;cursor:default}` +
	`[hidden]{display:none!important}` +
	`@media(prefers-color-scheme:dark){button{background:#141616;color:#f2f4f4;border-color:#f2f4f4}button.primary{background:#f2f4f4;color:#141616}button:focus-visible{outline-color:#f2f4f4}}`

const confirmScript = `(function(){var f=document.getElementById("confirm");if(!f)return;` +
	`var ended=document.getElementById("ended"),open=document.getElementById("open");` +
	`function stop(){f.hidden=true;ended.hidden=false;}` +
	`function go(approve){var b=f.querySelectorAll("button");for(var i=0;i<b.length;i++)b[i].disabled=true;` +
	`fetch(f.getAttribute("data-action"),{method:"POST",credentials:"same-origin",headers:{"Content-Type":"application/json","X-CSRF-Token":f.getAttribute("data-csrf")},` +
	`body:JSON.stringify({ticket:f.getAttribute("data-ticket"),approve:approve})})` +
	`.then(function(r){return r.json();}).then(function(a){var l=a&&a.data&&a.data.location;if(!l){stop();return;}` +
	`f.hidden=true;open.setAttribute("href",l);open.hidden=false;location.assign(l);}).catch(stop);}` +
	`document.getElementById("approve").addEventListener("click",function(){go(true);});` +
	`document.getElementById("cancel").addEventListener("click",function(){go(false);});})();`

var confirmCSP = "default-src 'none'; img-src data:; script-src " + cspSHA256(confirmScript) +
	"; style-src " + cspSHA256(confirmStyle) +
	"; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// confirmPage asks the person whether to sign in the install that started
// the flow. The ticket in the page works once, for confirmLifetime.
func (h *handlers) confirmPage(w http.ResponseWriter, r *http.Request, flow providerFlow, account authn.Account, data []byte) {
	ticket, err := h.s.Issue(r.Context(), appsession.Grant{AccountID: account.ID, AuthVersion: account.AppAuthVersion,
		Purpose: confirmGrant, Data: data, ExpiresAt: h.a.Now().Add(confirmLifetime)}, auditlog.Actor{})
	if err != nil {
		h.providerReturnError(w, r, flow, "provider_refused")
		return
	}
	lang := kit.Lang(r)
	if !i18n.Known(lang) {
		lang = i18n.Fallback
	}
	server := kit.Host(r)
	if u, err := url.Parse(routeutil.BaseURL(r, "")); err == nil && u.Host != "" {
		server = u.Host
	}
	vars := kit.Vars{"name": flow.Install.Name, "username": account.Username, "server": server}
	text := func(key, fallback string) string {
		if t := kit.T(r, key, vars); t != key {
			return t
		}
		return fallback
	}
	title := text("app_sign_in.confirm_title", "Sign in to NeoPBX on "+flow.Install.Name+"?")
	body := text("app_sign_in.confirm_body", "You are signing in as "+account.Username+" on "+server+
		". Continue only if you started this sign-in yourself on that device.")

	var buf bytes.Buffer
	esc := func(s string) { buf.WriteString(html.EscapeString(s)) }
	buf.WriteString("<!doctype html>\n<html lang=\"")
	esc(lang)
	buf.WriteString("\" dir=\"")
	buf.WriteString(textDirection(lang))
	buf.WriteString("\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<meta name=\"referrer\" content=\"no-referrer\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	esc(title)
	buf.WriteString("</title>\n<style>")
	buf.WriteString(confirmStyle)
	buf.WriteString("</style>\n</head>\n<body>\n<main>\n<h1>")
	esc(title)
	buf.WriteString("</h1>\n<div id=\"confirm\" data-action=\"")
	esc(confirmPath)
	buf.WriteString("\" data-ticket=\"")
	esc(ticket)
	buf.WriteString("\" data-csrf=\"")
	esc(kit.CSRFToken(r))
	buf.WriteString("\">\n<p>")
	esc(body)
	buf.WriteString("</p>\n<div class=\"actions\"><button id=\"approve\" class=\"primary\" type=\"button\">")
	esc(text("app_sign_in.confirm_approve", "Sign in"))
	buf.WriteString("</button><button id=\"cancel\" type=\"button\">")
	esc(text("app_sign_in.confirm_cancel", "Cancel"))
	buf.WriteString("</button></div>\n</div>\n<p id=\"ended\" hidden>")
	esc(text("app_sign_in.confirm_ended", "This sign-in has ended. Start it again in the app."))
	buf.WriteString("</p>\n<a id=\"open\" class=\"open\" hidden>")
	esc(returnText(r, "app_sign_in.return_open", "Open NeoPBX"))
	buf.WriteString("</a>\n</main>\n<script>")
	buf.WriteString(confirmScript)
	buf.WriteString("</script>\n</body>\n</html>\n")

	head := w.Header()
	head.Set("Content-Security-Policy", confirmCSP)
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("Cache-Control", "no-store")
	httpx.WriteBody(w, r, http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
}

// providerConfirm takes the person's answer. Yes hands the code to the
// app's return address; no tells the app the sign-in was cancelled.
func (h *handlers) providerConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ticket  string `json:"ticket"`
		Approve bool   `json:"approve"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	g, err := h.s.Take(ctx, in.Ticket, confirmGrant)
	var flow providerFlow
	if err != nil || json.Unmarshal(g.Data, &flow) != nil || !secure || flow.Origin != origin {
		fail(w, r, http.StatusBadRequest, "app_provider_invalid")
		return
	}
	s, err := h.settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	returnURL, ok := normalizeReturn(flow.ReturnURL)
	if !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		fail(w, r, http.StatusBadRequest, "app_return_invalid")
		return
	}
	params := url.Values{"state": {flow.State}}
	if in.Approve {
		code, err := h.s.Issue(ctx, appsession.Grant{AccountID: g.AccountID, AuthVersion: g.AuthVersion,
			Purpose: codeGrant, Data: g.Data, ExpiresAt: h.a.Now().Add(time.Minute)}, auditlog.Actor{})
		if err != nil {
			params.Set("error", "provider_refused")
		} else {
			params.Set("code", code)
		}
	} else {
		_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: kit.ClientIP(r)}, auditlog.Entry{
			Action: "app_session.sign_in_failed", TargetType: "account", Details: map[string]any{"method": "provider", "reason": "sign_in_cancelled"}})
		params.Set("error", "sign_in_cancelled")
	}
	kit.OK(w, r, struct {
		Location string `json:"location"`
	}{returnURL + "#" + params.Encode()})
}
