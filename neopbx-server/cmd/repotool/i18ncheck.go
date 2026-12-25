package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
)

// langDir is the folder of the console's language files, from the root.
const langDir = "neopbx-server/console/static/files/lang"

// i18nCheck is "i18n-check": it audits the language files against
// en.json. It fails when a file does not parse or holds a value that is
// neither text nor object, a file's name is no language of the console,
// a language of the console has no file, a language lacks a key of
// en.json or has one en.json lacks, a text is empty, or a plural form
// (key#few) stands next to no key, or a German text says "Sie", as the
// console says "du". A text that is still the English one is
// reported as unfinished translation work and does not fail. The command
// never writes. A folder without any file passes with a note: the
// language files come with their own change.
func i18nCheck(root string, args []string, stdout, stderr io.Writer) int {
	verbose := slices.Contains(args, "--verbose")
	for _, a := range args {
		if a != "--verbose" {
			fmt.Fprintln(stderr, "usage: repotool i18n-check [--verbose]")
			return 2
		}
	}
	report, err := auditLanguages(os.DirFS(filepath.Join(root, filepath.FromSlash(langDir))))
	if err != nil {
		fmt.Fprintf(stderr, "i18n check failed: %v\n", err)
		return 1
	}
	if report.empty {
		fmt.Fprintf(stdout, "i18n check: %s has no language files yet; nothing to check\n", langDir)
		return 0
	}
	if len(report.failures) > 0 {
		fmt.Fprintln(stderr, "i18n check failed:")
		for _, f := range report.failures {
			fmt.Fprintf(stderr, "  - %s\n", f)
		}
		return 1
	}
	fmt.Fprintf(stdout, "i18n check OK: %d languages, %d keys each\n", report.languages, report.keys)
	if len(report.english) > 0 {
		fmt.Fprintf(stdout, "%d texts are still in English (translation work, not a failure)\n", len(report.english))
		if verbose {
			for _, e := range report.english {
				fmt.Fprintf(stdout, "  %s\n", e)
			}
		}
	}
	return 0
}

type languageReport struct {
	empty     bool
	languages int
	keys      int
	failures  []string
	english   []string
}

// flatTexts reads a language file into its texts by dot path.
func flatTexts(raw []byte) (map[string]string, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var tree map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	if tree == nil {
		return nil, errors.New("not a JSON object")
	}
	out := map[string]string{}
	var walk func(prefix string, v map[string]any) error
	walk = func(prefix string, v map[string]any) error {
		for k, val := range v {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			switch x := val.(type) {
			case string:
				out[key] = x
			case map[string]any:
				if err := walk(key, x); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s is neither a text nor an object", key)
			}
		}
		return nil
	}
	return out, walk("", tree)
}

// formalGerman are the words of the formal address. "Sie" at the start of a
// sentence can also mean "they": such a text names its subject instead.
var formalGerman = regexp.MustCompile(`\b(Sie|Ihnen|Ihr|Ihre[mnrs]?)\b`)

func auditLanguages(dir fs.FS) (languageReport, error) {
	var r languageReport
	entries, err := fs.ReadDir(dir, ".")
	if errors.Is(err, fs.ErrNotExist) {
		r.empty = true
		return r, nil
	}
	if err != nil {
		return r, err
	}
	files := map[string]map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == ".gitkeep" {
			continue
		}
		code, ok := strings.CutSuffix(name, ".json")
		if !ok || !i18n.Known(code) {
			r.failures = append(r.failures, fmt.Sprintf("%s is no language file of the console (<code>.json with one of the 26 codes)", name))
			continue
		}
		raw, err := fs.ReadFile(dir, name)
		if err != nil {
			return r, err
		}
		texts, err := flatTexts(raw)
		if err != nil {
			r.failures = append(r.failures, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		files[code] = texts
	}
	if len(files) == 0 && len(r.failures) == 0 {
		r.empty = true
		return r, nil
	}
	en, ok := files[i18n.Fallback]
	if !ok {
		r.failures = append(r.failures, "en.json is missing: it is the key list every language follows")
		return r, nil
	}
	base := keysOf(en)
	r.keys = len(base)
	for _, l := range i18n.Languages {
		texts, ok := files[l.Code]
		if !ok {
			r.failures = append(r.failures, fmt.Sprintf("%s.json is missing (%s)", l.Code, l.Name))
			continue
		}
		r.languages++
		have := keysOf(texts)
		for _, k := range base {
			if _, ok := texts[k]; !ok {
				r.failures = append(r.failures, fmt.Sprintf("%s.json lacks %s", l.Code, k))
			}
		}
		for _, k := range have {
			if _, ok := en[k]; !ok {
				r.failures = append(r.failures, fmt.Sprintf("%s.json has %s, which en.json lacks", l.Code, k))
			}
		}
		for k, v := range texts {
			if strings.TrimSpace(v) == "" {
				r.failures = append(r.failures, fmt.Sprintf("%s.json: %s is empty", l.Code, k))
			}
			if word := formalGerman.FindString(v); l.Code == "de" && word != "" {
				r.failures = append(r.failures, fmt.Sprintf("de.json: %s says %q, the console says du", k, word))
			}
			if i18n.PluralForm(k) {
				if stem, _, _ := strings.Cut(k, "#"); texts[stem] == "" && en[stem] == "" {
					r.failures = append(r.failures, fmt.Sprintf("%s.json: the plural form %s stands next to no key", l.Code, k))
				}
				continue
			}
			if l.Code != i18n.Fallback && !strings.HasPrefix(k, "meta.") && v == en[k] && hasLetters(v) {
				r.english = append(r.english, l.Code+": "+k)
			}
		}
	}
	sort.Strings(r.failures)
	sort.Strings(r.english)
	return r, nil
}

// keysOf lists the keys of a file without plural forms, sorted.
func keysOf(texts map[string]string) []string {
	var out []string
	for k := range texts {
		if !i18n.PluralForm(k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// hasLetters reports a text with at least two letters in a row, so "OK",
// "SIP" and placeholders alone count, "{count}" and "—" do not.
func hasLetters(s string) bool {
	run := 0
	inPlaceholder := false
	for _, c := range s {
		switch {
		case c == '{':
			inPlaceholder = true
		case c == '}':
			inPlaceholder = false
		case !inPlaceholder && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'):
			run++
			if run >= 2 {
				return true
			}
			continue
		}
		run = 0
	}
	return false
}
