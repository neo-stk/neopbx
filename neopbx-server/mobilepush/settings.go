package mobilepush

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

const DefaultRelayURL = "https://push.neopbx.org"
const settingsKey = "mobile_push.relay"

type Mode string

const (
	Default Mode = "default"
	Off     Mode = "off"
	Own     Mode = "own"
)

var (
	ErrSettings = errors.New("invalid mobile push relay settings")
	ErrRegister = errors.New("mobile push relay registration failed")
	ErrNotReady = errors.New("mobile push relay is not registered")
)

type Settings struct {
	Mode       Mode   `json:"mode"`
	URL        string `json:"url"`
	DefaultURL string `json:"default_url"`
	ServerID   string `json:"server_id"`
}

type Change struct {
	Mode            *Mode   `json:"mode"`
	URL             *string `json:"url"`
	Register        bool    `json:"register"`
	RegistrationKey string  `json:"registration_key"`
}

type saved struct {
	Mode      Mode   `json:"mode"`
	URL       string `json:"url"`
	ServerID  string `json:"server_id"`
	SealedKey string `json:"sealed_key"`
}

func (s saved) url() string {
	switch s.Mode {
	case Default:
		return DefaultRelayURL
	case Own:
		return s.URL
	default:
		return ""
	}
}

func (s saved) public() Settings {
	return Settings{Mode: s.Mode, URL: s.URL, DefaultURL: DefaultRelayURL, ServerID: s.ServerID}
}

func read(ctx context.Context, db store.Querier) (saved, error) {
	var v string
	if err := db.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, settingsKey).Scan(&v); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return saved{Mode: Default}, nil
		}
		return saved{}, err
	}
	var st saved
	err := json.Unmarshal([]byte(v), &st)
	return st, err
}

func normalizeURL(raw string) (string, error) {
	if len(raw) > 1024 {
		return "", ErrSettings
	}
	u, err := ssrfguard.CheckURL(raw, false)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", ErrSettings
	}
	u.Path = ""
	return u.String(), nil
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	st, err := read(ctx, s.db)
	return st.public(), err
}

func (s *Service) Save(ctx context.Context, in Change, audit func(*store.Tx, Settings) error) (Settings, error) {
	// Serialize first use and settings writes without holding a store
	// transaction across an HTTPS request.
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	st, err := read(ctx, s.db)
	if err != nil {
		return Settings{}, err
	}
	oldURL := st.url()
	if in.Mode != nil {
		st.Mode = *in.Mode
	}
	if in.URL != nil {
		st.URL = strings.TrimSpace(*in.URL)
		if st.URL != "" {
			st.URL, err = normalizeURL(st.URL)
			if err != nil {
				return Settings{}, err
			}
		}
	}
	switch st.Mode {
	case Default, Off:
	case Own:
		if st.URL == "" {
			return Settings{}, ErrSettings
		}
	default:
		return Settings{}, ErrSettings
	}
	if oldURL != st.url() {
		st.ServerID, st.SealedKey = "", ""
	}
	if len(in.RegistrationKey) > 1024 || strings.ContainsAny(in.RegistrationKey, "\r\n") || (in.RegistrationKey != "" && !in.Register) || (in.Register && st.Mode == Off) {
		return Settings{}, ErrSettings
	}
	if in.Register {
		if err := s.register(ctx, &st, in.RegistrationKey); err != nil {
			return Settings{}, err
		}
	}
	if err := s.save(ctx, st, audit); err != nil {
		return Settings{}, err
	}
	return st.public(), nil
}

func (s *Service) save(ctx context.Context, st saved, audit func(*store.Tx, Settings) error) error {
	v, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, settingsKey, string(v), s.now()); err != nil {
			return err
		}
		if audit != nil {
			return audit(tx, st.public())
		}
		return nil
	})
}

func (s *Service) register(ctx context.Context, st *saved, registrationKey string) error {
	cred, err := s.client(st.url()).Register(ctx, registrationKey)
	if err != nil {
		return ErrRegister
	}
	sealed, err := s.sealer.Seal(cred.Key)
	if err != nil {
		return err
	}
	st.ServerID, st.SealedKey = cred.ServerID, sealed
	return nil
}

// RegisterDefault attempts open enrolment on first use of the default relay.
// A closed relay is enrolled explicitly from the administrator's settings.
func (s *Service) RegisterDefault(ctx context.Context) (string, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	st, err := read(ctx, s.db)
	if err != nil || st.Mode != Default || st.ServerID != "" {
		return st.ServerID, err
	}
	if s.now().Before(s.nextRegistration) {
		return "", ErrNotReady
	}
	s.nextRegistration = s.now().Add(time.Minute)
	if err := s.register(ctx, &st, ""); err != nil {
		return "", err
	}
	if err := s.save(ctx, st, nil); err != nil {
		return "", err
	}
	return st.ServerID, nil
}

func (s *Service) client(url string) *protocol.Client {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.relayClient == nil || s.relayClient.URL != url {
		s.relayClient = &protocol.Client{URL: url, HTTP: s.http}
	}
	return s.relayClient
}

func clientWithNoRedirect(src *http.Client, networks []netip.Prefix) *http.Client {
	var client http.Client
	if src != nil {
		client = *src
	} else {
		client = *ssrfguard.Policy{Allowed: networks}.HTTPClient(5 * time.Second)
	}
	client.Timeout = 5 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func newSealer(secret string) (*auth.Sealer, error) {
	return auth.NewSealerFor(secret, "neopbx mobile push")
}
