package phonefarm

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
)

// testRegistrar is a small registrar with digest authentication for the
// self-tests. It also accepts message-summary subscriptions and sends one
// NOTIFY for each.
type testRegistrar struct {
	t      testing.TB
	addr   string
	realm  string
	alg    string // digest algorithm of the challenges, MD5 unless set
	users  map[string]string
	ua     *sipgo.UserAgent
	client *sipgo.Client
	conn   net.PacketConn
	wg     sync.WaitGroup

	mu       sync.Mutex
	bindings map[string]string // user -> contact URI
	nonce    int
	closed   bool // set before cleanup waits for wg
	lastUA   string
	subTags  []string // the To tag of each SUBSCRIBE, "" for a new one
	grant    int      // the longest lifetime granted in seconds, 0 for any
	regs     int      // accepted REGISTERs
}

// NewTestRegistrar starts a registrar for the self-tests. The external
// test package reaches it through this exported name.
func NewTestRegistrar(t testing.TB, users map[string]string) *testRegistrar {
	t.Helper()
	r := &testRegistrar{t: t, realm: "example.com", users: users, bindings: map[string]string{}}
	ua, err := sipgo.NewUA(sipgo.WithUserAgent("test-registrar"))
	if err != nil {
		t.Fatal(err)
	}
	r.ua = ua
	srv, err := sipgo.NewServer(ua)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.conn = conn
	r.addr = conn.LocalAddr().String()
	r.client, err = sipgo.NewClient(ua, sipgo.WithClientHostname("127.0.0.1"),
		sipgo.WithClientPort(conn.LocalAddr().(*net.UDPAddr).Port), sipgo.WithClientConnectionAddr(r.addr))
	if err != nil {
		t.Fatal(err)
	}
	srv.OnRegister(r.handleRegister)
	srv.OnSubscribe(r.handleSubscribe)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		_ = srv.ServeUDP(conn)
	}()
	t.Cleanup(func() {
		r.mu.Lock()
		r.closed = true
		r.mu.Unlock()
		_ = r.ua.Close()
		_ = r.conn.Close()
		r.wg.Wait()
	})
	return r
}

// LastUserAgent is the User-Agent of the last SUBSCRIBE.
func (r *testRegistrar) LastUserAgent() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastUA
}

// SubscribeTags lists the To tag of every authorized SUBSCRIBE in order;
// "" is a new subscription, a tag is one inside a dialog.
func (r *testRegistrar) SubscribeTags() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.subTags...)
}

// authorized checks the request's digest credentials and sends a challenge
// when they are missing or wrong. It returns the user on success.
func (r *testRegistrar) authorized(req *sip.Request, tx sip.ServerTransaction) (string, bool) {
	r.mu.Lock()
	r.nonce++
	nonce := fmt.Sprintf("nonce%d", r.nonce)
	r.mu.Unlock()
	challenge := func() {
		chal := digest.Challenge{Realm: r.realm, Nonce: nonce, Algorithm: r.algorithm(), QOP: []string{"auth"}}
		res := sip.NewResponseFromRequest(req, 401, "Unauthorized", nil)
		res.AppendHeader(sip.NewHeader("WWW-Authenticate", chal.String()))
		_ = tx.Respond(res)
	}
	h := req.GetHeader("Authorization")
	if h == nil {
		challenge()
		return "", false
	}
	cred, err := digest.ParseCredentials(h.Value())
	if err != nil {
		respond(tx, req, 400, "Bad Authorization")
		return "", false
	}
	if cred.Algorithm != r.algorithm() {
		respond(tx, req, 400, "Wrong Digest Algorithm")
		return "", false
	}
	pw, ok := r.users[cred.Username]
	if !ok {
		respond(tx, req, 403, "Forbidden")
		return "", false
	}
	want, err := digest.Digest(&digest.Challenge{Realm: cred.Realm, Nonce: cred.Nonce, Algorithm: cred.Algorithm, QOP: []string{cred.QOP}, Opaque: cred.Opaque},
		digest.Options{Method: string(req.Method), URI: cred.URI, Username: cred.Username, Password: pw, Count: cred.Nc, Cnonce: cred.Cnonce})
	if err != nil || want.Response != cred.Response {
		respond(tx, req, 403, "Forbidden")
		return "", false
	}
	return cred.Username, true
}

func (r *testRegistrar) handleRegister(req *sip.Request, tx sip.ServerTransaction) {
	user, ok := r.authorized(req, tx)
	if !ok {
		return
	}
	expires := 3600
	if h := req.GetHeader("Expires"); h != nil {
		expires, _ = strconv.Atoi(h.Value())
	}
	expires = r.granted(expires)
	r.mu.Lock()
	r.regs++
	if expires == 0 {
		delete(r.bindings, user)
	} else if c := req.Contact(); c != nil {
		r.bindings[user] = c.Address.String()
	}
	r.mu.Unlock()
	res := sip.NewResponseFromRequest(req, 200, "OK", nil)
	if c := req.Contact(); c != nil {
		granted := *c
		granted.Params = sip.NewParams()
		granted.Params.Add("expires", strconv.Itoa(expires))
		res.AppendHeader(&granted)
	}
	_ = tx.Respond(res)
}

// GrantAtMost makes the registrar grant registrations and subscriptions for
// at most that many seconds.
func (r *testRegistrar) GrantAtMost(seconds int) {
	r.mu.Lock()
	r.grant = seconds
	r.mu.Unlock()
}

func (r *testRegistrar) granted(asked int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.grant > 0 {
		return min(asked, r.grant)
	}
	return asked
}

// Registers counts the accepted REGISTER requests.
func (r *testRegistrar) Registers() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.regs
}

// ChallengeWith sets the digest algorithm of the registrar's challenges,
// such as SHA-256.
func (r *testRegistrar) ChallengeWith(alg string) {
	r.mu.Lock()
	r.alg = alg
	r.mu.Unlock()
}

func (r *testRegistrar) algorithm() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.alg == "" {
		return "MD5"
	}
	return r.alg
}

// Addr is the registrar's host:port.
func (r *testRegistrar) Addr() string { return r.addr }

// Binding is the contact a user registered, or "".
func (r *testRegistrar) Binding(user string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bindings[user]
}

func (r *testRegistrar) handleSubscribe(req *sip.Request, tx sip.ServerTransaction) {
	if _, ok := r.authorized(req, tx); !ok {
		return
	}
	r.mu.Lock()
	if h := req.GetHeader("User-Agent"); h != nil {
		r.lastUA = h.Value()
	}
	toTag, _ := req.To().Params.Get("tag")
	r.subTags = append(r.subTags, toTag)
	r.mu.Unlock()
	if ev := req.GetHeader("Event"); ev == nil || ev.Value() != "message-summary" {
		respond(tx, req, 489, "Bad Event")
		return
	}
	expires := 600
	if h := req.GetHeader("Expires"); h != nil {
		expires, _ = strconv.Atoi(h.Value())
	}
	expires = r.granted(expires)
	res := sip.NewResponseFromRequest(req, 200, "OK", nil)
	tag := "reg" + strconv.Itoa(int(time.Now().UnixNano()%1e6))
	if t, ok := req.To().Params.Get("tag"); ok {
		tag = t
	} else {
		res.To().Params.Add("tag", tag)
	}
	res.AppendHeader(&sip.ContactHeader{Address: sip.Uri{Scheme: "sip", Host: "127.0.0.1", Port: r.conn.LocalAddr().(*net.UDPAddr).Port}})
	res.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(expires)))
	_ = tx.Respond(res)

	state := "active;expires=" + strconv.Itoa(expires)
	if expires == 0 {
		state = "terminated;reason=timeout"
	}
	notify := sip.NewRequest(sip.NOTIFY, req.Contact().Address)
	from := req.To().AsFrom()
	from.Params = sip.NewParams()
	from.Params.Add("tag", tag)
	to := req.From().AsTo()
	callID := sip.CallIDHeader(req.CallID().Value())
	notify.AppendHeader(&from)
	notify.AppendHeader(&to)
	notify.AppendHeader(&callID)
	notify.AppendHeader(&sip.CSeqHeader{SeqNo: uint32(time.Now().UnixNano() % 1e6), MethodName: sip.NOTIFY})
	notify.AppendHeader(sip.NewHeader("Event", "message-summary"))
	notify.AppendHeader(sip.NewHeader("Subscription-State", state))
	notify.AppendHeader(sip.NewHeader("Content-Type", "application/simple-message-summary"))
	notify.SetBody([]byte("Messages-Waiting: yes\r\nMessage-Account: sip:mailbox@example.com\r\nVoice-Message: 2/1 (0/0)\r\n"))
	// The subscriber gets the 200 OK before this point, so its test can
	// end and the cleanup can already wait for wg here.
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := r.client.Do(ctx, notify); err != nil {
			r.t.Logf("registrar: NOTIFY failed: %v", err)
		}
	}()
}
