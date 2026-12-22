package astconf

import (
	"strings"
	"testing"
)

// A bridge open to every department gets its hint pattern in a context
// every phone subscribes through; one limited to a department only in that
// department's, so no other company's phone finds it (#445).
func TestBridgeHintsStayWithTheirDepartment(t *testing.T) {
	cfg := sampleConfig()
	cfg.SubscribeScopes = append(cfg.SubscribeScopes, SubscribeScope{ID: "one", Departments: []string{"1"}}, SubscribeScope{ID: "two", Departments: []string{"2"}})
	cfg.BridgeHints = []BridgeHint{{TrunkID: "b1", Prefix: "95"}, {TrunkID: "b2", Prefix: "76", Prepend: "4", Department: "2"}}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ext := string(files[FileExtensions])
	section := func(name string) string {
		_, rest, ok := strings.Cut(ext, "\n["+name+"]\n")
		if !ok {
			return ""
		}
		body, _, _ := strings.Cut(rest, "\n[")
		return body
	}
	open := "exten => _95XXX,hint,Stasis:bridge-none&Stasis:bridge-b1-${EXTEN:2}\n"
	sales := "exten => _76XXX,hint,Stasis:bridge-none&Stasis:bridge-b2-4${EXTEN:2}\n"
	if s := section(BridgeHintContext); !strings.Contains(s, open) || strings.Contains(s, "_76") {
		t.Errorf("the open bridges' hints: %q", s)
	}
	if s := section(DepartmentHintContext("2")); !strings.Contains(s, sales) {
		t.Errorf("department 2's hints: %q", s)
	}
	if strings.Count(ext, "_76XXX,hint") != 1 || strings.Contains(section(SubscribeScopeContext("one")), DepartmentHintContext("2")) {
		t.Error("department 1 reaches department 2's bridge")
	}
	for _, s := range []string{"one", "two"} {
		if !strings.Contains(section(SubscribeScopeContext(s)), "include => "+BridgeHintContext) {
			t.Errorf("scope %s does not see the open bridge", s)
		}
	}
	// A pattern that takes any character lets the phone that subscribes
	// write other devices into the hint.
	for _, l := range strings.Split(ext, "\n") {
		if pattern, _, ok := strings.Cut(strings.TrimPrefix(l, "exten => _"), ",hint,"); ok && strings.HasPrefix(l, "exten => _") && strings.Trim(pattern, "0123456789X") != "" {
			t.Errorf("the hint pattern %q takes more than digits", pattern)
		}
	}
	cfg.BridgeHints = []BridgeHint{{TrunkID: "b1", Prefix: "9,hint", Prepend: "x"}}
	if _, err := Render(cfg); err == nil {
		t.Error("a prefix and digits that are none went into the dialplan")
	}
}
