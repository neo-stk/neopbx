package providers

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every hint has its text with the placeholders its values fill, the
// language files hold none without a hint, and some template uses each.
func TestEveryHintHasItsText(t *testing.T) {
	raw, err := os.ReadFile("../console/static/files/lang/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var en struct {
		Server struct {
			Hints map[string]string `json:"provider_hints"`
		} `json:"server"`
	}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	templates, err := List("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range templates {
		for _, v := range tpl.Variants {
			for _, h := range v.Hints {
				used[h.Text] = true
			}
		}
	}
	placeholder := regexp.MustCompile(`\{\w+\}`)
	for name, values := range hintValues {
		var got []string
		for _, p := range placeholder.FindAllString(en.Server.Hints[name], -1) {
			got = append(got, strings.Trim(p, "{}"))
		}
		slices.Sort(got)
		if en.Server.Hints[name] == "" || !slices.Equal(got, values) {
			t.Errorf("%s: the text %q does not take the values %v", name, en.Server.Hints[name], values)
		}
		if !used[name] {
			t.Errorf("no template uses the hint %s", name)
		}
	}
	for name := range en.Server.Hints {
		if _, ok := hintValues[name]; !ok {
			t.Errorf("server.provider_hints.%s is no hint", name)
		}
	}
}

func TestBrokenHintsAreRefused(t *testing.T) {
	for want, hints := range map[string][]Hint{
		"unknown hint":     {{Text: "call_us"}},
		"twice":            {{Text: "alg_off"}, {Text: "alg_off"}},
		"takes the values": {{Text: "firewall", Values: map[string]string{"addresses": "192.0.2.0/24"}}},
	} {
		if err := checkHints(hints); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", hints, err)
		}
	}
}
