package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestEncryptMatchesRFC8291 is the example of RFC 8291, Appendix A.
func TestEncryptMatchesRFC8291(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(mustB64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	uaPublic := mustB64(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	authSecret := mustB64(t, "BTBZMqHH6r4Tts7J_aSIgg")
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"), uaPublic, authSecret,
		encryption{salt: mustB64(t, "DGv6ra1nlYgDCS1FRnbzlw"), key: as})
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Errorf("body\n got %s\nwant %s", b64.EncodeToString(got), want)
	}
	ua, err := ecdh.P256().NewPrivateKey(mustB64(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Decrypt(got, ua, authSecret)
	if err != nil || string(plain) != "When I grow up, I want to be a watermelon" {
		t.Errorf("decrypt: %q %v", plain, err)
	}
}

func TestEncryptRefusesBadKeysAndLargeMessages(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	if _, err := Encrypt([]byte("x"), []byte("not a key"), authSecret); err != ErrBadKeys {
		t.Errorf("a bad key: %v", err)
	}
	if _, err := Encrypt([]byte("x"), ua.PublicKey().Bytes(), authSecret[:8]); err != ErrBadKeys {
		t.Errorf("a short secret: %v", err)
	}
	if _, err := Encrypt(make([]byte, MaxPayload+1), ua.PublicKey().Bytes(), authSecret); err != ErrTooLarge {
		t.Errorf("a large message: %v", err)
	}
	body, err := Encrypt(make([]byte, MaxPayload), ua.PublicKey().Bytes(), authSecret)
	if err != nil || len(body) > 4096 {
		t.Errorf("the largest message makes %d bytes: %v", len(body), err)
	}
}

func TestVAPIDTokensVerifyAndKeysSurviveTheStore(t *testing.T) {
	k, err := NewKeys()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	h, err := k.Authorization("https://fcm.googleapis.com/fcm/send/abc", "https://pbx.fernhill.example", now)
	if err != nil {
		t.Fatal(err)
	}
	if sub, err := VerifyAuthorization(h, k.PublicKey(), "https://fcm.googleapis.com", now); err != nil || sub != "https://pbx.fernhill.example" {
		t.Errorf("verify: %q %v", sub, err)
	}
	if _, err := VerifyAuthorization(h, k.PublicKey(), "https://web.push.apple.com", now); err == nil {
		t.Error("a token for another push service verified")
	}
	if _, err := VerifyAuthorization(h, k.PublicKey(), "https://fcm.googleapis.com", now.Add(13*time.Hour)); err == nil {
		t.Error("an expired token verified")
	}
	other, _ := NewKeys()
	if _, err := VerifyAuthorization(h, other.PublicKey(), "https://fcm.googleapis.com", now); err == nil {
		t.Error("a token verified with another key")
	}
	back, err := parseKeys(k.marshal())
	if err != nil || back.PublicKey() != k.PublicKey() {
		t.Errorf("the key read back: %v", err)
	}
}

func TestOnlyPushServicesOfBrowsersAreEndpoints(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                     true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":      true,
		"https://web.push.apple.com/QGx":                              true,
		"https://api.push.apple.com/3/device/x":                       true,
		"https://push.apple.com.example/x":                            false,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":         true,
		"http://fcm.googleapis.com/fcm/send/abc":                      false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":                false,
		"https://user:pass@fcm.googleapis.com/x":                      false,
		"https://notify.windows.com/x":                                false,
		"https://fcm.googleapis.com.example/x":                        false,
		"https://127.0.0.1/x":                                         false,
		"https://evil.example/?u=https://fcm.googleapis.com/fcm/send": false,
	} {
		if AllowedEndpoint(raw) != want {
			t.Errorf("%s: %v, want %v", raw, !want, want)
		}
	}
}

// pushService is a fake push service: it checks the VAPID token, decrypts
// each message with the browser's keys it knows and keeps it.
type pushService struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	got    []received
	status int
	keys   map[string]browser
	public func() string
}

type received struct {
	path    string
	message Message
	header  http.Header
}

type browser struct {
	private *ecdh.PrivateKey
	auth    []byte
}

func newPushService(t *testing.T) *pushService {
	p := &pushService{t: t, status: http.StatusCreated, keys: map[string]browser{}}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.status != http.StatusCreated {
			w.WriteHeader(p.status)
			return
		}
		if _, err := VerifyAuthorization(r.Header.Get("Authorization"), p.public(), p.srv.URL, time.Now()); err != nil {
			t.Errorf("push service: %v", err)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b := p.keys[r.URL.Path]
		body, _ := io.ReadAll(r.Body)
		plain, err := Decrypt(body, b.private, b.auth)
		if err != nil {
			t.Errorf("push service: decrypt: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var m Message
		if err := json.Unmarshal(plain, &m); err != nil {
			t.Errorf("push service: %s: %v", plain, err)
		}
		p.got = append(p.got, received{path: r.URL.Path, message: m, header: r.Header.Clone()})
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// subscribe makes a browser's subscription at path.
func (p *pushService) subscribe(path string) Input {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	p.mu.Lock()
	p.keys[path] = browser{private: priv, auth: a}
	p.mu.Unlock()
	var in Input
	in.Endpoint = p.srv.URL + path
	in.Keys.P256DH = b64.EncodeToString(priv.PublicKey().Bytes())
	in.Keys.Auth = b64.EncodeToString(a)
	return in
}

func (p *pushService) received() []received {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]received(nil), p.got...)
}

// office has Ben (extension 200 with a desk phone and a web device) and
// Ada (201, desk phone only), each with an account.
type office struct {
	t        *testing.T
	ctx      context.Context
	db       *store.DB
	svc      *Service
	push     *pushService
	ben, ada int64
	benExt   int64
	adaExt   int64
	benDesk  int64
	benWeb   int64
	adaDesk  int64
}

func newOffice(t *testing.T, db *store.DB) *office {
	t.Helper()
	o := &office{t: t, ctx: context.Background(), db: db}
	calls, err := calling.New(db, "test-only-secret-of-web-push")
	if err != nil {
		t.Fatal(err)
	}
	main, err := access.DefaultDepartment(o.ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	o.ben = o.account("ben", main)
	o.ada = o.account("ada", main)
	o.tx(func(tx *store.Tx) error {
		if o.benExt, err = calls.CreateExtension(o.ctx, tx, calling.Extension{Number: "200", DepartmentID: main, AccountID: &o.ben, Name: "Ben Kohl", Enabled: true}); err != nil {
			return err
		}
		if o.adaExt, err = calls.CreateExtension(o.ctx, tx, calling.Extension{Number: "201", DepartmentID: main, AccountID: &o.ada, Name: "Ada Lang", Enabled: true}); err != nil {
			return err
		}
		if o.benDesk, _, err = calls.CreateDevice(o.ctx, tx, calling.Device{ExtensionID: o.benExt, Name: "Desk", Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true}); err != nil {
			return err
		}
		if o.benWeb, _, err = calls.CreateDevice(o.ctx, tx, calling.Device{ExtensionID: o.benExt, Name: "Web caller", Kind: calling.DeviceWeb, Transport: "ws", Enabled: true}); err != nil {
			return err
		}
		o.adaDesk, _, err = calls.CreateDevice(o.ctx, tx, calling.Device{ExtensionID: o.adaExt, Name: "Desk", Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true})
		return err
	})
	sealer, err := auth.NewSealerFor("test-only-secret-of-web-push", "neopbx web push key")
	if err != nil {
		t.Fatal(err)
	}
	o.push = newPushService(t)
	o.svc = New(Options{DB: db, Sealer: sealer, Client: o.push.srv.Client(), Subject: func() string { return "https://pbx.fernhill.example" },
		AllowEndpoint: func(u string) bool { return strings.HasPrefix(u, o.push.srv.URL+"/") }})
	o.push.public = func() string {
		k, err := o.svc.Keys(o.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return k.PublicKey()
	}
	return o
}

func (o *office) tx(fn func(tx *store.Tx) error) {
	o.t.Helper()
	if err := o.db.InTx(o.ctx, fn); err != nil {
		o.t.Fatal(err)
	}
}

func (o *office) account(name string, dept int64) int64 {
	o.t.Helper()
	var id int64
	o.tx(func(tx *store.Tx) error {
		now := store.TimeValue(time.Now())
		var err error
		if id, err = tx.Insert(o.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now); err != nil {
			return err
		}
		_, err = tx.Exec(o.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)`, id, dept, "user", now)
		return err
	})
	return id
}

func (o *office) subscribe(account int64, path string) Subscription {
	o.t.Helper()
	sub, err := o.svc.Check(o.push.subscribe(path))
	if err != nil {
		o.t.Fatal(err)
	}
	var saved Subscription
	o.tx(func(tx *store.Tx) error {
		// A browser subscribes in a session of its own, which the
		// subscription goes with.
		now := time.Now()
		session, err := tx.Insert(o.ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
			fmt.Sprintf("%s-%d", path, now.UnixNano()), account, store.TimeValue(now), store.TimeValue(now), store.TimeValue(now.Add(time.Hour)))
		if err != nil {
			return err
		}
		saved, _, err = o.svc.Save(o.ctx, tx, account, session, sub)
		return err
	})
	return saved
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

func TestARingingCallIsPushedOnceWithoutTheCallerUnlessTheSettingSaysSo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben-laptop")
		o.subscribe(o.ada, "/ada-phone")
		n := NewNotifier(o.svc)
		call := &engine.CallSnapshot{ID: "c1", State: engine.CallRinging,
			From: engine.Party{ExtensionID: id(o.adaExt), Extension: "201", Name: "Ada Lang", DeviceID: id(o.adaDesk)},
			To:   engine.Party{ExtensionID: id(o.benExt), Extension: "200", Name: "Ben Kohl", Number: "200"}, Ringing: []string{id(o.benDesk)}}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
		// The same call rings again (another device joins): no second push.
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
		n.Drain(o.ctx)
		got := o.push.received()
		if len(got) != 1 || got[0].path != "/ben-laptop" {
			t.Fatalf("pushes %+v", got)
		}
		m := got[0].message
		if m.Type != "call" || m.CallID != "c1" || m.FromName != "" || m.FromNumber != "" {
			t.Errorf("the push says %+v", m)
		}
		if h := got[0].header; h.Get("Urgency") != "high" || h.Get("TTL") != "45" || h.Get("Content-Encoding") != "aes128gcm" || h.Get("Topic") != "c1" {
			t.Errorf("headers %v", h)
		}
		// Nobody took it: Ben's browser hears that it was missed.
		ended := *call
		ended.State, ended.Ringing = engine.CallEnded, nil
		n.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: &ended})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 2 || got[1].message.Type != "missed" || got[1].message.CallID != "c1" || got[1].message.AsFax {
			t.Fatalf("after the end %+v", got)
		}
		// With the setting on, the caller comes along.
		o.tx(func(tx *store.Tx) error {
			return WriteSettings(o.ctx, tx, Settings{Enabled: true, ShowCaller: true}, time.Now())
		})
		call2 := *call
		call2.ID = "c2"
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: &call2})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 3 || got[2].message.FromName != "Ada Lang" || got[2].message.FromNumber != "201" {
			t.Fatalf("with the caller %+v", got)
		}
		// Push switched off: nothing.
		o.tx(func(tx *store.Tx) error { return WriteSettings(o.ctx, tx, Settings{Enabled: false}, time.Now()) })
		call3 := *call
		call3.ID = "c3"
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: &call3})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 3 {
			t.Fatalf("push off still pushed: %+v", got[3:])
		}
	})
}

func TestNoPushWhileATabHoldsTheWebCallerOrForTheCallersOwnCall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben-laptop")
		n := NewNotifier(o.svc)
		web := id(o.benWeb)
		n.SetConnected(func(d string) bool { return d == web })
		call := &engine.CallSnapshot{ID: "c1", State: engine.CallRinging, From: engine.Party{ExtensionID: id(o.adaExt), Extension: "201"},
			To: engine.Party{ExtensionID: id(o.benExt), Extension: "200"}, Ringing: []string{id(o.benDesk), web}}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
		n.Drain(o.ctx)
		// Ben calls Ada from his desk phone: his own call is no reason to
		// wake his browser.
		n.SetConnected(func(string) bool { return false })
		own := &engine.CallSnapshot{ID: "c2", State: engine.CallRinging, From: engine.Party{ExtensionID: id(o.benExt), Extension: "200", DeviceID: id(o.benDesk)},
			To: engine.Party{ExtensionID: id(o.adaExt), Extension: "201"}, Ringing: []string{id(o.adaDesk)}}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: own})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 0 {
			t.Fatalf("pushes %+v", got)
		}
		// The tab closed: the next call is pushed.
		call.ID = "c3"
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 1 {
			t.Fatalf("pushes once the tab closed: %+v", got)
		}
	})
}

func TestAGoneSubscriptionIsDeletedAndAFailedOneKeepsItsError(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		sub := o.subscribe(o.ben, "/ben-laptop")
		o.push.status = http.StatusInternalServerError
		sent, failed, err := o.svc.SendTo(o.ctx, []int64{o.ben}, Message{Type: "test", At: "2026-12-05T10:00:00.000Z"})
		if err != nil || sent != 0 || failed != 1 {
			t.Fatalf("sent %d failed %d: %v", sent, failed, err)
		}
		got, err := o.svc.Get(o.ctx, db, o.ben, sub.ID)
		if err != nil || !strings.Contains(got.LastError, "500") || got.LastSentAt != nil {
			t.Errorf("after a failure %+v %v", got, err)
		}
		o.push.status = http.StatusGone
		if _, _, err := o.svc.SendTo(o.ctx, []int64{o.ben}, Message{Type: "test"}); err != nil {
			t.Fatal(err)
		}
		if _, err := o.svc.Get(o.ctx, db, o.ben, sub.ID); err != ErrNotFound {
			t.Errorf("a gone subscription is still there: %v", err)
		}
	})
}

func TestSubscriptionsMoveWithTheirBrowserAndKeepTheNewest(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		first := o.subscribe(o.ben, "/shared")
		// Ada signs in to the same browser: the subscription is hers now.
		moved := o.subscribe(o.ada, "/shared")
		if moved.ID != first.ID {
			t.Errorf("a new row for the same endpoint")
		}
		if _, total, _ := o.svc.List(o.ctx, db, o.ben, 50, 0); total != 0 {
			t.Errorf("Ben keeps %d subscriptions", total)
		}
		for i := 0; i < MaxSubscriptions+2; i++ {
			o.subscribe(o.ben, "/ben-"+string(rune('a'+i)))
		}
		subs, total, err := o.svc.List(o.ctx, db, o.ben, 50, 0)
		if err != nil || total != MaxSubscriptions || len(subs) != MaxSubscriptions {
			t.Fatalf("%d of %d: %v", len(subs), total, err)
		}
		if _, err := o.svc.Check(Input{Endpoint: "https://evil.example/x"}); err != ErrEndpoint {
			t.Errorf("a made-up endpoint: %v", err)
		}
		in := o.push.subscribe("/x")
		in.Keys.Auth = "short"
		if _, err := o.svc.Check(in); err != ErrKeys {
			t.Errorf("a short auth secret: %v", err)
		}
	})
}

func TestAChatMessageIsPushedWithItsConversationAndNoText(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben")
		sent, failed, err := o.svc.SendTo(o.ctx, []int64{o.ben}, Message{Type: "chat", ConversationID: "42", At: "2026-12-06T10:00:00.000Z"})
		if err != nil || sent != 1 || failed != 0 {
			t.Fatalf("sent %d, failed %d, %v", sent, failed, err)
		}
		got := o.push.received()
		if len(got) != 1 || got[0].message.Type != "chat" || got[0].message.ConversationID != "42" || got[0].message.CallID != "" {
			t.Fatalf("the push %+v", got)
		}
		if h := got[0].header; h.Get("Topic") != "chat42" || h.Get("Urgency") != "normal" || h.Get("TTL") != "3600" {
			t.Errorf("the headers: topic %q, urgency %q, TTL %q", h.Get("Topic"), h.Get("Urgency"), h.Get("TTL"))
		}
	})
}

// A call fax detection took from Ben's ringing phone is answered by the
// fax: Ben's browser hears "missed" only when no page arrived (#1461).
func TestACallDivertedAsAFaxIsPushedAsMissedOnlyWithoutAPage(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben-laptop")
		n := NewNotifier(o.svc)
		for i, missed := range []bool{false, true} {
			call := &engine.CallSnapshot{ID: fmt.Sprintf("f%d", i), State: engine.CallRinging,
				To: engine.Party{ExtensionID: id(o.benExt), Extension: "200", Name: "Ben Kohl", Number: "200"}, Ringing: []string{id(o.benDesk)}}
			n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: call})
			answered := *call
			answered.State, answered.Ringing, answered.AnsweredAt, answered.FaxDiverted = engine.CallTalking, nil, time.Now(), true
			n.Publish(engine.LiveEvent{Type: engine.LiveCallAnswered, At: time.Now(), Call: &answered})
			ended := answered
			ended.State, ended.MissedAsFax = engine.CallEnded, missed
			n.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: &ended})
			n.Drain(o.ctx)
			var types []string
			for _, p := range o.push.received() {
				if p.message.CallID == call.ID {
					types = append(types, p.message.Type)
					// The missed message says it sounded like a fax machine
					if p.message.Type == "missed" && !p.message.AsFax {
						t.Fatalf("missed %v: the missed message has no as_fax", missed)
					}
				}
			}
			want := "call"
			if missed {
				want = "call missed"
			}
			if strings.Join(types, " ") != want {
				t.Fatalf("missed %v: pushes %v, want %s", missed, types, want)
			}
		}
	})
}

// A status with push off keeps calls from the person's browsers, also when
// the call rings somebody else for them, and not the emergency service's
// call-back (EXT-14).
func TestAStatusWithPushOffKeepsCallsFromItsBrowsers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben-laptop")
		o.subscribe(o.ada, "/ada-phone")
		n := NewNotifier(o.svc)
		n.SetPushOff(func(x string) bool { return x == id(o.benExt) })
		// The call to Ben rings Ada's phone too
		call := engine.CallSnapshot{ID: "c1", State: engine.CallRinging, From: engine.Party{Number: "+493023125123"},
			To: engine.Party{ExtensionID: id(o.benExt), Extension: "200"}, Ringing: []string{id(o.benDesk), id(o.adaDesk)}}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: &call})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 1 || got[0].path != "/ada-phone" {
			t.Fatalf("pushes %+v, want Ada's only", got)
		}
		back := call
		back.ID, back.CallBack, back.Ringing = "c2", true, []string{id(o.benDesk)}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, At: time.Now(), Call: &back})
		n.Drain(o.ctx)
		if got := o.push.received(); len(got) != 2 || got[1].path != "/ben-laptop" {
			t.Fatalf("pushes %+v, want Ben's for the call-back", got)
		}
	})
}

// A queue offers its caller to agents, and somebody is added to a call that
// talks: neither sends call.ringing, and both reach the person's closed
// browser by the rules of a direct call (#2677): the status, an open tab
// and the emergency service calling back.
func TestAQueueOfferAndAnAddedPersonReachAClosedBrowser(t *testing.T) {
	queue := func(o *office, callID string) engine.CallSnapshot {
		return engine.CallSnapshot{ID: callID, State: engine.CallRouting, From: engine.Party{Number: "+493023125123"},
			To: engine.Party{Name: "Support", Number: "801"}, Queues: []string{"1"}, RingingForIDs: []string{id(o.benExt)}}
	}
	added := func(o *office, callID string) engine.CallSnapshot {
		return engine.CallSnapshot{ID: callID, State: engine.CallTalking, From: engine.Party{Number: "+493023125123"},
			To: engine.Party{ExtensionID: id(o.adaExt), Extension: "201"}, AnsweredBy: &engine.Party{ExtensionID: id(o.adaExt)}, AnsweredAt: time.Now(),
			Ringing: []string{id(o.benDesk)}, RingingForIDs: []string{id(o.benExt)}, WakeCaller: asterisk.Party{Name: "Ada Lang", Number: "201"},
			Adding: &engine.AddState{Party: engine.Party{ExtensionID: id(o.benExt), Extension: "200"}, State: engine.AddRinging}}
	}
	for name, call := range map[string]func(*office, string) engine.CallSnapshot{"a queue offer": queue, "an added person": added} {
		t.Run(name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				o := newOffice(t, db)
				o.subscribe(o.ben, "/ben-laptop")
				o.subscribe(o.ada, "/ada-phone")
				o.tx(func(tx *store.Tx) error {
					return WriteSettings(o.ctx, tx, Settings{Enabled: true, ShowCaller: true}, time.Now())
				})
				n := NewNotifier(o.svc)
				send := func(typ engine.LiveEventType, c engine.CallSnapshot) []received {
					t.Helper()
					before := len(o.push.received())
					n.Publish(engine.LiveEvent{Type: typ, At: time.Now(), Call: &c})
					n.Drain(o.ctx)
					return o.push.received()[before:]
				}
				got := send(engine.LiveCallChanged, call(o, "c1"))
				if len(got) != 1 || got[0].path != "/ben-laptop" || got[0].message.Type != "call" || got[0].message.CallID != "c1" {
					t.Fatalf("pushes %+v, want Ben's", got)
				}
				who := "+493023125123"
				if name == "an added person" {
					who = "201"
				}
				if got[0].message.FromNumber != who {
					t.Errorf("the push names %q, want %q", got[0].message.FromNumber, who)
				}
				if got := send(engine.LiveCallChanged, call(o, "c1")); len(got) != 0 {
					t.Errorf("the same ringing is pushed twice: %+v", got)
				}

				n.SetPushOff(func(x string) bool { return x == id(o.benExt) })
				if got := send(engine.LiveCallChanged, call(o, "c2")); len(got) != 0 {
					t.Errorf("pushed although the status has push off: %+v", got)
				}
				back := call(o, "c3")
				back.CallBack = true
				if got := send(engine.LiveCallChanged, back); len(got) != 1 {
					t.Errorf("the emergency service calling back is not pushed: %+v", got)
				}
				n.SetPushOff(nil)
				n.SetConnected(func(d string) bool { return d == id(o.benWeb) })
				if got := send(engine.LiveCallChanged, call(o, "c4")); len(got) != 0 {
					t.Errorf("pushed although a tab is open: %+v", got)
				}
			})
		})
	}
}

// Agents that were offered a queue's caller hear nothing once another took
// the call, however it changes then, and "missed" when the caller gave up.
func TestAQueueCallTakenByAnotherAgentIsNotPushedAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		o.subscribe(o.ben, "/ben-laptop")
		n := NewNotifier(o.svc)
		types := func() string {
			n.Drain(o.ctx)
			var out []string
			for _, p := range o.push.received() {
				out = append(out, p.message.Type)
			}
			return strings.Join(out, " ")
		}
		offer := engine.CallSnapshot{ID: "c1", State: engine.CallRouting, From: engine.Party{Number: "+493023125123"},
			Queues: []string{"1"}, RingingForIDs: []string{id(o.benExt), id(o.adaExt)}}
		n.Publish(engine.LiveEvent{Type: engine.LiveCallChanged, At: time.Now(), Call: &offer})
		taken := offer
		taken.State, taken.AnsweredAt, taken.AnsweredBy = engine.CallTalking, time.Now(), &engine.Party{ExtensionID: id(o.adaExt)}
		// Ben's phone still stops ringing when these go out
		for _, typ := range []engine.LiveEventType{engine.LiveCallAnswered, engine.LiveCallChanged} {
			n.Publish(engine.LiveEvent{Type: typ, At: time.Now(), Call: &taken})
		}
		ended := taken
		ended.State = engine.CallEnded
		n.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: &ended})
		if got := types(); got != "call" {
			t.Errorf("pushes %q, want one call", got)
		}
		gaveUp := offer
		gaveUp.ID = "c2"
		n.Publish(engine.LiveEvent{Type: engine.LiveCallChanged, At: time.Now(), Call: &gaveUp})
		over := gaveUp
		over.State, over.RingingForIDs = engine.CallEnded, nil
		n.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, At: time.Now(), Call: &over})
		if got := types(); got != "call call missed" {
			t.Errorf("pushes %q, want a missed call after the caller gave up", got)
		}
	})
}
