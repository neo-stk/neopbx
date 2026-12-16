package identity

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"io"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type providerIconView struct {
	IconSet bool   `json:"icon_set"`
	IconURL string `json:"icon_url"`
}

func iconView(id int64, version string) providerIconView {
	return providerIconView{IconSet: version != "", IconURL: iconURL("/api/settings/oidc/providers/", id, version)}
}

func iconURL(prefix string, id int64, version string) string {
	if version == "" {
		return ""
	}
	return prefix + routeutil.IDText(id) + "/icon?v=" + version
}

func (h *handlers) setIcon(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.provider_not_found", "provider_not_found")
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, identity.MaxIconBytes))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			settingError(w, r, identity.ErrIconTooLarge)
		} else {
			settingError(w, r, identity.ErrIconInvalid)
		}
		return
	}
	ctx := r.Context()
	var version string
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		version, err = identity.SetProviderIcon(ctx, tx, signinsettings.ProofOf(r), id, data, h.id.Now())
		if err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action: "oidc_provider.icon_set", TargetType: "oidc_provider", TargetID: routeutil.IDText(id),
		})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "set provider icon", err)
		}
		return
	}
	kit.OK(w, r, iconView(id, version))
}

func (h *handlers) removeIcon(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.provider_not_found", "provider_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := identity.RemoveProviderIcon(ctx, tx, signinsettings.ProofOf(r), id, h.id.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{
			Action: "oidc_provider.icon_removed", TargetType: "oidc_provider", TargetID: routeutil.IDText(id),
		})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "remove provider icon", err)
		}
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) getIcon(public bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := routeutil.ID(w, r, "id", "api_errors.icon_not_found", "icon_not_found")
		if !ok {
			return
		}
		icon, found, err := identity.GetProviderIcon(r.Context(), h.d.Store, id, public)
		if err != nil {
			routeutil.Internal(w, r, "get provider icon", err)
			return
		}
		version := r.URL.Query().Get("v")
		if !found || (version != "" && version != icon.SHA256) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.icon_not_found", "icon_not_found")
			return
		}
		ext := map[string]string{"image/svg+xml": "svg", "image/png": "png", "image/webp": "webp"}[icon.ContentType]
		headers := w.Header()
		headers.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		headers.Set("Content-Disposition", `inline; filename="provider-icon.`+ext+`"`)
		headers.Set("ETag", `"`+icon.SHA256+`"`)
		if public && version != "" {
			headers.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		httpx.WriteBody(w, r, http.StatusOK, icon.ContentType, icon.Data)
	}
}
