package appsignin

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	identityroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const settingsKey = "apps.associations"
const defaultAppID = "org.neopbx.app"
const returnPath = "/app/return"

type associationCache struct {
	mu    sync.Mutex
	value settings
	until time.Time
}

func (h *handlers) associationSettings(ctx context.Context) (settings, error) {
	cache := &h.associations
	cache.mu.Lock()
	defer cache.mu.Unlock()
	now := h.a.Now()
	if now.Before(cache.until) {
		return cache.value, nil
	}
	value, err := h.settings(ctx)
	if err == nil {
		cache.value = value
		cache.until = now.Add(3 * time.Second)
	}
	return value, err
}

type settings struct {
	IOSBundleID  string   `json:"ios_bundle_id"`
	IOSTeamID    string   `json:"ios_team_id"`
	AndroidAppID string   `json:"android_package_name"`
	Fingerprints []string `json:"android_sha256_fingerprints"`
	ReturnURLs   []string `json:"return_urls"`
}

var (
	appIDPattern  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*(\.[a-zA-Z][a-zA-Z0-9_-]*)+$`)
	teamPattern   = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+-]*(\.[a-z0-9+-]+)+$`)
)

func (h *handlers) settings(ctx context.Context) (settings, error) {
	s := settings{IOSBundleID: defaultAppID, AndroidAppID: defaultAppID, Fingerprints: []string{},
		ReturnURLs: []string{defaultAppID + ":/sign-in"}}
	raw, found, err := h.d.Store.GetConfig(ctx, settingsKey)
	if err != nil || !found {
		return s, err
	}
	err = json.Unmarshal([]byte(raw), &s)
	return s, err
}

func (s *settings) valid() bool {
	if len(s.IOSBundleID) > 160 || !appIDPattern.MatchString(s.IOSBundleID) ||
		len(s.AndroidAppID) > 160 || !appIDPattern.MatchString(s.AndroidAppID) ||
		s.IOSTeamID != "" && !teamPattern.MatchString(s.IOSTeamID) ||
		len(s.Fingerprints) > 10 || len(s.ReturnURLs) > 10 {
		return false
	}
	for i, fp := range s.Fingerprints {
		b, err := hex.DecodeString(strings.ReplaceAll(fp, ":", ""))
		if err != nil || len(b) != 32 {
			return false
		}
		parts := make([]string, len(b))
		for j := range b {
			parts[j] = strings.ToUpper(hex.EncodeToString(b[j : j+1]))
		}
		s.Fingerprints[i] = strings.Join(parts, ":")
	}
	for i, raw := range s.ReturnURLs {
		norm, ok := normalizeReturn(raw)
		if !ok {
			return false
		}
		s.ReturnURLs[i] = norm
	}
	return true
}

func normalizeReturn(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || u.User != nil || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(raw, "\\#") {
		return "", false
	}
	if strings.EqualFold(u.Scheme, "https") {
		if u.Hostname() == "" || u.Path != returnPath {
			return "", false
		}
		host := strings.ToLower(u.Host)
		if u.Port() == "443" {
			host = strings.TrimSuffix(host, ":443")
		}
		return "https://" + host + returnPath, true
	}
	if schemePattern.MatchString(u.Scheme) && u.Host == "" &&
		(u.Path == "/sign-in" || u.Path == "/oauth/callback") && raw == u.Scheme+":"+u.Path {
		return raw, true
	}
	return "", false
}

func validReturn(raw string) bool {
	_, ok := normalizeReturn(raw)
	return ok
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	kit.OK(w, r, s)
}

func (h *handlers) updateSettings(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		IOSBundleID  *string   `json:"ios_bundle_id"`
		IOSTeamID    *string   `json:"ios_team_id"`
		AndroidAppID *string   `json:"android_package_name"`
		Fingerprints *[]string `json:"android_sha256_fingerprints"`
		ReturnURLs   *[]string `json:"return_urls"`
	}
	if !kit.Bind(w, r, &patch) {
		return
	}
	ctx := r.Context()
	s, err := h.settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	if patch.IOSBundleID != nil {
		s.IOSBundleID = *patch.IOSBundleID
	}
	if patch.IOSTeamID != nil {
		s.IOSTeamID = *patch.IOSTeamID
	}
	if patch.AndroidAppID != nil {
		s.AndroidAppID = *patch.AndroidAppID
	}
	if patch.Fingerprints != nil {
		s.Fingerprints = *patch.Fingerprints
	}
	if patch.ReturnURLs != nil {
		s.ReturnURLs = *patch.ReturnURLs
	}
	if !s.valid() {
		fail(w, r, http.StatusBadRequest, "app_settings_invalid")
		return
	}
	raw, err := json.Marshal(s)
	if err == nil {
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
				settingsKey, string(raw), store.TimeValue(h.a.Now())); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "app_settings.updated", TargetType: "settings"})
		})
	}
	if err != nil {
		routeutil.Internal(w, r, "save app settings", err)
		return
	}
	h.associations.mu.Lock()
	h.associations.until = time.Time{}
	h.associations.mu.Unlock()
	kit.OK(w, r, s)
}

func (h *handlers) appRP(r *http.Request) (passkeys.RP, []string, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return passkeys.RP{}, nil, err
	}
	rp, err := routeutil.PasskeyRP(r, set.PublicURL)
	if err != nil {
		return passkeys.RP{}, nil, err
	}
	apps, err := h.settings(r.Context())
	if err != nil {
		return passkeys.RP{}, nil, err
	}
	platforms := []string{"desktop"}
	if strings.HasPrefix(rp.Origin, "https://") {
		if apps.IOSTeamID != "" {
			platforms = append(platforms, "ios")
			if origin := "https://" + rp.ID; origin != rp.Origin {
				rp.AppOrigins = append(rp.AppOrigins, origin)
			}
		}
		if len(apps.Fingerprints) > 0 {
			platforms = append(platforms, "android")
			for _, fp := range apps.Fingerprints {
				b, err := hex.DecodeString(strings.ReplaceAll(fp, ":", ""))
				if err != nil {
					return passkeys.RP{}, nil, err
				}
				rp.AppOrigins = append(rp.AppOrigins, "android:apk-key-hash:"+base64.RawURLEncoding.EncodeToString(b))
			}
		}
	}
	return rp, platforms, nil
}

func (h *handlers) discovery(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "sign-in settings", err)
		return
	}
	providers, err := identityroutes.ProviderChoices(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	apps, err := h.settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	platforms := []string{}
	if set.PasskeySignIn {
		_, p, err := h.appRP(r)
		switch {
		case err == nil:
			platforms = p
		case errors.Is(err, passkeys.ErrUnavailable):
		default:
			routeutil.Internal(w, r, "app passkeys", err)
			return
		}
	}
	_, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	if !secure {
		providers = []identityroutes.ProviderChoice{}
	}
	if len(apps.ReturnURLs) == 0 {
		providers = []identityroutes.ProviderChoice{}
	}
	kit.OK(w, r, struct {
		Product           string                          `json:"product"`
		Version           string                          `json:"version"`
		MinimumAppVersion int                             `json:"minimum_app_version"`
		Password          bool                            `json:"password"`
		Passkey           bool                            `json:"passkey"`
		PasskeyPlatforms  []string                        `json:"passkey_platforms"`
		Providers         []identityroutes.ProviderChoice `json:"providers"`
		ReturnURLs        []string                        `json:"return_urls"`
	}{"NeoPBX", h.d.Version, minimumAppVersion, secure, len(platforms) > 0, platforms, providers, apps.ReturnURLs})
}

func (s settings) claimsReturn(r *http.Request) bool {
	origin, ok := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	return ok && slices.Contains(s.ReturnURLs, origin+returnPath)
}

func (h *handlers) appleAssociation(w http.ResponseWriter, r *http.Request) {
	s, err := h.associationSettings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	apps := []string{}
	details := []map[string]any{}
	if s.IOSTeamID != "" {
		id := s.IOSTeamID + "." + s.IOSBundleID
		apps = append(apps, id)
		if s.claimsReturn(r) {
			details = append(details, map[string]any{"appIDs": []string{id}, "components": []map[string]string{{"/": returnPath}}})
		}
	}
	kit.JSON(w, r, http.StatusOK, map[string]any{
		"webcredentials": map[string]any{"apps": apps},
		"applinks":       map[string]any{"details": details},
	})
}

func (h *handlers) androidAssociation(w http.ResponseWriter, r *http.Request) {
	s, err := h.associationSettings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	links := []map[string]any{}
	if len(s.Fingerprints) != 0 {
		rel := []string{"delegate_permission/common.get_login_creds"}
		if s.claimsReturn(r) {
			rel = append(rel, "delegate_permission/common.handle_all_urls")
		}
		links = append(links, map[string]any{"relation": rel, "target": map[string]any{
			"namespace": "android_app", "package_name": s.AndroidAppID, "sha256_cert_fingerprints": s.Fingerprints,
		}})
	}
	kit.JSON(w, r, http.StatusOK, links)
}
