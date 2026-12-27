//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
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

// The server restarts, and Asterisk's check of an app falls into the time it is
// away: the keeper holds the app's connection, nobody answers, and Asterisk calls
// the app unreachable. A call that comes before the app is back waits for it and
// rings once its socket is attached and Asterisk checked it again (#3247).
func TestACallBeforeTheAppIsBackFromTheServersRestartRings(t *testing.T) {
	t.Parallel()
	const device = "app1"
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: device}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Uploads: []sandbox.Upload{{Dir: sandbox.ConfigDir, Files: map[string][]byte{
			"custom/pjsip_ws.conf": []byte("[" + astconf.DeviceEndpoint(device) + "](+type=endpoint)\ntransport = transport-ws\n"),
		}}},
	})
	sock := startKeeper(t, "ws://"+net.JoinHostPort(pbx.Asterisk.IP, "8088")+"/ws")
	server := &restartingServer{sock: sock, device: device}
	app, err := phonefarm.NewPhone(phonefarm.Config{
		User:          astconf.DeviceEndpoint(device),
		Password:      pbx.DevicePassword(device),
		DisplayName:   "Ada Lang",
		Registrar:     server.listen(t, pbx.Sandbox.IP),
		Domain:        pbx.Asterisk.IP,
		Transport:     phonefarm.WS,
		WebSocketPath: "/ws",
		IP:            pbx.Sandbox.IP,
		Tone:          1200,
		Logf:          func(line string) { t.Log(line) },
	})
	must(t, err)
	t.Cleanup(func() { _ = app.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	must(t, app.Register(ctx))
	must(t, pbx.WaitOnline(ctx, device))

	server.stop()
	qualify := func() {
		t.Helper()
		_, err := pbx.Asterisk.CLI(ctx, "pjsip qualify "+astconf.DeviceEndpoint(device))
		must(t, err)
	}
	qualify()
	for {
		out, err := pbx.Asterisk.CLI(ctx, "pjsip show contacts")
		must(t, err)
		if strings.Contains(out, "Unavail") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	kept := sipkeep.Parked(ctx, sock)
	if kept[device] <= 0 {
		t.Fatalf("the keeper holds %v", kept)
	}
	must(t, pbx.Engine().KeepDevices(ctx, kept))

	bob := pbx.Phone("b1")
	out, err := bob.Dial(ctx, "201")
	must(t, err)
	must(t, out.WaitRinging(ctx))
	time.Sleep(time.Second)
	server.start(t)
	pbx.Engine().DeviceBack(device)
	pbx.Engine().DeviceChecked(device)
	qualify()
	in, err := app.WaitCall(ctx)
	if err != nil {
		t.Fatalf("the app does not ring once it is back: %v", err)
	}
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	talk(t, pbx, out, in, bob.Tone(), app.Tone(), 2*time.Second)
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// restartingServer stands in for the server's /ws/sip of one app, whose own
// socket stays while the server's side at the keeper goes and comes back.
type restartingServer struct {
	sock, device string

	mu     sync.Mutex
	app    *websocket.Conn
	keeper *websocket.Conn
}

func (s *restartingServer) listen(t *testing.T, ip string) string {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	must(t, err)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		s.mu.Lock()
		s.app = app
		s.mu.Unlock()
		s.start(t)
		for {
			typ, data, err := app.Read(context.Background())
			if err != nil {
				return
			}
			s.mu.Lock()
			keeper := s.keeper
			s.mu.Unlock()
			if keeper != nil {
				_ = keeper.Write(context.Background(), typ, data)
			}
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); s.stop() })
	return ln.Addr().String()
}

// start attaches the app to the keeper, as a server does that is back.
func (s *restartingServer) start(t *testing.T) {
	keeper, err := sipkeep.Dial(context.Background(), s.sock, s.device, "1:app:test")
	if err != nil {
		t.Errorf("attach to the keeper: %v", err)
		return
	}
	s.mu.Lock()
	s.keeper = keeper
	app := s.app
	s.mu.Unlock()
	go func() {
		for {
			typ, data, err := keeper.Read(context.Background())
			if err != nil || app.Write(context.Background(), typ, data) != nil {
				return
			}
		}
	}()
}

// stop drops the server's side at the keeper without a close.
func (s *restartingServer) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keeper != nil {
		_ = s.keeper.CloseNow()
		s.keeper = nil
	}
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
