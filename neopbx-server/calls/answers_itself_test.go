//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// answerHeaders ask a phone to answer by itself, in every form a maker
// reads (ringgroups/autoanswer.json, RFC 5373 and what Yealink lists).
var answerHeaders = []string{
	"Call-Info: <sip:x.invalid>;answer-after=0", "Call-Info: answer-after=0",
	"Alert-Info: <http://www.notused.com>;info=alert-autoanswer;delay=0", "Alert-Info: Auto Answer", "Alert-Info: Intercom", "Alert-Info: ring-answer",
	"Answer-Mode: Auto", "Priv-Answer-Mode: Auto;require", "P-Auto-Answer: normal",
}

// askedToAnswer are the headers of a call at a phone that ask it to answer.
func askedToAnswer(in *phonefarm.Call) (out []string) {
	for _, name := range []string{"Call-Info", "Alert-Info", "Answer-Mode", "Priv-Answer-Mode", "P-Auto-Answer"} {
		for _, v := range in.Headers(name) {
			out = append(out, name+": "+v)
		}
	}
	return out
}

// asksRaw sends one INVITE with all answerHeaders from the carrier's
// address; user and password answer a challenge. The phone takes the call and
// the test reads what it got.
func asksRaw(t *testing.T, ctx context.Context, pbx *calls.PBX, from *calls.PBX, port int, ruser, user, password string, phone *phonefarm.Phone) {
	t.Helper()
	_, err := pbx.Asterisk.CLI(ctx, "pjsip set logger on")
	must(t, err)
	// The script writes the Call-ID as it is given, so more headers follow it
	id := fmt.Sprintf("answers-%d@x", port) + `\x0d\x0a` + strings.Join(answerHeaders, `\x0d\x0a`)
	args := []string{"perl", "-e", rawInvitePerl, pbx.Asterisk.IP, fmt.Sprint(port), ruser, id}
	if user != "" {
		args = append(args, user, password)
	}
	done := make(chan string, 1)
	go func() {
		out, _, err := from.Carrier.Asterisk().Exec(ctx, args...)
		if err != nil {
			out += err.Error()
		}
		done <- out
	}()
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	in, err := phone.WaitCall(wait)
	if err != nil {
		t.Fatalf("the call did not reach the phone: %v\n%s", err, <-done)
	}
	if got := askedToAnswer(in); len(got) != 0 {
		t.Errorf("the phone was asked to answer by itself: %v", got)
	}
	must(t, in.Reject(ctx, 486))
	<-done
	// Asterisk did get them
	log, err := pbx.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	_, got, _ := strings.Cut(string(log), fmt.Sprintf("answers-%d@x", port))
	for _, h := range answerHeaders {
		if !strings.Contains(got, h) {
			t.Errorf("the call did not carry %q", h)
		}
	}
}

// Only the server asks a phone to answer by itself: a call from a line, from
// a bridge or from another phone that carries such a header reaches the
// phone without it (#315).
func TestACallerCannotMakeAPhoneAnswerByItself(t *testing.T) {
	t.Parallel()
	t.Run("a line and another phone", func(t *testing.T) {
		t.Parallel()
		pbx := calls.Start(t, calls.Setup{
			Extensions: aliceBobCarol(),
			Carrier:    &carriersim.Options{},
			Routing: func(p *calls.PBX) *engine.Routing {
				return calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob"})
			},
		})
		ctx := pbx.WaitRegistered()
		asksRaw(t, ctx, pbx, pbx, 5081, carriersim.AddressDID(2), "", "", pbx.Phone("b1"))
		asksRaw(t, ctx, pbx, pbx, 5082, "202", astconf.DeviceEndpoint("c1"), pbx.DevicePassword("c1"), pbx.Phone("b1"))
	})
	t.Run("a bridge", func(t *testing.T) {
		t.Parallel()
		bridge := bridges.Bridge{ID: 1, Name: "Berlin office", Mode: bridges.ModeAccept, Prefix: "8", Transport: "udp",
			Codecs: []string{"alaw", "ulaw"}, Enabled: true, Inbound: true, Outbound: true}
		pbx := calls.Start(t, calls.Setup{
			Extensions: aliceBobCarol(),
			Carrier:    &carriersim.Options{},
			Configure: func(p *calls.PBX, cfg *astconf.Config) error {
				cfg.Trunks = append(cfg.Trunks, bridges.TrunkConfig(bridge, bridgePassword))
				return nil
			},
			Routing: bridgeRouting(bridge, "hamburg"),
		})
		asksRaw(t, pbx.Context(), pbx, pbx, 5083, "202", astconf.TrunkEndpoint(bridge.TrunkID()), bridgePassword, pbx.Phone("b1"))
	})
}
