package settings

import (
	"net/http"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/authn"
	"github.com/neo-stk/neopbx/neopbx-server/console/i18n"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neo-stk/neopbx/neopbx-server/console/serversettings"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/serverzone"
)

// General is Settings › General as the API answers it. Every value
// applies right away.
type General struct {
	ServerName      string `json:"server_name"`
	DefaultLanguage string `json:"default_language"`
	TimeZone        string `json:"time_zone"`
	DefaultFormats  string `json:"default_formats"`
	DefaultClock    string `json:"default_clock"`
}

func (h *handlers) readGeneral(r *http.Request) (General, error) {
	ctx := r.Context()
	g, err := serversettings.Read(ctx, h.d.Store)
	if err != nil {
		return General{}, err
	}
	return General{
		ServerName: g.ServerName, DefaultLanguage: h.d.DefaultLanguage(), TimeZone: serverzone.Name(),
		DefaultFormats: g.DefaultFormats, DefaultClock: g.DefaultClock,
	}, nil
}

func (h *handlers) general(w http.ResponseWriter, r *http.Request) {
	g, err := h.readGeneral(r)
	if err != nil {
		routeutil.Internal(w, r, "general settings", err)
		return
	}
	kit.OK(w, r, g)
}

func (h *handlers) saveGeneral(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ServerName      *string `json:"server_name"`
		DefaultLanguage *string `json:"default_language"`
		TimeZone        *string `json:"time_zone"`
		DefaultFormats  *string `json:"default_formats"`
		DefaultClock    *string `json:"default_clock"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	old, err := h.readGeneral(r)
	if err != nil {
		routeutil.Internal(w, r, "general settings", err)
		return
	}
	next := old
	trim := func(p *string, dst *string) {
		if p != nil {
			*dst = strings.TrimSpace(*p)
		}
	}
	trim(in.ServerName, &next.ServerName)
	trim(in.DefaultLanguage, &next.DefaultLanguage)
	trim(in.TimeZone, &next.TimeZone)
	trim(in.DefaultFormats, &next.DefaultFormats)
	trim(in.DefaultClock, &next.DefaultClock)
	if !serversettings.ValidServerName(next.ServerName) {
		fail(w, r, http.StatusBadRequest, "api_errors.server_name_invalid", "server_name_invalid", kit.Vars{"max": serversettings.MaxServerName})
		return
	}
	if !i18n.Known(next.DefaultLanguage) || !h.d.I18n.Has(next.DefaultLanguage) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.language_invalid", "language_invalid")
		return
	}
	zone, err := serverzone.Load(next.TimeZone)
	if err != nil || next.TimeZone == "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.time_zone_invalid", "time_zone_invalid")
		return
	}
	if !serversettings.ValidFormats(next.DefaultFormats) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.formats_invalid", "formats_invalid")
		return
	}
	if !serversettings.ValidClock(next.DefaultClock) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.clock_invalid", "clock_invalid")
		return
	}
	// Only the values that changed are saved: the others keep following
	// the environment.
	changed := map[string]any{}
	var rows [][2]string
	for _, f := range []struct {
		name, key, old, next string
	}{
		{"server_name", serversettings.KeyServerName, old.ServerName, next.ServerName},
		{"default_language", serversettings.KeyDefaultLanguage, old.DefaultLanguage, next.DefaultLanguage},
		{"time_zone", serversettings.KeyTimeZone, old.TimeZone, next.TimeZone},
		{"default_formats", serversettings.KeyDefaultFormats, old.DefaultFormats, next.DefaultFormats},
		{"default_clock", serversettings.KeyDefaultClock, old.DefaultClock, next.DefaultClock},
	} {
		if f.old != f.next {
			changed[f.name] = f.next
			rows = append(rows, [2]string{f.key, f.next})
		}
	}
	if len(changed) > 0 {
		ctx := r.Context()
		now := h.now()
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			for _, row := range rows {
				if err := setConfig(ctx, tx, row[0], row[1], now); err != nil {
					return err
				}
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.general_changed", TargetType: "settings",
				TargetID: "general", Details: changed})
		})
		if err != nil {
			routeutil.Internal(w, r, "general settings", err)
			return
		}
		h.d.I18n.SetDefault(next.DefaultLanguage)
		serverzone.Set(zone)
		h.changed()
	}
	h.general(w, r)
}
