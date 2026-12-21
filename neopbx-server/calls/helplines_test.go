//go:build calls

package calls_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A server in Germany, Austria or Switzerland, with two companies: a person
// of each calls a help line of the country through the carrier simulator.
// The call goes out as a normal call (a short code as it is, a free number,
// or the emergency route where the law puts the help line), the help line
// answers and both sides hear each other, and the call keeps its place in
// the journal with who called, the times and the trunk. But neither the
// journal record nor any live event holds the number in any form (decision
// P86). The simulator stands in for the carrier; no call leaves the
// sandbox.
func TestCallsToHelpLinesKeepTheirNumberNowhere(t *testing.T) {
	t.Parallel()
	type call struct {
		from, dialled string
		// sim is the number the simulator sees: a phone registered there
		// with that number answers; an emergency number goes to the sink.
		sim       string
		emergency bool
		// visible marks an emergency number that calls out help to a
		// place (decision P92): it stays visible.
		visible bool
		// forms are what must show nowhere.
		forms *regexp.Regexp
	}
	for _, tc := range []struct {
		country string
		calls   []call
	}{
		{"DE", []call{
			{"alice", "116123", "116123", false, false, regexp.MustCompile(`116\D{0,3}123`)},
			{"dave", "0800-111-0-111", "+498001110111", false, false, regexp.MustCompile(`800\D{0,3}111\D{0,3}0\D{0,3}111|8001110111`)},
		}},
		{"AT", []call{
			{"alice", "116006", "116006", false, false, regexp.MustCompile(`116\D{0,3}006`)},
			{"dave", "0043116123", "116123", false, false, regexp.MustCompile(`116\D{0,3}123`)},
		}},
		{"CH", []call{
			{"alice", "116%20111", "116111", false, false, regexp.MustCompile(`116\D{0,3}111`)},
			{"dave", "+41%20143", "143", true, false, regexp.MustCompile(`"143"|\+41\D{0,3}143|0041\D{0,3}143`)},
		}},
		{"FR", []call{
			{"alice", "3114", "3114", false, false, regexp.MustCompile(`3114`)},
			{"dave", "116%20006", "116006", false, false, regexp.MustCompile(`116\D{0,3}006`)},
		}},
		{"IT", []call{
			{"alice", "1522", "1522", false, false, regexp.MustCompile(`1522`)},
			{"dave", "114", "114", true, false, regexp.MustCompile(`"114"`)},
		}},
		{"LU", []call{
			{"alice", "116123", "116123", false, false, regexp.MustCompile(`116\D{0,3}123`)},
			{"dave", "00352116111", "116111", false, false, regexp.MustCompile(`116\D{0,3}111`)},
		}},
	} {
		t.Run(tc.country, func(t *testing.T) {
			t.Parallel()
			var phones []carriersim.Phone
			for i, c := range tc.calls {
				if !c.emergency {
					phones = append(phones, carriersim.Phone{User: "helpline-" + string(rune('a'+i)), Number: c.sim})
				}
			}
			setup := calls.Setup{
				Country: tc.country,
				Extensions: []calls.Extension{
					{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "a1"}}},
					{ID: "dave", Number: "301", Name: "Dave Example", DepartmentID: "d2", Devices: []calls.Device{{ID: "d1"}}},
				},
				Carrier: &carriersim.Options{Phones: phones},
				Routing: func(p *calls.PBX) *engine.Routing {
					r := calls.SimRouting(p, map[string]string{})
					r.MultiCompany = true
					for id, t := range r.Trunks {
						t.Departments = map[string]int{"d1": 0, "d2": 0}
						r.Trunks[id] = t
					}
					return r
				},
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			farm := map[string]string{"alice": "a1", "dave": "d1"}
			for i, c := range tc.calls {
				phone := pbx.Phone(farm[c.from])
				var hl *phonefarm.Phone
				if !c.emergency {
					var err error
					hl, err = pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "helpline-"+string(rune('a'+i)))
					must(t, err)
				}
				out, err := phone.Dial(ctx, c.dialled)
				must(t, err)
				if c.emergency {
					must(t, out.WaitAnswered(ctx))
					must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				} else {
					in, err := hl.WaitCall(ctx)
					must(t, err)
					must(t, in.Answer(ctx))
					must(t, out.WaitAnswered(ctx))
					must(t, out.HearsOnly(ctx, hl.Tone()))
					must(t, in.HearsOnly(ctx, phone.Tone()))
				}
				must(t, out.Hangup(ctx))
				recs, err := pbx.Carrier.Records(ctx)
				must(t, err)
				// The simulator records the number as the trunk sent it: the
				// national form, or the short code.
				if r := recs[len(recs)-1]; r.Number != c.sim && r.Number != strings.ReplaceAll(c.dialled, "-", "") {
					t.Errorf("%s: the carrier saw %q, want %s", c.dialled, r.Number, c.sim)
				}
			}
			for i := range tc.calls {
				rec, err := pbx.WaitEnded(ctx, "c"+string(rune('1'+i)))
				must(t, err)
				c := tc.calls[i]
				wantTo := ""
				if c.visible {
					wantTo = c.sim
				}
				if rec.HelpLine == c.visible || rec.To.Number != wantTo || rec.Outcome != engine.OutcomeAnswered || rec.From.ExtensionID != c.from {
					t.Errorf("record %s: help line %v, to %+v, outcome %s, from %+v", rec.ID, rec.HelpLine, rec.To, rec.Outcome, rec.From)
				}
			}
			all := helpLineSearchText(t, pbx.Journal.All(), pbx.Live())
			for _, c := range tc.calls {
				if c.forms == nil {
					continue
				}
				if loc := c.forms.FindIndex(all); loc != nil {
					t.Errorf("%s leaked: ...%s...", c.dialled, all[max(0, loc[0]-100):min(len(all), loc[1]+40)])
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}

func helpLineSearchText(t *testing.T, records []engine.CallRecord, events []engine.LiveEvent) []byte {
	t.Helper()
	data, err := json.Marshal([]any{records, events})
	must(t, err)
	var values any
	must(t, json.Unmarshal(data, &values))
	stripCallMetadata(values)
	data, err = json.Marshal(values)
	must(t, err)
	return data
}

func stripCallMetadata(value any) {
	switch fields := value.(type) {
	case []any:
		for _, item := range fields {
			stripCallMetadata(item)
		}
	case map[string]any:
		for key, field := range fields {
			switch key {
			case "At", "StartedAt", "AnsweredAt", "EndedAt", "started_at", "ringing_at", "answered_at", "ended_at", "ring_ms", "talk_ms",
				"id", "ID", "channel_id", "department_id", "device_id", "extension_id", "trunk_id", "outbound_rule_id", "recording_id", "target_id",
				"DepartmentID", "TrunkID", "CallID", "ExtensionID", "FromDeviceID", "ToDeviceID", "Ringing", "WakeDevices", "DeclinedWake", "Queues":
				delete(fields, key)
			default:
				stripCallMetadata(field)
			}
		}
	}
}

func TestHelpLineSearchIgnoresTimesAndIDsButKeepsNumbers(t *testing.T) {
	at := time.Date(2026, 12, 12, 12, 56, 22, 507615227, time.UTC)
	records := []engine.CallRecord{{ID: "c1522", StartedAt: at, AnsweredAt: at.Add(1522 * time.Millisecond), Legs: []engine.LegRecord{{Channel: "ch1522"}}}}
	events := []engine.LiveEvent{{At: at, Call: &engine.CallSnapshot{StartedAt: at, ID: "c1522", Ringing: []string{"dev1522"}}}}
	if strings.Contains(string(helpLineSearchText(t, records, events)), "1522") {
		t.Error("matched the digits in an ID, timestamp or duration")
	}
	records[0].Legs[0].Number = "1522"
	records[0].CallerIDPresented = "+391522"
	records[0].DID = "1522"
	events[0].Call.To.Number = "1522"
	if count := strings.Count(string(helpLineSearchText(t, records, events)), "1522"); count != 4 {
		t.Errorf("found the number %d times, want the journal leg, caller ID, DID and live call", count)
	}
}

// A phone at a French site of a German server dials 03919 (#2477): the
// French help line 3919, which a German server would read as the national
// number 03919. It leaves as 3919 over the line of the site's department
// (the registration trunk), not over the line of the outbound rule (the
// address trunk), the help line answers, and the journal keeps no number.
// The simulator stands in for both carriers; no call leaves the sandbox.
func TestAHelpLineOfASitesCountryLeavesOnTheSitesLine(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Country: "DE",
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1",
				Devices: []calls.Device{{ID: "a1", Country: "FR", AtSite: true, SiteDepartment: "d1"}}},
		},
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "helpline-fr", Number: "3919"}}},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			r.AreaCode = "30"
			r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress}}}
			r.DepartmentCountry = map[string]string{"d1": "FR"}
			r.DepartmentEmergency = map[string]engine.EmergencyRoute{"d1": {TrunkID: calls.TrunkRegistration}}
			return r
		},
	})
	ctx := pbx.WaitRegistered()
	hl, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "helpline-fr")
	must(t, err)
	phone := pbx.Phone("a1")
	out, err := phone.Dial(ctx, "03919")
	must(t, err)
	in, err := hl.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, hl.Tone()))
	must(t, in.HearsOnly(ctx, phone.Tone()))
	must(t, out.Hangup(ctx))
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	var pbxCalls []carriersim.Record
	for _, r := range recs {
		if r.Source == "pbx" {
			pbxCalls = append(pbxCalls, r)
		}
	}
	if len(pbxCalls) != 1 || pbxCalls[0].Trunk != carriersim.Registration || pbxCalls[0].Number != "3919" {
		t.Fatalf("the carrier saw %+v, want one call to 3919 on the site's line", pbxCalls)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !rec.HelpLine || rec.To.Number != "" || rec.OutsideNumber != "" || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record: help line %v, to %+v, outside %q, outcome %s", rec.HelpLine, rec.To, rec.OutsideNumber, rec.Outcome)
	}
	all := helpLineSearchText(t, pbx.Journal.All(), pbx.Live())
	if loc := regexp.MustCompile(`3919`).FindIndex(all); loc != nil {
		t.Errorf("3919 leaked: ...%s...", all[max(0, loc[0]-100):min(len(all), loc[1]+40)])
	}
	pbx.AssertIdle(ctx)
}
