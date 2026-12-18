package meetingsfence

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The table drops UDP to LiveKit SIP's RTP ports, as its sip.yaml names
// them, unless it comes in on the loopback: Asterisk reaches them, other
// machines don't (#2407).
func TestTheFenceDropsUDPToLiveKitSIPsRTPPortsFromOtherInterfaces(t *testing.T) {
	start, end, err := Ports(strings.NewReader("log_level: info\nsip_port: 5070\nrtp_port: 51000-51199\nredis:\n  address: 127.0.0.1:6390\n"))
	if err != nil || start != 51000 || end != 51199 {
		t.Fatalf("the ports: %d-%d %v", start, end, err)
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
}

// The fence runs as root with NET_ADMIN: from sip.yaml it takes the one
// rtp_port line as two integers, and nothing else reaches the script.
func TestTheFenceTakesTwoNumbersAndNothingElse(t *testing.T) {
	for _, body := range []string{
		"", "rtp_port: 51000-51199; flush ruleset\n", "rtp_port: 51000-51199\nrtp_port: 52000-52199\n",
		"rtp_port: +5100-51199\n", "rtp_port: 0x100-51199\n", "rtp_port: 1023-1100\n", "rtp_port: 51000-65536\n",
		"rtp_port: 51199-51000\n", "rtp_port: 510000-510199\n", "rtp_port: 51000\n",
	} {
		if s, e, err := Ports(strings.NewReader(body)); err == nil {
			t.Errorf("%q is taken: %d-%d", body, s, e)
		}
	}
	if _, ok := TableName("neopbx; flush ruleset"); ok {
		t.Error("an instance that is not letters and digits is taken")
	}
}

// The mark says the table holds LiveKit SIP's ports: it is written after
// the table and touched on every pass, it goes when the table cannot be
// written again, and a mark that is old or names other ports counts as
// none (#2407).
func TestTheMarkIsThereOnlyWhileTheTableHoldsThesePorts(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "sip.yaml")
	mark := filepath.Join(dir, "ready")
	write := func(ports string) {
		if err := os.WriteFile(conf, []byte("rtp_port: "+ports+"\n"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write("51000-51199")
	const f0 = "neopbx_meetings_neopbx"
	listed, runs := "", 0
	var fail error
	now := time.Now()
	f := &Fence{Table: "neopbx_meetings_neopbx", SIPConfig: conf, Mark: mark, Now: func() time.Time { return now },
		Run: func(_ context.Context, script string, dry bool) error {
			if fail != nil {
				return fail
			}
			// The mark never names ports before their table is in
			for _, p := range [][2]int{{51000, 51199}, {52000, 52199}} {
				if strings.Contains(script, Rule(p[0], p[1])) && Marked(mark, p[0], p[1], now) {
					t.Errorf("the mark for %d-%d is there before its table", p[0], p[1])
				}
			}
			runs++
			// nft lists the table without the script's first two lines
			listed = script[strings.Index(script, "table inet "+f0+" {"):]
			return nil
		},
		List: func(context.Context, string) (string, error) { return listed, nil },
	}
	ctx := context.Background()
	if _, _, err := f.Keep(ctx); err != nil || runs != 1 {
		t.Fatalf("the first keep: %v, %d runs", err, runs)
	}
	if !Marked(mark, 51000, 51199, now) {
		t.Fatal("no mark for 51000-51199 after the table")
	}
	if Marked(mark, 52000, 52199, now) {
		t.Error("the mark counts for other ports")
	}
	if Marked(mark, 51000, 51199, now.Add(MarkMaxAge+time.Second)) {
		t.Error("an old mark counts")
	}
	now = now.Add(time.Minute)
	if _, _, err := f.Keep(ctx); err != nil || runs != 1 || !Marked(mark, 51000, 51199, now) {
		t.Errorf("a table that holds is written again, or the mark is not touched: %v, %d runs", err, runs)
	}
	// A rule someone added to the table: the fence writes it again
	listed = strings.Replace(listed, "\t\tiifname", "\t\tudp dport 51000-51199 accept\n\t\tiifname", 1)
	if _, _, err := f.Keep(ctx); err != nil || runs != 2 || strings.Contains(listed, "accept\n") {
		t.Errorf("a changed table is kept: %v, %d runs", err, runs)
	}
	// New ports in sip.yaml: the table follows them
	write("52000-52199")
	if _, _, err := f.Keep(ctx); err != nil || runs != 3 || !f.Holds(ctx, 52000, 52199) || !Marked(mark, 52000, 52199, now) {
		t.Errorf("the table does not follow sip.yaml: %v, %d runs", err, runs)
	}
	// Someone's ruleset flush takes the table; nft is refused from now on
	listed, fail = "", errors.New("Operation not permitted")
	if _, _, err := f.Keep(ctx); err == nil || !strings.Contains(err.Error(), "not permitted") {
		t.Errorf("the refusal: %v", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the mark stays without the table")
	}
	fail = nil
	if _, _, err := f.Keep(ctx); err != nil || !f.Holds(ctx, 52000, 52199) || !Marked(mark, 52000, 52199, now) {
		t.Errorf("the table and mark do not come back: %v", err)
	}
	// A sip.yaml the fence cannot read takes the mark too
	write("nonsense")
	if _, _, err := f.Keep(ctx); err == nil {
		t.Error("an unreadable rtp_port is taken")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the mark stays with an unreadable sip.yaml")
	}
}
