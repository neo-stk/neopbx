package pbx

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// What Asterisk 24 prints with the module and after "module unload"
const (
	opusThere = "--- Translation paths SRC Codec \"opus\" sample rate 48000 ---\n" +
		"\topus:48000       To gsm:8000        : No Translation Path                                         \n" +
		"\topus:48000       To slin:8000       : (opus@48000)->(slin@8000)                                   \n"
	opusGone = "--- Translation paths SRC Codec \"opus\" sample rate 48000 ---\n" +
		"\topus:48000       To gsm:8000        : No Translation Path                                         \n" +
		"\topus:48000       To slin:8000       :                                                             \n"
)

// The configuration names Opus only while the running Asterisk has the
// module for it: asked before the first apply, after a reload and at every
// connect. A look that fails changes nothing (#2650).
func TestOpusFollowsTheRunningAsterisk(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	paths := opusGone
	say := func(text string) { mu.Lock(); defer mu.Unlock(); paths = text }
	h.control.reply = func(command string) string {
		mu.Lock()
		defer mu.Unlock()
		if command == OpusPaths {
			return paths
		}
		return ""
	}
	var has []bool
	port := 5060
	h.src.fill = func(ctx context.Context, m *Model) {
		mu.Lock()
		defer mu.Unlock()
		has = append(has, HasOpus(ctx))
		m.Asterisk.System.UDP.Port, m.Asterisk.System.TCP.Port = port, port
	}
	last := func() bool { mu.Lock(); defer mu.Unlock(); return has[len(has)-1] }
	h.start()
	h.connect(time.Now())
	if last() || !h.svc.OpusMissing() {
		t.Fatal("Opus is offered though the module is missing")
	}
	say("No such command")
	if h.svc.learnOpus(context.Background()) || !h.svc.OpusMissing() {
		t.Error("an answer that says nothing counts as one")
	}
	say(opusThere)
	h.link.setStarted(time.Now())
	h.link.Disconnect()
	h.link.Reconnect()
	h.eventually("Opus after a restart with the module", last)
	if h.svc.OpusMissing() {
		t.Error("still missing")
	}
}

func TestWithoutOpusLeavesEveryEndpointACodec(t *testing.T) {
	cfg := astconf.Config{Devices: []astconf.Device{{Codecs: []string{"opus", "alaw"}}, {Codecs: []string{"opus"}}},
		Trunks: []astconf.Trunk{{Codecs: []string{"g722", "opus"}}, {}}}
	got := astconf.WithoutOpus(cfg)
	if !slices.Equal(got.Devices[0].Codecs, []string{"alaw"}) || !slices.Equal(got.Devices[1].Codecs, []string{"g722", "alaw", "ulaw"}) ||
		!slices.Equal(got.Trunks[0].Codecs, []string{"g722"}) || len(got.Trunks[1].Codecs) != 0 || cfg.Devices[0].Codecs[0] != "opus" {
		t.Errorf("got %+v, from %+v", got, cfg)
	}
	// The live chat widgets' callers have codecs of their own
	guests := astconf.Defaults()
	guests.System.ARIPassword, guests.Modules = "test-only-ari-password", Modules()
	guests.Guests = []astconf.Guest{{Name: "gst-1", CallerName: "Visitor"}}
	for want, cfg := range map[string]astconf.Config{"allow = opus,alaw,ulaw\n": guests, "allow = alaw,ulaw\n": astconf.WithoutOpus(guests)} {
		files, err := astconf.Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(files[astconf.FilePJSIPDevices]); !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}
