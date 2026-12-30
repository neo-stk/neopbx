//go:build calls

package attack_test

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// TestAVisitorsLineReachesNoNumber calls from a website visitor's endpoint
// on Asterisk's own WebSocket transport, past the server's guest socket and
// its checks (#615). The dial plan knows "call" and nothing else there: no
// emergency number, no outside number, no extension and no dial code. The
// endpoint takes no call from another address either.
func TestAVisitorsLineReachesNoNumber(t *testing.T) {
	t.Parallel()
	const slot = "gst-w1-1"
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: "a1"}}}},
		Carrier:    &carriersim.Options{},
		Routing:    func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.Guests = []astconf.Guest{{Name: slot, CallerName: "Website"}}
			return nil
		},
	})
	ctx := p.Context()
	dial := func(target, toTag string) string {
		c, _, err := websocket.Dial(ctx, "ws://"+net.JoinHostPort(p.Asterisk.IP, "8088")+"/ws", &websocket.DialOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.CloseNow() }()
		id := fmt.Sprintf("v%d", time.Now().UnixNano())
		msg := strings.Join([]string{"INVITE sip:" + target + "@pbx SIP/2.0", "Via: SIP/2.0/WS " + id + ".invalid;branch=z9hG4bK" + id, "Max-Forwards: 70",
			"From: <sip:" + slot + "@pbx>;tag=" + id, "To: <sip:" + target + "@pbx>" + toTag, "Call-ID: " + id, "CSeq: 1 INVITE",
			"Contact: <sip:" + slot + "@" + id + ".invalid;transport=ws>", "Content-Length: 0", "", ""}, "\r\n")
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
		for {
			rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, data, err := c.Read(rctx)
			cancel()
			if err != nil {
				return "nothing"
			}
			if s := strings.Fields(string(data)); len(s) > 1 && s[0] == "SIP/2.0" && s[1][0] != '1' {
				return s[1]
			}
		}
	}
	for _, target := range []string{"112", "110", "0112", "+49112", "911", "+493023125001", "03023125001", "201", "*1", "s", "h", "i"} {
		if got := dial(target, ""); got != "404" {
			t.Errorf("a visitor's line that dials %s got %s, want 404", target, got)
		}
		if got := dial(target, ";tag=made-up"); got != "481" {
			t.Errorf("a visitor's line in a made-up call to %s got %s, want 481", target, got)
		}
	}
	// The probe reaches the dial plan: the one number there is, is not
	// unknown. Without a grant the engine refuses the call.
	if got := dial("call", ""); got == "404" || got == "401" || got == "nothing" {
		t.Errorf("a visitor's line that dials call got %s", got)
	}
	recs, err := p.Carrier.Records(ctx)
	if err != nil || len(recs) != 0 {
		t.Errorf("the carrier got %v %v, want no call", recs, err)
	}
	for _, r := range p.Journal.All() {
		if len(r.Legs) > 1 || !r.AnsweredAt.IsZero() {
			t.Errorf("a call of a visitor without a grant went on: %+v", r)
		}
	}
	// From another address on the network the endpoint is of no use
	sc := startScanner(t, p.Sandbox, p.Asterisk.IP+":5060")
	for _, number := range []string{"call", "112"} {
		if got := sc.run("call:"+number, slot, "-", 1)[0]; got == 200 {
			t.Errorf("a visitor's endpoint called %s from another address", number)
		}
	}
}
