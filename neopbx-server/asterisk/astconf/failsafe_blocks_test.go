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
	numbers := []string{"+493023125150", "+4930231251500", "+493023125151", "+493023125777", "+493023125778",
		"+494066969200", "+12025550100", "03023125150", "030231251", "+5", "+4977755"}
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
// before it rings, says when it refuses a caller and ends the call with
// cause 21, and refuses a caller without a digit only when "anonymous" is
// blocked.
func TestTheInboundFailsafeChecksEveryBlockBeforeItRings(t *testing.T) {
	var patterns []string
	for i := range 3000 {
		patterns = append(patterns, fmt.Sprintf("+49301%08d", i), fmt.Sprintf("*301%05d*", i))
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
		conf := string(files["extensions.conf"])
		inbound := between(conf, "["+FailsafeInboundContext+"]", "\n[")
		blocks := between(conf, "["+FailsafeBlocksContext+"]", "\n[")
		var steps []string
		for _, l := range strings.Split(blocks, "\n") {
			if strings.Contains(l, "REGEX(") {
				steps = append(steps, l)
				re := l[strings.Index(l, `REGEX("`)+7 : strings.Index(l, `" ${`)]
				if len(re) > blockStepBytes {
					t.Errorf("a step holds %d bytes", len(re))
				}
				if !strings.HasSuffix(l, `" ${`+blockE164Var+`})})`) || !strings.Contains(l, ",1,Return(${REGEX(") {
					t.Errorf("a step: %.200s", l)
				}
			}
		}
		all := strings.Join(steps, "\n")
		for _, p := range ps {
			if re := blockRegex(p); re != "" && !strings.Contains(all, re) {
				t.Errorf("no step checks %s", p)
			}
		}
		if len(steps) < 2 || !strings.Contains(blocks, "exten => _X!,1,Return(end)") {
			t.Errorf("%d steps, or no end:\n%.500s", len(steps), blocks)
		}
		for i := range steps {
			if !strings.Contains(all, fmt.Sprintf("exten => %d,1,", i+1)) {
				t.Errorf("no step %d", i+1)
			}
		}
		read := "n(anonymous),Goto(ring)"
		if anonymous {
			read = "n(anonymous),Goto(blocked)"
		}
		for _, want := range []string{read,
			`"${CHANNEL(endpoint)}" = "trk-t1"`, " same => n(ring),Dial(",
			" same => n(blocked),Log(NOTICE,The failsafe refused a caller the server blocks on ${CHANNEL})\n same => n,Hangup(21)"} {
			if !strings.Contains(inbound, want) {
				t.Errorf("anonymous blocked %v: the failsafe lacks %q:\n%s", anonymous, want, inbound)
			}
		}
		if strings.Index(inbound, "n(ring),Dial(") < strings.Index(inbound, "Gosub("+FailsafeBlocksContext) {
			t.Error("the failsafe rings before it checks the blocks")
		}
	}
}

// The inbound failsafe has the same steps whatever the blocks, the plan
// and the trunks are, so a dialplan reload never moves a call's place in
// it: one in Dial goes on to its Hangup, never into the check again. A
// reload in the middle of the check starts it again: the version the
// check started with changes with the blocks.
func TestTheInboundFailsafeKeepsItsStepsWhateverTheBlocks(t *testing.T) {
	shape := func(cfg Config) (string, string) {
		files, err := Render(cfg)
		if err != nil {
			t.Fatal(err)
		}
		inbound := between(string(files["extensions.conf"]), "["+FailsafeInboundContext+"]", "\n[")
		var labels []string
		version := ""
		for _, l := range strings.Split(inbound, "\n") {
			if i := strings.Index(l, "n("); strings.HasPrefix(l, " same => ") && i >= 0 {
				labels = append(labels, l[i:strings.Index(l, ")")+1])
			} else if strings.HasPrefix(l, " same => n,") || strings.HasPrefix(l, "exten => s,1,") {
				labels = append(labels, "-")
			}
			if strings.Contains(l, blockVersionVar+"=") {
				version = l
			}
		}
		return strings.Join(labels, " "), version
	}
	none := sampleConfig()
	some := blocksConfig("+493023125150", "*777", numbering.Anonymous)
	open := blocksConfig("+103023125150")
	open.InboundFallback.Blocks.CountryCode, open.InboundFallback.Blocks.NationalPrefix = "39", ""
	open.InboundFallback.Blocks.TrunksWithoutPlus = nil
	var many []string
	for i := range 5000 {
		many = append(many, fmt.Sprintf("+49301%08d", i))
	}
	want, v1 := shape(none)
	for name, cfg := range map[string]Config{"some": some, "open numbering": open, "many": blocksConfig(many...)} {
		got, v2 := shape(cfg)
		if got != want {
			t.Errorf("%s: the failsafe's steps moved:\n%s\nwant\n%s", name, got, want)
		}
		if v1 == "" || v2 == v1 {
			t.Errorf("%s: the version did not change: %q", name, v2)
		}
	}
	for _, want := range []string{`n(step),GotoIf($["${` + blockVersionVar + `}" != "`, `]?check)`} {
		files, _ := Render(some)
		if !strings.Contains(string(files["extensions.conf"]), want) {
			t.Errorf("the check does not start again after a reload: no %q", want)
		}
	}
}

// One step and the longest E.164 number the failsafe can read fit in what
// Asterisk holds of a function's arguments, also with the caller cut as it
// is now: raising the cut takes room from the steps (#1976).
func TestABlockStepFitsWhatAsteriskHolds(t *testing.T) {
	if blockSubjectBytes != len("+")+3+callerMax {
		t.Errorf("the longest number is %d bytes, the cut reads %d", blockSubjectBytes, callerMax)
	}
	longest := strings.Repeat("9", blockSubjectBytes)
	call := `REGEX("` + strings.Repeat("x", blockStepBytes) + `" ` + longest + `)`
	if len(call) > funcArgBytes {
		t.Errorf("a full step with the longest number takes %d bytes, Asterisk holds %d", len(call), funcArgBytes)
	}
	// Patterns of 18 bytes, the longest a block can be, fill steps up to
	// the bound and never past it
	var ps []string
	for i := range 2000 {
		ps = append(ps, fmt.Sprintf("+%015d*", i))
	}
	steps, _ := blockSteps(ps)
	for i, st := range steps {
		if len(st) > blockStepBytes || i < len(steps)-1 && len(st) < blockStepBytes-20 {
			t.Errorf("step %d holds %d bytes, the bound is %d", i+1, len(st), blockStepBytes)
		}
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
