package sysadmin

import (
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// parameters answers GET /api/system/parameters: every documented setting
// with its value, where it comes from and whether a change needs a
// restart. The text is in the reader's language. ?q= matches part of the
// name, the saved key or the text, the English one too; ?source= keeps one
// source. It reads the configuration of this start and
// the settings saved now, so a saved value the server has not read yet
// shows as saved.
func (h *handlers) parameters(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	source := r.URL.Query().Get("source")
	switch source {
	case "", config.SourceSaved, config.SourceEnvironment, config.SourceDefault:
	default:
		routeutil.BadFilter(w, r, "source")
		return
	}
	if len(q) > 100 {
		routeutil.BadFilter(w, r, "q")
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 200, 500)
	if !ok {
		return
	}
	saved, err := h.d.Store.AllConfig(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "parameters", err)
		return
	}
	var match []config.Parameter
	for _, p := range h.d.Config.Parameters(saved) {
		if source != "" && p.Source != source {
			continue
		}
		english, key := p.About, config.TextKey(p.Name)
		if text := kit.T(r, key, nil); text != key {
			p.About = text
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.SavedKey+" "+english+" "+p.About), q) {
			continue
		}
		match = append(match, p)
	}
	page := []config.Parameter{}
	for i, p := range match {
		if i >= offset && len(page) < limit {
			page = append(page, p)
		}
	}
	kit.OK(w, r, kit.Page[config.Parameter]{Items: page, Total: len(match), Limit: limit, Offset: offset})
}
