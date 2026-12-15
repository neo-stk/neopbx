// Package sms is the SMS channel of the chat: one adapter behind the
// message channel interface (package chat/channel) over a Provider, the
// company that carries the messages. NeoPBX ships two providers:
//
//   - seven (seven.io, formerly sms77, in Kiel): a REST API for sending
//     and webhooks for incoming messages and delivery reports, signed with
//     HMAC-SHA256. Written from its public documentation
//     (docs.seven.io, December 2026) without an account.
//   - test: sends nothing and takes unsigned webhooks. It can be chosen
//     only on a database of the test stack (cmd/devseed's marker), so the
//     browser tests and screenshots have SMS without a provider.
//
// The settings are rows of server_config: sms.provider, the provider's
// keys sealed with a key made from the server secret, and the token in
// the address of the webhook. docs/chat.md says how to set a provider up.
package sms

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Name is the channel's name.
const Name = "sms"

// The providers.
const (
	ProviderNone  = ""
	ProviderSeven = "seven"
	ProviderTest  = "test"
)

// Event is what a provider's webhook carried: a message that came in, or
// a delivery report of one that went out.
type Event struct {
	Inbound *channel.Inbound
	Status  *channel.Status
}

// Provider carries SMS.
type Provider interface {
	Name() string
	// Send hands one message to the provider and answers its id. from is
	// the sender: one of the server's numbers in E.164.
	Send(ctx context.Context, from, to, text string) (id string, err error)
	// Webhook reads one request of the provider. url is the address the
	// provider was told, which a signature may cover; body is the request's
	// body, read once.
	Webhook(r *http.Request, url string, body []byte) ([]Event, error)
}

// ErrSignature is a webhook whose signature is missing or wrong.
var ErrSignature = errors.New("sms: the webhook's signature does not match")

// ErrReplay is a signed webhook that came before.
var ErrReplay = errors.New("sms: the webhook was replayed")

// Sealer seals the providers' keys in the store.
type Sealer interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

// The keys of the settings.
const (
	KeyProvider     = "sms.provider"
	KeySevenAPIKey  = "sms.seven.api_key"
	KeySevenSigning = "sms.seven.signing_key"
	KeyWebhookToken = "sms.webhook_token"
	// MarkerKey is cmd/devseed's marker of a test stack's database.
	MarkerKey = "devseed_test_stack"
)

// Settings are the SMS settings as the API answers them: never a key.
type Settings struct {
	Provider string `json:"provider"`
	// APIKeySet and SigningKeySet say whether the keys are saved.
	APIKeySet     bool `json:"api_key_set"`
	SigningKeySet bool `json:"signing_key_set"`
	// WebhookPath is the path the provider sends to, behind the console's
	// address.
	WebhookPath string `json:"webhook_path"`
	// Providers are the providers this server may choose.
	Providers []string `json:"providers"`
}

// Service holds the SMS settings and makes the provider.
type Service struct {
	db     *store.DB
	sealer Sealer
	client *http.Client
	now    func() time.Time

	mu   sync.Mutex
	test *Test
	// sevenURL is the API's address; tests point it at a fake.
	sevenURL string
}

// Options configure the Service.
type Options struct {
	DB     *store.DB
	Sealer Sealer
	// Client posts to the provider; nil is a client with a timeout.
	Client *http.Client
	// SevenURL overrides seven's API address (tests).
	SevenURL string
	Now      func() time.Time
}

// New returns the service.
func New(o Options) *Service {
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	if o.SevenURL == "" {
		o.SevenURL = SevenAPI
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{db: o.DB, sealer: o.Sealer, client: o.Client, now: o.Now, sevenURL: o.SevenURL, test: NewTest()}
}

// TestProvider is the test provider of this server, for tests that read
// what it sent.
func (s *Service) TestProvider() *Test { return s.test }

// TestAllowed reports whether the test provider may be chosen: only on a
// test stack's database.
func (s *Service) TestAllowed(ctx context.Context, q store.Querier) bool {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, MarkerKey).Scan(&v)
	return err == nil && v == "1"
}

func (s *Service) get(ctx context.Context, q store.Querier, key string) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Service) set(ctx context.Context, tx *store.Tx, key, value string) error {
	if value == "" {
		return store.DropConfig(ctx, tx, key)
	}
	err := store.PutConfig(ctx, tx, key, value, s.now())
	return err
}

func (s *Service) open(ctx context.Context, q store.Querier, key string) (string, error) {
	v, err := s.get(ctx, q, key)
	if err != nil || v == "" {
		return "", err
	}
	return s.sealer.Open(v)
}

// WebhookToken is the token of the webhook's address; the first call
// makes it.
func (s *Service) WebhookToken(ctx context.Context) (string, error) {
	t, err := s.get(ctx, s.db, KeyWebhookToken)
	if err != nil || t != "" {
		return t, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t = hex.EncodeToString(b)
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.AddConfig(ctx, tx, KeyWebhookToken, t, s.now()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyWebhookToken).Scan(&t)
	})
	return t, err
}

// WebhookPath is the path of the webhook for a token.
func WebhookPath(token string) string { return "/api/chat/sms/webhook/" + token }

// Read reads the settings.
func (s *Service) Read(ctx context.Context) (Settings, error) {
	var st Settings
	var err error
	if st.Provider, err = s.get(ctx, s.db, KeyProvider); err != nil {
		return st, err
	}
	for k, dst := range map[string]*bool{KeySevenAPIKey: &st.APIKeySet, KeySevenSigning: &st.SigningKeySet} {
		v, err := s.get(ctx, s.db, k)
		if err != nil {
			return st, err
		}
		*dst = v != ""
	}
	token, err := s.WebhookToken(ctx)
	if err != nil {
		return st, err
	}
	st.WebhookPath = WebhookPath(token)
	st.Providers = []string{ProviderSeven}
	if s.TestAllowed(ctx, s.db) {
		st.Providers = append(st.Providers, ProviderTest)
	}
	return st, nil
}

// Input changes the settings. A key left nil stays; an empty one is
// removed.
type Input struct {
	Provider   *string `json:"provider"`
	APIKey     *string `json:"api_key"`
	SigningKey *string `json:"signing_key"`
	// NewWebhookToken makes a new address for the webhook; the old one
	// stops working.
	NewWebhookToken bool `json:"new_webhook_token"`
}

// ErrInvalid is a refused change of the settings.
var ErrInvalid = errors.New("sms: invalid settings")

// Write saves a change of the settings in tx.
func (s *Service) Write(ctx context.Context, tx *store.Tx, in Input) error {
	if in.Provider != nil {
		switch *in.Provider {
		case ProviderNone, ProviderSeven:
		case ProviderTest:
			if !s.TestAllowed(ctx, tx) {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
		if err := s.set(ctx, tx, KeyProvider, *in.Provider); err != nil {
			return err
		}
	}
	for key, v := range map[string]*string{KeySevenAPIKey: in.APIKey, KeySevenSigning: in.SigningKey} {
		if v == nil {
			continue
		}
		val := strings.TrimSpace(*v)
		if len(val) > 512 || strings.ContainsAny(val, " \r\n\t") {
			return ErrInvalid
		}
		sealed := ""
		if val != "" {
			var err error
			if sealed, err = s.sealer.Seal(val); err != nil {
				return err
			}
		}
		if err := s.set(ctx, tx, key, sealed); err != nil {
			return err
		}
	}
	if in.NewWebhookToken {
		if err := s.set(ctx, tx, KeyWebhookToken, ""); err != nil {
			return err
		}
	}
	return nil
}

// Provider makes the chosen provider from the settings; nil when none is
// chosen or its key is missing.
func (s *Service) Provider(ctx context.Context) (Provider, error) {
	name, err := s.get(ctx, s.db, KeyProvider)
	if err != nil {
		return nil, err
	}
	switch name {
	case ProviderSeven:
		key, err := s.open(ctx, s.db, KeySevenAPIKey)
		if err != nil || key == "" {
			return nil, err
		}
		signing, err := s.open(ctx, s.db, KeySevenSigning)
		if err != nil {
			return nil, err
		}
		return &Seven{APIKey: key, SigningKey: signing, URL: s.sevenURL, Client: s.client, Now: s.now, Nonces: s}, nil
	case ProviderTest:
		if !s.TestAllowed(ctx, s.db) {
			return nil, nil
		}
		return s.test, nil
	}
	return nil, nil
}

// Seen records a webhook's nonce and reports whether it came before.
func (s *Service) Seen(ctx context.Context, nonce string) (bool, error) {
	res, err := s.db.Exec(ctx, `INSERT INTO chat_webhook_nonces (nonce, seen_at) VALUES (?, ?) ON CONFLICT (nonce) DO NOTHING`,
		nonce, store.TimeValue(s.now()))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 0, err
}

// Channel is the SMS channel of the chat.
type Channel struct{ S *Service }

// Name is "sms".
func (c Channel) Name() string { return Name }

// Ready reports whether a provider is chosen and has its key.
func (c Channel) Ready(ctx context.Context) bool {
	p, err := c.S.Provider(ctx)
	return err == nil && p != nil
}

// Send sends one SMS.
func (c Channel) Send(ctx context.Context, m channel.Outbound) (string, error) {
	p, err := c.S.Provider(ctx)
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", channel.Permanent(errors.New("no SMS provider"))
	}
	return p.Send(ctx, m.From, m.To.Address, m.Text)
}
