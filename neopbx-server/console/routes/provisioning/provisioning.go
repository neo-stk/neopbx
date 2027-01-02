// Package provisioning holds the routes of desk phone provisioning: the
// files phones fetch, and the admin API of phones, models and settings.
// The engine is package provisioning at the module's top; this package
// only reads requests, checks permissions and writes the audit log.
package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// The saved settings: one JSON value each (docs/provisioning.md).
const (
	keySettings   = "provisioning.settings"
	keyYealinkRPS = "provisioning.yealink_rps"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	svc *prov.Service
	// logins counts the SIP logins a phone's URL and window hand out
	// (decision P98)
	logins *siplogins.Limits
}

// NewService makes the provisioning engine for the server: the store the
// server has for phones (MemoryStore until the phone tables exist), tokens
// from the server's secret, the settings from server_config, NOTIFY through
// Asterisk and the audit log.
func NewService(d *kit.Deps, store prov.Store, secret string, sealer *auth.Sealer) (*prov.Service, error) {
	svc, err := prov.NewService(store, prov.NewTokens(secret), nil)
	if err != nil {
		return nil, err
	}
	svc.Settings = func(ctx context.Context) (prov.Settings, error) { return loadSettings(ctx, d) }
	if d.I18n != nil {
		svc.Text = func(lang, key string, vars map[string]any) string { return d.I18n.T(lang, key, vars) }
	}
	if d.Certs != nil {
		svc.Trust = d.Certs.Trust
	}
	if d.PBX != nil {
		svc.Notifier = pbxNotifier{d.PBX}
		svc.Contacts = d.PBX
	}
	svc.Redirector = func(ctx context.Context, service string) (prov.Redirector, error) {
		return redirector(ctx, d, sealer, service)
	}
	svc.Audit = func(ctx context.Context, e prov.AuditEvent) { auditFetch(ctx, d, e) }
	return svc, nil
}

type pbxNotifier struct{ s *link.Service }

func (n pbxNotifier) Notify(ctx context.Context, notifyType, endpoint string) error {
	return n.s.SendNotify(ctx, notifyType, endpoint)
}

// auditFetch writes a phone's fetch into the audit log. The actions are
// spelled out at each call.
func auditFetch(ctx context.Context, d *kit.Deps, e prov.AuditEvent) {
	if d.Store == nil {
		return
	}
	actor := auditlog.Actor{Name: "phone", Via: auditlog.ViaSystem, IP: e.Address}
	var err error
	switch e.Action {
	case "phone.config_fetched":
		err = auditlog.Write(ctx, d.Store, actor, auditlog.Entry{Action: "phone.config_fetched", TargetType: "phone",
			TargetID: e.PhoneID, DepartmentID: e.DepartmentID, Details: e.Details})
	case "phone.config_refused":
		err = auditlog.Write(ctx, d.Store, actor, auditlog.Entry{Action: "phone.config_refused", TargetType: "phone",
			TargetID: e.PhoneID, DepartmentID: e.DepartmentID, Details: e.Details})
	case "provisioning.address_locked":
		err = auditlog.Write(ctx, d.Store, actor, auditlog.Entry{Action: "provisioning.address_locked", TargetType: "address",
			TargetID: e.Address, Details: e.Details})
	}
	if err != nil {
		logging.Logf("provisioning", "ERROR: %v", err)
	}
}

// Register adds the group's routes. The phone-facing routes need no
// sign-in: the phone's URL, its user agent and its certificate are its
// proof (docs/provisioning.md).
func Register(d *kit.Deps, a *authn.Service, svc *prov.Service) {
	h := &handlers{d: d, a: a, svc: svc, logins: siplogins.For(d)}
	d.TellPhones = h.tellPhones
	d.ResyncPhones = h.resyncPhones
	d.KeysChanged = h.keysChanged
	d.PhoneAuthority, d.PhonesLacking = h.phoneAuthority, h.phonesLacking
	d.EndingMakerAuthorities = h.endingMakerAuthorities
	d.PhoneCertificatesRequired = h.certificatesRequired
	if d.Certs != nil {
		// From here on a certificate phones would refuse waits for them
		d.Certs.SetPhones(phonesAndCertificates{svc})
	}
	d.DoorChanged = h.doorChanged
	d.SharedBases = nil
	for _, v := range svc.Catalog.Vendors() {
		for _, m := range v.Models {
			if m.SharesSIPSettings() {
				d.SharedBases = append(d.SharedBases, m.ID)
			}
		}
	}
	// A phone moves with its device's endpoint once Asterisk took a
	// configuration in which SIP over TLS came on or went off, and after
	// an update that moved it (#2573)
	if of, ok := svc.Store.(oldFiles); ok && d.Calling != nil {
		d.Calling.OnOffer(func(o astconf.Offer) { h.tellOldFiles(of, o) })
	}
	d.Router.Get(prov.URLPrefix+"{id}/{token}/{file}", h.phoneFile)
	d.Router.Get(prov.URLPrefix+prov.MACFolder+"/{file}", h.phoneFile)
	// A Snom phone asks for its phonebook with POST
	d.Router.Post(prov.URLPrefix+"{id}/{token}/{file}", h.phonebookByPost, kit.MachineCall)

	view, edit := d.RequirePermission("device.view"), d.RequirePermission("device.edit")
	d.Router.Get("/api/provisioning/vendors", h.vendors, view)
	d.Router.Get("/api/provisioning/models", h.models, view)
	d.Router.Get("/api/provisioning/models/{id}", h.model, view)
	d.Router.Get("/api/provisioning/fetches", h.allFetches, view)
	d.Router.Get("/api/provisioning/discovered", h.discovered, view)
	d.Router.Get("/api/provisioning/settings", h.settings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/provisioning/settings", h.saveSettings, d.RequirePermission("server.config"), a.StepUpForSessions)

	d.Router.Get("/api/desk-phones", h.deskPhones, view)
	d.Router.Get("/api/phones", h.list, view)
	d.Router.Post("/api/phones", h.create, edit)
	d.Router.Get("/api/phones/{id}", h.get, view)
	d.Router.Patch("/api/phones/{id}", h.update, edit)
	d.Router.Delete("/api/phones/{id}", h.remove, edit)
	d.Router.Put("/api/phones/{id}/handsets/{slot}", h.setHandset, edit)
	d.Router.Delete("/api/phones/{id}/handsets/{slot}", h.removeHandset, edit)
	// The URL opens the phone's files like a password: a browser session
	// shows it only after a step-up (P26); a token with device.edit may.
	// A rotation answers the new URL with the same secrets
	d.Router.Get("/api/phones/{id}/provisioning", h.provisioning, edit, a.StepUpForSessions)
	d.Router.Get("/api/phones/{id}/provisioning/qr", h.qr, edit, a.StepUpForSessions)
	d.Router.Post("/api/phones/{id}/provisioning/rotate", h.rotate, edit, a.StepUpForSessions)
	d.Router.Post("/api/phones/{id}/provisioning/reset-certificate", h.resetCertificate, d.RequirePermission("server.config"), edit, a.StepUpForSessions)
	// An open window lets the MAC path hand out the URL (#579)
	d.Router.Post("/api/phones/{id}/provisioning/window", h.window, edit, a.StepUpForSessions)
	d.Router.Get("/api/phones/{id}/config", h.config, edit)
	d.Router.Post("/api/phones/{id}/resync", h.resync, edit)
	d.Router.Post("/api/phones/{id}/reboot", h.reboot, edit)
	// It opens the window too
	d.Router.Post("/api/phones/{id}/redirect", h.redirect, edit, a.StepUpForSessions)
	d.Router.Delete("/api/phones/{id}/redirect", h.unredirect, edit)
	d.Router.Get("/api/phones/{id}/fetches", h.fetches, view)
	if d.Jobs != nil {
		d.Job("provisioning-pnp", func(ctx context.Context) { runPnP(ctx, svc) })
		d.Job("shared-phones", h.runSharedPhones)
		d.Job("phones-waiting", h.runWaiting)
	}
}

// runPnP listens for SIP PnP while the setting is on, and follows changes
// of the setting within half a minute.
func runPnP(ctx context.Context, svc *prov.Service) {
	var stop context.CancelFunc
	listening, iface, lastErr := false, "", ""
	// ended is closed when the listener stopped by itself
	var ended chan struct{}
	check := func() {
		set, err := svc.Settings(ctx)
		want := err == nil && set.PnP
		select {
		case <-ended:
			// It is opened again below
			stop()
			listening, ended = false, nil
		default:
		}
		if listening && (!want || set.PnPInterface != iface) {
			stop()
			listening = false
			logging.Logf("provisioning", "SIP PnP stopped")
		}
		if !want {
			svc.PnP.SetState(prov.PnPOff)
		}
		if !want || listening {
			return
		}
		in, out, err := prov.ListenPnP(set.PnPInterface)
		if err != nil {
			svc.PnP.SetState(prov.PnPBlocked)
			if err.Error() != lastErr {
				logging.Logf("provisioning", "WARN: SIP PnP cannot listen on %s: %v", prov.PnPGroup, err)
				lastErr = err.Error()
			}
			return
		}
		lastErr = ""
		var c context.Context
		c, stop = context.WithCancel(ctx)
		listening, iface = true, set.PnPInterface
		over := make(chan struct{})
		ended = over
		svc.PnP.SetState(prov.PnPListening)
		logging.Logf("provisioning", "SIP PnP answers on %s", prov.PnPGroup)
		go func() {
			defer close(over)
			defer out.Close()
			if err := svc.PnP.Serve(c, in, out); err != nil {
				logging.Logf("provisioning", "WARN: SIP PnP: %v", err)
			}
		}()
	}
	check()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
			}
			return
		case <-tick.C:
			check()
		}
	}
}

func (h *handlers) phoneFile(w http.ResponseWriter, r *http.Request) {
	h.svc.ServePhone(w, r, prov.RequestOf(r, kit.ClientIP(r), kit.Secure(r)))
}

// phonebookByPost answers a phone that asks for its phonebook with POST. Every
// other file is asked for with GET.
func (h *handlers) phonebookByPost(w http.ResponseWriter, r *http.Request) {
	if !prov.IsPhonebookFile(r.PathValue("file")) {
		http.NotFound(w, r)
		return
	}
	h.phoneFile(w, r)
}

// loadSettings reads the saved provisioning settings over the server's
// own: the SIP ports, the time zone, the language, the time servers and
// the country.
func loadSettings(ctx context.Context, d *kit.Deps) (prov.Settings, error) {
	set := prov.DefaultSettings()
	if d.Store == nil {
		return set, nil
	}
	saved, err := d.Store.AllConfig(ctx)
	if err != nil {
		return set, err
	}
	// The server's settings with the saved values over its environment,
	// as the start read them
	var cfg *config.Config
	if d.Config != nil {
		cfg, _ = d.Config.Reload(saved)
	} else {
		cfg, _ = config.Load(os.Getenv, saved)
	}
	if cfg != nil {
		set.SIPPort, set.SIPTLSPort = cfg.SIPPort, cfg.SIPTLSPort
		if cfg.TimeZone != nil {
			set.TimeZone = cfg.TimeZone.String()
		}
		if cfg.DefaultLanguage != "" {
			set.Language = cfg.DefaultLanguage
		}
		set.NTPServers = append([]string(nil), cfg.NTPServers...)
		set.LocalNetworks = append([]string(nil), cfg.LocalNetworks...)
		// With the phones' own HTTPS listener and a public host, phones
		// reach the server there unless an admin sets another address
		if cfg.ProvisioningPort > 0 && cfg.PublicHost != "" {
			set.DefaultBaseURL = "https://" + net.JoinHostPort(cfg.PublicHost, strconv.Itoa(cfg.ProvisioningPort))
		}
	}
	// Phones play the tones of the server's country unless an admin
	// picks another.
	if c := saved[calling.KeyCountry]; c != "" {
		set.Country = c
	}
	if raw := saved[keySettings]; raw != "" {
		var s savedSettings
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			logging.Logf("provisioning", "WARN: the saved provisioning settings do not read: %v", err)
		} else {
			s.apply(&set)
		}
	}
	set.OwnHTTPS = cfg != nil && ownHTTPS(cfg, set.Base())
	return set, nil
}

// ownHTTPS reports whether an address for phones is one of the server's own
// HTTPS listeners. Behind a reverse proxy the server's plain port answers, and
// phones see the proxy's certificate.
func ownHTTPS(cfg *config.Config, base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" {
		return false
	}
	port := 443
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	return cfg.HTTPS && port == cfg.HTTPSPort || cfg.ProvisioningPort > 0 && port == cfg.ProvisioningPort
}

// savedSettings are the settings an admin changes, as saved and as the API
// answers them.
type savedSettings struct {
	BaseURL            string `json:"base_url"`
	SIPHost            string `json:"sip_host"`
	Transport          string `json:"transport"`
	TLSMinVersion      string `json:"tls_min_version"`
	RegisterSeconds    int    `json:"register_seconds"`
	Country            string `json:"country"`
	FirstContact       string `json:"first_contact"`
	WindowSeconds      int    `json:"window_seconds"`
	ClientCertificates string `json:"client_certificates"`
	ResyncMinutes      int    `json:"resync_minutes"`
	PnP                bool   `json:"pnp"`
	PnPInterface       string `json:"pnp_interface"`
	KeyTransfer        string `json:"key_transfer"`
	SyslogOutside      bool   `json:"syslog_outside"`
	// Phonebook is off in settings saved before it was there: an update
	// hands nobody's contacts to phones
	Phonebook bool `json:"phonebook"`
	// FirmwareHosts answers a list, never null
	FirmwareHosts []string `json:"firmware_hosts"`
}

func (s savedSettings) apply(set *prov.Settings) {
	set.BaseURL, set.SIPHost = s.BaseURL, s.SIPHost
	if s.Transport != "" {
		set.Transport = s.Transport
	}
	if s.TLSMinVersion != "" {
		set.TLSMinVersion = s.TLSMinVersion
	}
	if s.RegisterSeconds != 0 {
		set.RegisterSeconds = s.RegisterSeconds
	}
	if s.Country != "" {
		set.Country = s.Country
	}
	if s.FirstContact != "" {
		set.FirstContact = s.FirstContact
	}
	if s.WindowSeconds != 0 {
		set.WindowSeconds = s.WindowSeconds
	}
	if s.ClientCertificates != "" {
		set.ClientCertificates = s.ClientCertificates
	}
	set.ResyncMinutes = s.ResyncMinutes
	set.PnP, set.PnPInterface = s.PnP, s.PnPInterface
	set.Phonebook = s.Phonebook
	set.KeyTransfer, set.SyslogOutside, set.FirmwareHosts = s.KeyTransfer, s.SyslogOutside, s.FirmwareHosts
}

func savedOf(set prov.Settings) savedSettings {
	return savedSettings{BaseURL: set.BaseURL, SIPHost: set.SIPHost, Transport: set.Transport,
		TLSMinVersion: set.TLSMinVersion, RegisterSeconds: set.RegisterSeconds, Country: set.Country,
		FirstContact: set.FirstContact, WindowSeconds: set.WindowSeconds,
		ClientCertificates: set.ClientCertificates, ResyncMinutes: set.ResyncMinutes, PnP: set.PnP, PnPInterface: set.PnPInterface,
		KeyTransfer: set.KeyTransfer, SyslogOutside: set.SyslogOutside, Phonebook: set.Phonebook,
		FirmwareHosts: append([]string{}, set.FirmwareHosts...)}
}

// rpsAccount is the saved Yealink RPS account; the secret is sealed.
type rpsAccount struct {
	BaseURL string `json:"base_url"`
	KeyID   string `json:"access_key_id"`
	Sealed  string `json:"sealed_secret"`
}

func readRPS(ctx context.Context, d *kit.Deps) (rpsAccount, error) {
	var acc rpsAccount
	if d.Store == nil {
		return acc, nil
	}
	raw, ok, err := d.Store.GetConfig(ctx, keyYealinkRPS)
	if err != nil || !ok {
		return acc, err
	}
	err = json.Unmarshal([]byte(raw), &acc)
	return acc, err
}

func redirector(ctx context.Context, d *kit.Deps, sealer *auth.Sealer, service string) (prov.Redirector, error) {
	switch service {
	case prov.RedirectYealinkRPS:
		acc, err := readRPS(ctx, d)
		if err != nil {
			return nil, err
		}
		if acc.KeyID == "" || acc.Sealed == "" || sealer == nil {
			return nil, prov.ErrRedirectNotSetUp
		}
		secret, err := sealer.Open(acc.Sealed)
		if err != nil {
			return nil, err
		}
		base := acc.BaseURL
		if base == "" {
			base = prov.YealinkRPSURL
		}
		return &prov.YealinkRPS{BaseURL: base, KeyID: acc.KeyID, Secret: secret}, nil
	case prov.RedirectSnomSRAPS:
		return nil, prov.ErrRedirectNotBuilt
	}
	return nil, prov.ErrRedirectNotBuilt
}

// fail answers an error with a text of the language files.
func fail(w http.ResponseWriter, r *http.Request, status int, key, code string, vars kit.Vars) {
	kit.FailCode(w, r, status, kit.T(r, key, vars), code)
}

// engineError answers the engine's errors.
func engineError(w http.ResponseWriter, r *http.Request, where string, err error) {
	var fe *prov.FieldError
	if p, ok := calling.AsProblem(err); ok {
		vars := kit.Vars{}
		for k, v := range p.Vars {
			vars[k] = v
		}
		fail(w, r, p.Status, "api_errors."+p.Code, p.Code, vars)
		return
	}
	switch {
	case errors.As(err, &fe) && fe.Field == "firmware.url":
		fail(w, r, http.StatusBadRequest, "api_errors.phone_firmware_address", "firmware_address", nil)
	case errors.As(err, &fe) && fe.Field == "handsets.ipui":
		fail(w, r, http.StatusBadRequest, "api_errors.phone_ipui_invalid", "ipui_invalid", nil)
	case errors.As(err, &fe) && fe.Field == "handsets.ipui_taken":
		fail(w, r, http.StatusConflict, "api_errors.phone_ipui_taken", "ipui_taken", nil)
	case errors.As(err, &fe) && fe.Field == "syslog.host":
		fail(w, r, http.StatusBadRequest, "api_errors.phone_syslog_address", "syslog_address", nil)
	case errors.As(err, &fe):
		fail(w, r, http.StatusBadRequest, "api_errors.phone_invalid", "phone_invalid", kit.Vars{"field": fe.Field})
	case errors.Is(err, prov.ErrUnknownModel):
		fail(w, r, http.StatusBadRequest, "api_errors.phone_model_unknown", "model_unknown", nil)
	case errors.Is(err, prov.ErrMACTaken):
		fail(w, r, http.StatusConflict, "api_errors.phone_mac_taken", "mac_taken", nil)
	case errors.Is(err, prov.ErrDeviceTaken):
		fail(w, r, http.StatusConflict, "api_errors.phone_device_taken", "device_taken", nil)
	case errors.Is(err, prov.ErrPhoneChanged):
		// Another change of the phone landed between this request's read
		// and its write (#1119)
		fail(w, r, http.StatusPreconditionFailed, "api_errors.changed_meanwhile", "changed_meanwhile", nil)
	case errors.Is(err, prov.ErrNoServerAddress):
		fail(w, r, http.StatusConflict, "api_errors.provisioning_no_address", "no_server_address", nil)
	case errors.Is(err, prov.ErrNoDevice), errors.Is(err, prov.ErrDeviceDisabled):
		fail(w, r, http.StatusConflict, "api_errors.phone_not_ready", "phone_not_ready", nil)
	case errors.Is(err, prov.ErrNoNotifier):
		fail(w, r, http.StatusConflict, "api_errors.pbx_asterisk_off", "asterisk_off", nil)
	case errors.Is(err, link.ErrNoContact):
		fail(w, r, http.StatusConflict, "api_errors.phone_unreachable", "phone_unreachable", nil)
	case errors.Is(err, link.ErrNotRunning):
		fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_not_running", nil)
	case errors.Is(err, prov.ErrRedirectNotSetUp):
		fail(w, r, http.StatusConflict, "api_errors.redirect_not_set_up", "redirect_not_set_up", nil)
	case errors.Is(err, prov.ErrRedirectNotBuilt):
		fail(w, r, http.StatusConflict, "api_errors.redirect_not_available", "redirect_not_available", nil)
	default:
		var re *prov.RedirectError
		if errors.As(err, &re) {
			logging.Logf("provisioning", "WARN: %s: %v", where, err)
			fail(w, r, http.StatusBadGateway, "api_errors.redirect_failed", "redirect_failed", nil)
			return
		}
		routeutil.Internal(w, r, where, err)
	}
}

// settingsAnswer is GET /api/provisioning/settings.
type settingsAnswer struct {
	savedSettings
	// MACURL is the URL for DHCP option 66 and SIP PnP, null until the
	// base URL is set.
	MACURL *string `json:"mac_url"`
	// PnPState is what the SIP PnP listener does: off, starting,
	// listening, or blocked by another program on its port.
	PnPState string `json:"pnp_state"`
	// DefaultBaseURL is the address phones get while base_url is empty:
	// the phones' own HTTPS port on the public host; "" without one.
	DefaultBaseURL string     `json:"default_base_url"`
	YealinkRPS     rpsSummary `json:"yealink_rps"`
	// UntrustedProxySeenAt is the last time since the start a phone came
	// through a proxy NEOPBX_TRUST_PROXY does not name; the console warns
	// with it. Null for never.
	UntrustedProxySeenAt *httpx.Time `json:"untrusted_proxy_seen_at"`
}

type rpsSummary struct {
	Configured  bool   `json:"configured"`
	BaseURL     string `json:"base_url"`
	AccessKeyID string `json:"access_key_id"`
}

func (h *handlers) settingsOf(ctx context.Context) (settingsAnswer, error) {
	set, err := h.svc.Settings(ctx)
	if err != nil {
		return settingsAnswer{}, err
	}
	out := settingsAnswer{savedSettings: savedOf(set), UntrustedProxySeenAt: routeutil.TimeOrNil(h.svc.UntrustedProxySeen()),
		DefaultBaseURL: set.DefaultBaseURL, PnPState: h.svc.PnP.State(set.PnP)}
	if u, err := h.svc.MACURL(set); err == nil {
		out.MACURL = &u
	}
	acc, err := readRPS(ctx, h.d)
	if err != nil {
		return settingsAnswer{}, err
	}
	out.YealinkRPS = rpsSummary{Configured: acc.KeyID != "" && acc.Sealed != "", BaseURL: firstOr(acc.BaseURL, prov.YealinkRPSURL), AccessKeyID: acc.KeyID}
	return out, nil
}

func firstOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	out, err := h.settingsOf(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL            *string   `json:"base_url"`
		SIPHost            *string   `json:"sip_host"`
		Transport          *string   `json:"transport"`
		TLSMinVersion      *string   `json:"tls_min_version"`
		RegisterSeconds    *int      `json:"register_seconds"`
		Country            *string   `json:"country"`
		FirstContact       *string   `json:"first_contact"`
		WindowSeconds      *int      `json:"window_seconds"`
		ClientCertificates *string   `json:"client_certificates"`
		ResyncMinutes      *int      `json:"resync_minutes"`
		PnP                *bool     `json:"pnp"`
		PnPInterface       *string   `json:"pnp_interface"`
		KeyTransfer        *string   `json:"key_transfer"`
		SyslogOutside      *bool     `json:"syslog_outside"`
		Phonebook          *bool     `json:"phonebook"`
		FirmwareHosts      *[]string `json:"firmware_hosts"`
		YealinkRPS         *struct {
			BaseURL     *string `json:"base_url"`
			AccessKeyID *string `json:"access_key_id"`
			Secret      *string `json:"access_key_secret"`
		} `json:"yealink_rps"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	set, err := h.svc.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	setStr := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	setStr(&set.BaseURL, in.BaseURL)
	set.BaseURL = strings.TrimSuffix(set.BaseURL, "/")
	setStr(&set.SIPHost, in.SIPHost)
	setStr(&set.Transport, in.Transport)
	setStr(&set.TLSMinVersion, in.TLSMinVersion)
	setStr(&set.Country, in.Country)
	setStr(&set.FirstContact, in.FirstContact)
	setStr(&set.ClientCertificates, in.ClientCertificates)
	if in.RegisterSeconds != nil {
		set.RegisterSeconds = *in.RegisterSeconds
	}
	if in.WindowSeconds != nil {
		set.WindowSeconds = *in.WindowSeconds
	}
	if in.ResyncMinutes != nil {
		set.ResyncMinutes = *in.ResyncMinutes
	}
	if in.PnP != nil {
		set.PnP = *in.PnP
	}
	setStr(&set.PnPInterface, in.PnPInterface)
	setStr(&set.KeyTransfer, in.KeyTransfer)
	if in.SyslogOutside != nil {
		set.SyslogOutside = *in.SyslogOutside
	}
	if in.Phonebook != nil {
		set.Phonebook = *in.Phonebook
	}
	if in.FirmwareHosts != nil {
		set.FirmwareHosts = nil
		for _, host := range *in.FirmwareHosts {
			if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
				set.FirmwareHosts = append(set.FirmwareHosts, host)
			}
		}
	}
	if err := set.Check(); err != nil {
		var fe *prov.FieldError
		field := ""
		if errors.As(err, &fe) {
			field = fe.Field
		}
		fail(w, r, http.StatusBadRequest, "api_errors.provisioning_settings_invalid", "settings_invalid", kit.Vars{"field": field})
		return
	}
	if set.RegisterSeconds < 60 || set.RegisterSeconds > 86400 {
		fail(w, r, http.StatusBadRequest, "api_errors.provisioning_settings_invalid", "settings_invalid", kit.Vars{"field": "register_seconds"})
		return
	}
	acc, err := readRPS(ctx, h.d)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	rpsChanged := false
	if rps := in.YealinkRPS; rps != nil {
		if rps.BaseURL != nil {
			acc.BaseURL = strings.TrimSpace(*rps.BaseURL)
			if acc.BaseURL != "" && !strings.HasPrefix(acc.BaseURL, "https://") {
				fail(w, r, http.StatusBadRequest, "api_errors.provisioning_settings_invalid", "settings_invalid", kit.Vars{"field": "yealink_rps.base_url"})
				return
			}
		}
		if rps.AccessKeyID != nil {
			acc.KeyID = strings.TrimSpace(*rps.AccessKeyID)
			if acc.KeyID == "" {
				acc.Sealed = ""
			}
		}
		if rps.Secret != nil {
			if *rps.Secret == "" {
				acc.Sealed = ""
			} else {
				if acc.Sealed, err = h.a.Sealer().Seal(*rps.Secret); err != nil {
					routeutil.Internal(w, r, "seal", err)
					return
				}
			}
		}
		if (acc.KeyID == "") != (acc.Sealed == "") {
			fail(w, r, http.StatusBadRequest, "api_errors.redirect_key_incomplete", "redirect_key_incomplete", nil)
			return
		}
		rpsChanged = true
	}
	raw, _ := json.Marshal(savedOf(set))
	now := h.a.Now()
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, keySettings, string(raw), now); err != nil {
			return err
		}
		if rpsChanged {
			accRaw, _ := json.Marshal(acc)
			if err := store.PutConfig(ctx, tx, keyYealinkRPS, string(accRaw), now); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "provisioning.settings_changed", TargetType: "settings",
			TargetID: "provisioning", Details: map[string]any{"settings": savedOf(set), "yealink_rps_access_id": acc.KeyID, "yealink_rps_changed": rpsChanged}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save provisioning settings", err)
		return
	}
	out, err := h.settingsOf(ctx)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	kit.OK(w, r, out)
}

// now is the sign-in service's clock, so tests move it.
func (h *handlers) now() time.Time {
	if h.a != nil {
		return h.a.Now()
	}
	return time.Now()
}
