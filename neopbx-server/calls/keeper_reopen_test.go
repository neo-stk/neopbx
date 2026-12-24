//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// A web caller that closes and opens again a while later (the desktop app
// closed for an install, #2311) registers at once through the SIP keeper
// against the real Asterisk, whatever the gap: the keeper ended the old
// connection to Asterisk when the browser left, and the new socket gets a
// new one.
func TestARegisterAfterTheBrowserLeftIsAnsweredThroughTheKeeper(t *testing.T) {
	t.Parallel()
	const device = "web1"
	pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
		{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: device, WebRTC: true}}},
	}})
	sock := startKeeper(t, "ws://"+net.JoinHostPort(pbx.Asterisk.IP, "8088")+"/ws")
	proxy := keeperProxy(t, pbx.Sandbox.IP, sock, astconf.DeviceEndpoint(device))

	phone := func() *phonefarm.Phone {
		t.Helper()
		ph, err := phonefarm.NewPhone(phonefarm.Config{
			User:          astconf.DeviceEndpoint(device),
			Password:      pbx.DevicePassword(device),
			Registrar:     proxy,
			Domain:        pbx.Asterisk.IP,
			Transport:     phonefarm.WS,
			WebSocketPath: "/ws",
			IP:            pbx.Sandbox.IP,
			Logf:          func(line string) { t.Log(line) },
		})
		if err != nil {
			t.Fatal(err)
		}
		return ph
	}
	register := func(what string) *phonefarm.Phone {
		t.Helper()
		ph := phone()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		start := time.Now()
		if err := ph.Register(ctx); err != nil {
			t.Fatalf("%s: register after %s: %v", what, time.Since(start), err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: the REGISTER took %s", what, d)
		} else {
			t.Logf("%s: registered in %s", what, d)
		}
		return ph
	}

	last := register("the first start")
	// Each phone stays up for a while before the app closes it: Asterisk
	// qualifies a contact at its REGISTER and every 60 s after, so with
	// "up" + "gap" past 60 s the next qualify of the left contact falls
	// into the gap, as after a day's use.
	// (Run by hand as well: gaps of 1, 5, 6, 30 and 45 s and up to 55 s
	// up; all registered within 25 ms.)
	for _, step := range []struct{ up, gap time.Duration }{
		{0, 17 * time.Second}, {45 * time.Second, 17 * time.Second},
	} {
		time.Sleep(step.up)
		// The app closes: its socket goes, the keeper's connection ends
		_ = last.Close()
		time.Sleep(step.gap)
		last = register("up " + step.up.String() + ", a start " + step.gap.String() + " after the close")
	}
	_ = last.Close()
}

// startKeeper runs a SIP keeper for upstream and returns its socket.
func startKeeper(t *testing.T, upstream string) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "keeper")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &sipkeep.Keeper{Upstream: upstream, PeerUID: os.Getuid(), Logf: t.Logf}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	return sock
}

// keeperProxy stands in for the server's /ws/sip: each WebSocket it takes
// goes to the keeper for the device, and a phone that goes away closes the
// keeper side normally, as the server does when a browser leaves.
func keeperProxy(t *testing.T, ip, sock, device string) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		k, err := sipkeep.Dial(r.Context(), sock, device, "1:app:test")
		if err != nil {
			_ = b.Close(sipkeep.CloseAsterisk, "no keeper")
			return
		}
		ctx := context.Background()
		go func() {
			for {
				typ, data, err := k.Read(ctx)
				if err != nil {
					_ = b.CloseNow()
					return
				}
				if b.Write(ctx, typ, data) != nil {
					return
				}
			}
		}()
		for {
			typ, data, err := b.Read(ctx)
			if err != nil {
				_ = k.Close(websocket.StatusNormalClosure, "")
				return
			}
			if k.Write(ctx, typ, data) != nil {
				return
			}
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}
