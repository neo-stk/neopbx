//go:build calls

package calls_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// abandonDials asks a frozen Asterisk for the server's event connection and
// goes away again, as the server's own dials do that ran out of time.
func abandonDials(t *testing.T, pbx *calls.PBX, n int) {
	t.Helper()
	auth := base64.StdEncoding.EncodeToString([]byte(astconf.ARIUser + ":" + pbx.Config.System.ARIPassword))
	for range n {
		nonce := make([]byte, 16)
		_, err := rand.Read(nonce)
		must(t, err)
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(pbx.Asterisk.IP, "8088"), 5*time.Second)
		must(t, err)
		_, err = fmt.Fprintf(conn, "GET /ari/events?app=%s,%s-holder&subscribeAll=false HTTP/1.1\r\nHost: asterisk\r\n"+
			"Authorization: Basic %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"+
			"Sec-WebSocket-Key: %s\r\n\r\n", asterisk.AppName, asterisk.AppName, auth, base64.StdEncoding.EncodeToString(nonce))
		must(t, err)
		must(t, conn.Close())
	}
}

// The server restarts while Asterisk stands still for longer than a dial waits.
// Asterisk then takes the abandoned connection and the live one together, and
// the end of the abandoned one can switch the application of the live one off.
// Whenever a party of the call hangs up, the other one does not stay in it
// (#3013).
func TestNobodyStaysInACallAfterAsteriskStoodStillAtARestart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		// after is when the caller hangs up after Asterisk goes on
		frozen bool
		after  time.Duration
	}{
		{"while Asterisk stands still", true, 0},
		{"while the server connects", false, 0},
		{"after it connected", false, 3 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
			ctx := pbx.Context()
			out, in := answered(t, pbx)
			frozen := func(f func(context.Context, string) error) { must(t, f(context.Background(), pbx.Asterisk.ID)) }

			pbx.StopEngine()
			frozen(pbx.Sandbox.Docker.PauseContainer)
			abandonDials(t, pbx, 2)
			var wg sync.WaitGroup
			wg.Go(func() {
				time.Sleep(time.Second)
				if c.frozen {
					go func() { _ = out.Hangup(ctx) }()
					time.Sleep(200 * time.Millisecond)
				}
				if err := pbx.Sandbox.Docker.UnpauseContainer(context.Background(), pbx.Asterisk.ID); err != nil {
					t.Error(err)
				}
			})
			pbx.StartEngine()
			wg.Wait()
			if !c.frozen {
				time.Sleep(c.after)
				must(t, out.Hangup(ctx))
			}
			from := time.Now()
			wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			err := in.WaitEnded(wctx)
			lost := 0
			for _, ev := range pbx.Live() {
				if ev.Type == engine.LiveAsteriskLost {
					lost++
				}
			}
			t.Logf("bob's phone was hung up after %v: %v; the server connected again %d times", time.Since(from).Round(time.Millisecond), err, lost)
			must(t, err)
			pbx.AssertIdle(ctx)
		})
	}
}
