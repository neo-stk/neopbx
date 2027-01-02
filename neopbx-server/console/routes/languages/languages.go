// Package languages holds the routes of the console's languages: which
// languages there are, and the texts of one.
package languages

import (
	"net/http"
	"strconv"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/i18n"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
)

type handlers struct{ d *kit.Deps }

// Register adds the group's routes.
func Register(d *kit.Deps) {
	h := &handlers{d: d}
	d.Router.Get("/api/i18n/languages", h.languages)
	d.Router.Get("/api/i18n/strings/{code}", h.strings)
}

type languageList struct {
	Languages []i18n.Language `json:"languages"`
	Default   string          `json:"default"`
}

func (h *handlers) languages(w http.ResponseWriter, r *http.Request) {
	list := h.d.I18n.Loaded()
	if list == nil {
		list = []i18n.Language{}
	}
	kit.OK(w, r, languageList{Languages: list, Default: h.d.DefaultLanguage()})
}

// strings answers GET /api/i18n/strings/{code}: the texts as plain JSON
// with their revision as the ETag. With ?v=<revision> they may be cached
// for a year.
func (h *handlers) strings(w http.ResponseWriter, r *http.Request) {
	body, revision, ok := h.d.I18n.Strings(r.PathValue("code"))
	if !ok {
		msg := kit.T(r, "api_errors.language_not_found", nil)
		if msg == "api_errors.language_not_found" {
			msg = "The server has no texts in this language."
		}
		kit.FailCode(w, r, http.StatusNotFound, msg, "language_not_found")
		return
	}
	head := w.Header()
	head.Set("ETag", strconv.Quote(revision))
	if r.URL.Query().Get("v") == revision {
		head.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		head.Set("Cache-Control", "no-cache")
	}
	httpx.WriteJSONBytes(w, r, http.StatusOK, body)
}
