package meetingsfence

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// The table drops UDP to LiveKit SIP's RTP ports, the 200 after the media
// range, unless it comes in on the loopback: Asterisk reaches them, other
// machines don't (#2407).
func TestTheFenceDropsUDPToLiveKitSIPsRTPPortsFromOtherInterfaces(t *testing.T) {
	start, end, err := Ports(env(nil))
	if err != nil || start != 51000 || end != 51199 {
		t.Fatalf("the default range: %d-%d %v", start, end, err)
	}
	want := `add table inet neopbx_meetings_neopbx
delete table inet neopbx_meetings_neopbx
table inet neopbx_meetings_neopbx {
	chain input {
		type filter hook input priority filter - 10; policy accept;
		iifname != "lo" udp dport 51000-51199 drop
	}
}
`
	if got := Script("neopbx_meetings_neopbx", start, end); got != want {
		t.Errorf("the script:\n%s\nwant:\n%s", got, want)
	}
	start, end, err = Ports(env(map[string]string{"NEOPBX_MEETINGS_RTC_PORT_START": "65000", "NEOPBX_MEETINGS_RTC_PORT_END": "65400"}))
	if err != nil || start != 64800 || end != 64999 {
		t.Errorf("a range near the top takes the 200 before it: %d-%d %v", start, end, err)
	}
}

// The fence runs as root with NET_ADMIN: from .env it takes two integers
// and nothing else reaches the script.
func TestTheFenceTakesTwoNumbersAndNothingElse(t *testing.T) {
	for _, v := range []string{"50000; drop", "50000\nflush ruleset", "0x1000", "-1", "+50000", "+5000", "99999", "1023", "500000", "5e4"} {
		if s, e, err := Ports(env(map[string]string{"NEOPBX_MEETINGS_RTC_PORT_START": v})); err == nil {
			t.Errorf("%q is taken: %d-%d", v, s, e)
		}
	}
	if _, _, err := Ports(env(map[string]string{"NEOPBX_MEETINGS_RTC_PORT_START": "51000", "NEOPBX_MEETINGS_RTC_PORT_END": "51000"})); err == nil {
		t.Error("a start not below the end is taken")
	}
	if _, ok := TableName("neopbx; flush ruleset"); ok {
		t.Error("an instance that is not letters and digits is taken")
	}
}

// The mark says the table is in: it is written after the table, and it
// goes when the table cannot be written again, so LiveKit SIP does not
// start without it.
func TestTheMarkIsThereOnlyWhileTheTableIsIn(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ready")
	listed, runs := "", 0
	var fail error
	f := &Fence{Table: "neopbx_meetings_neopbx", Start: 51000, End: 51199, Mark: mark,
		Run: func(_ context.Context, script string, dry bool) error {
			if fail != nil {
				return fail
			}
			runs++
			listed = script
			return nil
		},
		List: func(context.Context, string) (string, error) { return listed, nil },
	}
	ctx := context.Background()
	if err := f.Keep(ctx); err != nil || runs != 1 {
		t.Fatalf("the first keep: %v, %d runs", err, runs)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("no mark after the table: %v", err)
	}
	if err := f.Keep(ctx); err != nil || runs != 1 {
		t.Errorf("a table that holds is written again: %v, %d runs", err, runs)
	}
	// Someone's ruleset flush takes the table; nft is refused from now on
	listed, fail = "", errors.New("Operation not permitted")
	if err := f.Keep(ctx); err == nil || !strings.Contains(err.Error(), "not permitted") {
		t.Errorf("the refusal: %v", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the mark stays without the table")
	}
	fail = nil
	if err := f.Keep(ctx); err != nil || runs != 2 || !f.Holds(ctx) {
		t.Errorf("the table is not written again: %v, %d runs", err, runs)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Error("the mark is not back with the table")
	}
}
