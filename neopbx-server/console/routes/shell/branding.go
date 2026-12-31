package shell

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
)

// favicon is the NeoPBX favicon, the file of web-ui/static/img/brand
// (from neo-stk/branding, neopbx/svg) unchanged. An uploaded favicon
// replaces it.
//
//go:embed favicon.svg
var favicon []byte

// pictureCSP is the policy of an uploaded picture opened on its own: an
// SVG document runs nothing and loads nothing.
const pictureCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// brandingCSS answers /css/branding.css: the palettes in effect as the
// variables tokens.css reads (plus active theme package tokens, fonts, and
// sanitized custom CSS). Unauthenticated requests always receive the
// server-wide theme; signed-in accounts may receive a department override.
// ?safe=1 returns the built-in NeoPBX palette without custom theme CSS.
func (h *handlers) brandingCSS(w http.ResponseWriter, r *http.Request) {
	if h.themes != nil {
		h.themes.RefreshIfChanged(r.Context())
		safe := r.URL.Query().Get("safe") == "1"
		deptID := int64(0)
		if !safe {
			if p := authn.From(r); p != nil {
				deptID = h.themes.PrimaryDepartmentID(r.Context(), p.Account.ID)
			}
		}
		res := h.themes.ResolveFor(deptID, safe)
		etag := `"` + res.Active.Revision + `"`
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		if h.themes.HasDepartmentOverrides() || deptID > 0 {
			w.Header().Set("Cache-Control", "private, no-cache")
			httpx.AddVary(w.Header(), "Cookie")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("X-Branding-Revision", res.Active.Revision)
		if match(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte(res.CSS))
		return
	}
	st := h.brand.State()
	etag := `"` + st.Revision + `"`
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Branding-Revision", st.Revision)
	if match(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(branding.CSS(st.Palettes)))
}

// themeGuardCSS answers /css/theme-guard.css, loaded after /css/branding.css
// only while a package theme is active for the request (server-wide or the
// signed-in account's department). Without an active package theme, or under
// ?safe=1, it returns an empty stylesheet.
func (h *handlers) themeGuardCSS(w http.ResponseWriter, r *http.Request) {
	body := "/* no active package theme */\n"
	private := false
	if h.themes != nil {
		h.themes.RefreshIfChanged(r.Context())
		safe := r.URL.Query().Get("safe") == "1"
		deptID := int64(0)
		if !safe {
			if p := authn.From(r); p != nil {
				deptID = h.themes.PrimaryDepartmentID(r.Context(), p.Account.ID)
			}
		}
		res := h.themes.ResolveFor(deptID, safe)
		private = h.themes.HasDepartmentOverrides() || deptID > 0
		if !safe && res.Active.Source == "package" {
			body = extkit.GuardCSS(h.brand.State().Palettes)
		}
	}
	sum := sha256.Sum256([]byte(body))
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	if private {
		w.Header().Set("Cache-Control", "private, no-cache")
		httpx.AddVary(w.Header(), "Cookie")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("ETag", etag)
	if match(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(body))
}

// match reports an If-None-Match that names etag.
func match(r *http.Request, etag string) bool {
	for _, v := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if v = strings.TrimSpace(v); v == etag || v == "W/"+etag || v == "*" {
			return true
		}
	}
	return false
}

// favicon answers /branding/favicon.svg: the uploaded favicon, else
// NeoPBX's.
func (h *handlers) favicon(w http.ResponseWriter, r *http.Request) {
	st := h.brand.State()
	if f, ok := st.Files[branding.KindFavicon]; ok {
		h.picture(w, r, f)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"neopbx"`)
	w.Header().Set("Content-Security-Policy", pictureCSP)
	if match(r, `"neopbx"`) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(favicon)
}

// logo answers /branding/logo and /branding/logo-dark: the uploaded
// picture, 404 without one (the console then draws the NeoPBX logo).
func (h *handlers) logo(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, ok := h.brand.State().Files[kind]
		if !ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("404 page not found\n"))
			return
		}
		h.picture(w, r, f)
	}
}

// picture answers an uploaded picture. With the version of its address
// (?v=) it may be kept for a year; without, the browser asks each time.
func (h *handlers) picture(w http.ResponseWriter, r *http.Request, f branding.File) {
	etag := `"` + f.SHA256[:16] + `"`
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Security-Policy", pictureCSP)
	if v := r.URL.Query().Get("v"); v != "" && strings.HasPrefix(f.SHA256, v) && len(v) >= 12 {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if match(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(f.Data())
}
