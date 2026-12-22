package shell

import (
	"net/http"
	"sort"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// avatar is one account with a picture in GET /api/users/avatars.
type avatar struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	AvatarVersion string `json:"avatar_version"`
	// ExtensionNumbers are the numbers of the person's extensions the
	// caller sees in its presence directory, so a call screen that knows
	// only a number finds the picture.
	ExtensionNumbers []string `json:"extension_numbers"`
}

// avatars lists the accounts with a profile picture whose name the caller
// sees (routeutil.SeenBy), by id.
func (h *handlers) avatars(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	seen, err := routeutil.SeenBy(ctx, h.d.Store, h.d.Presence, authn.Grants(r))
	if err != nil {
		routeutil.Internal(w, r, "seen", err)
		return
	}
	rows, err := h.d.Store.Query(ctx, `SELECT p.account_id, a.username, p.version FROM account_pictures p
		JOIN accounts a ON a.id = p.account_id WHERE p.version <> '' ORDER BY p.account_id`)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	defer rows.Close()
	items := []avatar{}
	for rows.Next() {
		var id int64
		var e avatar
		if err := rows.Scan(&id, &e.Username, &e.AvatarVersion); err != nil {
			routeutil.Internal(w, r, "list", err)
			return
		}
		if !seen.Has(id) {
			continue
		}
		e.ID = routeutil.IDText(id)
		e.ExtensionNumbers = append([]string{}, seen.Numbers[id]...)
		sort.Strings(e.ExtensionNumbers)
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[avatar]{Items: items, Total: len(items), Limit: len(items), Offset: 0})
}

// avatar serves an account's picture to a caller who sees the person's
// name: size small (96 px) or large (512 px, the default). An address
// that names the picture's version (?v=) may be kept for a year; without
// it, or with an old one, the answer is checked again each time. A person
// the caller may not see answers 404 as one without a picture.
func (h *handlers) avatar(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.avatar_not_found", "avatar_not_found")
	if !ok {
		return
	}
	size := r.URL.Query().Get("size")
	if size != "" && size != "small" && size != "large" {
		routeutil.BadFilter(w, r, "size")
		return
	}
	ctx := r.Context()
	seen, err := routeutil.SeenBy(ctx, h.d.Store, h.d.Presence, authn.Grants(r))
	if err != nil {
		routeutil.Internal(w, r, "seen", err)
		return
	}
	if !seen.Has(id) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.avatar_not_found", "avatar_not_found")
		return
	}
	data, row, found, err := pictures.Data(ctx, h.d.Store, id, size == "small")
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.avatar_not_found", "avatar_not_found")
		return
	}
	etag := `"` + row.Version + "-" + size + `"`
	hd := w.Header()
	if r.URL.Query().Get("v") == row.Version {
		hd.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		hd.Set("Cache-Control", "private, no-cache")
	}
	hd.Set("ETag", etag)
	hd.Set("Vary", "Cookie, Authorization")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	hd.Set("Content-Type", row.ContentType)
	hd.Set("Content-Length", strconv.Itoa(len(data)))
	hd.Set("Content-Disposition", "inline")
	_, _ = w.Write(data)
}
