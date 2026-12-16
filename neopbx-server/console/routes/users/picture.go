package users

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// pictureView is the answer of the picture routes.
type pictureView struct {
	AvatarVersion *string `json:"avatar_version"`
	AvatarSource  string  `json:"avatar_source"`
}

// setPicture serves PUT /api/users/{id}/avatar: an admin who may edit the
// account sets its picture (the image is the body). It counts as the
// person's own: it wins over the provider's until removed.
func (h *handlers) setPicture(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	pic, ok := routeutil.ReadPicture(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var row pictures.Row
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := pictures.Put(ctx, tx, a.ID, pictures.SourceAdmin, pic, "", h.a.Now()); err != nil {
			return err
		}
		var err error
		if row, _, err = pictures.Get(ctx, tx, a.ID); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.picture_set", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"source": pictures.SourceAdmin, "username": a.Username}})
	})
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	h.d.Pictures.Changed(a.ID)
	kit.OK(w, r, pictureView{AvatarVersion: &row.Version, AvatarSource: row.Source})
}

// removePicture serves DELETE /api/users/{id}/avatar.
func (h *handlers) removePicture(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	ctx := r.Context()
	removed := false
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		removed, err = pictures.Remove(ctx, tx, a.ID, h.a.Now())
		if err != nil || !removed {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.picture_removed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"username": a.Username}})
	})
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	if removed {
		h.d.Pictures.Changed(a.ID)
	}
	kit.OK(w, r, pictureView{})
}
