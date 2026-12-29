// Package certificates holds the routes of the server's certificate: its
// state, the settings, the source, an upload, a new self-signed
// certificate and an ACME order (package certs does the work).
//
// Every route asks for server.config. The writes change the key the
// server and Asterisk use, so a browser session needs a step-up first;
// an API token with server.config may write without one, so scripts and
// the command line keep working (as decision P26 does for an Asterisk
// restart). No answer, log line or audit entry holds a private key.
package certificates

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"net/mail"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Permission is what every route of the group asks for.
const Permission = "server.config"

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	now func() time.Time
}

// Register adds the group's routes. A browser session needs a step-up for
// a change, an API token with server.config none (decision P26).
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a, now: a.Now}
	guard, step := d.RequirePermission(Permission), a.StepUpForSessions
	d.Router.Get("/api/certificates", h.status, guard)
	d.Router.Patch("/api/certificates/settings", h.settings, guard, step, signinsettings.ChangesPart(d, a, signinsettings.AreaPublicHost))
	d.Router.Post("/api/certificates/source", h.source, guard, step)
	d.Router.Post("/api/certificates/upload", h.upload, guard, step)
	d.Router.Post("/api/certificates/self-signed", h.selfSigned, guard, step)
	d.Router.Post("/api/certificates/acme/order", h.order, guard, step)
	d.Router.Post("/api/certificates/use-now", h.useNow, guard, step)
}

// audit writes an audit entry of the group in tx.
func (h *handlers) audit(r *http.Request, tx *store.Tx, action string, details map[string]any) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "certificate", Details: details})
}

// status answers GET /api/certificates.
func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, h.view(r))
}

// problemText is the sentence for a certificate problem's code.
func problemText(r *http.Request, code string) string {
	switch code {
	case certs.ProblemNoCertificate:
		return kit.T(r, "api_errors.certificate_no_certificate", nil)
	case certs.ProblemNoKey:
		return kit.T(r, "api_errors.certificate_no_private_key", nil)
	case certs.ProblemKeyMismatch:
		return kit.T(r, "api_errors.certificate_key_mismatch", nil)
	case certs.ProblemChain:
		return kit.T(r, "api_errors.certificate_chain_broken", nil)
	case certs.ProblemExpired:
		return kit.T(r, "api_errors.certificate_expired", nil)
	case certs.ProblemNotYetValid:
		return kit.T(r, "api_errors.certificate_not_yet_valid", nil)
	case certs.ProblemName:
		return kit.T(r, "api_errors.certificate_name_mismatch", nil)
	case certs.ProblemKeyType:
		return kit.T(r, "api_errors.certificate_key_type", nil)
	case certs.ProblemNotForServers:
		return kit.T(r, "api_errors.certificate_not_for_servers", nil)
	case certs.ProblemTooLarge:
		return kit.T(r, "api_errors.certificate_too_large", nil)
	case certs.ProblemSeveralKeys:
		return kit.T(r, "api_errors.certificate_several_keys", nil)
	case certs.ProblemCACertificate:
		return kit.T(r, "api_errors.certificate_ca_certificate", nil)
	default:
		return kit.T(r, "api_errors.certificate_unreadable", nil)
	}
}

// orderText is the sentence for an ACME error's code.
func orderText(r *http.Request, code string) string {
	switch code {
	case certs.ErrorNoHost:
		return kit.T(r, "api_errors.acme_no_public_host", nil)
	case certs.ErrorIPHost:
		return kit.T(r, "api_errors.acme_ip_public_host", nil)
	case certs.ErrorNoChallenge:
		return kit.T(r, "api_errors.acme_no_challenge", nil)
	case certs.ErrorRateLimited:
		return kit.T(r, "api_errors.acme_rate_limited", nil)
	case certs.ErrorChallenge:
		return kit.T(r, "api_errors.acme_challenge_failed", nil)
	case certs.ErrorDirectory:
		return kit.T(r, "api_errors.acme_directory_unreachable", nil)
	case certs.ErrorStore:
		return kit.T(r, "api_errors.acme_store_failed", nil)
	default:
		return kit.T(r, "api_errors.acme_order_refused", nil)
	}
}

// warningText is the sentence for a warning of the status.
func warningText(r *http.Request, code string) string {
	switch code {
	case certs.WarningWaits:
		return kit.T(r, "api_errors.certificate_warning_waits_for_phones", nil)
	case certs.WarningFallback:
		return kit.T(r, "api_errors.certificate_warning_fallback", nil)
	case certs.WarningSelfSigned:
		return kit.T(r, "api_errors.certificate_warning_self_signed", nil)
	case certs.WarningExpiring:
		return kit.T(r, "api_errors.certificate_warning_expiring", nil)
	default:
		return kit.T(r, "api_errors.certificate_warning_untrusted", nil)
	}
}

// failProblem answers a refused certificate.
func failProblem(w http.ResponseWriter, r *http.Request, status int, err error) {
	p := certs.AsProblem(err)
	if p == nil {
		routeutil.Internal(w, r, "certificate", err)
		return
	}
	kit.FailCode(w, r, status, problemText(r, p.Code), "certificate_"+p.Code)
}

type settingsRequest struct {
	PublicHost    *string `json:"public_host"`
	ACMEEmail     *string `json:"acme_email"`
	ACMEDirectory *string `json:"acme_directory"`
	ACMEChallenge *string `json:"acme_challenge"`
	CertFile      *string `json:"cert_file"`
	KeyFile       *string `json:"key_file"`
	WarnDays      *int    `json:"warn_days"`
	SIPTLS        *bool   `json:"sip_tls"`
}

// settings answers PATCH /api/certificates/settings: the fields given are
// saved (an empty text removes the saved value, so the environment
// applies again), then the manager and Asterisk follow.
func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if !kit.Bind(w, r, &in) {
		return
	}
	save := map[string]string{}
	invalid := func(field string) {
		kit.FailCode(w, r, http.StatusUnprocessableEntity, kit.T(r, "api_errors.certificate_setting_invalid", kit.Vars{"field": field}), "invalid_"+field)
	}
	if in.PublicHost != nil {
		v, err := certs.CheckHost(*in.PublicHost)
		if err != nil {
			invalid("public_host")
			return
		}
		save["server.public_host"] = v
	}
	if in.ACMEEmail != nil {
		v := strings.TrimSpace(*in.ACMEEmail)
		if a, err := mail.ParseAddress(v); v != "" && (err != nil || a.Address != v) {
			invalid("acme_email")
			return
		}
		save["acme.email"] = v
	}
	if in.ACMEDirectory != nil {
		v := strings.TrimSpace(*in.ACMEDirectory)
		if _, err := certs.DirectoryURL(v); err != nil {
			invalid("acme_directory")
			return
		}
		save["acme.directory"] = v
	}
	if in.ACMEChallenge != nil {
		if certs.CheckChallenge(*in.ACMEChallenge) != nil {
			invalid("acme_challenge")
			return
		}
		save["acme.challenge"] = *in.ACMEChallenge
	}
	for _, f := range []struct {
		v     *string
		key   string
		field string
	}{{in.CertFile, "certs.cert_file", "cert_file"}, {in.KeyFile, "certs.key_file", "key_file"}} {
		if f.v == nil {
			continue
		}
		v := strings.TrimSpace(*f.v)
		if v != "" && (!filepath.IsAbs(v) || filepath.Clean(v) != v) {
			invalid(f.field)
			return
		}
		save[f.key] = v
	}
	if in.WarnDays != nil {
		if *in.WarnDays < 0 || *in.WarnDays > 365 {
			invalid("warn_days")
			return
		}
		save["certs.warn_days"] = strconv.Itoa(*in.WarnDays)
	}
	if in.SIPTLS != nil {
		save["sip.tls"] = strconv.FormatBool(*in.SIPTLS)
	}
	if len(save) == 0 {
		kit.OK(w, r, h.view(r))
		return
	}
	ctx := r.Context()
	// The console address follows the host name when it has none of its
	// own, and with it every sign-in and reset link: a sign-in setting
	// (P151, signinsettings)
	if v, ok := save["server.public_host"]; ok {
		if v == h.d.Certs.Status().PublicHost {
			// Unchanged: nothing to write, so no sign-in setting changes
			delete(save, "server.public_host")
		} else if !signinsettings.OwnerOnly(w, r) || !signinsettings.Change(w, r) {
			return
		}
	}
	if _, ok := save["server.public_host"]; ok {
		agree, err := routeutil.ConsoleAddressAgrees(ctx, h.d, map[string]string{"server.public_host": save["server.public_host"]})
		if err != nil {
			routeutil.Internal(w, r, "save", err)
			return
		}
		if !agree {
			routeutil.ConsoleAddressRefusal(w, r)
			return
		}
	}
	changed := make([]string, 0, len(save))
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		for k, v := range save {
			if err := setConfig(ctx, tx, signinsettings.ProofOf(r), k, v); err != nil {
				return err
			}
			changed = append(changed, k)
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "certificate.settings_changed", TargetType: "certificate",
			Details: map[string]any{"settings": sorted(changed)}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save", err)
		return
	}
	if _, ok := save["server.public_host"]; ok {
		// The console address follows the host name when it has none of its own
		h.a.SettingsChanged()
	}
	h.applied(ctx)
	kit.OK(w, r, h.view(r))
}

// applied tells the manager and Asterisk that saved settings changed.
func (h *handlers) applied(ctx context.Context) {
	h.d.Certs.Refresh(ctx)
	if h.d.PBX != nil {
		h.d.PBX.Changed()
	}
}

// setConfig saves a setting or removes it for an empty value; the host
// name needs the proof of the sign-in settings check.
func setConfig(ctx context.Context, tx *store.Tx, proof signinproof.Proof, key, value string) error {
	if value == "" {
		return store.DropConfigProved(ctx, tx, proof, key)
	}
	err := store.PutConfigProved(ctx, tx, proof, key, value, time.Now())
	return err
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// source answers POST /api/certificates/source: the source to use. A
// source without a usable certificate is refused, except ACME, which
// starts an order; the certificate in use stays until the order is done.
func (h *handlers) source(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	src := certs.Source(in.Source)
	if !src.Valid() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.certificate_invalid_source", "invalid_source")
		return
	}
	settings := h.d.Certs.Status()
	s := certs.Settings{Source: src, PublicHost: settings.PublicHost, CertFile: settings.CertFile, KeyFile: settings.KeyFile,
		ACMEDirectory: settings.ACME.Directory, ACMEEmail: settings.ACME.Email, ACMEChallenge: settings.ACME.Challenge}
	if err := h.d.Certs.CheckSource(src, s); err != nil {
		var oe *certs.OrderError
		if errors.As(err, &oe) {
			kit.FailCode(w, r, http.StatusConflict, orderText(r, oe.Code), "acme_"+oe.Code)
			return
		}
		failProblem(w, r, http.StatusConflict, err)
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := setConfig(ctx, tx, signinproof.Proof{}, "certs.source", string(src)); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "certificate.source_changed", TargetType: "certificate",
			Details: map[string]any{"from": string(settings.Source), "to": string(src)}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save", err)
		return
	}
	h.applied(ctx)
	kit.OK(w, r, h.view(r))
}

// uploadLimitBytes caps each PEM text of an upload.
const uploadLimitBytes = 64 << 10

// upload answers POST /api/certificates/upload: a certificate with its
// chain and its private key in PEM, checked and kept as the uploaded
// source. With "use" true (the default) the server switches to it.
func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CertificatePEM string `json:"certificate_pem"`
		PrivateKeyPEM  string `json:"private_key_pem"`
		Use            *bool  `json:"use"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.CertificatePEM) > uploadLimitBytes || len(in.PrivateKeyPEM) > uploadLimitBytes {
		kit.FailCode(w, r, http.StatusRequestEntityTooLarge, problemText(r, certs.ProblemTooLarge), "certificate_"+certs.ProblemTooLarge)
		return
	}
	key := in.PrivateKeyPEM
	if strings.TrimSpace(key) == "" {
		key = in.CertificatePEM // one text with both
	}
	ctx := r.Context()
	info, err := h.d.Certs.SaveUploaded(ctx, []byte(in.CertificatePEM), []byte(key))
	if err != nil {
		failProblem(w, r, http.StatusUnprocessableEntity, err)
		return
	}
	use := in.Use == nil || *in.Use
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if use {
			if err := setConfig(ctx, tx, signinproof.Proof{}, "certs.source", string(certs.SourceUploaded)); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "certificate.uploaded", TargetType: "certificate",
			Details: map[string]any{"names": info.Names, "issuer": info.Issuer, "fingerprint_sha256": info.Fingerprint,
				"not_after": httpx.ISOTime(info.NotAfter), "use": use}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save", err)
		return
	}
	h.applied(ctx)
	kit.OK(w, r, h.view(r))
}

// selfSigned answers POST /api/certificates/self-signed: a new
// self-signed certificate for the public host.
func (h *handlers) selfSigned(w http.ResponseWriter, r *http.Request) {
	// The new key is kept once its audit entry is committed: a failed
	// commit leaves the old key in use (#2536)
	ctx := r.Context()
	b, err := h.d.Certs.MakeSelfSigned()
	if err == nil {
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			return h.audit(r, tx, "certificate.self_signed_requested", map[string]any{"names": b.Info.Names, "fingerprint_sha256": b.Info.Fingerprint})
		})
	}
	if err == nil {
		err = h.d.Certs.KeepSelfSigned(b)
	}
	h.d.Certs.Refresh(ctx)
	if err != nil {
		routeutil.Internal(w, r, "self-signed", err)
		return
	}
	kit.OK(w, r, h.view(r))
}

// order answers POST /api/certificates/acme/order: an ACME order for the
// public host starts in the background (202). Without force it starts
// only when the ACME certificate is missing, names another host or is
// due for renewal.
func (h *handlers) order(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Force bool `json:"force"`
	}
	if len(strings.TrimSpace(string(middleware.Body(r)))) > 0 && !kit.Bind(w, r, &in) {
		return
	}
	st := h.d.Certs.Status()
	if !in.Force {
		for _, s := range st.Sources {
			if s.Source == certs.SourceACME && s.Certificate != nil && s.ErrorCode == "" && st.ACME.RenewAt.After(h.now()) {
				kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.acme_not_due", nil), "acme_not_due")
				return
			}
		}
	}
	// The entry goes in only with an order that started, and an order
	// starts only when its entry is in the transaction.
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.audit(r, tx, "certificate.acme_order_requested", map[string]any{"host": st.PublicHost, "force": in.Force}); err != nil {
			return err
		}
		return h.d.Certs.Order(in.Force)
	})
	var oe *certs.OrderError
	switch {
	case errors.Is(err, certs.ErrOrdering):
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.acme_ordering", nil), "acme_ordering")
		return
	case errors.As(err, &oe) && oe.Code == certs.ErrorRateLimited:
		if !oe.RetryAt.IsZero() {
			w.Header().Set("Retry-After", strconv.Itoa(max(int(time.Until(oe.RetryAt).Seconds()), 1)))
		}
		kit.FailCode(w, r, http.StatusTooManyRequests, orderText(r, oe.Code), "acme_"+oe.Code)
		return
	case errors.As(err, &oe):
		kit.FailCode(w, r, http.StatusConflict, orderText(r, oe.Code), "acme_"+oe.Code)
		return
	case err != nil:
		routeutil.Internal(w, r, "order", err)
		return
	}
	kit.JSON(w, r, http.StatusAccepted, accepted{Success: true, Data: h.view(r)})
}

// useNow answers POST /api/certificates/use-now: the certificate that waits
// for desk phones comes into use now. Phones that cannot check it refuse the
// server from then on, so the audit entry says how many.
func (h *handlers) useNow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := h.d.Certs.Status()
	if st.Waits == nil {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.certificate_nothing_waits", nil), "certificate_nothing_waits")
		return
	}
	details := map[string]any{"source": string(st.Waits.Source), "names": st.Waits.Certificate.Names, "fingerprint_sha256": st.Waits.Certificate.Fingerprint}
	if h.d.PhonesLacking != nil {
		_, n, err := h.d.PhonesLacking(ctx)
		if err != nil {
			routeutil.Internal(w, r, "use now", err)
			return
		}
		details["phones"] = n
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return h.audit(r, tx, "certificate.used_before_phones", details)
	})
	if err != nil {
		routeutil.Internal(w, r, "use now", err)
		return
	}
	// It may have come into use by itself in between: that is what was asked
	if err := h.d.Certs.UseNow(ctx); err != nil && !errors.Is(err, certs.ErrNothingWaits) {
		routeutil.Internal(w, r, "use now", err)
		return
	}
	kit.OK(w, r, h.view(r))
}

// accepted is the answer envelope of a 202.
type accepted struct {
	Success bool `json:"success"`
	Data    any  `json:"data"`
}

// ---- the answer ----

type certificateAnswer struct {
	Names             []string   `json:"names"`
	Subject           string     `json:"subject"`
	Issuer            string     `json:"issuer"`
	NotBefore         httpx.Time `json:"not_before"`
	NotAfter          httpx.Time `json:"not_after"`
	DaysLeft          int        `json:"days_left"`
	Serial            string     `json:"serial"`
	FingerprintSHA256 string     `json:"fingerprint_sha256"`
	KeyType           string     `json:"key_type"`
	SelfSigned        bool       `json:"self_signed"`
	Trusted           bool       `json:"trusted"`
	ChainLength       int        `json:"chain_length"`
}

type sourceAnswer struct {
	Source      string             `json:"source"`
	Certificate *certificateAnswer `json:"certificate"`
	ErrorCode   *string            `json:"error_code"`
	Error       *string            `json:"error"`
	Detail      *string            `json:"detail"`
}

type acmeAnswer struct {
	Directory         string      `json:"directory"`
	DirectoryName     string      `json:"directory_name"`
	Email             *string     `json:"email"`
	Challenge         string      `json:"challenge"`
	HTTPChallenges    bool        `json:"http_challenges"`
	TLSALPNChallenges bool        `json:"tls_alpn_challenges"`
	Ordering          bool        `json:"ordering"`
	LastAttemptAt     *httpx.Time `json:"last_attempt_at"`
	LastSuccessAt     *httpx.Time `json:"last_success_at"`
	LastErrorCode     *string     `json:"last_error_code"`
	LastError         *string     `json:"last_error"`
	LastErrorDetail   *string     `json:"last_error_detail"`
	Failures          int         `json:"failures"`
	RateLimited       bool        `json:"rate_limited"`
	NextAttemptAt     *httpx.Time `json:"next_attempt_at"`
	RenewAt           *httpx.Time `json:"renew_at"`
	// RenewByDirectory: the directory chose RenewAt (RFC 9773).
	RenewByDirectory bool `json:"renew_by_directory"`
}

type httpsAnswer struct {
	Enabled  bool `json:"enabled"`
	Port     int  `json:"port"`
	HTTPPort int  `json:"http_port"`
}

type sipTLSAnswer struct {
	Enabled      bool    `json:"enabled"`
	Port         int     `json:"port"`
	Asterisk     bool    `json:"asterisk"`
	AsteriskFile *string `json:"asterisk_file"`
	Error        *string `json:"error"`
}

// waitsAnswer is the certificate that waits until desk phones can check it.
type waitsAnswer struct {
	Source      string             `json:"source"`
	Certificate *certificateAnswer `json:"certificate"`
	Since       httpx.Time         `json:"since"`
	// LatestAt is when it comes into use at the latest.
	LatestAt httpx.Time `json:"latest_at"`
	// PhonesTotal is how many phones are not ready. Phones names them, at most
	// 50, and only those the reader may see.
	PhonesTotal int            `json:"phones_total"`
	Phones      []waitingPhone `json:"phones"`
}

type waitingPhone struct {
	ID              string `json:"id"`
	Model           string `json:"model"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
	// Reason is waits, one_place, never or host.
	Reason      string      `json:"reason"`
	LastFetchAt *httpx.Time `json:"last_fetch_at"`
}

type statusAnswer struct {
	Source       string             `json:"source"`
	ActiveSource *string            `json:"active_source"`
	Active       *certificateAnswer `json:"active"`
	PublicHost   *string            `json:"public_host"`
	Warning      *string            `json:"warning"`
	WarningText  *string            `json:"warning_text"`
	WarnDays     int                `json:"warn_days"`
	Waits        *waitsAnswer       `json:"waits"`
	Sources      []sourceAnswer     `json:"sources"`
	CertFile     *string            `json:"cert_file"`
	KeyFile      *string            `json:"key_file"`
	ACME         acmeAnswer         `json:"acme"`
	HTTPS        httpsAnswer        `json:"https"`
	SIPTLS       sipTLSAnswer       `json:"sip_tls"`
}

func text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func certificateOf(i *certs.Info, now time.Time) *certificateAnswer {
	if i == nil {
		return nil
	}
	return &certificateAnswer{
		Names: append([]string{}, i.Names...), Subject: i.Subject, Issuer: i.Issuer,
		NotBefore: httpx.TimeOf(i.NotBefore), NotAfter: httpx.TimeOf(i.NotAfter),
		DaysLeft: max(int(i.NotAfter.Sub(now).Hours()/24), 0), Serial: i.Serial, FingerprintSHA256: i.Fingerprint,
		KeyType: i.KeyType, SelfSigned: i.SelfSigned, Trusted: i.Trusted, ChainLength: i.ChainLength,
	}
}

func directoryName(url string) string {
	switch url {
	case certs.LetsEncryptURL:
		return certs.DirectoryLetsEncrypt
	case certs.LetsEncryptStagingURL:
		return certs.DirectoryLetsEncryptStaging
	}
	return "custom"
}

// waits is the certificate that waits, with the phones it waits for.
func (h *handlers) waits(r *http.Request, w certs.WaitStatus, now time.Time) *waitsAnswer {
	out := &waitsAnswer{Source: string(w.Source), Certificate: certificateOf(&w.Certificate, now), Since: httpx.TimeOf(w.Since), LatestAt: httpx.TimeOf(w.Latest), Phones: []waitingPhone{}}
	if h.d.PhonesLacking == nil {
		return out
	}
	phones, total, err := h.d.PhonesLacking(r.Context())
	if err != nil {
		logging.Logf("certificates", "ERROR: the phones the next certificate waits for: %v", err)
		return out
	}
	out.PhonesTotal = total
	g := authn.Grants(r)
	for _, p := range phones {
		if !g.HasIn("device.view", p.DepartmentID) {
			continue
		}
		out.Phones = append(out.Phones, waitingPhone{ID: p.ID, Model: p.Model, ExtensionNumber: p.Number, ExtensionName: p.Name,
			Reason: p.Why, LastFetchAt: routeutil.TimeOrNil(p.LastFetchAt)})
	}
	return out
}

func (h *handlers) view(r *http.Request) statusAnswer {
	st := h.d.Certs.Status()
	now := h.now()
	cfg := h.d.Config
	out := statusAnswer{
		Source: string(st.Source), ActiveSource: text(string(st.ActiveSource)), Active: certificateOf(st.Active, now),
		PublicHost: text(st.PublicHost), Warning: text(st.Warning), WarnDays: st.WarnDays, Sources: []sourceAnswer{},
		CertFile: text(st.CertFile), KeyFile: text(st.KeyFile),
		ACME: acmeAnswer{
			Directory: st.ACME.Directory, DirectoryName: directoryName(st.ACME.Directory), Email: text(st.ACME.Email),
			Challenge: st.ACME.Challenge, HTTPChallenges: st.ACME.HTTPChallenges, TLSALPNChallenges: st.ACME.TLSALPNChallenges,
			Ordering: st.ACME.Ordering, LastAttemptAt: routeutil.TimeOrNil(st.ACME.LastAttemptAt),
			LastSuccessAt: routeutil.TimeOrNil(st.ACME.LastSuccessAt), LastErrorCode: text(st.ACME.LastErrorCode),
			LastErrorDetail: text(st.ACME.LastError), Failures: st.ACME.Failures, RateLimited: st.ACME.RateLimited,
			NextAttemptAt: routeutil.TimeOrNil(st.ACME.NextAttemptAt), RenewAt: routeutil.TimeOrNil(st.ACME.RenewAt), RenewByDirectory: st.ACME.RenewByDirectory,
		},
		SIPTLS: sipTLSAnswer{Enabled: st.SIPTLS, Asterisk: st.Asterisk, AsteriskFile: text(st.AsteriskFile), Error: text(st.AsteriskError)},
	}
	if cfg != nil {
		out.HTTPS = httpsAnswer{Enabled: cfg.HTTPS, Port: cfg.HTTPSPort, HTTPPort: cfg.HTTPPort}
		out.SIPTLS.Port = cfg.SIPTLSPort
	}
	if st.Warning != "" {
		out.WarningText = text(warningText(r, st.Warning))
	}
	if st.ACME.LastErrorCode != "" {
		out.ACME.LastError = text(orderText(r, st.ACME.LastErrorCode))
	}
	if st.Waits != nil {
		out.Waits = h.waits(r, *st.Waits, now)
	}
	for _, s := range st.Sources {
		a := sourceAnswer{Source: string(s.Source), Certificate: certificateOf(s.Certificate, now)}
		if s.ErrorCode != "" {
			a.ErrorCode = text(s.ErrorCode)
			a.Error = text(problemText(r, s.ErrorCode))
			a.Detail = text(s.Error)
		}
		out.Sources = append(out.Sources, a)
	}
	return out
}
