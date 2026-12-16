package me

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// PictureView is the answer of the picture routes: the picture's version
// and where it came from, both null and "" without one.
type PictureView struct {
	AvatarVersion *string `json:"avatar_version"`
	AvatarSource  string  `json:"avatar_source"`
}

// PictureViewOf is the view of a picture row.
func PictureViewOf(row pictures.Row) PictureView {
	if row.Version == "" {
		return PictureView{}
	}
	return PictureView{AvatarVersion: &row.Version, AvatarSource: row.Source}
}

// setPicture serves PUT /api/me/avatar: the image is the body. The
// person's own picture wins over the sign-in provider's and the
// directory's until they remove it.
func (h *handlers) setPicture(w http.ResponseWriter, r *http.Request) {
	pic, ok := routeutil.ReadPicture(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	id := authn.From(r).Account.ID
	var row pictures.Row
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := pictures.Put(ctx, tx, id, pictures.SourceUpload, pic, "", h.a.Now()); err != nil {
			return err
		}
		var err error
		if row, _, err = pictures.Get(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "account.picture_set", TargetType: "account",
			TargetID: routeutil.IDText(id), Details: map[string]any{"source": pictures.SourceUpload}})
	})
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	h.d.Pictures.Changed(id)
	kit.OK(w, r, PictureViewOf(row))
}

// removePicture serves DELETE /api/me/avatar. A picture from the sign-in
// provider or the directory is not taken again until it changes there.
func (h *handlers) removePicture(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := authn.From(r).Account.ID
	removed := false
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		removed, err = pictures.Remove(ctx, tx, id, h.a.Now())
		if err != nil || !removed {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "account.picture_removed", TargetType: "account",
			TargetID: routeutil.IDText(id)})
	})
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	if removed {
		h.d.Pictures.Changed(id)
	}
	kit.OK(w, r, PictureView{})
}
