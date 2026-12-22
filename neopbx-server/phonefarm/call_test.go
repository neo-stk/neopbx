package phonefarm_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// connect has caller call callee directly, lets it ring and answers it.
func connect(t *testing.T, ctx context.Context, caller, callee *phonefarm.Phone) (out, in *phonefarm.Call) {
	t.Helper()
	out, err := caller.Dial(ctx, callee.URI())
	if err != nil {
		t.Fatal(err)
	}
	in, err = callee.WaitCall(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Ring(ctx); err != nil {
		t.Fatal(err)
	}
	if err := out.WaitRinging(ctx); err != nil {
		t.Fatal(err)
	}
	if err := in.Answer(ctx); err != nil {
		t.Fatal(err)
	}
	if err := out.WaitAnswered(ctx); err != nil {
		t.Fatal(err)
	}
	return out, in
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// short returns a context for checks that are expected to fail.
func short(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func TestCallBothWaysAudio(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.DisplayName("Alice Example"))
	bob := f.Phone("bob")

	out, in := connect(t, ctx, alice, bob)

	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))

	if r := in.Remote(); r.User != "alice" || r.DisplayName != "Alice Example" {
		t.Errorf("bob sees the caller as %+v", r)
	}
	if got := in.Header("User-Agent"); got != "phonefarm" {
		t.Errorf("User-Agent of the INVITE is %q", got)
	}
	if out.Status() != 200 || in.Status() != 200 {
		t.Errorf("status codes %d and %d, want 200", out.Status(), in.Status())
	}
	st := out.Stats()
	if st.PacketsReceived < 10 || st.PacketsLost != 0 || len(st.Sources) != 1 || !strings.HasPrefix(st.LastSource(), "127.0.0.1:") {
		t.Errorf("alice's RTP stats: %+v", st)
	}

	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if !in.EndedByRemote() || out.EndedByRemote() {
		t.Errorf("ended by remote: bob %v, alice %v", in.EndedByRemote(), out.EndedByRemote())
	}
}

func TestHangupFromCallee(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	out, in := connect(t, ctx, alice, bob)
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	if !out.EndedByRemote() {
		t.Error("alice does not see that bob hung up")
	}
	// Audio stops with the call.
	must(t, out.HearsSilence(ctx))
}

// TestBrokenAudioFails proves the audio checks can fail: each broken path
// must make the check for it fail.
func TestBrokenAudioFails(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	out, in := connect(t, ctx, alice, bob)
	must(t, out.Hears(ctx, bob.Tone()))
	must(t, in.Hears(ctx, alice.Tone()))

	t.Run("muted sender", func(t *testing.T) {
		in.Mute(true)
		defer in.Mute(false)
		must(t, out.HearsSilence(ctx))
		if err := out.Hears(short(t), bob.Tone()); err == nil {
			t.Fatal("alice hears bob although bob is muted")
		}
	})
	t.Run("swapped frequency", func(t *testing.T) {
		in.SetTone(alice.Tone())
		defer in.SetTone(bob.Tone())
		must(t, out.Hears(ctx, alice.Tone()))
		if err := out.Hears(short(t), bob.Tone()); err == nil {
			t.Fatal("alice hears bob's tone although bob plays alice's")
		}
	})
	t.Run("mixed audio", func(t *testing.T) {
		in.PlayTones(bob.Tone(), alice.Tone())
		defer in.PlayTones(bob.Tone())
		must(t, out.Hears(ctx, bob.Tone()))
		err := out.HearsOnly(ctx, bob.Tone())
		if err == nil || !strings.Contains(err.Error(), "also") {
			t.Fatalf("HearsOnly passes with a second tone mixed in: %v", err)
		}
	})
	t.Run("one-way RTP", func(t *testing.T) {
		in.PauseRTP(true)
		defer in.PauseRTP(false)
		must(t, out.HearsSilence(ctx))
		if err := out.Hears(short(t), bob.Tone()); err == nil {
			t.Fatal("alice hears bob although bob sends no RTP")
		}
		// The other direction still works.
		must(t, in.HearsOnly(ctx, alice.Tone()))
	})
	// Everything restored: both directions are back.
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
}

func TestHoldAndResume(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"sendonly", "inactive"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t)
			ctx := f.Context()
			alice, bob := f.Phone("alice"), f.Phone("bob")
			out, in := connect(t, ctx, alice, bob)
			must(t, out.HearsOnly(ctx, bob.Tone()))

			if mode == "sendonly" {
				must(t, out.Hold(ctx))
			} else {
				must(t, out.HoldInactive(ctx))
			}
			must(t, in.WaitRemoteHold(ctx, true))
			if out.RemoteHold() {
				t.Error("alice holds but sees herself held")
			}
			must(t, out.HearsSilence(ctx))
			must(t, in.HearsSilence(ctx))

			must(t, out.Resume(ctx))
			must(t, in.WaitRemoteHold(ctx, false))
			must(t, out.HearsOnly(ctx, bob.Tone()))
			must(t, in.HearsOnly(ctx, alice.Tone()))
		})
	}
}

// A re-INVITE that crosses one of the far side's gets 491; the phone tries
// again after a pause, as RFC 3261 says, and the hold goes through.
func TestHoldIsSentAgainAfterRequestPending(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice")
	bob := f.Phone("bob", phonefarm.Configure(func(c *phonefarm.Config) { c.PendingReInvites = 1 }))
	out, in := connect(t, ctx, alice, bob)
	must(t, out.Hold(ctx))
	must(t, in.WaitRemoteHold(ctx, true))
	must(t, in.HearsSilence(ctx))
}

// TestFailedHoldKeepsAudio checks that a hold whose re-INVITE fails leaves
// the call as it was: the phone keeps sending and can hold again.
func TestFailedHoldKeepsAudio(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	out, in := connect(t, ctx, alice, bob)
	must(t, in.HearsOnly(ctx, alice.Tone()))

	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := out.Hold(gone); !errors.Is(err, context.Canceled) {
		t.Fatalf("hold with an ended context gives %v, want context.Canceled", err)
	}
	// Nothing goes out once the context has ended. A re-INVITE sent anyway
	// would hold bob's side while alice thinks the hold failed.
	if err := in.WaitRemoteHold(short(t), true); err == nil {
		t.Fatal("bob got the re-INVITE of a hold whose context had ended")
	}
	if err := in.HearsSilence(short(t)); err == nil {
		t.Fatal("alice stopped sending after a hold that failed")
	}
	must(t, in.HearsOnly(ctx, alice.Tone()))

	must(t, out.Hold(ctx))
	must(t, in.WaitRemoteHold(ctx, true))
	must(t, in.HearsSilence(ctx))
}

func TestDTMF(t *testing.T) {
	t.Parallel()
	const keys = "0123456789*#ABCD"
	for _, mode := range []struct {
		name string
		mode phonefarm.DTMFMode
	}{{"rfc4733", phonefarm.DTMFRFC4733}, {"inband", phonefarm.DTMFInband}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			f := phonefarm.New(t)
			ctx := f.Context()
			alice := f.Phone("alice", phonefarm.SendsDTMF(mode.mode))
			bob := f.Phone("bob", phonefarm.SendsDTMF(mode.mode))
			out, in := connect(t, ctx, alice, bob)
			must(t, out.SendDTMF(ctx, keys))
			must(t, in.WaitDTMF(ctx, keys))
			if got := in.DTMF(); got != keys {
				t.Fatalf("bob received %q, want %q", got, keys)
			}
			must(t, in.SendDTMF(ctx, "#1"))
			must(t, out.WaitDTMF(ctx, "#1"))
			if got := out.DTMF(); got != "#1" {
				t.Fatalf("alice received %q, want %q", got, "#1")
			}
			// The tone comes back after the keys.
			must(t, in.HearsOnly(ctx, alice.Tone()))
		})
	}
}

func TestRejectGivesCallerTheCode(t *testing.T) {
	t.Parallel()
	for _, code := range []int{phonefarm.Busy, phonefarm.Decline} {
		f := phonefarm.New(t)
		ctx := f.Context()
		alice, bob := f.Phone("alice"), f.Phone("bob")
		out, err := alice.Dial(ctx, bob.URI())
		must(t, err)
		in, err := bob.WaitCall(ctx)
		must(t, err)
		must(t, in.Reject(ctx, code))
		err = out.WaitAnswered(ctx)
		var se *phonefarm.StatusError
		if !errors.As(err, &se) || se.Code != code {
			t.Fatalf("caller got %v, want status %d", err, code)
		}
		if got, err := out.WaitFailed(ctx); err != nil || got != code {
			t.Fatalf("WaitFailed = %d, %v", got, err)
		}
		if out.Status() != code || in.Status() != code {
			t.Fatalf("Status %d and %d, want %d", out.Status(), in.Status(), code)
		}
	}
}

func TestCancelWhileRinging(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	out, err := alice.Dial(ctx, bob.URI())
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if in.Status() != 487 || !in.EndedByRemote() {
		t.Fatalf("bob's call ended with %d (by remote %v), want 487", in.Status(), in.EndedByRemote())
	}
	if err := in.Answer(ctx); err == nil {
		t.Fatal("a cancelled call can still be answered")
	}
}

func TestBlindTransfer(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob, carol := f.Phone("alice"), f.Phone("bob"), f.Phone("carol")
	ab, ba := connect(t, ctx, alice, bob)

	must(t, ba.Transfer(ctx, carol.URI()))
	ca, err := carol.WaitCall(ctx)
	must(t, err)
	if r := ca.Remote(); r.User != "alice" {
		t.Errorf("carol sees the call from %+v, want alice", r)
	}
	if !strings.Contains(ca.Header("Referred-By"), "bob") {
		t.Errorf("Referred-By is %q", ca.Header("Referred-By"))
	}
	must(t, ca.Answer(ctx))
	ac, err := ab.WaitReferredCall(ctx)
	must(t, err)
	must(t, ac.WaitAnswered(ctx))
	if code, err := ba.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("transfer result %d, %v", code, err)
	}
	// Bob hangs up after the transfer, as a desk phone does.
	must(t, ba.WaitEnded(ctx))
	must(t, ab.WaitEnded(ctx))

	must(t, ac.HearsOnly(ctx, carol.Tone()))
	must(t, ca.HearsOnly(ctx, alice.Tone()))
}

func TestAttendedTransfer(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob, carol := f.Phone("alice"), f.Phone("bob"), f.Phone("carol")
	ab, ba := connect(t, ctx, alice, bob)
	must(t, ba.Hold(ctx))
	must(t, ab.WaitRemoteHold(ctx, true))

	bc, cb := connect(t, ctx, bob, carol)
	must(t, bc.HearsOnly(ctx, carol.Tone()))

	must(t, ba.AttendedTransfer(ctx, bc))
	ca, err := carol.WaitCall(ctx)
	must(t, err)
	if ca.Replaces() != cb {
		t.Fatal("carol's new call does not replace her call with bob")
	}
	ac, err := ab.WaitReferredCall(ctx)
	must(t, err)
	must(t, ac.WaitAnswered(ctx))
	if code, err := ba.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("transfer result %d, %v", code, err)
	}
	// Both of bob's calls end: carol ends the replaced one, bob the other.
	must(t, cb.WaitEnded(ctx))
	must(t, bc.WaitEnded(ctx))
	must(t, ba.WaitEnded(ctx))
	must(t, ab.WaitEnded(ctx))

	must(t, ac.HearsOnly(ctx, carol.Tone()))
	must(t, ca.HearsOnly(ctx, alice.Tone()))
}

// The way desk phones, baresip and Linphone do it: Refer-To names the
// target itself and carries Replaces. The transferee's INVITE goes there
// with Replaces, and the target swaps the calls.
func TestAttendedTransferNamingTheTarget(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob, carol := f.Phone("alice"), f.Phone("bob"), f.Phone("carol")
	ab, ba := connect(t, ctx, alice, bob)
	must(t, ba.Hold(ctx))
	bc, cb := connect(t, ctx, bob, carol)

	must(t, ba.AttendedTransferTo(ctx, bc, carol.URI()))
	ca, err := carol.WaitCall(ctx)
	must(t, err)
	if ca.Replaces() != cb {
		t.Fatal("carol's new call does not replace her call with bob")
	}
	if r := ca.Remote(); r.User != "alice" {
		t.Errorf("carol sees the call from %+v, want alice", r)
	}
	ac, err := ab.WaitReferredCall(ctx)
	must(t, err)
	must(t, ac.WaitAnswered(ctx))
	if code, err := ba.WaitTransferResult(ctx); err != nil || code != 200 {
		t.Fatalf("transfer result %d, %v", code, err)
	}
	must(t, cb.WaitEnded(ctx))
	must(t, ba.WaitEnded(ctx))
	must(t, ac.HearsOnly(ctx, carol.Tone()))
	must(t, ca.HearsOnly(ctx, alice.Tone()))
}

func TestTransferRefused(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Configure(func(c *phonefarm.Config) { c.RejectTransfers = true }))
	bob, carol := f.Phone("bob"), f.Phone("carol")
	_, ba := connect(t, ctx, alice, bob)
	err := ba.Transfer(ctx, carol.URI())
	var se *phonefarm.StatusError
	if !errors.As(err, &se) || se.Code != phonefarm.Decline {
		t.Fatalf("refused transfer gives %v, want 603", err)
	}
	must(t, ba.HearsOnly(ctx, alice.Tone()))
}

func TestTCP(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t, phonefarm.WithTransport(phonefarm.TCP))
	ctx := f.Context()
	alice, bob := f.Phone("alice"), f.Phone("bob")
	if !strings.Contains(alice.URI(), "transport=tcp") {
		t.Fatalf("URI %s does not ask for TCP", alice.URI())
	}
	out, in := connect(t, ctx, alice, bob)
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	must(t, out.Hold(ctx))
	must(t, in.WaitRemoteHold(ctx, true))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
}

func TestCodecs(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Codecs(phonefarm.PCMA, phonefarm.PCMU))
	bob := f.Phone("bob", phonefarm.Codecs(phonefarm.PCMA))
	out, in := connect(t, ctx, alice, bob)
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))

	erin := f.Phone("erin", phonefarm.Codecs(phonefarm.G722, phonefarm.PCMU))
	frank := f.Phone("frank", phonefarm.Codecs(phonefarm.G722))
	out, in = connect(t, ctx, erin, frank)
	must(t, out.HearsOnly(ctx, frank.Tone()))
	must(t, in.HearsOnly(ctx, erin.Tone()))

	olga := f.Phone("olga", phonefarm.Codecs(phonefarm.Opus, phonefarm.PCMU))
	oscar := f.Phone("oscar", phonefarm.Codecs(phonefarm.Opus))
	out, in = connect(t, ctx, olga, oscar)
	must(t, out.HearsOnly(ctx, oscar.Tone()))
	must(t, in.HearsOnly(ctx, olga.Tone()))
	// Keys go out on Opus's clock, and the stream goes on after them.
	must(t, out.SendDTMF(ctx, "42#"))
	must(t, in.WaitDTMF(ctx, "42#"))
	must(t, in.HearsOnly(ctx, olga.Tone()))
	if log := oscar.Log(); !strings.Contains(log, "opus/48000/2") || !strings.Contains(log, "media: opus/111") {
		t.Error("oscar did not speak Opus")
	}

	carol := f.Phone("carol", phonefarm.Codecs(phonefarm.PCMU))
	dave := f.Phone("dave", phonefarm.Codecs(phonefarm.PCMA))
	c, err := carol.Dial(ctx, dave.URI())
	must(t, err)
	if code, err := c.WaitFailed(ctx); err != nil || code != 488 {
		t.Fatalf("call without a common codec ended with %d, %v; want 488", code, err)
	}
}

func TestRegister(t *testing.T) {
	t.Parallel()
	reg := phonefarm.NewTestRegistrar(t, map[string]string{"alice": "secret-a"})
	f := phonefarm.New(t, phonefarm.WithRegistrar(reg.Addr()))
	ctx := f.Context()

	alice := f.Phone("alice", phonefarm.Password("secret-a"))
	must(t, alice.Register(ctx))
	if got := reg.Binding("alice"); got != alice.URI() {
		t.Fatalf("binding is %q, want %q", got, alice.URI())
	}
	must(t, alice.Unregister(ctx))
	if got := reg.Binding("alice"); got != "" {
		t.Fatalf("binding after unregister is %q", got)
	}

	wrong := f.Phone("alice", phonefarm.Password("wrong"))
	err := wrong.Register(ctx)
	var se *phonefarm.StatusError
	if !errors.As(err, &se) || se.Code != 403 {
		t.Fatalf("wrong password gives %v, want 403", err)
	}
	none := f.Phone("alice")
	if err := none.Register(ctx); !errors.As(err, &se) || se.Code != 401 {
		t.Fatalf("no password gives %v, want 401", err)
	}
	if got := reg.Binding("alice"); got != "" {
		t.Fatalf("a failed registration left the binding %q", got)
	}
}

func TestRegisterSHA256(t *testing.T) {
	t.Parallel()
	reg := phonefarm.NewTestRegistrar(t, map[string]string{"alice": "secret-a"})
	reg.ChallengeWith("SHA-256")
	f := phonefarm.New(t, phonefarm.WithRegistrar(reg.Addr()))
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Password("secret-a"))
	must(t, alice.Register(ctx))
	if got := reg.Binding("alice"); got != alice.URI() {
		t.Fatalf("binding is %q, want %q", got, alice.URI())
	}
	wrong := f.Phone("alice", phonefarm.Password("wrong"))
	var se *phonefarm.StatusError
	if err := wrong.Register(ctx); !errors.As(err, &se) || se.Code != 403 {
		t.Fatalf("wrong password gives %v, want 403", err)
	}
}

func TestSubscribeMWI(t *testing.T) {
	t.Parallel()
	reg := phonefarm.NewTestRegistrar(t, map[string]string{"alice": "secret-a"})
	f := phonefarm.New(t, phonefarm.WithRegistrar(reg.Addr()))
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Password("secret-a"))
	sub, err := alice.SubscribeMWI(ctx)
	must(t, err)
	n, err := sub.Wait(ctx, func(n phonefarm.Notification) bool { return n.Event == "message-summary" })
	must(t, err)
	waiting, newMsgs, oldMsgs, ok := n.MessagesWaiting()
	if !ok || !waiting || newMsgs != 2 || oldMsgs != 1 {
		t.Fatalf("message summary %v %d/%d (ok %v) from %q", waiting, newMsgs, oldMsgs, ok, n.Body)
	}
	must(t, sub.Unsubscribe(ctx))
}

func TestRefreshRenewsASubscriptionInItsDialog(t *testing.T) {
	t.Parallel()
	reg := phonefarm.NewTestRegistrar(t, map[string]string{"alice": "secret-a"})
	f := phonefarm.New(t, phonefarm.WithRegistrar(reg.Addr()))
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Password("secret-a"), phonefarm.UserAgent("Digium D65"))
	sub, err := alice.SubscribeMWI(ctx)
	must(t, err)
	_, err = sub.Wait(ctx, nil)
	must(t, err)
	must(t, sub.Refresh(ctx))
	// The server's NOTIFY after the refresh lands in the same subscription:
	// the refresh went inside the dialog.
	seen := 0
	_, err = sub.Wait(ctx, func(phonefarm.Notification) bool { seen++; return seen == 2 })
	must(t, err)
	if got := reg.LastUserAgent(); got != "Digium D65" {
		t.Errorf("the registrar saw the User-Agent %q", got)
	}
	if tags := reg.SubscribeTags(); len(tags) < 2 || tags[len(tags)-1] == "" {
		t.Errorf("the refresh was no SUBSCRIBE inside the dialog: To tags %q", tags)
	}
	must(t, sub.Unsubscribe(ctx))
}

// SDES-SRTP (#5): two phones set to SRTP agree on keys in SDP, and the
// audio goes both ways encrypted. A phone that speaks only plain RTP and
// one set to SRTP refuse each other with 488.
func TestSDESSRTP(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	secure := func(c *phonefarm.Config) { c.Media = phonefarm.SDESSRTP }
	alice := f.Phone("alice", phonefarm.Configure(secure))
	bob := f.Phone("bob", phonefarm.Configure(secure))
	out, in := connect(t, ctx, alice, bob)
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	if !strings.Contains(alice.Log(), "RTP/SAVP") || !strings.Contains(alice.Log(), "a=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:") {
		t.Error("alice's INVITE carries no SDES offer")
	}
	must(t, out.Hold(ctx))
	must(t, out.Resume(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, out.SendDTMF(ctx, "5"))
	must(t, in.WaitDTMF(ctx, "5"))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))

	plain := f.Phone("carol")
	call, err := plain.Dial(ctx, alice.URI())
	must(t, err)
	if code, err := call.WaitFailed(ctx); err != nil || code != 488 {
		t.Errorf("plain RTP to an SRTP phone: %d, %v", code, err)
	}
	call, err = alice.Dial(ctx, plain.URI())
	must(t, err)
	if code, err := call.WaitFailed(ctx); err != nil || code != 488 {
		t.Errorf("SRTP to a plain RTP phone: %d, %v", code, err)
	}
}
