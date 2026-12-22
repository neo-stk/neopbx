package sandbox

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
)

const routesWithout = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	0020A8C0	00000000	0001	0	0	0	00F0FFFF	0	0	0
`

const routesWith = routesWithout + `eth0	00000000	0120A8C0	0003	0	0	0	00000000	0	0	0
`

func TestCheckNoDefaultRoute(t *testing.T) {
	if err := CheckNoDefaultRoute(routesWithout); err != nil {
		t.Errorf("a network route alone: %v", err)
	}
	if err := CheckNoDefaultRoute(routesWith); err == nil || !strings.Contains(err.Error(), "default route through eth0") {
		t.Errorf("a default route: %v", err)
	}
	if err := CheckNoDefaultRoute("garbage"); err == nil {
		t.Error("an unreadable table passed")
	}
}

// The kernel's unreachable ::/0 on lo passes; a real default route fails
// (#140).
func TestCheckNoDefaultRoute6(t *testing.T) {
	const local = "fd00000000000000000000000000000a 80 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001     eth0\n"
	const unreachable = "00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 ffffffff 00000001 00000000 00200200       lo\n"
	const def = "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fd000000000000000000000000000001 00000400 00000001 00000000 00000003     eth0\n"
	if err := CheckNoDefaultRoute6(""); err != nil {
		t.Errorf("an empty table: %v", err)
	}
	if err := CheckNoDefaultRoute6(local + unreachable); err != nil {
		t.Errorf("a network route and the unreachable route: %v", err)
	}
	if err := CheckNoDefaultRoute6(local + def + unreachable); err == nil || !strings.Contains(err.Error(), "IPv6 default route through eth0") {
		t.Errorf("a default route: %v", err)
	}
	if err := CheckNoDefaultRoute6("garbage"); err == nil {
		t.Error("an unreadable table passed")
	}
}

func TestWritableDirsNamesOutputFolders(t *testing.T) {
	t.Setenv("GOCOVERDIR", "")
	got := writableDirs([]string{"-test.v=true", "-test.outputdir=/tmp/out", "-test.gocoverdir=/tmp/cover", "-test.outputdir=relative"})
	if strings.Join(got, ",") != "/tmp/out,/tmp/cover" {
		t.Errorf("dirs %v", got)
	}
}

// Without -count=1 go test names a log for its cache, in a folder that is
// not in the container: the binary stopped before its first test (#2686).
func TestTheTestCacheLogStaysOutside(t *testing.T) {
	got := testArgs([]string{"-test.paniconexit0", "-test.testlogfile=/tmp/go-build1/b001/testlog.txt", "-test.run=TestX"})
	if strings.Join(got, " ") != "-test.paniconexit0 -test.run=TestX" {
		t.Errorf("arguments %q", got)
	}
}

func TestProblemLinesFindsWarningsAndErrors(t *testing.T) {
	log := "[t] NOTICE[1]: x\n[t] WARNING[2]: y\n[t] ERROR[3]: z\nAsterisk Ready.\n"
	if got := ProblemLines(log); len(got) != 2 || !strings.Contains(got[0], "y") || !strings.Contains(got[1], "z") {
		t.Errorf("problems %q", got)
	}
}

// Seen in a call test on a busy machine: a trunk's first request went out
// while res_pjsip_session was still loading.
func TestProblemLinesSkipStartupRaces(t *testing.T) {
	log := `[2026-12-05T04:01:52.833Z] WARNING[7]: pjproject: <?>: 	        sip_endpoint.c Warning: Module "mod-invite" registered during operation. Enable PJSIP_SAFE_MODULE to prevent race condition.` + "\n" +
		"[2026-12-05T04:01:52.900Z] WARNING[7]: res_pjsip.c: something else\n"
	if got := ProblemLines(log); len(got) != 1 || !strings.Contains(got[0], "something else") {
		t.Errorf("problems %q", got)
	}
}

func TestToneWAVHoldsTheTone(t *testing.T) {
	wav := ToneWAV([]float64{1000}, 100*time.Millisecond)
	if string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" {
		t.Fatal("not a WAV header")
	}
	if rate := binary.LittleEndian.Uint32(wav[24:28]); rate != 8000 {
		t.Errorf("rate %d", rate)
	}
	samples := make([]int16, binary.LittleEndian.Uint32(wav[40:44])/2)
	if err := binary.Read(bytes.NewReader(wav[44:]), binary.LittleEndian, samples); err != nil {
		t.Fatal(err)
	}
	if len(samples) != 800 {
		t.Fatalf("%d samples", len(samples))
	}
	// 1000 Hz at 8 kHz: one cycle every 8 samples, peak near a quarter of
	// full scale.
	peak := 0.0
	for _, s := range samples {
		peak = math.Max(peak, math.Abs(float64(s)))
	}
	if peak < 0.24*math.MaxInt16 || peak > 0.26*math.MaxInt16 {
		t.Errorf("peak %v", peak)
	}
	if samples[0] != 0 || samples[2] <= 0 || samples[6] >= 0 || samples[8] != samples[0] {
		t.Errorf("not a 1000 Hz sine: %v", samples[:9])
	}
}

// Fixed addresses come from the top of the range down, stay inside it and
// leave the lower half to Docker.
func TestFixedIPCountsDownFromTheTop(t *testing.T) {
	for _, c := range []struct {
		cidr string
		n    int
		want string
	}{
		{"172.18.0.0/16", 1, "172.18.255.254"},
		{"172.18.0.0/16", 2, "172.18.255.253"},
		{"192.168.48.0/20", 1, "192.168.63.254"},
		{"192.168.48.0/20", 300, "192.168.62.211"},
		{"10.1.2.0/24", 127, "10.1.2.128"},
	} {
		got, err := fixedIP(c.cidr, c.n)
		if err != nil || got != c.want {
			t.Errorf("fixedIP(%s, %d) = %q, %v, want %s", c.cidr, c.n, got, err, c.want)
		}
	}
	for _, c := range []struct {
		cidr string
		n    int
	}{
		{"10.1.2.0/24", 128}, {"10.1.2.0/24", 0}, {"10.1.2.0/25", 1}, {"fd00::/64", 1}, {"nonsense", 1},
	} {
		if got, err := fixedIP(c.cidr, c.n); err == nil {
			t.Errorf("fixedIP(%s, %d) = %q, want an error", c.cidr, c.n, got)
		}
	}
}
