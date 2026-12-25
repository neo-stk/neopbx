package calling

import (
	"errors"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// emergencyChecks is how many dialled strings one person may have read
// in a minute. The web caller asks once for each call it places without a
// microphone; a person dials far fewer.
const emergencyChecks = 60

// emergencyCheckLength is the longest dialled string the check reads: no
// phone dials a longer one, and each code the reading takes off costs it
// another pass over the outside lines. A longer string is none.
const emergencyCheckLength = 80

type emergencyCheckAnswer struct {
	// Emergency says the server places the string as an emergency call
	// when this person dials it from the device.
	Emergency bool `json:"emergency"`
	// Number is the emergency number the call goes to, null for none.
	Number *string `json:"number"`
	// Extension says the string is an extension the person calls with it, and
	// no emergency call: a phone app abroad then calls it instead of a help
	// line of the country it is in (#2692).
	Extension bool `json:"extension"`
}

func (h *handlers) registerEmergencyCheck() {
	d := h.d
	checks := limits.New(limits.Config{
		Name: "emergency_check", WindowMs: time.Minute.Milliseconds(), Max: emergencyChecks,
		KeyKind: "person", Key: func(r *http.Request) string { return routeutil.IDText(authn.From(r).Account.ID) },
		MessageFor: func(r *http.Request) any {
			return map[string]any{"success": false, "error": kit.T(r, "api_errors.emergency_check_rate_limited", nil), "code": "emergency_check_rate_limited"}
		},
	})
	d.Router.Post("/api/emergency/check", h.checkEmergency, d.RequireAuth, checks.Middleware)
}

// checkEmergency says whether the server places a dialled string as an
// emergency call when the person dials it from one of their devices: by
// the engine's own reading (engine.Routing.EmergencyNumber), with the
// outside lines of the person's department and the country of the
// device's site. The web caller asks it before it places a call without a
// microphone (P84a); the server decides, as it does for the call itself.
func (h *handlers) checkEmergency(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number   string `json:"number"`
		DeviceID string `json:"device_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	dir, err := h.s.Directory().Fresh(ctx)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	routing, err := dir.Routing(ctx)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	department := ""
	var dev engine.Device
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if found {
		ext, err := dir.Extension(ctx, routeutil.IDText(x.ID))
		if err != nil {
			routeutil.Internal(w, r, "extension", err)
			return
		}
		department = ext.DepartmentID
		devices, err := dir.Devices(ctx, ext.ID)
		if err != nil {
			routeutil.Internal(w, r, "devices", err)
			return
		}
		known := in.DeviceID == ""
		for _, d := range devices {
			if d.ID == in.DeviceID {
				dev, known = d, true
			}
		}
		if !known {
			kit.FailCode(w, r, http.StatusNotFound, kit.T(r, "api_errors.device_not_found", nil), "device_not_found")
			return
		}
	} else if in.DeviceID != "" {
		kit.FailCode(w, r, http.StatusNotFound, kit.T(r, "api_errors.device_not_found", nil), "device_not_found")
		return
	}
	out := emergencyCheckAnswer{}
	if len(in.Number) <= emergencyCheckLength {
		if n, ok := routing.EmergencyNumber(in.Number, department, dev); ok {
			out.Emergency, out.Number = true, &n
		} else if to, err := dir.ResolveNumber(ctx, in.Number); err == nil && to.Kind == engine.DestinationExtension && found {
			// Another company's extension is none, as for the call itself
			out.Extension = routing.Reaches(department, engine.Ref{Kind: to.Kind, ID: to.ID})
		} else if err != nil && !errors.Is(err, engine.ErrUnknown) {
			routeutil.Internal(w, r, "number", err)
			return
		}
	}
	kit.OK(w, r, out)
}
