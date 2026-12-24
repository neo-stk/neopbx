//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/http"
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

// An app's SIP socket that goes away in a call without a close (a lost
// network, Wi-Fi to mobile data) ends its connection to Asterisk through
// the keeper, as the server does. The app opens a new socket and sends a
// re-INVITE in the call's dialog, as the apps do: Asterisk takes it on the
// new connection, the audio goes on both ways, and the far end's BYE
// reaches the app over the new socket (#2325).
func TestAnAppsCallGoesOnOverANewSocketAfterTheOldOneWasLost(t *testing.T) {
	t.Parallel()
	const device = "app1"
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: device}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		// The app's device signals over the WebSocket. Its endpoint is no
		// WebRTC one, which the configuration would ask for: the farm's
		// phone speaks plain RTP
		Uploads: []sandbox.Upload{{Dir: sandbox.ConfigDir, Files: map[string][]byte{
			"custom/pjsip_ws.conf": []byte("[" + astconf.DeviceEndpoint(device) + "](+type=endpoint)\ntransport = transport-ws\n"),
		}}},
	})
	sock := startKeeper(t, "ws://"+net.JoinHostPort(pbx.Asterisk.IP, "8088")+"/ws")
	addr, drop := droppingProxy(t, pbx.Sandbox.IP, sock, astconf.DeviceEndpoint(device))
	app, err := phonefarm.NewPhone(phonefarm.Config{
		User:          astconf.DeviceEndpoint(device),
		Password:      pbx.DevicePassword(device),
		DisplayName:   "Ada Lang",
		Registrar:     addr,
		Domain:        pbx.Asterisk.IP,
		Transport:     phonefarm.WS,
		WebSocketPath: "/ws",
		IP:            pbx.Sandbox.IP,
		Tone:          1200,
		Logf:          func(line string) { t.Log(line) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	must(t, app.Register(ctx))
	bob := pbx.Phone("b1")
	out, err := app.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	talk(t, pbx, out, in, app.Tone(), bob.Tone(), 2*time.Second)

	// The network goes: the socket ends without a close frame, and the
	// server ends the keeper's connection to Asterisk as for a browser
	// that left
	drop()
	time.Sleep(time.Second)
	start := time.Now()
	err = out.Resume(ctx)
	t.Logf("the re-INVITE over a new socket: %v after %s", err, time.Since(start).Round(time.Millisecond))
	if err != nil {
		t.Fatalf("the re-INVITE after the socket loss: %v", err)
	}
	talk(t, pbx, out, in, app.Tone(), bob.Tone(), 2*time.Second)
	must(t, in.Hangup(ctx))
	if err := out.WaitEnded(ctx); err != nil {
		t.Fatalf("the far end's BYE did not reach the app after the new socket: %v", err)
	}
	pbx.AssertIdle(ctx)
}

// droppingProxy is keeperProxy with a drop: it ends the current socket at
// once, as a lost network does, and closes the keeper side normally, as
// the server does when the browser left.
func droppingProxy(t *testing.T, ip, sock, device string) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var current *websocket.Conn
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		mu.Lock()
		current = b
		mu.Unlock()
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
	return ln.Addr().String(), func() {
		mu.Lock()
		defer mu.Unlock()
		if current != nil {
			_ = current.CloseNow()
		}
	}
}
