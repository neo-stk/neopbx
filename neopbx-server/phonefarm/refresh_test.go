package phonefarm_test

import (
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// waitUntil polls a condition of the test's registrar.
func waitUntil(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not within %v", what, d)
		}
	}
}

// A phone renews its registration and its subscription at half of the time
// granted (#8), again and again, and stops with unregister and
// unsubscribe. With NoRefresh it renews nothing.
func TestThePhoneRenewsWhatItWasGranted(t *testing.T) {
	t.Parallel()
	reg := phonefarm.NewTestRegistrar(t, map[string]string{"alice": "secret-a"})
	reg.GrantAtMost(1)
	f := phonefarm.New(t, phonefarm.WithRegistrar(reg.Addr()))
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Password("secret-a"))
	must(t, alice.Register(ctx))
	sub, err := alice.SubscribeMWI(ctx)
	must(t, err)
	waitUntil(t, 4*time.Second, "three REGISTERs and three SUBSCRIBEs", func() bool {
		return reg.Registers() >= 3 && len(reg.SubscribeTags()) >= 3
	})
	if tags := reg.SubscribeTags(); tags[0] != "" || tags[1] == "" || tags[2] != tags[1] {
		t.Errorf("the SUBSCRIBEs have the To tags %q, want one new and the rest in its dialog", tags)
	}
	must(t, alice.Unregister(ctx))
	must(t, sub.Unsubscribe(ctx))
	regs, subs := reg.Registers(), len(reg.SubscribeTags())
	time.Sleep(1200 * time.Millisecond)
	if reg.Registers() != regs || len(reg.SubscribeTags()) != subs {
		t.Error("the phone went on renewing after unregister and unsubscribe")
	}

	quiet := f.Phone("alice", phonefarm.Password("secret-a"), phonefarm.Configure(func(c *phonefarm.Config) { c.NoRefresh = true }))
	must(t, quiet.Register(ctx))
	regs = reg.Registers()
	time.Sleep(1200 * time.Millisecond)
	if reg.Registers() != regs {
		t.Error("a phone with NoRefresh renewed its registration")
	}
}

// A far side that challenges every request inside the call gets each one
// again with the right credentials, and the ACK of the re-INVITE carries
// them too (#8).
func TestRequestsInACallAnswerAChallenge(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Password("pw"), phonefarm.Configure(func(c *phonefarm.Config) { c.KeepCallAfterTransfer = true }))
	peer := newNATPeer(t)
	out, err := alice.Dial(ctx, "peer@"+peer.front.LocalAddr().String())
	must(t, err)
	invite, from := peer.read(peer.front, sip.INVITE)
	peer.answer(peer.front, invite, from, 200, "OK", peer.sdp("sendrecv"))
	must(t, out.WaitAnswered(ctx))
	peer.read(peer.back, sip.ACK)

	var last uint32
	// challenged reads the request twice: refused with code, then with
	// credentials, which it checks.
	challenged := func(method sip.RequestMethod, code int) (*sip.Request, string) {
		t.Helper()
		asks, answers := "WWW-Authenticate", "Authorization"
		if code == 407 {
			asks, answers = "Proxy-Authenticate", "Proxy-Authorization"
		}
		req, from := peer.read(peer.back, method)
		if req.GetHeader(answers) != nil {
			t.Errorf("the first %s carries credentials already", method)
		}
		chal := digest.Challenge{Realm: "example.com", Nonce: "n" + string(method), Algorithm: "MD5", QOP: []string{"auth"}}
		res := sip.NewResponseFromRequest(req, code, "Challenge", nil)
		res.AppendHeader(sip.NewHeader(asks, chal.String()))
		peer.send(peer.front, res, from)
		again, from := peer.read(peer.back, method)
		if a, b := req.CSeq().SeqNo, again.CSeq().SeqNo; a <= last || b <= a {
			t.Errorf("%s: CSeq %d, then %d, after %d", method, a, b, last)
		}
		last = again.CSeq().SeqNo
		h := again.GetHeader(answers)
		if h == nil {
			t.Fatalf("the second %s has no %s", method, answers)
		}
		cred, err := digest.ParseCredentials(h.Value())
		must(t, err)
		want, err := digest.Digest(&chal, digest.Options{Method: string(method), URI: cred.URI, Username: "alice", Password: "pw", Count: cred.Nc, Cnonce: cred.Cnonce})
		must(t, err)
		if cred.Response != want.Response {
			t.Errorf("%s: wrong digest in %s", method, h.Value())
		}
		return again, from
	}
	run := func(fn func() error) chan error {
		done := make(chan error, 1)
		go func() { done <- fn() }()
		return done
	}

	held := run(func() error { return out.Hold(ctx) })
	req, from := challenged(sip.INVITE, 401)
	peer.answer(peer.front, req, from, 200, "OK", peer.sdp("recvonly"))
	// The first ACK is the transaction's, for the 401.
	ack, _ := peer.read(peer.back, sip.ACK)
	if ack.CSeq().SeqNo != last {
		ack, _ = peer.read(peer.back, sip.ACK)
	}
	if ack.CSeq().SeqNo != last || ack.GetHeader("Authorization") == nil {
		t.Errorf("the ACK of the re-INVITE has CSeq %d (want %d) and credentials %v", ack.CSeq().SeqNo, last, ack.GetHeader("Authorization"))
	}
	must(t, <-held)

	referred := run(func() error { return out.Transfer(ctx, "sip:carol@127.0.0.1:9") })
	req, from = challenged(sip.REFER, 407)
	if h := req.GetHeader("Refer-To"); h == nil || !strings.Contains(h.Value(), "carol") {
		t.Errorf("the second REFER has Refer-To %v", h)
	}
	peer.answer(peer.front, req, from, 202, "Accepted", "")
	must(t, <-referred)

	hungUp := run(func() error { return out.Hangup(ctx) })
	req, from = challenged(sip.BYE, 401)
	peer.answer(peer.front, req, from, 200, "OK", "")
	must(t, <-hungUp)
}
