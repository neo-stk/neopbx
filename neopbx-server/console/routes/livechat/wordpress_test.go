package livechat

import (
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

func findPHP(t *testing.T) string {
	t.Helper()
	php, err := exec.LookPath("php")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("no php here")
	}
	return php
}

// Deleting the plugin leaves nothing behind, in a network on no site of it.
func TestDeletingTheWordPressPluginTakesTheSettingsOfEverySite(t *testing.T) {
	php := findPHP(t)
	for sites, want := range map[int]int{0: 1, 3: 3, 150: 150} {
		out, err := exec.Command(php, "../../../../apps/wordpress/check.php", "uninstall", strconv.Itoa(sites)).CombinedOutput()
		var gone []string
		if err != nil || json.Unmarshal(out, &gone) != nil {
			t.Fatalf("%v: %s", err, out)
		}
		slices.Sort(gone)
		if gone = slices.Compact(gone); len(gone) != want || !slices.Contains(gone, "1 neopbx_live_chat") {
			t.Errorf("a network of %d sites: gone are %v", sites, gone)
		}
	}
}

// The WordPress plugin (apps/wordpress) takes the embed code as the console
// shows it, puts the same tag on the site except where the chat is hidden, and
// takes nothing else.
func TestTheWordPressPluginTakesTheEmbedCodeAndNothingElse(t *testing.T) {
	php := findPHP(t)
	type result struct {
		Kept struct {
			Src string `json:"src"`
			Key string `json:"key"`
		} `json:"kept"`
		Tag    string `json:"tag"`
		Code   string `json:"code"`
		Hidden string `json:"hidden"`
	}
	run := func(code string) result {
		t.Helper()
		out, err := exec.Command(php, "../../../../apps/wordpress/check.php", code).CombinedOutput()
		var r result
		if err != nil || json.Unmarshal(out, &r) != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return r
	}
	for _, base := range []string{"https://pbx.fernhill.example", "https://pbx.fernhill.example:8443", "http://localhost:3378"} {
		e := EmbedOf(base, widget.Widget{PublicKey: widget.NewPublicKey()})
		r := run(e.Snippet)
		if r.Kept.Src != e.ScriptURL || r.Kept.Key != e.PublicKey || r.Code != e.Snippet {
			t.Errorf("%s: the plugin keeps %+v", e.Snippet, r)
		}
		if want := `<script async data-neopbx-widget="` + e.PublicKey + `" src="` + e.ScriptURL + `"></script>`; r.Tag != want {
			t.Errorf("the site gets %s, want %s", r.Tag, want)
		}
		if r.Hidden != "" {
			t.Errorf("a page without the chat gets %s", r.Hidden)
		}
	}
	for _, code := range []string{
		"",
		"hello",
		`<script src="https://elsewhere.example/x.js" data-neopbx-widget="abc"></script>`,
		`<script src="http://pbx.fernhill.example/widget/v1/widget.js" data-neopbx-widget="abc"></script>`,
		`<script src="https://user@elsewhere.example/widget/v1/widget.js" data-neopbx-widget="abc"></script>`,
		`<script src="javascript:alert(1)//https://a.example/widget/v1/widget.js" data-neopbx-widget="abc"></script>`,
		`<script src="https://pbx.fernhill.example/widget/v1/widget.js" data-neopbx-widget="a&quot; onload=&quot;x"></script>`,
	} {
		if r := run(code); r.Kept.Src != "" || r.Kept.Key != "" || r.Tag != "" {
			t.Errorf("%s: %+v", code, r)
		}
	}
}
