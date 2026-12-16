package astconf

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A block pattern's regular expression matches the E.164 numbers
// numbering.Match matches, and no others.
func TestABlockPatternMatchesWhatTheEngineMatches(t *testing.T) {
	patterns := []string{"+493023125150", "+4930*", "*777", "*2312*", "03023125150", "0302312*", "+1*", "*5"}
	numbers := []string{"+493023125150", "+4930231251500", "+493023125151", "+4930555777", "+4930555778",
		"+4940231200", "+12025550100", "03023125150", "030231251", "+5", "+4977755"}
	for _, p := range patterns {
		re := regexp.MustCompile(blockRegex(p))
		for _, n := range numbers {
			if got, want := re.MatchString(n), numbering.Match(p, n); got != want {
				t.Errorf("%s (%s) on %s: %v, numbering.Match says %v", p, blockRegex(p), n, got, want)
			}
		}
	}
	if blockRegex(numbering.Anonymous) != "" {
		t.Error("anonymous became a regular expression")
	}
}

func blocksConfig(patterns ...string) Config {
	cfg := sampleConfig()
	cfg.InboundFallback.Blocks = CallerBlocks{Patterns: patterns, CountryCode: "49", NationalPrefix: "0",
		InternationalPrefix: "00", TrunksWithoutPlus: []string{"t1"}}
	return cfg
}

// The inbound failsafe checks every block in steps of a bounded size
// before it rings, ends a blocked call with cause 21, and blocks a caller
// without a number only when "anonymous" is blocked.
func TestTheInboundFailsafeChecksEveryBlockBeforeItRings(t *testing.T) {
	var patterns []string
	for i := range 3000 {
		patterns = append(patterns, fmt.Sprintf("+49301%08d", i), fmt.Sprintf("0301%05d*", i))
	}
	for _, anonymous := range []bool{false, true} {
		ps := patterns
		if anonymous {
			ps = append(ps, numbering.Anonymous)
		}
		files, err := Render(blocksConfig(ps...))
		if err != nil {
			t.Fatal(err)
		}
		section := between(string(files["extensions.conf"]), "["+FailsafeInboundContext+"]", "\n[")
		var steps []string
		for _, l := range strings.Split(section, "\n") {
			if strings.Contains(l, "REGEX(") && strings.HasSuffix(l, "?blocked)") {
				steps = append(steps, l)
				re := l[strings.Index(l, `REGEX("`)+7 : strings.Index(l, `" ${`)]
				if len(re) > blockStepBytes {
					t.Errorf("a step holds %d bytes", len(re))
				}
			}
		}
		all := strings.Join(steps, "\n")
		for _, p := range ps {
			if re := blockRegex(p); re != "" && !strings.Contains(all, re) {
				t.Errorf("no step checks %s", p)
			}
		}
		if len(steps) < 2 {
			t.Errorf("%d steps", len(steps))
		}
		read := "?ring)"
		if anonymous {
			read = "?blocked)"
		}
		for _, want := range []string{"n(read),GotoIf($[${LEN(${" + blockE164Var + "})} < 2]" + read,
			`"${CHANNEL(endpoint)}" = "trk-t1"`, " same => n(ring),Dial(", " same => n(blocked),Hangup(21)"} {
			if !strings.Contains(section, want) {
				t.Errorf("anonymous blocked %v: the failsafe lacks %q:\n%.2000s", anonymous, want, section)
			}
		}
		if strings.Index(section, "n(ring),Dial(") < strings.LastIndex(section, "?blocked)") {
			t.Error("the failsafe rings before it has checked every block")
		}
	}
	// Without blocks, the failsafe rings at once, as before
	files, err := Render(sampleConfig())
	if err != nil {
		t.Fatal(err)
	}
	section := between(string(files["extensions.conf"]), "["+FailsafeInboundContext+"]", "\n[")
	if strings.Contains(section, "REGEX(") || !strings.Contains(section, "exten => s,1,Dial(") {
		t.Errorf("the failsafe without blocks:\n%s", section)
	}
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	s = s[i:]
	if j := strings.Index(s[len(from):], to); j >= 0 {
		return s[:len(from)+j]
	}
	return s
}

// What goes into the failsafe's expressions is digits and the pattern's +
// and *: Validate refuses anything else, and a trunk it does not know.
func TestValidateRefusesABlockTheFailsafeCannotWrite(t *testing.T) {
	cases := map[string]Config{
		"inbound_fallback.blocks.patterns[0]":     blocksConfig("*"),
		"inbound_fallback.blocks.patterns[1]":     blocksConfig("+4930*", `+49")]?x`),
		"inbound_fallback.blocks.country_code":    func() Config { c := blocksConfig("+4930*"); c.InboundFallback.Blocks.CountryCode = "0"; return c }(),
		"inbound_fallback.blocks.national_prefix": func() Config { c := blocksConfig("+4930*"); c.InboundFallback.Blocks.NationalPrefix = "0x"; return c }(),
		"inbound_fallback.blocks.international_prefix": func() Config {
			c := blocksConfig("+4930*")
			c.InboundFallback.Blocks.InternationalPrefix = ""
			return c
		}(),
		"inbound_fallback.blocks.trunks_without_plus[0]": func() Config {
			c := blocksConfig("+4930*")
			c.InboundFallback.Blocks.TrunksWithoutPlus = []string{"t9"}
			return c
		}(),
	}
	for field, cfg := range cases {
		if _, ok := fieldErrors(t, cfg)[field]; !ok {
			t.Errorf("Validate does not refuse %s: %v", field, fieldErrors(t, cfg))
		}
	}
	if errs := fieldErrors(t, blocksConfig("+4930*", "*777", "anonymous", "03023125150")); len(errs) > 0 {
		t.Errorf("Validate refuses good blocks: %v", errs)
	}
}
