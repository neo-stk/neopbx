package forwarding_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

const (
	shownCaller = "+494066969123"
	ownNumber   = "+493023125000"
	itsMobile   = "+4917139200001"
)

// shownOn dials the harness's DID as an outside caller and answers what the
// line of the forwarded leg was given: the number in From, the headers the
// engine added and the endpoint's line.
func shownOn(h *harness, fwd *fake.Phone, from asterisk.Party) (shown string, headers map[string]string, foreign bool) {
	h.t.Helper()
	h.carrier.CallIn("03023125001", from, nil)
	h.advance(31 * time.Second)
	a, b := h.carrier.Dials(), fwd.Dials()
	if len(a)+len(b) != 1 {
		h.t.Fatalf("%d calls on the line, %d that show a caller", len(a), len(b))
	}
	d := append(a, b...)[0]
	if d.Number != itsMobile {
		h.t.Errorf("dialled %s", d.Number)
	}
	headers = map[string]string{}
	for k, v := range d.Variables {
		if name, ok := strings.CutPrefix(k, "PJSIP_HEADER(add,"); ok {
			headers[strings.TrimSuffix(name, ")")] = v
		}
	}
	return d.Variables["CONNECTEDLINE(num)"], headers, len(b) == 1
}

// What a forwarded call shows (#3188): the caller's number in From with the
// line's own in the header for the provider, when the server or the extension
// wants that and the line's provider allows it; else the line's own number, as
// before. A caller who hides their number stays hidden.
func TestWhatAForwardedCallShows(t *testing.T) {
	caller := asterisk.Party{Number: "04066969123"}
	for _, tc := range []struct {
		name         string
		server, line bool
		extension    string
		header       string
		diversion    bool
		from         asterisk.Party
		wantCaller   bool
		bare         bool // the line has no number of its own
	}{
		{"as before", false, false, "", "pai", false, caller, false, false},
		{"the line does not allow it", true, false, engine.ForwardedShowsCaller, "pai", false, caller, false, false},
		{"the server says own", false, true, "", "pai", false, caller, false, false},
		{"the server says the caller's", true, true, "", "pai", false, caller, true, false},
		{"the extension says own", true, true, engine.ForwardedShowsOwn, "pai", false, caller, false, false},
		{"the extension says the caller's", false, true, engine.ForwardedShowsCaller, "pai", false, caller, true, false},
		{"P-Preferred-Identity", true, true, "", "ppi", false, caller, true, false},
		{"From alone, with Diversion", true, true, "", "", true, caller, true, false},
		{"a hidden caller", true, true, "", "pai", false, asterisk.Party{Number: "anonymous"}, false, false},
		{"a line without a number", true, true, "", "pai", false, caller, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, func(r *engine.Routing) {
				tr := r.Trunks["1"]
				tr.ForeignNumbers, tr.NetworkHeader, tr.ForeignDiversion = tc.line, tc.header, tc.diversion
				if tc.bare {
					tr.MainNumber, tr.Numbers = "", nil
				}
				r.Trunks["1"], r.ForwardedCaller = tr, tc.server
			})
			fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
			h.alice.ForwardedCaller = tc.extension
			h.dir.AddExtension(h.alice)
			h.state("alice", func(st *forwarding.State) {
				profile(st, forwarding.Available, func(p *forwarding.Profile) { p.Forward.NoAnswer.External = to("external_number", itsMobile) })
			})
			shown, headers, foreign := shownOn(h, fwd, tc.from)
			want, identity := ownNumber, map[string]string{}
			own := "<sip:" + ownNumber + "@carrier.example>"
			if tc.bare {
				want = ""
			}
			if tc.wantCaller {
				want = shownCaller
				if tc.header == "pai" {
					identity["P-Asserted-Identity"] = own
				}
				if tc.diversion {
					identity["Diversion"] = own
				}
			}
			if tc.header == "ppi" {
				identity["P-Preferred-Identity"] = own
			}
			if shown != want || foreign != (tc.wantCaller && tc.header == "pai") {
				t.Errorf("shows %q on the endpoint for others' numbers %v, want %q", shown, foreign, want)
			}
			for _, k := range []string{"P-Asserted-Identity", "P-Preferred-Identity", "Diversion", "Privacy"} {
				if headers[k] != identity[k] {
					t.Errorf("%s %q, want %q", k, headers[k], identity[k])
				}
			}
			if rec := h.call("c1"); rec.CallerIDPresented != want {
				t.Errorf("the call log has %q as shown", rec.CallerIDPresented)
			}
		})
	}
}

// easybell takes only the line's own user in From and reads the number shown from
// the display name, P-Preferred-Identity or P-Asserted-Identity, as the customer
// chose there: the caller's number goes in all three (#3188).
func TestAForwardedCallNamesTheLineInFromWhereItsProviderAsksForIt(t *testing.T) {
	h := newHarness(t, func(r *engine.Routing) {
		tr := r.Trunks["1"]
		tr.ForeignNumbers, tr.NetworkHeader, tr.LineUser, r.ForwardedCaller = true, "pai", "fernhill", true
		r.Trunks["1"] = tr
	})
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
	user, headers, foreign := shownOn(h, fwd, asterisk.Party{Number: "04066969123"})
	if user != "fernhill" || foreign {
		t.Errorf("From names %q, on the endpoint for others' numbers %v", user, foreign)
	}
	if got := h.carrier.Dials()[0].Variables["CONNECTEDLINE(name)"]; got != shownCaller {
		t.Errorf("the display name is %q", got)
	}
	for _, k := range []string{"P-Asserted-Identity", "P-Preferred-Identity"} {
		if want := "<sip:" + shownCaller + "@carrier.example>"; headers[k] != want {
			t.Errorf("%s %q, want %q", k, headers[k], want)
		}
	}
	if rec := h.call("c1"); rec.CallerIDPresented != shownCaller {
		t.Errorf("the call log has %q as shown", rec.CallerIDPresented)
	}
}

// Every way a call reaches a mobile shows the caller: a call forward, an
// exception, the mobile that rings along and the number that forwards to it.
func TestEveryWayToAMobileShowsTheCaller(t *testing.T) {
	for name, set := range map[string]func(*forwarding.State){
		"all calls": func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) },
		"exception": func(st *forwarding.State) {
			st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("my_mobile", "alice")}}
		},
		"rings along": func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, foreignLine)
			fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
			h.state("alice", func(st *forwarding.State) { st.MobileNumber = itsMobile; set(st) })
			if shown, _, _ := shownOn(h, fwd, asterisk.Party{Number: "04066969123"}); shown != shownCaller {
				t.Errorf("shows %q", shown)
			}
		})
	}
}

func foreignLine(r *engine.Routing) {
	tr := r.Trunks["1"]
	tr.ForeignNumbers = true
	r.Trunks["1"], r.ForwardedCaller = tr, true
}

// A colleague's call that is forwarded, a call dialled by hand and an
// emergency call show what they always did, whatever the settings say.
func TestOnlyAForwardedOutsideCallShowsItsCaller(t *testing.T) {
	h := newHarness(t, foreignLine)
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
	for _, dial := range []string{"201", "04066969124", "112"} {
		h.c1.Dial(dial)
		h.advance(time.Second)
		h.c1.HangUp()
		h.settle()
	}
	dials := h.carrier.Dials()
	if len(fwd.Dials()) != 0 || len(dials) != 3 {
		t.Fatalf("%d calls show somebody else, %d do not", len(fwd.Dials()), len(dials))
	}
	for _, d := range dials {
		if d.Variables["CONNECTEDLINE(num)"] != ownNumber || d.Variables["PJSIP_HEADER(add,P-Asserted-Identity)"] != "" {
			t.Errorf("%s shows %q", d.Number, d.Variables["CONNECTEDLINE(num)"])
		}
	}
}

// A caller from outside whom somebody transfers blindly to a person who
// forwards is still the one the provider named, so the mobile shows them.
func TestABlindTransferKeepsTheCallerShown(t *testing.T) {
	h := newHarness(t, foreignLine)
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	h.state("bob", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	h.a1.Transfer("202")
	h.settle()
	if d := fwd.Dials(); len(d) != 1 || d[0].Variables["CONNECTEDLINE(num)"] != shownCaller {
		t.Errorf("calls that show a caller %+v, others %+v", d, h.carrier.Dials())
	}
}

// A caller whose number is no subscriber's is not shown to a mobile: emergency,
// short, 116 and premium numbers. Ordinary callers from here and abroad are.
func TestOnlyASubscribersNumberIsShown(t *testing.T) {
	for from, want := range map[string]string{
		"116117": ownNumber, "115": ownNumber, "11833": ownNumber, "+1911": ownNumber, "0190123456": ownNumber, "09000234567": ownNumber,
		"013712345": ownNumber, "+449098790123": ownNumber, "112": ownNumber, "+49112": ownNumber, "0049110": ownNumber, "+43133": ownNumber, "116123": ownNumber,
		"04066969123": shownCaller, "+431098765": "+431098765", "+442079460123": "+442079460123", "+12025550123": "+12025550123", "+18765550123": "+18765550123", "+18095550123": "+18095550123", "+19005550123": ownNumber, "+12129765501": ownNumber, "017139200002": "+4917139200002",
	} {
		h := newHarness(t, foreignLine)
		fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
		h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
		if shown, _, _ := shownOn(h, fwd, asterisk.Party{Number: from}); shown != want {
			t.Errorf("a call from %s shows %q, want %q", from, shown, want)
		}
	}
}

// A provider that does not take the caller's number, or an Asterisk without the
// line's endpoint for it, gets the call once more with our number. The call's
// trace says so of the provider, and nothing of a missing endpoint. A call that rang, a busy or declined mobile, nobody
// there, an unknown number and a refused sign-in get no second try.
func TestARefusedCallerIsTriedOnceMoreWithOurNumber(t *testing.T) {
	for _, tc := range []struct {
		name  string
		b     fake.Behaviour
		gone  bool // no endpoint
		again bool
	}{
		{"403", fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403}, false, true},
		{"500", fake.Behaviour{FailCause: asterisk.CauseFailure, FailSIP: 500}, false, true},
		{"no endpoint", fake.Behaviour{}, true, true},
		{"403 after ringing", fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403, FailRings: true, RespondAfter: time.Second}, false, false},
		{"busy", fake.Behaviour{FailCause: asterisk.CauseBusy, FailSIP: 486}, false, false},
		{"declined", fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 603}, false, false},
		{"nobody there", fake.Behaviour{FailCause: asterisk.CauseNoAnswer, FailSIP: 480}, false, false},
		{"unknown number", fake.Behaviour{FailCause: asterisk.CauseUnallocated, FailSIP: 404}, false, false},
		{"the sign-in", fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 401}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, foreignLine)
			var fwd *fake.Phone
			if !tc.gone {
				fwd = h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
				fwd.SetNumber(itsMobile, tc.b)
			}
			h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
			h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
			h.advance(3 * time.Second)
			own := h.carrier.Dials()
			if (len(own) == 1) != tc.again || len(own) > 1 {
				t.Fatalf("%d calls with our number, want a second try %v", len(own), tc.again)
			}
			if fwd != nil && len(fwd.Dials()) != 1 {
				t.Errorf("%d calls with the caller's number", len(fwd.Dials()))
			}
			if tc.again && (own[0].Variables["CONNECTEDLINE(num)"] != ownNumber || own[0].Variables["PJSIP_HEADER(add,P-Asserted-Identity)"] != "") {
				t.Errorf("the second try %+v", own[0])
			}
			// The mobile rings on, or the call has ended
			h.advance(time.Minute)
			if len(h.carrier.Dials()) != len(own) {
				t.Errorf("%d calls with our number in the end", len(h.carrier.Dials()))
			}
			rec := h.call("c1")
			said := slices.ContainsFunc(rec.Trace, func(s engine.TraceStep) bool { return s.Result == engine.TraceOwnNumber && s.Target.ID == "1" })
			want := shownCaller
			if tc.again {
				want = ownNumber
			}
			if said != (tc.again && !tc.gone) || rec.CallerIDPresented != want {
				t.Errorf("the trace says it %v, the call log has %q as shown", said, rec.CallerIDPresented)
			}
		})
	}
}

// The second try ends when the first would have: a provider that takes its time
// to refuse does not make the call ring longer.
func TestTheSecondTryKeepsTheRingTime(t *testing.T) {
	h := newHarness(t, foreignLine)
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	fwd.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403, RespondAfter: 40 * time.Second})
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(41 * time.Second)
	if len(h.carrier.Dials()) != 1 {
		t.Fatalf("%d second tries", len(h.carrier.Dials()))
	}
	h.advance(78 * time.Second) // the ring time is two minutes
	if live, _ := h.eng.Calls(t.Context()); len(live) != 1 {
		t.Fatal("the call ended before the ring time")
	}
	h.advance(2 * time.Second)
	if live, _ := h.eng.Calls(t.Context()); len(live) != 0 {
		t.Error("the call rings past the ring time of the first try")
	}
}

// The mobile that rings along gets the second try too, and the refusal is not
// the person's busy: when nobody answers, the rule for that takes the call.
func TestTheMobileThatRingsAlongIsTriedOnceMore(t *testing.T) {
	h := newHarness(t, foreignLine)
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	fwd.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403})
	h.a1.SetOnline(false)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = itsMobile
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingMobile, p.NoAnswerSeconds = true, 20
			p.Forward.NoAnswer.External, p.Forward.Busy.External = to("extension", "bob"), to("extension", "dave")
		})
	})
	h.carrier.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseNoAnswer, FailSIP: 480, FailRings: true, RespondAfter: 5 * time.Second})
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(2 * time.Second)
	if len(fwd.Dials()) != 1 || len(h.carrier.Dials()) != 1 {
		t.Fatalf("%d calls with the caller's number, %d with ours", len(fwd.Dials()), len(h.carrier.Dials()))
	}
	h.advance(5 * time.Second)
	if !h.b1.Ringing() || h.d1.Ringing() {
		t.Errorf("the rule for no answer rings %v, the one for busy %v", h.b1.Ringing(), h.d1.Ringing())
	}
}

// Lines that refuse the caller's number and then fail with ours too: each gets
// one second try, so the call reaches whoever a line can reach, and no line a
// third.
func TestTheSecondTryHappensOnceForALine(t *testing.T) {
	for _, lines := range [][]string{{"1"}, {"1", "2"}} {
		h := newHarness(t, foreignLine, func(r *engine.Routing) {
			two := r.Trunks["1"]
			two.ID, two.Name, two.MainNumber, two.Numbers = "2", "Second", "+493023125100", []string{"+493023125100"}
			r.Trunks["2"] = two
			r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: lines}}
		})
		var phones []*fake.Phone
		for _, id := range lines {
			fwd, own := h.ast.AddPhone("fwd-"+id, asterisk.Party{}, fake.Behaviour{}), h.carrier
			if id != "1" {
				own = h.ast.AddPhone("trk-"+id, asterisk.Party{}, fake.Behaviour{})
			}
			fwd.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403})
			own.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseCongestion, FailSIP: 503})
			phones = append(phones, fwd, own)
		}
		h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
		h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		h.advance(3 * time.Minute)
		for i, p := range phones {
			if n := len(p.Dials()); n != 1 {
				t.Errorf("lines %v: %d calls at %d (with the caller, with ours, for each line), want 1", lines, n, i)
			}
		}
	}
}

// The trace names a second try only when there was one: Asterisk cannot dial the
// line any more here.
func TestTheTraceNamesOnlyASecondTryThatWasMade(t *testing.T) {
	h := newHarness(t, foreignLine)
	fwd := h.ast.AddPhone("fwd-1", asterisk.Party{}, fake.Behaviour{})
	fwd.SetNumber(itsMobile, fake.Behaviour{FailCause: asterisk.CauseRejected, FailSIP: 403, RespondAfter: 2 * time.Second})
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("external_number", itsMobile)) })
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(time.Second)
	h.carrier.SetOnline(false)
	h.advance(5 * time.Second)
	if rec := h.call("c1"); len(h.carrier.Dials()) != 0 || slices.ContainsFunc(rec.Trace, func(s engine.TraceStep) bool { return s.Result == engine.TraceOwnNumber }) {
		t.Errorf("%d second tries, trace %+v", len(h.carrier.Dials()), rec.Trace)
	}
}
