package appsignin

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"html"
	"net/http"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/i18n"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/routeutil"
)

const returnStyle = `:root{color-scheme:light dark}` +
	`*{box-sizing:border-box}` +
	`body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;font:16px/1.5 system-ui,-apple-system,sans-serif;background:#fff;color:#141616}` +
	`main{width:100%;max-width:26rem}` +
	`h1{margin:0 0 12px;font-size:1.375rem;font-weight:600;line-height:1.25}` +
	`p{margin:0 0 20px;color:#4a5050}` +
	`a.open{display:inline-flex;align-items:center;justify-content:center;min-height:44px;padding:0 20px;border-radius:10px;background:#141616;color:#fff;font-weight:500;text-decoration:none}` +
	`a.open:focus-visible{outline:2px solid #141616;outline-offset:2px}` +
	`.note{margin:20px 0 0;font-size:.875rem}` +
	`@media(prefers-color-scheme:dark){body{background:#141616;color:#f2f4f4}p{color:#a8b0b0}a.open{background:#f2f4f4;color:#141616}a.open:focus-visible{outline-color:#f2f4f4}}`

const returnScript = `(function(){var a=document.getElementById("open");if(!a)return;var base=a.getAttribute("href")||"";function sync(){var h=location.hash;if(h&&h.charAt(0)==="#"){a.setAttribute("href",base+h);}}sync();window.addEventListener("hashchange",sync);a.addEventListener("click",sync);})();`

var returnCSP = "default-src 'none'; img-src data:; script-src " + cspSHA256(returnScript) +
	"; style-src " + cspSHA256(returnStyle) +
	"; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func cspSHA256(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

func customReturnURL(s settings) string {
	for _, raw := range s.ReturnURLs {
		norm, ok := normalizeReturn(raw)
		if ok && !strings.HasPrefix(norm, "https://") {
			return norm
		}
	}
	return defaultAppID + ":/sign-in"
}

func returnText(r *http.Request, key, fallback string) string {
	if text := kit.T(r, key, nil); text != key {
		return text
	}
	return fallback
}

func textDirection(lang string) string {
	for _, l := range i18n.Languages {
		if l.Code == lang && l.RTL {
			return "rtl"
		}
	}
	return "ltr"
}

func (h *handlers) returnPage(w http.ResponseWriter, r *http.Request) {
	s, err := h.settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	lang := kit.Lang(r)
	if !i18n.Known(lang) {
		lang = i18n.Fallback
	}
	title := returnText(r, "app_sign_in.return_title", "Sign-in complete")
	bodyText := returnText(r, "app_sign_in.return_body", "You are signed in. Open NeoPBX to finish.")
	openLabel := returnText(r, "app_sign_in.return_open", "Open NeoPBX")
	notInstalled := returnText(r, "app_sign_in.return_not_installed", "If NeoPBX is not installed on this device, close this page.")
	target := customReturnURL(s)

	var buf bytes.Buffer
	buf.WriteString("<!doctype html>\n<html lang=\"")
	buf.WriteString(html.EscapeString(lang))
	buf.WriteString("\" dir=\"")
	buf.WriteString(textDirection(lang))
	buf.WriteString("\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<meta name=\"referrer\" content=\"no-referrer\">\n<link rel=\"icon\" href=\"data:,\">\n<title>")
	buf.WriteString(html.EscapeString(title))
	buf.WriteString("</title>\n<style>")
	buf.WriteString(returnStyle)
	buf.WriteString("</style>\n</head>\n<body>\n<main>\n<h1>")
	buf.WriteString(html.EscapeString(title))
	buf.WriteString("</h1>\n<p>")
	buf.WriteString(html.EscapeString(bodyText))
	buf.WriteString("</p>\n<a id=\"open\" class=\"open\" href=\"")
	buf.WriteString(html.EscapeString(target))
	buf.WriteString("\">")
	buf.WriteString(html.EscapeString(openLabel))
	buf.WriteString("</a>\n<p class=\"note\">")
	buf.WriteString(html.EscapeString(notInstalled))
	buf.WriteString("</p>\n</main>\n<script>")
	buf.WriteString(returnScript)
	buf.WriteString("</script>\n</body>\n</html>\n")

	head := w.Header()
	head.Set("Content-Security-Policy", returnCSP)
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("Cache-Control", "no-store")
	httpx.WriteBody(w, r, http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
}
