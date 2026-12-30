package widget

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The size budgets of the widget's scripts as they are sent, gzipped: what
// every page of a company's website loads (widget.js), and what a call adds
// (call.js).
const (
	widgetBudgetBytes = 11 << 10
	callBudgetBytes   = 4 << 10
)

func gzipped(t *testing.T, b []byte) int {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return buf.Len()
}

func readAsset(t *testing.T, name string) []byte {
	t.Helper()
	b, err := Asset(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheWidgetScriptsKeepTheirBudget(t *testing.T) {
	for name, budget := range map[string]int{"widget.js": widgetBudgetBytes, "call.js": callBudgetBytes} {
		b := readAsset(t, name)
		if n := gzipped(t, b); n > budget {
			t.Errorf("%s is %d bytes gzipped, the budget is %d", name, n, budget)
		}
		// No dependencies and nothing that turns text into code or markup.
		for _, bad := range []string{"import ", "require(", "eval(", "new Function", "document.write", "insertAdjacentHTML", "outerHTML", "innerHTML"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Errorf("%s uses %q", name, bad)
			}
		}
		if bytes.Contains(b, []byte("document.cookie")) || bytes.Contains(b, []byte("localStorage")) {
			t.Errorf("%s keeps something beyond the tab", name)
		}
	}
}

// Asset takes whole lines out, which is safe only while no text and no
// comment of the scripts runs over several lines.
func TestTheWidgetScriptsCanBeCompacted(t *testing.T) {
	for _, name := range []string{"widget.js", "call.js"} {
		src, err := Assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(src, []byte("`")) || regexp.MustCompile(`(?m)\\$`).Match(src) {
			t.Errorf("%s has a text over several lines", name)
		}
		for line := range bytes.Lines(src) {
			if bytes.Count(line, []byte("/*")) != bytes.Count(line, []byte("*/")) {
				t.Errorf("%s has a comment over several lines: %s", name, line)
			}
		}
		if !bytes.HasPrefix(readAsset(t, name), []byte("/*! NeoPBX")) {
			t.Errorf("%s is sent without its licence line", name)
		}
	}
}

func TestTheWidgetTextsAreInEveryLanguage(t *testing.T) {
	script := string(readAsset(t, "widget.js"))
	var en map[string]string
	if err := json.Unmarshal(readAsset(t, "lang/en.json"), &en); err != nil {
		t.Fatal(err)
	}
	// Every key the script asks for is there.
	used := map[string]bool{}
	for _, re := range []*regexp.Regexp{regexp.MustCompile(`\bt\('([a-z_]+)'\)`), regexp.MustCompile(`field\([a-z]+, '([a-z_]+)'`),
		regexp.MustCompile(`done\('([a-z_]+)'\)`), regexp.MustCompile(`'(error_[a-z]+)'`), regexp.MustCompile(`'(file_[a-z_]+)'`)} {
		for _, m := range re.FindAllStringSubmatch(script, -1) {
			used[m[1]] = true
		}
	}
	for _, r := range []string{"good", "bad"} {
		used["rate_"+r] = true
	}
	for _, code := range []string{CodeEndedByVisitor, CodeEndedByAgent, CodeCallStarted, CodeMissed} {
		used[code] = true
	}
	for k := range used {
		if en[k] == "" {
			t.Errorf("the script asks for %q, which en.json lacks", k)
		}
	}
	for k := range en {
		if !used[k] {
			t.Errorf("en.json has %q, which nothing uses", k)
		}
	}
	keys := func(m map[string]string) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	for _, lang := range Languages {
		var texts map[string]string
		if err := json.Unmarshal(readAsset(t, "lang/"+lang+".json"), &texts); err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if !slices.Equal(keys(texts), keys(en)) {
			t.Errorf("%s has other keys than en", lang)
		}
		// The script fills in {size}, {n} and {name}: every language
		// keeps the ones of English.
		holes := regexp.MustCompile(`\{\w+\}`)
		for k, v := range texts {
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s.%s is empty", lang, k)
			}
			if got, want := holes.FindAllString(v, -1), holes.FindAllString(en[k], -1); !slices.Equal(got, want) {
				t.Errorf("%s.%s fills in %v, en %v", lang, k, got, want)
			}
		}
		if lang == "de" {
			for k, v := range texts {
				if regexp.MustCompile(`\b(Sie|Ihnen|Ihr|Ihre)\b`).MatchString(v) {
					t.Errorf("de.%s says Sie: %q", k, v)
				}
			}
		}
	}
}

func TestTheWidgetKnowsEveryLanguageOfTheConsole(t *testing.T) {
	script := string(readAsset(t, "widget.js"))
	for _, lang := range Languages {
		if !strings.Contains(script, "'"+lang+"'") {
			t.Errorf("widget.js does not know %s", lang)
		}
	}
}
