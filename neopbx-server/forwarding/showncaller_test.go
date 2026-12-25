package forwarding_test

import (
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
	}{
		{"as before", false, false, "", "pai", false, caller, false},
		{"the line does not allow it", true, false, engine.ForwardedShowsCaller, "pai", false, caller, false},
		{"the server says own", false, true, "", "pai", false, caller, false},
		{"the server says the caller's", true, true, "", "pai", false, caller, true},
		{"the extension says own", true, true, engine.ForwardedShowsOwn, "pai", false, caller, false},
		{"the extension says the caller's", false, true, engine.ForwardedShowsCaller, "pai", false, caller, true},
		{"P-Preferred-Identity", true, true, "", "ppi", false, caller, true},
		{"From alone, with Diversion", true, true, "", "", true, caller, true},
		{"a hidden caller", true, true, "", "pai", false, asterisk.Party{Number: "anonymous"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, func(r *engine.Routing) {
				tr := r.Trunks["1"]
				tr.ForeignNumbers, tr.NetworkHeader, tr.ForeignDiversion = tc.line, tc.header, tc.diversion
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
