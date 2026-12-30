package presence

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// Account-level favourites belong to the signed-in account and work
// without a web device, while staying in step with the person's web
// device BLF keys when a web device exists:
//
//   - GET /api/me/favourites: any signed-in account but a scoped token
//     (403 token_not_for_self), no extra permission. Returns only favourites whose target extension the signed-in account
//     may currently see in presence (world.SeenBy(grants)).
//   - PUT /api/me/favourites: as GET.
//     Every target extension must be visible to the signed-in account in
//     presence; hidden extensions answer 400 key_target_hidden. Syncs the
//     person's web device BLF keys when a web device exists.

type favouritesView struct {
	Max   int                  `json:"max"`
	Items []presence.Favourite `json:"items"`
}

type favouriteInput struct {
	ExtensionID string `json:"extension_id"`
	Label       string `json:"label"`
}

func (h *handlers) favourites(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.unauthorized", "unauthorized")
		return
	}
	// The favourites are the keys of the person's web caller and fall back
	// to them: a scoped token has no extension of its own (#1051)
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	h.answerFavourites(w, r, p.Account.ID)
}

func (h *handlers) answerFavourites(w http.ResponseWriter, r *http.Request, accountID int64) {
	ctx := r.Context()
	world, err := h.s.FreshWorld(ctx)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	items, err := presence.Favourites(ctx, h.d.Store, accountID)
	if err != nil {
		routeutil.Internal(w, r, "list favourites", err)
		return
	}
	if len(items) == 0 {
		if x, found, err := calling.ExtensionOfAccount(ctx, h.d.Store, accountID); err == nil && found {
			webItems, err := presence.FavouritesFromWebDevice(ctx, h.d.Store, x.ID)
			if err != nil {
				routeutil.Internal(w, r, "list web favourites", err)
				return
			}
			items = webItems
		}
	}
	seen := world.SeenBy(authn.Grants(r))
	visible := make([]presence.Favourite, 0, len(items))
	for _, f := range items {
		x, ok := world.Extensions[f.ExtensionID]
		if !ok || !seen.Contains(x.DepartmentID) {
			continue
		}
		f.Position = len(visible) + 1
		visible = append(visible, f)
	}
	kit.OK(w, r, favouritesView{Max: presence.MaxKeys, Items: visible})
}

func (h *handlers) setFavourites(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.unauthorized", "unauthorized")
		return
	}
	// The favourites become the keys of the person's web caller: a scoped
	// token does not set them (#354, #1051)
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	var in struct {
		Items []favouriteInput `json:"items"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Items == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	ctx := r.Context()
	world, err := h.s.FreshWorld(ctx)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	seen := world.SeenBy(authn.Grants(r))
	raw := make([]presence.Favourite, len(in.Items))
	for i, it := range in.Items {
		id, ok := routeutil.ParseID(it.ExtensionID)
		if !ok {
			fail(w, r, "", presence.ErrKeyTargetHidden)
			return
		}
		raw[i] = presence.Favourite{ExtensionID: id, Label: it.Label}
	}
	checked, err := presence.CheckFavourites(raw, func(id int64) bool {
		x, ok := world.Extensions[id]
		return ok && seen.Contains(x.DepartmentID)
	})
	if err != nil {
		fail(w, r, "", err)
		return
	}
	ext, hasExt, err := calling.ExtensionOfAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	var webChanged bool
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		targets := map[int64]int64{}
		if hasExt {
			targets[ext.ID] = ext.DepartmentID
		}
		for _, f := range checked {
			targets[f.ExtensionID] = world.Extensions[f.ExtensionID].DepartmentID
		}
		if there, err := presence.HoldTargets(ctx, tx, targets); err != nil {
			return err
		} else if !there {
			return presence.ErrKeyTargetHidden
		}
		if hasExt {
			var err error
			if webChanged, err = presence.SyncFavouritesToWebDevices(ctx, tx, ext.ID, checked); err != nil {
				return err
			}
		}
		if err := presence.SetFavourites(ctx, tx, p.Account.ID, checked); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action:     "account.favourites_updated",
			TargetType: "account",
			TargetID:   routeutil.IDText(p.Account.ID),
			Details:    map[string]any{"entries": len(checked)},
		})
	}); err != nil {
		fail(w, r, "save favourites", err)
		return
	}
	if webChanged {
		h.d.Calling.Changed()
		h.tellSharedPhone(r, ext.ID)
	}
	h.answerFavourites(w, r, p.Account.ID)
}

// tellSharedPhone tells the shared phone an extension is logged in at that
// the person's keys changed: their web caller's are what it shows.
func (h *handlers) tellSharedPhone(r *http.Request, extension int64) {
	if h.d.KeysChanged == nil {
		return
	}
	var device int64
	if err := h.d.Store.QueryRow(r.Context(), `SELECT device_id FROM hotdesk_devices WHERE extension_id = ?`, extension).Scan(&device); err == nil {
		h.d.KeysChanged(r, device)
	}
}
