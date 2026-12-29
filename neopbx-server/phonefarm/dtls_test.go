package phonefarm_test

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm/farmdtls"
)

// webRTC makes a phone speak DTLS-SRTP and Opus over WebSocket.
func webRTC(t *testing.T) phonefarm.PhoneOption {
	t.Helper()
	stack, err := farmdtls.New()
	must(t, err)
	return phonefarm.Configure(func(c *phonefarm.Config) {
		c.Transport, c.Media, c.DTLS = phonefarm.WS, phonefarm.DTLSSRTP, stack
		c.Codecs = []phonefarm.Codec{phonefarm.Opus}
	})
}

// Two phones with DTLS-SRTP (#5): audio both ways, a hold keeps the DTLS
// connection, keys arrive, and a phone on plain RTP is refused each way.
func TestDTLSSRTP(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice, bob := f.Phone("alice", webRTC(t)), f.Phone("bob", webRTC(t))
	out, in := connect(t, ctx, alice, bob)
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	must(t, in.Hold(ctx))
	must(t, out.HearsSilence(ctx))
	must(t, in.Resume(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	must(t, in.HearsOnly(ctx, alice.Tone()))
	must(t, out.SendDTMF(ctx, "7#"))
	must(t, in.WaitDTMF(ctx, "7#"))
	for _, p := range []*phonefarm.Phone{alice, bob} {
		if n := strings.Count(p.Log(), "media: DTLS-SRTP as the DTLS "); n != 1 {
			t.Errorf("%s made %d DTLS connections, want 1", p.User(), n)
		}
	}
	must(t, out.Hangup(ctx))

	plain := f.Phone("carol", phonefarm.UsesTransport(phonefarm.WS), phonefarm.Codecs(phonefarm.Opus))
	for _, c := range [][2]*phonefarm.Phone{{plain, bob}, {bob, plain}} {
		call, err := c[0].Dial(ctx, c[1].URI())
		must(t, err)
		if code, err := call.WaitFailed(ctx); err != nil || code != 488 {
			t.Errorf("%s calling %s ended with %d, %v; want 488", c[0].User(), c[1].User(), code, err)
		}
	}
}

// lyingStack names a fingerprint in the SDP that its certificate does not
// have.
type lyingStack struct{ phonefarm.DTLSStack }

func (lyingStack) Fingerprint() string { return strings.Repeat("00:", 31) + "00" }

// A far side whose certificate does not match its SDP gets no audio
// through: the handshake fails.
func TestDTLSRefusesAnotherCertificate(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", webRTC(t))
	mallory := f.Phone("mallory", webRTC(t), phonefarm.Configure(func(c *phonefarm.Config) { c.DTLS = lyingStack{c.DTLS} }))
	out, _ := connect(t, ctx, alice, mallory)
	if err := out.HearsOnly(short(t), mallory.Tone()); err == nil {
		t.Error("alice hears a far side with another certificate")
	}
	for !strings.Contains(alice.Log(), "media: DTLS handshake failed") {
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("alice's log does not name the failed handshake")
		}
	}
}
