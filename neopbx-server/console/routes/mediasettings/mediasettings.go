// Package mediasettings holds the routes of the media settings
// (docs/media.md): codecs, SRTP, TLS, DTMF and NAT handling per device
// kind, for trunks and per device or trunk, STUN, TURN and the ICE
// candidates, and the tone zone; and the ICE servers a web caller uses.
// Reading and changing them needs server.config; a browser session proves
// the password again before a change, an API token does not (decision
// P26). The ICE servers are for every signed-in account.
package mediasettings

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
)

// Permission is what the settings need.
const Permission = "server.config"

// TURNCredentialTTL is how long the TURN credentials a web caller gets
// last.
const TURNCredentialTTL = 24 * time.Hour

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	now func() time.Time
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, a: a, now: time.Now}
	need := d.RequirePermission(Permission)
	step := a.StepUpForSessions
	d.Router.Get("/api/media/settings", h.get, need)
	d.Router.Patch("/api/media/settings", h.save, need, step)
	d.Router.Get("/api/media/overrides", h.overrides, need)
	d.Router.Put("/api/media/devices/{id}", h.setDevice, need, step)
	d.Router.Delete("/api/media/devices/{id}", h.removeDevice, need, step)
	d.Router.Put("/api/media/trunks/{id}", h.setTrunk, need, step)
	d.Router.Delete("/api/media/trunks/{id}", h.removeTrunk, need, step)
	d.Router.Get("/api/media/ice-servers", h.iceServers, d.RequireAuth)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		vars := kit.Vars{}
		for k, v := range p.Vars {
			vars[k] = v
		}
		kit.FailCode(w, r, p.Status, kit.T(r, "api_errors."+p.Code, vars), p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// ToneZone is a tone zone as the settings list them.
type ToneZone struct {
	Zone        string `json:"zone"`
	Description string `json:"description"`
	Dial        string `json:"dial"`
	Ring        string `json:"ring"`
	Busy        string `json:"busy"`
}

// Warning is a combination devices or trunks often cannot do.
type Warning struct {
	Target  string `json:"target"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Held is a device or trunk held to emergency calls, with why.
type Held struct {
	mediaconf.Held
	Message string `json:"message"`
}

// Answer is the settings as the routes answer them.
type Answer struct {
	// Kinds is the effective profile of each target, Defaults the
	// built-in one.
	Kinds             map[string]mediaconf.Profile `json:"kinds"`
	Defaults          map[string]mediaconf.Profile `json:"defaults"`
	Codecs            []mediaconf.Codec            `json:"codecs"`
	DTMFModes         []string                     `json:"dtmf_modes"`
	STUNServer        string                       `json:"stun_server"`
	TURNServer        string                       `json:"turn_server"`
	TURNUsername      string                       `json:"turn_username"`
	HasTURNPassword   bool                         `json:"has_turn_password"`
	HasTURNSecret     bool                         `json:"has_turn_secret"`
	TURNTransports    []string                     `json:"turn_transports"`
	TURNTLSServer     string                       `json:"turn_tls_server"`
	ICEHostCandidates []mediaconf.ICEHostCandidate `json:"ice_host_candidates"`
	// ToneZone is the chosen zone, "" while the zone follows the server's
	// country; ToneZoneInUse the zone Asterisk plays.
	ToneZone      string     `json:"tone_zone"`
	ToneZoneInUse string     `json:"tone_zone_in_use"`
	ToneZones     []ToneZone `json:"tone_zones"`
	Warnings      []Warning  `json:"warnings"`
	Held          []Held     `json:"held"`
}

func (h *handlers) answer(r *http.Request, s mediaconf.Settings) (Answer, error) {
	ctx := r.Context()
	a := Answer{Kinds: map[string]mediaconf.Profile{}, Defaults: mediaconf.Defaults(), Codecs: mediaconf.Codecs,
		DTMFModes: mediaconf.DTMFModes, STUNServer: s.STUNServer, TURNServer: s.TURNServer, TURNUsername: s.TURNUsername,
		HasTURNPassword: s.TURNPassword != "", HasTURNSecret: s.TURNSecret != "", TURNTransports: s.Transports(),
		TURNTLSServer: s.TURNTLSServer, ICEHostCandidates: s.ICEHostCandidates,
		ToneZone: s.ToneZone, ToneZoneInUse: mediaconf.ToneZone(ctx, h.d.Store, s), Warnings: []Warning{}, Held: []Held{}}
	if a.ICEHostCandidates == nil {
		a.ICEHostCandidates = []mediaconf.ICEHostCandidate{}
	}
	for _, t := range mediaconf.Targets {
		p := s.Profile(t)
		if p.Codecs == nil {
			p.Codecs = []string{}
		}
		a.Kinds[t] = p
		for _, w := range mediaconf.Warnings(t, p) {
			a.Warnings = append(a.Warnings, Warning{Target: w.Target, Code: w.Code, Message: kit.T(r, "server.media.warning."+w.Code, nil)})
		}
	}
	for _, z := range astconf.ToneZones() {
		info, _ := astconf.ToneZoneInfo(z)
		a.ToneZones = append(a.ToneZones, ToneZone{Zone: z, Description: info.Description, Dial: info.Dial, Ring: info.Ring, Busy: info.Busy})
	}
	held, err := mediaconf.HeldNow(ctx, h.d.Store, s)
	if err != nil {
		return a, err
	}
	for _, x := range held {
		a.Held = append(a.Held, Held{Held: x, Message: kit.T(r, "server.media.held."+x.Reason, nil)})
	}
	return a, nil
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	s, err := mediaconf.Load(r.Context(), h.d.Store, h.d.Calling)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	a, err := h.answer(r, s)
	if err != nil {
		routeutil.Internal(w, r, "answer", err)
		return
	}
	kit.OK(w, r, a)
}

// settingsIn is what a save may set; a member left out keeps its value. A
// password or secret of "" removes it.
type settingsIn struct {
	Kinds             map[string]mediaconf.Profile  `json:"kinds"`
	STUNServer        *string                       `json:"stun_server"`
	TURNServer        *string                       `json:"turn_server"`
	TURNUsername      *string                       `json:"turn_username"`
	TURNPassword      *string                       `json:"turn_password"`
	TURNSecret        *string                       `json:"turn_secret"`
	TURNTransports    *[]string                     `json:"turn_transports"`
	TURNTLSServer     *string                       `json:"turn_tls_server"`
	ICEHostCandidates *[]mediaconf.ICEHostCandidate `json:"ice_host_candidates"`
	ToneZone          *string                       `json:"tone_zone"`
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	var saved mediaconf.Settings
	phones := routeutil.PhoneEndpointsOf(h.d)
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := phones.Before(ctx, tx); err != nil {
			return err
		}
		s, err := mediaconf.Load(ctx, tx, h.d.Calling)
		if err != nil {
			return err
		}
		var changed []string
		for target, p := range in.Kinds {
			if !slices.Contains(mediaconf.Targets, target) {
				return mediaconf.ErrTarget
			}
			s.Kinds[target] = p
			changed = append(changed, "kinds."+target)
		}
		str := func(name string, dst *string, v *string) {
			if v != nil && *v != *dst {
				*dst = *v
				changed = append(changed, name)
			}
		}
		str("stun_server", &s.STUNServer, in.STUNServer)
		str("turn_server", &s.TURNServer, in.TURNServer)
		str("turn_username", &s.TURNUsername, in.TURNUsername)
		str("turn_password", &s.TURNPassword, in.TURNPassword)
		str("turn_secret", &s.TURNSecret, in.TURNSecret)
		str("turn_tls_server", &s.TURNTLSServer, in.TURNTLSServer)
		str("tone_zone", &s.ToneZone, in.ToneZone)
		if in.TURNTransports != nil && !slices.Equal(*in.TURNTransports, s.Transports()) {
			s.TURNTransports = slices.Clone(*in.TURNTransports)
			if s.TURNTransports == nil {
				s.TURNTransports = []string{}
			}
			changed = append(changed, "turn_transports")
		}
		if in.ICEHostCandidates != nil {
			s.ICEHostCandidates = *in.ICEHostCandidates
			changed = append(changed, "ice_host_candidates")
		}
		slices.Sort(changed)
		if err := mediaconf.Save(ctx, tx, h.d.Calling, s); err != nil {
			return err
		}
		saved = s
		if err := phones.After(ctx, tx); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "media.settings_updated", TargetType: "settings", TargetID: "media",
			Details: map[string]any{"changed": changed}})
	}); err != nil {
		fail(w, r, "save", err)
		return
	}
	h.d.Calling.Changed()
	phones.Resync(r, h.d)
	a, err := h.answer(r, saved)
	if err != nil {
		routeutil.Internal(w, r, "answer", err)
		return
	}
	kit.OK(w, r, a)
}

// overridePage is the list of overrides.
type overridePage = kit.Page[mediaconf.Override]

func (h *handlers) overrides(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	list, err := mediaconf.Overrides(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	total := len(list)
	offset = min(offset, total)
	kit.OK(w, r, overridePage{Items: list[offset:min(offset+limit, total)], Total: total, Limit: limit, Offset: offset})
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", mediaconf.ErrNotFound)
		return 0, false
	}
	return id, true
}

func (h *handlers) setOverride(w http.ResponseWriter, r *http.Request, target string) {
	var in mediaconf.Profile
	if !kit.Bind(w, r, &in) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if in.IsZero() {
		// Removing an override is DELETE.
		fail(w, r, "", mediaconf.ErrEmpty)
		return
	}
	ctx := r.Context()
	phones := routeutil.PhoneEndpointsOf(h.d)
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := phones.Before(ctx, tx); err != nil {
			return err
		}
		if err := mediaconf.SetOverride(ctx, tx, target, id, in); err != nil {
			return err
		}
		if err := phones.After(ctx, tx); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "media.override_set", TargetType: target, TargetID: strconv.FormatInt(id, 10),
			Details: map[string]any{"codecs": in.Codecs, "srtp": in.SRTP, "tls": in.TLS, "dtmf": in.DTMF, "nat": in.NAT}})
	}); err != nil {
		fail(w, r, "save", err)
		return
	}
	h.d.Calling.Changed()
	phones.Resync(r, h.d)
	o, err := mediaconf.GetOverride(ctx, h.d.Store, target, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, o)
}

func (h *handlers) removeOverride(w http.ResponseWriter, r *http.Request, target string) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	phones := routeutil.PhoneEndpointsOf(h.d)
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := phones.Before(ctx, tx); err != nil {
			return err
		}
		if err := mediaconf.DeleteOverride(ctx, tx, target, id); err != nil {
			return err
		}
		if err := phones.After(ctx, tx); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "media.override_removed", TargetType: target, TargetID: strconv.FormatInt(id, 10)})
	}); err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.d.Calling.Changed()
	phones.Resync(r, h.d)
	kit.OK(w, r, nil)
}

func (h *handlers) setDevice(w http.ResponseWriter, r *http.Request) {
	h.setOverride(w, r, mediaconf.OverrideDevice)
}
func (h *handlers) setTrunk(w http.ResponseWriter, r *http.Request) {
	h.setOverride(w, r, mediaconf.OverrideTrunk)
}
func (h *handlers) removeDevice(w http.ResponseWriter, r *http.Request) {
	h.removeOverride(w, r, mediaconf.OverrideDevice)
}
func (h *handlers) removeTrunk(w http.ResponseWriter, r *http.Request) {
	h.removeOverride(w, r, mediaconf.OverrideTrunk)
}

// ICEServer is one entry of a browser's RTCConfiguration.iceServers.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// ICEServers is the answer of GET /api/media/ice-servers: the entries for
// RTCConfiguration.iceServers (and the phone apps' WebRTC), and when the
// TURN credentials in them end; null without TURN.
type ICEServers struct {
	ICEServers []ICEServer `json:"ice_servers"`
	ExpiresAt  *httpx.Time `json:"expires_at"`
}

// TURNCredential makes the credentials of the TURN REST scheme coturn
// follows with a shared secret (use-auth-secret): the user is the end as
// Unix time and the account, the password the base64 of its HMAC-SHA1
// under the secret.
func TURNCredential(secret, account string, until time.Time) (user, password string) {
	user = strconv.FormatInt(until.Unix(), 10) + ":" + account
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(user))
	return user, base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (h *handlers) iceServers(w http.ResponseWriter, r *http.Request) {
	s, err := mediaconf.Load(r.Context(), h.d.Store, h.d.Calling)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	out := ICEServers{ICEServers: []ICEServer{}}
	if s.STUNServer != "" {
		out.ICEServers = append(out.ICEServers, ICEServer{URLs: []string{"stun:" + s.STUNServer}})
	}
	// A web caller or app gets TURN only with the shared secret:
	// credentials of its own that end in a day, for each way to reach the
	// relay (UDP, TCP, TLS). Asterisk's own TURN account is never handed
	// out.
	if urls := s.TURNURLs(); len(urls) > 0 && s.TURNSecret != "" {
		account := "anonymous"
		if who := kit.Who(r); who != nil {
			account = strconv.FormatInt(who.UserID, 10)
		}
		until := h.now().Add(TURNCredentialTTL).Truncate(time.Second)
		user, password := TURNCredential(s.TURNSecret, account, until)
		out.ICEServers = append(out.ICEServers, ICEServer{URLs: urls, Username: user, Credential: password})
		at := httpx.TimeOf(until)
		out.ExpiresAt = &at
	}
	kit.OK(w, r, out)
}
