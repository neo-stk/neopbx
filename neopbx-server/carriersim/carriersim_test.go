package carriersim

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/examplenumbers"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

func TestParseRecordsJoinsTheLinesOfACall(t *testing.T) {
	log := `[2026-12-05T10:00:00.100Z] VERBOSE[1] pbx.c: Executing [112@carrier-from-pbx:1] Gosub(...)
[2026-12-05T10:00:00.120Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC call|1796.7|pbx|address|neopbx-addr|112|+493023125101|allowed_not_screened|Alice|"Alice" <sip:+493023125101@pbx>;tag=x|<sip:+493023125101@pbx>||
[2026-12-05T10:00:00.125Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC sink|1796.7
[2026-12-05T10:00:00.130Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC answer|1796.7
[2026-12-05T10:00:01.000Z] NOTICE[86][C-00000002] app_verbose.c: SIMREC call|simcall-1|test|registration|neopbx-reg-pai|+493023125207|03023125742|prohib|Outside||||
[2026-12-05T10:00:02.500Z] NOTICE[85][C-00000001] app_verbose.c: SIMREC end|1796.7|16|
[2026-12-05T10:00:03.000Z] NOTICE[86][C-00000002] app_verbose.c: SIMREC end|simcall-1|17|BUSY
`
	recs, err := ParseRecords(log)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("%d records", len(recs))
	}
	e := recs[0]
	if !e.Emergency() || e.Trunk != Address || e.CallerNumber != "+493023125101" || e.Source != "pbx" ||
		!strings.Contains(e.FromHeader, `"Alice"`) || e.PAI != "<sip:+493023125101@pbx>" || e.Privacy != "" {
		t.Errorf("emergency record %+v", e)
	}
	if !e.Answered() || !e.Ended() || e.Cause != 16 || e.EndedAt.Sub(e.At) != 2380*time.Millisecond {
		t.Errorf("emergency record times %+v", e)
	}
	p := recs[1]
	if p.Emergency() {
		t.Error("a call that did not reach the sink is an emergency call")
	}
	if p.Key != "simcall-1" || p.Trunk != Registration || p.Presentation != "prohib" || p.Answered() || p.DialStatus != "BUSY" || p.Cause != 17 {
		t.Errorf("placed call %+v", p)
	}
}

func TestParseRecordsRefusesBrokenLines(t *testing.T) {
	for _, log := range []string{
		"[2026-12-05T10:00:00.120Z] NOTICE: SIMREC call|1|pbx\n",
		"no time SIMREC answer|1\n",
		"[2026-12-05T10:00:00.120Z] NOTICE: SIMREC hello|1\n",
	} {
		if _, err := ParseRecords(log); err == nil {
			t.Errorf("%q passed", log)
		}
	}
}

func TestNumberPlan(t *testing.T) {
	for got, want := range map[string]string{
		ToneNumber(1900):            "+493023125932",
		RingingNumber(7):            "+493023125917",
		BusyNumber(1):               "+493023125921",
		FailingNumber(503):          "+493023125503",
		AddressDID(3):               "+493023125803",
		RegistrationDID(42):         "+493023125892",
		PhoneNumber(1):              "+493023125701",
		BusyFaxNumber(1):            "+493023125961",
		National("+493023125701"):   "03023125701",
		WithoutPlus("+49302312570"): "49302312570",
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

// The routing of the call tests puts a number on the trunk the simulator
// sends it through, so the two kinds of DID must not be taken for each
// other.
func TestIsRegistrationDID(t *testing.T) {
	for n := range 50 {
		if !IsRegistrationDID(RegistrationDID(n)) || IsRegistrationDID(AddressDID(n)) {
			t.Fatalf("n=%d: %s through the address trunk, %s through the registration trunk", n, AddressDID(n), RegistrationDID(n))
		}
	}
}

// Every number the simulator hands out is reserved for made-up numbers.
func TestTheNumberPlanIsReserved(t *testing.T) {
	table, err := examplenumbers.Load()
	if err != nil {
		t.Fatal(err)
	}
	numbers := []string{}
	for _, hz := range phonefarm.Tones {
		numbers = append(numbers, ToneNumber(hz))
	}
	for n := 1; n < 10; n++ {
		numbers = append(numbers, RingingNumber(n), BusyNumber(n), FaxNumber(n), AudioFaxNumber(n), BusyFaxNumber(n),
			AddressDID(n), RegistrationDID(n), PhoneNumber(n))
	}
	for code := 400; code < 700; code++ {
		numbers = append(numbers, FailingNumber(code))
	}
	seen := map[string]bool{}
	for _, n := range numbers {
		if !table.Allows(n) || len(n) != len("+493023125000") || seen[n] {
			t.Errorf("%s is not a reserved number of its own", n)
		}
		seen[n] = true
	}
}
