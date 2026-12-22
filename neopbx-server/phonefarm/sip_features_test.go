package phonefarm_test

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// configured is a phone option that sets fields of the configuration.
func configured(fn func(*phonefarm.Config)) phonefarm.PhoneOption { return phonefarm.Configure(fn) }

// Early media both ways before the answer (#9), reliably with PRACK and
// without: the callee sends its tone with the 183, a caller with EarlyMedia
// answers with its own, and the call goes on as usual once answered.
func TestEarlyMedia(t *testing.T) {
	t.Parallel()
	for _, prack := range []bool{false, true} {
		name := "plain"
		if prack {
			name = "prack"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t)
			ctx := f.Context()
			opt := configured(func(c *phonefarm.Config) { c.EarlyMedia, c.PRACK = true, prack })
			alice, bob := f.Phone("alice", opt), f.Phone("bob", opt)
			out, err := alice.Dial(ctx, bob.URI())
			must(t, err)
			in, err := bob.WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			must(t, in.Progress(ctx))
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
			if out.State() != phonefarm.Calling || in.State() != phonefarm.Incoming {
				t.Fatalf("the call is %s and %s during early media", out.State(), in.State())
			}
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
			// The requests after the PRACKs have a CSeq the far side takes.
			must(t, out.Hold(ctx))
			must(t, in.WaitRemoteHold(ctx, true))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			want := 0
			if prack {
				want = 2 // the 180 and the 183
			}
			if n := strings.Count(bob.Log(), "the caller confirmed the provisional response"); n != want {
				t.Errorf("bob got %d PRACKs, want %d", n, want)
			}
		})
	}
}

// Without EarlyMedia a caller listens to early media and stays silent, and
// a caller that gives up ends it.
func TestACallerWithoutEarlyMediaOnlyListens(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	out, err := alice.Dial(ctx, bob.URI())
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Progress(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsSilence(ctx))
	if n := in.Stats().PacketsReceived; n != 0 {
		t.Errorf("bob received %d packets before the answer", n)
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
}

// The answer came in a reliable 183, so the 200 OK carries no SDP, as
// Asterisk sends it: the call is up with the media of the 183.
func TestAnAnswerWithoutSDPAfterAReliableOne(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", configured(func(c *phonefarm.Config) { c.PRACK = true }))
	peer := newNATPeer(t)
	out, err := alice.Dial(ctx, "peer@"+peer.front.LocalAddr().String())
	must(t, err)
	invite, from := peer.read(peer.front, "INVITE")
	peer.reliable = "7"
	peer.answer(peer.front, invite, from, 183, "Session Progress", peer.sdp("sendrecv"))
	prack, prackFrom := peer.read(peer.back, "PRACK")
	if h := prack.GetHeader("RAck"); h == nil || h.Value() != "7 1 INVITE" {
		t.Errorf("the PRACK carries RAck %v", h)
	}
	peer.reliable = ""
	peer.answer(peer.front, prack, prackFrom, 200, "OK", "")
	peer.answer(peer.front, invite, from, 200, "OK", "")
	must(t, out.WaitAnswered(ctx))
	hungUp := make(chan error, 1)
	go func() { hungUp <- out.Hangup(ctx) }()
	bye, from := peer.read(peer.back, "BYE")
	if a, b := prack.CSeq().SeqNo, bye.CSeq().SeqNo; b <= a {
		t.Errorf("the BYE has CSeq %d after the PRACK's %d", b, a)
	}
	peer.answer(peer.front, bye, from, 200, "OK", "")
	must(t, <-hungUp)
	if out.Status() != 200 {
		t.Errorf("the call ended with status %d", out.Status())
	}
}

// A phone sends keys as SIP INFO (#9).
func TestDTMFWithSIPInfo(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice", phonefarm.SendsDTMF(phonefarm.DTMFInfo)), f.Phone("bob")
	out, in := connect(t, ctx, alice, bob)
	must(t, out.SendDTMF(ctx, "159*0#D"))
	must(t, in.WaitDTMF(ctx, "159*0#D"))
	if n := strings.Count(bob.Log(), "(SIP INFO)"); n != 7 {
		t.Errorf("bob got %d keys as SIP INFO, want 7", n)
	}
	must(t, in.HearsOnly(ctx, alice.Tone()))
}

// The session timer (#9): the side that has to refreshes at half of the
// time, whichever it is, and the call goes on; a side whose far side does
// not refresh hangs up.
func TestSessionTimer(t *testing.T) {
	t.Parallel()
	timer := func(who phonefarm.Refresher) phonefarm.PhoneOption {
		return configured(func(c *phonefarm.Config) { c.SessionExpires, c.SessionRefresher = 2*time.Second, who })
	}
	for _, who := range []phonefarm.Refresher{phonefarm.RefresherUAC, phonefarm.RefresherUAS} {
		t.Run("refresher "+string(who), func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t)
			ctx := f.Context()
			alice, bob := f.Phone("alice", timer(who)), f.Phone("bob", timer(""))
			out, in := connect(t, ctx, alice, bob)
			from, to := out, in
			if who == phonefarm.RefresherUAS {
				from, to = in, out
			}
			waitUntil(t, 6*time.Second, "two refreshes", func() bool {
				sent, _ := from.SessionRefreshes()
				_, received := to.SessionRefreshes()
				return sent >= 2 && received >= 2
			})
			if sent, _ := to.SessionRefreshes(); sent != 0 {
				t.Errorf("the other side sent %d refreshes too", sent)
			}
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
			must(t, out.Hangup(ctx))
		})
	}
	t.Run("no refresh", func(t *testing.T) {
		t.Parallel()
		f := phonefarm.New(t)
		ctx := f.Context()
		alice := f.Phone("alice", timer(phonefarm.RefresherUAS))
		peer := newNATPeer(t)
		out, err := alice.Dial(ctx, "peer@"+peer.front.LocalAddr().String())
		must(t, err)
		invite, from := peer.read(peer.front, "INVITE")
		if h := invite.GetHeader("Session-Expires"); h == nil || h.Value() != "2;refresher=uas" {
			t.Errorf("the INVITE asks for %v", h)
		}
		peer.agreeTimer = "2;refresher=uas"
		peer.answer(peer.front, invite, from, 200, "OK", peer.sdp("sendrecv"))
		must(t, out.WaitAnswered(ctx))
		bye, from := peer.read(peer.back, "BYE")
		peer.agreeTimer = ""
		peer.answer(peer.front, bye, from, 200, "OK", "")
		must(t, out.WaitEnded(ctx))
		if out.EndedByRemote() {
			t.Error("the call counts as ended by the far side")
		}
	})
}

// A phone with SymmetricRTP answers audio where it comes from, not where
// the SDP says (#9): the peer's SDP names a socket nobody reads.
func TestSymmetricRTP(t *testing.T) {
	t.Parallel()
	for _, symmetric := range []bool{true, false} {
		f := phonefarm.New(t)
		ctx := f.Context()
		alice := f.Phone("alice", configured(func(c *phonefarm.Config) { c.SymmetricRTP = symmetric }))
		peer := newNATPeer(t)
		out, err := alice.Dial(ctx, "peer@"+peer.front.LocalAddr().String())
		must(t, err)
		invite, from := peer.read(peer.front, "INVITE")
		peer.answer(peer.front, invite, from, 200, "OK", peer.sdp("sendrecv"))
		must(t, out.WaitAnswered(ctx))
		// Behind its NAT the peer sends from another port: its back socket.
		if got := peer.rtpFrom(peer.back, invite); got != symmetric {
			t.Errorf("SymmetricRTP %v: audio came back to the real source: %v", symmetric, got)
		}
		go func() { // the BYE of the cleanup
			bye, from := peer.read(peer.back, "BYE")
			peer.answer(peer.front, bye, from, 200, "OK", "")
		}()
		must(t, out.Hangup(ctx))
	}
}

// Phones on IPv6 call each other with audio both ways (#9).
func TestIPv6(t *testing.T) {
	t.Parallel()
	for _, tr := range []phonefarm.Transport{phonefarm.UDP, phonefarm.TCP} {
		t.Run(string(tr), func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t, phonefarm.WithIP("::1"), phonefarm.WithTransport(tr))
			ctx := f.Context()
			alice, bob := f.Phone("alice"), f.Phone("bob")
			out, in := connect(t, ctx, alice, bob)
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
			if src := in.Stats().LastSource(); !strings.HasPrefix(src, "[::1]:") {
				t.Errorf("audio came from %s", src)
			}
			must(t, in.Hold(ctx))
			must(t, out.WaitRemoteHold(ctx, true))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
		})
	}
}
