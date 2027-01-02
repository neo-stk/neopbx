package sms

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// fakeSeven answers like seven's API does and keeps what it got.
type fakeSeven struct {
	mu     sync.Mutex
	got    []url.Values
	key    string
	answer string
}

func (f *fakeSeven) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Api-Key") != f.key {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"success":"900","messages":[]}`)
		return
	}
	if r.Header.Get("Accept") != "application/json" || r.Method != http.MethodPost {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_ = r.ParseForm()
	f.mu.Lock()
	f.got = append(f.got, r.PostForm)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.answer != "" {
		_, _ = io.WriteString(w, f.answer)
		return
	}
	_, _ = io.WriteString(w, `{"success":"100","total_price":0.075,"balance":593.9,"debug":"false","sms_type":"direct",
		"messages":[{"id":"77229318510","sender":"493023125005","recipient":"493023125831","text":"Hello","encoding":"gsm",
		"label":null,"parts":1,"udh":null,"is_binary":false,"price":0.075,"success":true,"error":null,"error_text":null}]}`)
}

func TestSevenSendsTheFormAndReadsTheMessageID(t *testing.T) {
	f := &fakeSeven{key: "test-key"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	p := &Seven{APIKey: "test-key", URL: srv.URL, Client: srv.Client(), Now: time.Now}
	id, err := p.Send(context.Background(), "+493023125005", "+493023125831", "Hello")
	if err != nil || id != "77229318510" {
		t.Fatalf("send: %q %v", id, err)
	}
	if len(f.got) != 1 || f.got[0].Get("to") != "493023125831" || f.got[0].Get("from") != "493023125005" || f.got[0].Get("text") != "Hello" {
		t.Errorf("seven got %v", f.got)
	}
	// A refused recipient is permanent; a lack of credit is not.
	f.answer = `{"success":"202","messages":[]}`
	if _, err := p.Send(context.Background(), "", "+493023125831", "x"); !channel.IsPermanent(err) {
		t.Errorf("code 202: %v", err)
	}
	f.answer = `{"success":"500","messages":[]}`
	if _, err := p.Send(context.Background(), "", "+493023125831", "x"); err == nil || channel.IsPermanent(err) {
		t.Errorf("code 500: %v", err)
	}
	f.answer = `{"success":"100","messages":[{"id":"1","success":false,"error":"407004"}]}`
	if _, err := p.Send(context.Background(), "", "+493023125831", "x"); !channel.IsPermanent(err) || !strings.Contains(err.Error(), "407004") {
		t.Errorf("an unsubscribed recipient: %v", err)
	}
	wrong := &Seven{APIKey: "other", URL: srv.URL, Client: srv.Client(), Now: time.Now}
	if _, err := wrong.Send(context.Background(), "", "+493023125831", "x"); !channel.IsPermanent(err) {
		t.Errorf("a wrong key: %v", err)
	}
}

type nonces struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (n *nonces) Seen(_ context.Context, nonce string) (bool, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	was := n.seen[nonce]
	n.seen[nonce] = true
	return was, nil
}

func signed(t *testing.T, key, address, body string, at time.Time, nonce string) *http.Request {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, address, strings.NewReader(body))
	ts := strconv.FormatInt(at.Unix(), 10)
	r.Header.Set("X-Timestamp", ts)
	r.Header.Set("X-Nonce", nonce)
	r.Header.Set("X-Signature", SevenSignature(key, ts, nonce, http.MethodPost, address, []byte(body)))
	return r
}

func TestSevenWebhooksAreSignedFreshAndOnce(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	address := "https://pbx.fernhill.example/api/chat/sms/webhook/abc"
	p := &Seven{SigningKey: "sign-key", Now: func() time.Time { return now }, Nonces: &nonces{seen: map[string]bool{}}}
	mo := `{"data":{"id":"681590","sender":"493023125831","system":"493023125005","text":"Hello World","time":"1765015200","message_type":"SMS"},"webhook_event":"sms_mo","webhook_timestamp":"2026-12-06 10:00:00"}`
	evs, err := p.Webhook(signed(t, "sign-key", address, mo, now, "fpPRhAd1s8GXacfR39mWqKPynmmXfJnc"), address, []byte(mo))
	if err != nil || len(evs) != 1 || evs[0].Inbound == nil {
		t.Fatalf("an inbound message: %v %v", evs, err)
	}
	in := evs[0].Inbound
	if in.To != "493023125005" || in.From.Address != "493023125831" || in.Text != "Hello World" || in.ProviderID != "681590" {
		t.Errorf("the message %+v", in)
	}
	_, err = p.Webhook(signed(t, "sign-key", address, mo, now, "fpPRhAd1s8GXacfR39mWqKPynmmXfJnc"), address, []byte(mo))
	if !errors.Is(err, ErrReplay) {
		t.Errorf("the same nonce again: %v", err)
	}
	for name, r := range map[string]*http.Request{
		"another key":     signed(t, "other-key", address, mo, now, "n2"),
		"too old":         signed(t, "sign-key", address, mo, now.Add(-31*time.Second), "n3"),
		"another address": signed(t, "sign-key", "https://elsewhere.example/hook", mo, now, "n4"),
		"no signature":    httptest.NewRequest(http.MethodPost, address, strings.NewReader(mo)),
	} {
		if _, err := p.Webhook(r, address, []byte(mo)); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A changed body fails the signature.
	r := signed(t, "sign-key", address, mo, now, "n5")
	if _, err := p.Webhook(r, address, []byte(strings.Replace(mo, "Hello", "Hallo", 1))); !errors.Is(err, ErrSignature) {
		t.Errorf("a changed body: %v", err)
	}
	dlr := `{"data":{"msg_id":"77149843739","status":"NOTDELIVERED","timestamp":"1765015210.3369","foreign_id":null},"webhook_event":"dlr","webhook_timestamp":"2026-12-06T10:00:10+01:00"}`
	evs, err = p.Webhook(signed(t, "sign-key", address, dlr, now, "n6"), address, []byte(dlr))
	if err != nil || len(evs) != 1 || evs[0].Status == nil {
		t.Fatalf("a delivery report: %v %v", evs, err)
	}
	if s := evs[0].Status; s.ProviderID != "77149843739" || s.State != channel.Failed || s.Reason != "notdelivered" {
		t.Errorf("the report %+v", s)
	}
}

func TestTheTestProviderNeedsATestStackDatabase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		sealer, err := auth.NewSealerFor("0123456789abcdef0123456789abcdef", "neopbx sms keys")
		if err != nil {
			t.Fatal(err)
		}
		s := New(Options{DB: db, Sealer: sealer})
		test := ProviderTest
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Write(ctx, tx, Input{Provider: &test}) }); !errors.Is(err, ErrInvalid) {
			t.Errorf("the test provider on a real database: %v", err)
		}
		seven, key := ProviderSeven, "seven-api-key"
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Write(ctx, tx, Input{Provider: &seven, APIKey: &key}) }); err != nil {
			t.Fatal(err)
		}
		st, err := s.Read(ctx)
		if err != nil || st.Provider != ProviderSeven || !st.APIKeySet || st.SigningKeySet || !strings.HasPrefix(st.WebhookPath, "/api/chat/sms/webhook/") {
			t.Errorf("the settings %+v %v", st, err)
		}
		var raw string
		if err := db.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeySevenAPIKey).Scan(&raw); err != nil || strings.Contains(raw, key) {
			t.Errorf("the key is stored as %q", raw)
		}
		p, err := s.Provider(ctx)
		if err != nil || p == nil || p.(*Seven).APIKey != key {
			t.Errorf("the provider %v %v", p, err)
		}
		// A new webhook token replaces the old one.
		old := st.WebhookPath
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Write(ctx, tx, Input{NewWebhookToken: true}) }); err != nil {
			t.Fatal(err)
		}
		if st, _ := s.Read(ctx); st.WebhookPath == old {
			t.Error("the webhook token stayed")
		}
		if err := db.SetConfig(ctx, MarkerKey, "1"); err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Write(ctx, tx, Input{Provider: &test}) }); err != nil {
			t.Errorf("the test provider on a test stack: %v", err)
		}
		ch := Channel{S: s}
		if !ch.Ready(ctx) {
			t.Fatal("the test channel is not ready")
		}
		id, err := ch.Send(ctx, channel.Outbound{From: "+493023125005", To: channel.Identity{Address: "+493023125831"}, Text: "Hi"})
		if err != nil || id != "test-1" || s.TestProvider().Outbox()[0].Text != "Hi" {
			t.Errorf("sent %q %v", id, err)
		}
		if _, err := ch.Send(ctx, channel.Outbound{To: channel.Identity{Address: TestRefused}}); !channel.IsPermanent(err) {
			t.Errorf("the refused number: %v", err)
		}
		none := ProviderNone
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Write(ctx, tx, Input{Provider: &none}) }); err != nil {
			t.Fatal(err)
		}
		if ch.Ready(ctx) {
			t.Error("the channel is ready without a provider")
		}
	})
}

// Only an answer that says so means that nobody got the text. After any
// other one it is not sent again (channel.Unknown).
func TestSevenSaysWhetherATextMayHaveGoneOut(t *testing.T) {
	const sent, again, refused, unknown = "sent", "again", "refused", "unknown"
	kind := func(err error) string {
		switch {
		case err == nil:
			return sent
		case channel.IsUnknown(err):
			return unknown
		case channel.IsPermanent(err):
			return refused
		}
		return again
	}
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"accepted", 200, `{"success":"100","messages":[{"id":"77","success":true}]}`, sent},
		{"accepted without a message", 200, `{"success":"100","messages":[]}`, sent},
		{"accepted as a bare code", 200, "100", sent},
		{"no credit", 200, `{"success":"500"}`, again},
		{"sent three minutes ago", 200, `{"success":"402"}`, refused},
		{"an error during sending", 200, `{"success":"600"}`, unknown},
		{"another page", 200, "<html>Welcome</html>", unknown},
		{"too many requests", 429, "", again},
		{"not available", 503, "", again},
		{"server error", 500, "", unknown},
		{"no answer behind the gateway", 504, "", unknown},
		{"wrong key", 401, "", refused},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		}))
		_, err := (&Seven{APIKey: "k", URL: srv.URL, Client: srv.Client()}).Send(t.Context(), "", "+493023125801", "Hello")
		if got := kind(err); got != c.want {
			t.Errorf("%s: %s (%v), want %s", c.name, got, err, c.want)
		}
		srv.Close()
	}

	hangs := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err := (&Seven{APIKey: "k", URL: hangs.URL, Client: hangs.Client()}).Send(ctx, "", "+493023125801", "Hello")
	if kind(err) != unknown {
		t.Errorf("no answer in time: %v", err)
	}
	hangs.CloseClientConnections()
	hangs.Close()
	if _, err := (&Seven{APIKey: "k", URL: hangs.URL, Client: http.DefaultClient}).Send(t.Context(), "", "+493023125801", "Hello"); kind(err) != again {
		t.Errorf("nobody listens: %v", err)
	}
}
