//go:build calls

package calls_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

type fixedSource struct{ model pbx.Model }

func (s fixedSource) Model(context.Context) (pbx.Model, error) { return s.model, nil }

// While Asterisk's Opus module is not loaded, the server takes Opus off
// every endpoint: a web caller that would rather speak Opus and a desk
// phone still hear each other, each way round (#2650).
func TestAWebCallerIsHeardWhileAsteriskHasNoOpus(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{NoEngine: true, PhoneTimeout: 45 * time.Second, Extensions: []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", WebRTC: true, FarmPhone: true}}},
		{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}})
	ctx := p.Context()
	if out, err := p.Asterisk.CLI(ctx, "module unload codec_opus_open_source.so"); err != nil || !strings.Contains(out, "Unloaded") {
		t.Fatalf("unload: %q %v", out, err)
	}
	dir := t.TempDir()
	files, err := astconf.Render(p.Config)
	must(t, err)
	_, err = astconf.Apply(ctx, dir, files, nil, astconf.Options{})
	must(t, err)
	client, err := ari.New(ari.Config{URL: "http://" + net.JoinHostPort(p.Asterisk.IP, "8088") + "/ari",
		Username: astconf.ARIUser, Password: p.Config.System.ARIPassword})
	must(t, err)
	svc, err := pbx.New(pbx.Options{Source: fixedSource{pbx.Model{Asterisk: p.Config}}, ConfigDir: dir, Directory: p.Directory,
		Link: syncLink{Client: client, dir: dir, ast: p.Asterisk}, Control: cliControl{dir: dir, ast: p.Asterisk}})
	must(t, err)
	svc.Start(ctx)
	defer svc.Stop()
	for !svc.Connected() {
		must(t, ctx.Err())
		time.Sleep(20 * time.Millisecond)
	}
	_, err = svc.Apply(ctx)
	must(t, err)
	if !svc.OpusMissing() {
		t.Error("the server does not say that Opus is missing")
	}
	a1, b1 := p.Phone("a1"), p.Phone("b1")
	for _, leg := range []struct {
		from, to *phonefarm.Phone
		number   string
	}{{a1, b1, "202"}, {b1, a1, "201"}} {
		out, err := leg.from.Dial(ctx, leg.number)
		must(t, err)
		in, err := leg.to.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, leg.to.Tone()))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	if strings.Contains(a1.Log(), "media: opus/") {
		t.Error("the web caller was given Opus")
	}
}
