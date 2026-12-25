package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// savingJournal keeps every version of every record the engine saved.
type savingJournal struct {
	*MemoryJournal
	mu  sync.Mutex
	all []CallRecord
}

func (j *savingJournal) Save(ctx context.Context, rec CallRecord) error {
	j.mu.Lock()
	j.all = append(j.all, rec)
	j.mu.Unlock()
	return j.MemoryJournal.Save(ctx, rec)
}

// syncBuffer is a log buffer the engine's goroutine writes to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// helpLineHarness is the routing harness's setup on a plan of the
// country, with every saved record, every live event and the whole log
// kept, and a recording companion offered for every answered call.
type helpLineHarness struct {
	*harness
	saved             *savingJournal
	log               *syncBuffer
	companions        int
	alice, bob        Extension
	a1, b1            *fake.Phone
	carrier, carrier2 *fake.Phone
}

type testCompanion struct{}

func (testCompanion) Name() string                      { return "test-recorder" }
func (testCompanion) Changed(*Call)                     {}
func (testCompanion) Event(*Call, *Leg, asterisk.Event) {}
func (testCompanion) End(*Call)                         {}

func newHelpLineHarness(t *testing.T, country string, change ...func(*Routing)) *helpLineHarness {
	t.Helper()
	plan, err := numbering.Get(country)
	if err != nil {
		t.Fatal(err)
	}
	cc := plan.CountryCode
	r := &Routing{
		Plan: plan,
		Trunks: map[string]Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+" + cc + "23125000",
				Numbers: []string{"+" + cc + "23125000"}, Domain: "carrier-a.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational, InboundFormat: numbering.FormatNational,
				InboundSource: "request_uri"},
		},
		DIDs:      map[string]DID{},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+" + cc + "23125000"},
	}
	for _, fn := range change {
		fn(r)
	}
	saved := &savingJournal{MemoryJournal: NewMemoryJournal()}
	buf := &syncBuffer{}
	s := &helpLineHarness{saved: saved, log: buf}
	s.harness = newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.Journal = saved
		c.Logger = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{
			Level: slog.LevelDebug,
			ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
				if len(groups) == 0 && attr.Key == slog.TimeKey && attr.Value.Kind() == slog.KindTime {
					return slog.Attr{}
				}
				return attr
			},
		}))
		c.Companions = func(*Call) []Companion {
			s.companions++
			return []Companion{testCompanion{}}
		}
	})
	s.journal = saved.MemoryJournal
	s.alice = Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1", OutboundCallerID: "+" + cc + "23125000"}
	s.bob = Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: "d1"}
	s.dir.AddExtension(s.alice)
	s.dir.AddExtension(s.bob)
	s.a1 = s.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = s.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.carrier = s.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return s
}

// noLeak fails when the help line's number shows in a saved record, a
// live event or the engine's log, in any of the forms given.
func (s *helpLineHarness) noLeak(forms ...string) {
	s.t.Helper()
	var all strings.Builder
	s.saved.mu.Lock()
	for _, r := range s.saved.all {
		b, _ := json.Marshal(r)
		all.Write(b)
	}
	s.saved.mu.Unlock()
	for _, ev := range s.sink.Events() {
		b, _ := json.Marshal(ev)
		all.Write(b)
	}
	all.WriteString(s.log.String())
	text := all.String()
	for _, f := range forms {
		if strings.Contains(text, f) {
			i := strings.Index(text, f)
			s.t.Errorf("the help line's number %q leaked: ...%s...", f, text[max(0, i-120):min(len(text), i+60)])
		}
	}
}

// A device dials 116 123: the call goes out to the help line and the two
// talk, but the record, every version of it, the live events and the log
// keep no number, and no recording companion joins (decision P86).
func TestACallToAHelpLineKeepsTheNumberNowhere(t *testing.T) {
	s := newHelpLineHarness(t, "DE")
	s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("116 123")
	s.advance(2 * time.Second)
	dials := s.carrier.Dials()
	if len(dials) != 1 || dials[0].Number != "116123" {
		t.Fatalf("the trunk was dialled with %+v, want the short code as it is", dials)
	}
	if !s.a1.TalksTo(s.carrier) {
		t.Fatal("alice does not talk to the help line")
	}
	live := s.liveCalls()
	if len(live) != 1 || !live[0].HelpLine || live[0].To.Number != "" {
		t.Fatalf("live call %+v", live)
	}
	if _, err := s.eng.Target(context.Background(), "c1", "", "bob"); !errors.Is(err, ErrNotPossibleForThisCall) {
		t.Errorf("listening in on the call: %v", err)
	}
	s.advance(20 * time.Second)
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	if !rec.HelpLine || rec.To.Number != "" || rec.To.Name != "" || rec.OutsideNumber != "" || rec.OutsideFor != "alice" {
		t.Errorf("record %+v", rec)
	}
	if rec.From.ExtensionID != "alice" || rec.Outcome != OutcomeAnswered || rec.TalkDuration() < 20*time.Second || rec.TrunkID != "1" {
		t.Errorf("the call's place in the log: from %+v outcome %s talk %s trunk %s", rec.From, rec.Outcome, rec.TalkDuration(), rec.TrunkID)
	}
	if s.companions != 0 {
		t.Errorf("%d recording companions were asked for", s.companions)
	}
	s.noLeak("116123", "116 123")
	s.assertClean()
}

// Every way an outside number is reached marks the call: a blind transfer
// of an outside caller, and click-to-call.
func TestEveryWayToAHelpLineKeepsTheNumberNowhere(t *testing.T) {
	t.Run("blind transfer", func(t *testing.T) {
		s := newHelpLineHarness(t, "DE")
		s.carrier.SetNumber("08001110111", fake.Behaviour{AnswerAfter: time.Second})
		s.a1.SetBehaviour(fake.Behaviour{})
		s.a1.Dial("202")
		s.advance(time.Second)
		if !s.a1.TalksTo(s.b1) {
			t.Fatal("alice and bob do not talk")
		}
		if err := s.eng.Transfer(context.Background(), "c1", "bob", "0800 111 0 111"); err != nil {
			t.Fatal(err)
		}
		s.advance(2 * time.Second)
		if !s.a1.TalksTo(s.carrier) {
			t.Fatal("alice does not talk to the help line")
		}
		s.a1.HangUp()
		s.settle()
		if rec := s.call("c1"); !rec.HelpLine {
			t.Errorf("record %+v", rec)
		}
		s.noLeak("8001110111")
		s.assertClean()
	})
	t.Run("click to call", func(t *testing.T) {
		s := newHelpLineHarness(t, "DE")
		s.a1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
		s.carrier.SetNumber("116111", fake.Behaviour{AnswerAfter: time.Second})
		if _, err := s.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "116111"}); err != nil {
			t.Fatal(err)
		}
		s.settle()
		if got := s.a1.ShownCaller(); strings.Contains(got.Number, "116111") {
			t.Errorf("alice's phone shows %+v", got)
		}
		s.advance(3 * time.Second)
		if !s.a1.TalksTo(s.carrier) {
			t.Fatal("alice does not talk to the help line")
		}
		s.a1.HangUp()
		s.settle()
		if rec := s.call("c1"); !rec.HelpLine || rec.To.Number != "" {
			t.Errorf("record %+v", rec)
		}
		s.noLeak("116111")
		s.assertClean()
	})
}

// A Swiss help line that the law routes like an emergency number (147)
// still goes out on the emergency route, and still keeps no number. 112
// stays visible.
func TestAHelpLineOnTheEmergencyRouteKeepsTheNumberNowhere(t *testing.T) {
	s := newHelpLineHarness(t, "CH")
	s.carrier.SetNumber("147", fake.Behaviour{AnswerAfter: time.Second})
	s.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("+41 147")
	s.advance(2 * time.Second)
	if dials := s.carrier.Dials(); len(dials) != 1 || dials[0].Number != "147" {
		t.Fatalf("dials %+v", dials)
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); !rec.HelpLine || !rec.Emergency || rec.To.Number != "" {
		t.Errorf("record %+v", rec)
	}
	s.noLeak("147")
	s.a1.Dial("112")
	s.advance(2 * time.Second)
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c2"); rec.HelpLine || rec.To.Number != "112" {
		t.Errorf("the emergency call %+v", rec)
	}
	s.assertClean()
}

// A call that becomes one to a help line ends the calls that listen to it
// and its recording companion; recording and snooping on it are refused.
func TestRecordingAndListeningAreRefusedOnAHelpLineCall(t *testing.T) {
	s := newHelpLineHarness(t, "DE")
	s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("202")
	s.advance(time.Second)
	if s.companions != 1 {
		t.Fatalf("%d companions for the answered call", s.companions)
	}
	if err := s.eng.Transfer(context.Background(), "c1", "bob", "116123"); err != nil {
		t.Fatal(err)
	}
	s.advance(2 * time.Second)
	err := s.eng.WithCall(context.Background(), "c1", func(c *Call) error {
		if c.Companion("test-recorder") != nil {
			t.Error("the recording companion stayed")
		}
		if err := c.StartRecording(nil, asterisk.RecordRequest{Name: "x"}); !errors.Is(err, ErrNotPossibleForThisCall) {
			t.Errorf("StartRecording: %v", err)
		}
		if err := c.RecordFor(testCompanion{}, asterisk.RecordRequest{Name: "y"}); !errors.Is(err, ErrNotPossibleForThisCall) {
			t.Errorf("RecordFor: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.a1.HangUp()
	s.settle()
	s.noLeak("116123")
	s.assertClean()
}

// One number of each kind per country (decision P92): an emergency number
// that calls out help to a place stays visible; a help line on the plan's
// emergency list takes the emergency route and is hidden; a plain help
// line goes out as dialled, a short one as it is (#1283), and is hidden.
func TestEachKindOfNumberPerCountry(t *testing.T) {
	type kind struct {
		dialled           string
		hidden, emergency bool
	}
	for country, kinds := range map[string][]kind{
		"DE": {{"110", false, true}, {"116123", true, false}},
		"AT": {{"133", false, true}, {"142", true, true}, {"116006", true, false}},
		"CH": {{"117", false, true}, {"143", true, true}, {"116111", true, false}},
		"FR": {{"17", false, true}, {"119", true, true}, {"3114", true, false}},
		"IT": {{"113", false, true}, {"114", true, true}, {"1522", true, false}},
		"LU": {{"113", false, true}, {"116123", true, false}},
		"BE": {{"100", false, true}, {"107", true, true}, {"116000", true, false}},
		"CZ": {{"158", false, true}, {"116111", true, false}},
		"DK": {{"112", false, true}, {"1813", true, false}},
		"ES": {{"062", false, true}, {"024", true, false}},
		"GB": {{"999", false, true}, {"111", true, false}, {"116123", true, false}},
		"IE": {{"999", false, true}, {"116123", true, false}},
		"LI": {{"117", false, true}, {"143", true, true}, {"116111", true, false}},
		"NL": {{"112", false, true}, {"113", true, false}},
		"PL": {{"997", false, true}, {"116123", true, false}},
		"US": {{"911", false, true}, {"988", true, true}},
	} {
		for _, k := range kinds {
			t.Run(country+" "+k.dialled, func(t *testing.T) {
				s := newHelpLineHarness(t, country)
				s.carrier.SetNumber(k.dialled, fake.Behaviour{AnswerAfter: time.Second})
				s.a1.Dial(k.dialled)
				s.advance(2 * time.Second)
				if dials := s.carrier.Dials(); len(dials) != 1 || dials[0].Number != k.dialled {
					t.Fatalf("dials %+v, want %s", dials, k.dialled)
				}
				s.a1.HangUp()
				s.settle()
				rec := s.call("c1")
				if rec.HelpLine != k.hidden || rec.Emergency != k.emergency {
					t.Errorf("record help line %v emergency %v, want %v %v", rec.HelpLine, rec.Emergency, k.hidden, k.emergency)
				}
				if k.hidden {
					s.noLeak(`"` + k.dialled + `"`)
				} else if rec.To.Number != k.dialled {
					t.Errorf("the emergency number shows as %q, want %s", rec.To.Number, k.dialled)
				}
				s.assertClean()
			})
		}
	}
}

// A help line of the country of the site a phone is at (#2477): a German
// server, a site in France whose department d1 has its own French line
// (trunk 2). 3919, dialled at the site in the forms France uses, goes out
// as the French short code over the French line, never as a Berlin number
// over the German one, and keeps its number nowhere. A number that is a
// help line in both countries (116 006) goes to France's, where the phone
// is. Without a line of its own the call is refused, still without its
// number.
func TestAHelpLineOfASitesCountryGoesOutInThatCountry(t *testing.T) {
	for _, c := range []struct{ dialled, want string }{
		{"3919", "3919"}, {"39 19", "3919"}, {"03919", "3919"}, {"+33 3919", "3919"}, {"00333919", "3919"},
		{"#31#3919", "3919"}, {"36513919", "3919"}, {"116006", "116006"}, {"+33 800 23 13 13", "0800231313"},
	} {
		t.Run(c.dialled, func(t *testing.T) {
			s := newSiteHelpLineHarness(t, true)
			s.a1.Dial(c.dialled)
			s.advance(2 * time.Second)
			if dials := s.carrier.Dials(); len(dials) != 0 {
				t.Fatalf("the German line was dialled with %+v", dials)
			}
			dials := s.carrier2.Dials()
			if len(dials) != 1 || dials[0].Number != c.want {
				t.Fatalf("the French line was dialled with %+v, want %s", dials, c.want)
			}
			if !s.a1.TalksTo(s.carrier2) {
				t.Fatal("alice does not talk to the help line")
			}
			s.advance(5 * time.Second)
			s.a1.HangUp()
			s.settle()
			rec := s.call("c1")
			if !rec.HelpLine || rec.To.Number != "" || rec.OutsideNumber != "" || rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			if s.companions != 0 {
				t.Errorf("%d recording companions were asked for", s.companions)
			}
			s.noLeak(c.want, "+33"+strings.TrimPrefix(c.want, "0"), "0303919")
		})
	}
	t.Run("no line of its own", func(t *testing.T) {
		s := newSiteHelpLineHarness(t, false)
		s.a1.Dial("3919")
		s.advance(2 * time.Second)
		if d1, d2 := s.carrier.Dials(), s.carrier2.Dials(); len(d1)+len(d2) != 0 {
			t.Fatalf("a line was dialled: %+v %+v", d1, d2)
		}
		s.settle()
		rec := s.call("c1")
		if !rec.HelpLine || rec.To.Number != "" || rec.Outcome != OutcomeNoRoute {
			t.Errorf("record %+v", rec)
		}
		s.noLeak("3919", "+333919")
	})
}

// In multi-company mode a help line dialled at a hot desk of another company's
// site stays on the lines of the caller's own company (#2526): over its line
// in that country, else there is no route. An emergency call from there takes
// the site's line as before.
func TestAHelpLineAtAnotherCompanysSiteStaysOnTheOwnLines(t *testing.T) {
	r := func(own bool) *Routing {
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		line := func(id, number, department string) Trunk {
			return Trunk{ID: id, Name: id, Enabled: true, Outbound: true, MainNumber: number, Departments: map[string]int{department: 0},
				CallerIDFormat: numbering.FormatNational, DialFormat: numbering.FormatNational}
		}
		r := &Routing{Plan: plan, AreaCode: "30", MultiCompany: true, DepartmentCountry: map[string]string{"site": "FR"},
			DepartmentEmergency: map[string]EmergencyRoute{"site": {TrunkID: "1"}},
			Trunks:              map[string]Trunk{"1": line("1", "+33199006000", "site"), "2": line("2", "+493023125100", "d1")},
			Outbound:            []OutboundRule{{ID: "r1", TrunkIDs: []string{"1", "2"}}}}
		if own {
			r.Trunks["3"] = line("3", "+33199007000", "d1")
		}
		return r
	}
	u := Extension{ID: "alice", Number: "201", DepartmentID: "d1"}
	dev := Device{ID: "a1", ExtensionID: "alice", Country: "FR", EmergencyDepartment: "site", AtSite: true}
	for _, c := range []struct {
		name, department, dialled string
		kind                      DecisionKind
		first                     string
		own                       bool
	}{
		{"a line of the own company there", "d1", "3919", DecideOutbound, "3", true},
		{"no line of the own company there", "d1", "3919", DecideNoRoute, "", false},
		{"somebody of the site's company", "site", "3919", DecideOutbound, "1", true},
		{"an emergency call", "d1", "112", DecideEmergency, "1", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			who := u
			who.DepartmentID = c.department
			d, err := Decide(t.Context(), NewMemoryDirectory(), r(c.own), who, dev, c.dialled, false)
			if err != nil {
				t.Fatal(err)
			}
			first := ""
			if len(d.Trunks) > 0 {
				first = d.Trunks[0].TrunkID
			}
			if d.Kind != c.kind || first != c.first || c.kind == DecideOutbound && len(d.Trunks) != 1 {
				t.Errorf("%s over %+v, want %s over line %q", d.Kind, d.Trunks, c.kind, c.first)
			}
		})
	}
}

// newSiteHelpLineHarness is the help line harness on a German server with
// alice's phone a1 at a French site of department d1; with ownLine d1 has
// a French line of its own (trunk 2, carrier2), as P156 asks of a site
// with its own country.
func newSiteHelpLineHarness(t *testing.T, ownLine bool) *helpLineHarness {
	s := newHelpLineHarness(t, "DE", func(r *Routing) {
		r.AreaCode = "30"
		r.DepartmentCountry = map[string]string{"d1": "FR"}
		// An outside-line 0 and a rule that would make anything a number
		// of the server's country
		r.Outbound = []OutboundRule{{ID: "r0", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", Prepend: "030", TrunkIDs: []string{"1"}}}
		if ownLine {
			r.Trunks["2"] = Trunk{ID: "2", Name: "Carrier FR", Enabled: true, Outbound: true, MainNumber: "+33199006000",
				CallerIDFormat: numbering.FormatNational, DialFormat: numbering.FormatNational}
			r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2"}}
		}
	})
	s.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", Country: "FR", EmergencyDepartment: "d1", AtSite: true})
	s.carrier2 = s.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return s
}

// A help line of a site's country in national form that the server's plan
// reads as one of its own numbers reaches that number over the server's
// rules (P156 (1)): on a German server in Berlin, French poison centres
// dialled at a French site are numbers in Kassel, Aachen and Leer, and
// Luxembourg's 2060 1060 at a Luxembourg site is a Berlin number. The call
// still keeps its number nowhere, as on main. In international form the
// same help lines leave on the site's line.
func TestAHelpLineOfASitesCountryThatIsANumberOfTheServersCountry(t *testing.T) {
	for _, c := range []struct{ country, dialled, line, want string }{
		{"FR", "0561 777447", "1", "0561777447"},
		{"FR", "0241 482121", "1", "0241482121"},
		{"FR", "0491 752525", "1", "0491752525"},
		{"LU", "2060 1060", "1", "03020601060"},
		{"FR", "+33 5 61 77 74 47", "2", "0561777447"},
		{"FR", "0033 241 482121", "2", "0241482121"},
		{"FR", "#31#+33491752525", "2", "0491752525"},
		{"LU", "+352 2060 1060", "2", "20601060"},
		{"LU", "00352 20601060", "2", "20601060"},
	} {
		t.Run(c.country+" "+c.dialled, func(t *testing.T) {
			cc := map[string]string{"FR": "33", "LU": "352"}[c.country]
			s := newHelpLineHarness(t, "DE", func(r *Routing) {
				r.AreaCode = "30"
				r.DepartmentCountry = map[string]string{"d1": c.country}
				r.Trunks["2"] = Trunk{ID: "2", Name: "Carrier " + c.country, Enabled: true, Outbound: true, MainNumber: "+" + cc + "123456000",
					CallerIDFormat: numbering.FormatNational, DialFormat: numbering.FormatNational}
				r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2"}}
			})
			s.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", Country: c.country, EmergencyDepartment: "d1", AtSite: true})
			s.carrier2 = s.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			s.carrier.SetNumber(c.want, fake.Behaviour{AnswerAfter: time.Second})
			s.a1.Dial(c.dialled)
			s.advance(2 * time.Second)
			line, other := s.carrier, s.carrier2
			if c.line == "2" {
				line, other = other, line
			}
			if dials := other.Dials(); len(dials) != 0 {
				t.Fatalf("the other line was dialled with %+v", dials)
			}
			if dials := line.Dials(); len(dials) != 1 || dials[0].Number != c.want {
				t.Fatalf("line %s was dialled with %+v, want %s", c.line, dials, c.want)
			}
			s.advance(5 * time.Second)
			s.a1.HangUp()
			s.settle()
			rec := s.call("c1")
			if !rec.HelpLine || rec.To.Number != "" || rec.OutsideNumber != "" || rec.TrunkID != c.line {
				t.Errorf("record %+v", rec)
			}
			s.noLeak(c.want)
		})
	}
}

// A help line keeps its number out of the record also when the call is
// refused: barred, blocked, or without a route.
func TestARefusedCallToAHelpLineKeepsTheNumberNowhere(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  func(*Routing)
		outcome Outcome
	}{
		{"no route", func(r *Routing) { r.Outbound = nil }, OutcomeNoRoute},
		{"blocked", func(r *Routing) { r.Blocked = []Block{{Pattern: "+49116123", Direction: "outbound"}} }, OutcomeBlocked},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newHelpLineHarness(t, "DE", c.change)
			s.a1.Dial("116123")
			s.advance(2 * time.Second)
			s.settle()
			rec := s.call("c1")
			if !rec.HelpLine || rec.To.Number != "" || rec.Outcome != c.outcome {
				t.Errorf("record %+v", rec)
			}
			s.noLeak("116123", "+49116123")
		})
	}
}

// A help line of a site's country that is also one of its emergency
// numbers (Austria's 142, P92) takes the emergency route of the site and
// keeps its number nowhere (#2477).
func TestAnEmergencyHelpLineOfASitesCountryKeepsTheNumberNowhere(t *testing.T) {
	s := newHelpLineHarness(t, "DE", func(r *Routing) {
		r.AreaCode = "30"
		r.DepartmentCountry = map[string]string{"d1": "AT"}
		r.Trunks["2"] = Trunk{ID: "2", Name: "Carrier AT", Enabled: true, Outbound: true, MainNumber: "+43103456000",
			CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational}
		r.DepartmentEmergency = map[string]EmergencyRoute{"d1": {TrunkID: "2"}}
	})
	s.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", Country: "AT", EmergencyDepartment: "d1", AtSite: true})
	s.carrier2 = s.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("142")
	s.advance(2 * time.Second)
	if dials := s.carrier2.Dials(); len(dials) != 1 || dials[0].Number != "142" {
		t.Fatalf("the Austrian line was dialled with %+v, want 142", dials)
	}
	s.advance(5 * time.Second)
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	if !rec.Emergency || !rec.HelpLine || rec.To.Number != "" || rec.OutsideNumber != "" {
		t.Errorf("record %+v", rec)
	}
	s.noLeak(`"142"`, "+43142", "number=142")
}
