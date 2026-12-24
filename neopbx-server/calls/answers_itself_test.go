//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"net/url"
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
	// As Snom's C520 and Panasonic read it (#2988)
	"Call-Info: <sip:broadworks.net>; answer-after=1",
	"Answer-Mode: Auto", "Priv-Answer-Mode: Auto;require", "P-Auto-Answer: normal",
}

// answerParameter asks in the address called, as Snom's C520 reads it.
const answerParameter = ";intercom=true"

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
	script := strings.Replace(rawInvitePerl, `"sip:$ruser\@$host"`, `"sip:$ruser\@$host`+answerParameter+`"`, 1)
	args := []string{"perl", "-e", script, pbx.Asterisk.IP, fmt.Sprint(port), ruser, id}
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
	for _, h := range append([]string{answerParameter}, answerHeaders...) {
		if !strings.Contains(got, h) {
			t.Errorf("the call did not carry %q", h)
		}
	}
	for _, sent := range strings.Split(log, "<--- Transmitting SIP request")[1:] {
		if line, _, _ := strings.Cut(sent, " SIP/2.0"); strings.Contains(line, "intercom") {
			t.Errorf("Asterisk asked a phone in the address: %s", line)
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

// Nor does one that arrives inside a call: on a re-INVITE or a REFER, in the
// address a transfer or a phone's forward key names, or while a call changes
// hands. Asterisk's own log has every request it sent (#315).
func TestNothingInACallMakesAPhoneAnswerByItself(t *testing.T) {
	t.Parallel()
	for road, take := range map[string]func(t *testing.T, r *roads){
		"re-INVITE and blind transfer": func(t *testing.T, r *roads) {
			out, in := r.call(t)
			must(t, in.Answer(r.ctx))
			must(t, out.WaitAnswered(r.ctx))
			must(t, out.Hold(r.ctx))
			must(t, out.Resume(r.ctx))
			must(t, in.Hold(r.ctx))
			must(t, in.Resume(r.ctx))
			must(t, out.TransferWith(r.ctx, "<"+r.toCarol+">"))
			got := r.carolRings(t)
			must(t, got.Answer(r.ctx))
			must(t, got.HearsOnly(r.ctx, r.pbx.Phone("b1").Tone()))
			must(t, got.Hangup(r.ctx))
			must(t, in.WaitEnded(r.ctx))
		},
		"attended transfer": func(t *testing.T, r *roads) {
			out, in := r.call(t)
			must(t, in.Answer(r.ctx))
			must(t, out.WaitAnswered(r.ctx))
			must(t, out.Hold(r.ctx))
			consult, err := r.pbx.Phone("a1").Dial(r.ctx, "203")
			must(t, err)
			got := r.carolRings(t)
			must(t, got.Answer(r.ctx))
			must(t, consult.WaitAnswered(r.ctx))
			must(t, out.AttendedTransfer(r.ctx, consult))
			must(t, got.HearsOnly(r.ctx, r.pbx.Phone("b1").Tone()))
			must(t, got.Hangup(r.ctx))
			must(t, in.WaitEnded(r.ctx))
		},
		"forward key": func(t *testing.T, r *roads) {
			out, in := r.call(t)
			must(t, in.Redirect(r.ctx, r.toCarol))
			must(t, r.carolRings(t).Reject(r.ctx, 486))
			must(t, out.WaitEnded(r.ctx))
		},
	} {
		t.Run(road, func(t *testing.T) {
			t.Parallel()
			// Over TLS, as an INVITE with every header is too long for UDP
			asks := func(c *phonefarm.Config) { c.Headers = answerHeaders }
			pbx := calls.Start(t, calls.Setup{Extensions: []calls.Extension{
				{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", SRTP: true, Configure: asks}}},
				{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", SRTP: true, Configure: asks}}},
				{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}},
			}})
			r := &roads{pbx: pbx, ctx: pbx.Context()}
			_, err := pbx.Asterisk.CLI(r.ctx, "pjsip set logger on")
			must(t, err)
			// What an address carries for the call it leads to (RFC 3261,
			// 19.1.1)
			var headers []string
			for _, h := range answerHeaders {
				name, value, _ := strings.Cut(h, ": ")
				headers = append(headers, name+"="+url.QueryEscape(value))
			}
			r.toCarol = "sip:203@" + pbx.Asterisk.IP + answerParameter + "?" + strings.Join(headers, "&")
			take(t, r)
			r.nothingSentAsks(t)
		})
	}
}

// roads is one phone system of TestNothingInACallMakesAPhoneAnswerByItself.
type roads struct {
	pbx     *calls.PBX
	ctx     context.Context
	toCarol string
}

func (r *roads) call(t *testing.T) (out, in *phonefarm.Call) {
	t.Helper()
	out, err := r.pbx.Phone("a1").Dial(r.ctx, "202")
	must(t, err)
	in, err = r.pbx.Phone("b1").WaitCall(r.ctx)
	must(t, err)
	return out, in
}

func (r *roads) carolRings(t *testing.T) *phonefarm.Call {
	t.Helper()
	in, err := r.pbx.Phone("c1").WaitCall(r.ctx)
	must(t, err)
	if got := askedToAnswer(in); len(got) != 0 {
		t.Errorf("the phone was asked to answer by itself: %v", got)
	}
	return in
}

// nothingSentAsks reads Asterisk's log: it got the headers and sent none.
func (r *roads) nothingSentAsks(t *testing.T) {
	t.Helper()
	log, err := r.pbx.Asterisk.ReadFile(r.ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	for _, h := range answerHeaders {
		if !strings.Contains(log, "\n"+h) {
			t.Errorf("no request carried %q", h)
		}
	}
	sent := strings.Split(log, "<--- Transmitting SIP request")[1:]
	if len(sent) < 2 {
		t.Fatalf("the log has %d requests Asterisk sent", len(sent))
	}
	for _, s := range sent {
		request, _, _ := strings.Cut(s, "<--- ")
		for _, name := range []string{"\nCall-Info:", "\nAlert-Info:", "\nAnswer-Mode:", "\nPriv-Answer-Mode:", "\nP-Auto-Answer:", "answer-after", "auto-answer", "intercom"} {
			if strings.Contains(request, name) {
				t.Errorf("Asterisk sent %q in:\n%s", name, request)
			}
		}
	}
}
