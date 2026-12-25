package phonebook

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const recentCallerLookup = 24 * time.Hour

func noCallerLookup(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
}

// hasCallWith reports whether the person has or had a call with the number, and with
// onServer that it may have been the emergency service calling back, also when that call
// was handed on or merged into another one: then no lookup provider is asked (#2852).
func (h *handlers) hasCallWith(w http.ResponseWriter, r *http.Request, extension calling.Extension, otherExtID, raw, number string) (found, onServer bool) {
	ctx := r.Context()
	current := routeutil.IDText(extension.ID)
	id := current
	if h.d.PBX != nil {
		person, err := routeutil.Person(r, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "own calls", err)
			return false, false
		}
		calls, err := h.d.PBX.Calls(ctx)
		if err != nil && !errors.Is(err, engine.ErrStopped) && !errors.Is(err, pbx.ErrOff) {
			routeutil.Internal(w, r, "live calls", err)
			return false, false
		}
		matches := func(p engine.Party) bool {
			return p.Number == number || p.Number == raw || p.Extension == raw || (otherExtID != "" && p.ExtensionID == otherExtID)
		}
		for _, c := range calls {
			if c.Monitor != nil || c.State == engine.CallEnded {
				continue
			}
			if id = c.PartOf(person); id == "" {
				id = current
				if !c.OwnPart(person, current, current) {
					// The call of who had the extension before (#2777)
					continue
				}
			}
			if c.From.ExtensionID == id && c.To.ExtensionID != id && matches(c.To) {
				return true, c.CallBack
			}
			if slices.ContainsFunc(c.Parties, func(p engine.Party) bool { return p.ExtensionID == id }) &&
				slices.ContainsFunc(c.Parties, func(p engine.Party) bool { return p.ExtensionID != id && matches(p) }) {
				return true, c.CallBack
			}
			otherMatches := (c.From.ExtensionID != id && matches(c.From)) ||
				(c.Direction != engine.DirectionInbound && c.To.ExtensionID != id && matches(c.To))
			if !otherMatches {
				continue
			}
			if c.To.ExtensionID == id || (c.AnsweredBy != nil && c.AnsweredBy.ExtensionID == id) {
				return true, c.CallBack
			}
			if len(c.Ringing) > 0 {
				ringing := access.Scope{}
				for _, d := range c.Ringing {
					if deviceID, ok := routeutil.ParseID(d); ok {
						ringing.IDs = append(ringing.IDs, deviceID)
					}
				}
				cond, args := ringing.SQL("id")
				var ownDevice bool
				err := h.d.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE extension_id = ? AND `+cond+`)`,
					append([]any{id}, args...)...).Scan(&ownDevice)
				if err != nil {
					routeutil.Internal(w, r, "ringing devices", err)
					return false, false
				}
				if ownDevice {
					return true, c.CallBack
				}
			}
		}
	}
	// The window starts when the person got the extension at the latest:
	// the previous person's calls are not theirs
	from := h.now().Add(-recentCallerLookup)
	if extension.AccountSince != nil && extension.AccountSince.After(from) {
		from = *extension.AccountSince
	}
	var err error
	found, err = calling.RecentCallWith(ctx, h.d.Store, current, otherExtID, raw, number, from)
	if err != nil {
		routeutil.Internal(w, r, "recent calls", err)
		return false, false
	}
	if !found {
		noCallerLookup(w, r)
		return false, false
	}
	onServer, err = calling.RecentCallBackWith(ctx, h.d.Store, current, otherExtID, raw, number, from)
	if err != nil {
		routeutil.Internal(w, r, "recent calls", err)
		return false, false
	}
	return true, onServer
}
