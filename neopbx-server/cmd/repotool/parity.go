package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// parity is "parity": the parity ledger. docs/parity/features.json holds
// one row per feature of the 3CX inventory with its status, build phase
// and the tests that prove it. --write puts the data file into its
// canonical form (order and layout) and generates docs/PARITY.md from it.
// --check fails when either file is not what --write would write, or when
// a row is wrong: see checkParity for the rules.
func parity(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "--write" && args[0] != "--check") {
		fmt.Fprint(stderr, parityUsage)
		return 2
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(parityDataPath)))
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	data, err := parseParityData(raw)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s: %v\n", parityDataPath, err)
		return 1
	}
	sortParityFeatures(&data)
	canonical := formatParityData(data)
	doc := renderParity(data)

	var problems []string
	if args[0] == "--write" {
		for path, content := range map[string]string{parityDataPath: canonical, parityDocPath: doc} {
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(content), 0o644); err != nil {
				fmt.Fprintf(stderr, "Error: %v\n", err)
				return 1
			}
		}
	} else {
		if string(raw) != canonical {
			problems = append(problems, parityDataPath+": not in the form --write gives it (order or layout)")
		}
		current, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(parityDocPath)))
		if err != nil || string(current) != doc {
			problems = append(problems, parityDocPath+": not what "+parityDataPath+" generates")
		}
	}

	tests, err := scanParityTests(root, data)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	problems = append(problems, checkParity(data, tests)...)
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
		fmt.Fprintf(stderr, "\nThe parity ledger has %d problem(s). Fix the rows in %s and run: go run ./cmd/repotool parity --write\n", len(problems), parityDataPath)
		return 1
	}
	done := 0
	for _, f := range data.Features {
		if f.Status == statusDone {
			done++
		}
	}
	verb := "is current"
	if args[0] == "--write" {
		verb = "written"
	}
	fmt.Fprintf(stdout, "Parity ledger %s: %d rows, %d done.\n", verb, len(data.Features), done)
	return 0
}

const parityUsage = `Usage: go run ./cmd/repotool parity --write | --check

  --write  Put docs/parity/features.json into its canonical form and generate docs/PARITY.md from it
  --check  Exit 1 if either file differs from what --write writes, or if a row is wrong
`

const (
	parityDataPath = "docs/parity/features.json"
	parityDocPath  = "docs/PARITY.md"
)

// The statuses a row can have, in the order the summary lists them.
const (
	statusPlanned       = "planned"
	statusDone          = "done"
	statusDeferred      = "deferred by owner"
	statusNotApplicable = "not applicable"
)

var parityStatuses = []string{statusPlanned, statusDone, statusDeferred, statusNotApplicable}

// parityData is docs/parity/features.json.
type parityData struct {
	Sections []paritySection `json:"sections"`
	Phases   []parityPhase   `json:"phases"`
	Features []parityFeature `json:"features"`
}

// paritySection is one section of the inventory. Its rows are numbered
// CODE-01 to CODE-<rows>, so rows is what makes a missing row visible.
type paritySection struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Rows int    `json:"rows"`
}

// parityPhase is one build phase of the plan.
type parityPhase struct {
	Phase int    `json:"phase"`
	Name  string `json:"name"`
}

// parityFeature is one row. Phase is nil ("phase": null) for rows that are
// deferred or not applicable.
type parityFeature struct {
	ID      string   `json:"id"`
	Section string   `json:"section"`
	Feature string   `json:"feature"`
	Status  string   `json:"status"`
	Phase   *int     `json:"phase"`
	Tests   []string `json:"tests"`
	Note    string   `json:"note,omitempty"`
}

func parseParityData(raw []byte) (parityData, error) {
	var data parityData
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&data); err != nil {
		return data, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return data, errors.New("more than one JSON value")
	}
	return data, nil
}

// reParityID is a row's ID: the section's code, a hyphen and two digits.
var (
	reParityID    = regexp.MustCompile(`^([A-Z]+)-([0-9]{2})$`)
	reSectionCode = regexp.MustCompile(`^[A-Z]+$`)
)

// sortParityFeatures puts the rows in the order of their sections, then by
// number. Rows with an ID that does not parse go last, in the order given.
func sortParityFeatures(data *parityData) {
	rank := map[string]int{}
	for i, s := range data.Sections {
		if _, ok := rank[s.Code]; !ok {
			rank[s.Code] = i
		}
	}
	key := func(f parityFeature) (int, int) {
		m := reParityID.FindStringSubmatch(f.ID)
		if m == nil {
			return len(data.Sections) + 1, 0
		}
		r, ok := rank[m[1]]
		if !ok {
			r = len(data.Sections)
		}
		n, _ := strconv.Atoi(m[2])
		return r, n
	}
	sort.SliceStable(data.Features, func(i, j int) bool {
		ri, ni := key(data.Features[i])
		rj, nj := key(data.Features[j])
		if ri != rj {
			return ri < rj
		}
		if ri == len(data.Sections) && data.Features[i].ID != data.Features[j].ID {
			return data.Features[i].ID < data.Features[j].ID // sections not in the list, by code
		}
		return ni < nj
	})
}

// formatParityData writes the data in its canonical layout: one section,
// phase or feature per line, keys in a fixed order.
func formatParityData(data parityData) string {
	var b strings.Builder
	b.WriteString("{\n  \"sections\": [\n")
	for i, s := range data.Sections {
		fmt.Fprintf(&b, "    {\"code\": %s, \"name\": %s, \"rows\": %d}%s\n", jsonString(s.Code), jsonString(s.Name), s.Rows, comma(i, len(data.Sections)))
	}
	b.WriteString("  ],\n  \"phases\": [\n")
	for i, p := range data.Phases {
		fmt.Fprintf(&b, "    {\"phase\": %d, \"name\": %s}%s\n", p.Phase, jsonString(p.Name), comma(i, len(data.Phases)))
	}
	b.WriteString("  ],\n  \"features\": [\n")
	for i, f := range data.Features {
		phase := "null"
		if f.Phase != nil {
			phase = strconv.Itoa(*f.Phase)
		}
		tests := make([]string, len(f.Tests))
		for j, t := range f.Tests {
			tests[j] = jsonString(t)
		}
		fmt.Fprintf(&b, "    {\"id\": %s, \"section\": %s, \"feature\": %s, \"status\": %s, \"phase\": %s, \"tests\": [%s]",
			jsonString(f.ID), jsonString(f.Section), jsonString(f.Feature), jsonString(f.Status), phase, strings.Join(tests, ", "))
		if f.Note != "" {
			fmt.Fprintf(&b, ", \"note\": %s", jsonString(f.Note))
		}
		fmt.Fprintf(&b, "}%s\n", comma(i, len(data.Features)))
	}
	b.WriteString("  ]\n}\n")
	return b.String()
}

func comma(i, n int) string {
	if i < n-1 {
		return ","
	}
	return ""
}

func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// renderParity is docs/PARITY.md: a summary, then one table per section.
func renderParity(data parityData) string {
	var b strings.Builder
	b.WriteString("# Parity with 3CX\n\n")
	b.WriteString("This file is generated from [parity/features.json](parity/features.json) by\n")
	b.WriteString("`go run ./cmd/repotool parity --write` in `neopbx-server/`. Change the data file, not this one:\n")
	b.WriteString("[parity/README.md](parity/README.md) says how.\n\n")
	b.WriteString("Each row is one feature of 3CX V20 Update 10. Its status is planned, done, deferred by owner or\n")
	b.WriteString("not applicable, and its phase is the build phase that delivers it. A row is done when the tests\n")
	b.WriteString("it names exist and pass.\n\n")

	statusRows := map[string]int{}
	phaseRows, phaseDone := map[int]int{}, map[int]int{}
	noPhase := 0
	for _, f := range data.Features {
		statusRows[f.Status]++
		if f.Phase == nil {
			noPhase++
			continue
		}
		phaseRows[*f.Phase]++
		if f.Status == statusDone {
			phaseDone[*f.Phase]++
		}
	}
	b.WriteString("## Summary\n\n| Status | Rows |\n|---|---:|\n")
	for _, s := range parityStatuses {
		fmt.Fprintf(&b, "| %s | %d |\n", s, statusRows[s])
	}
	fmt.Fprintf(&b, "| total | %d |\n\n", len(data.Features))
	b.WriteString("| Phase | Name | Rows | Done |\n|---:|---|---:|---:|\n")
	for _, p := range data.Phases {
		fmt.Fprintf(&b, "| %d | %s | %d | %d |\n", p.Phase, mdCell(p.Name), phaseRows[p.Phase], phaseDone[p.Phase])
	}
	fmt.Fprintf(&b, "| none | deferred or not applicable | %d | |\n", noPhase)

	for _, s := range data.Sections {
		fmt.Fprintf(&b, "\n## %s (%s)\n\n", s.Name, s.Code)
		b.WriteString("| ID | Feature | Status | Phase | Tests | Note |\n|---|---|---|---|---|---|\n")
		for _, f := range data.Features {
			if f.Section != s.Code {
				continue
			}
			phase := "none"
			if f.Phase != nil {
				phase = strconv.Itoa(*f.Phase)
			}
			tests := make([]string, len(f.Tests))
			for i, t := range f.Tests {
				tests[i] = mdCode(t)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n",
				mdCell(f.ID), mdCell(f.Feature), mdCell(f.Status), phase, strings.Join(tests, "<br>"), mdCell(f.Note))
		}
	}
	return b.String()
}

// mdCell makes text safe in a table cell: no pipes, no HTML, one line.
func mdCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.Join(strings.Fields(s), " ")
}

// mdCode is a code span in a table cell.
func mdCode(s string) string {
	s = strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", `\|`)
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}
	return "`" + s + "`"
}

// The kinds of test a row can name, written "<kind>:<name>":
//
//	go:<TestName>  a Go test function, func TestName(t *testing.T), in a
//	               _test.go file outside testdata folders
//	web:<title>    a vitest test: the title of it(...) or test(...) in a
//	               *.test.ts or *.test.js file outside any e2e folder
//	e2e:<title>    a Playwright test: the title of test(...) in a *.spec.ts
//	               or *.spec.js file inside a folder named e2e
//	flutter:<title>  a Flutter test of the phone and desktop apps: the title
//	               of test(...) or testWidgets(...) in a *_test.dart file
//
// A title is the test's own title, without the titles of the describe or
// group blocks around it, and must be written as one string literal
// ('...', "..." or `...` without ${}; in Dart without $ interpolation).
// Skipped tests (.skip, .todo, .fixme, skip: in Dart) do not count.
//
// A name that two files share is refused. Such a row writes the file in
// front of the name, "<kind>:<path of the file> > <name>", where the path
// is the file's path in the repository or its end from a folder on
// (queues.test.ts > shows the agents).
const (
	testKindGo      = "go"
	testKindWeb     = "web"
	testKindE2E     = "e2e"
	testKindFlutter = "flutter"
)

const parityKindsHint = `must start with "go:", "web:", "e2e:" or "flutter:"`

// parityTests are the tests found in the repository: by kind, then by
// title, the files (paths from the root, in order) that declare a test of
// that title.
type parityTests map[string]map[string][]string

// reParityFile is the path in front of " > " in a test name: no spaces and
// the end of a test file's name.
var reParityFile = regexp.MustCompile(`^[^\s>]+(?:_test\.go|_test\.dart|\.(?:test|spec)\.(?:ts|js))$`)

// parseParityTestName splits a test name into its kind, the file it is
// limited to (empty when it names none) and the test's title.
func parseParityTestName(name string) (kind, file, title string, err error) {
	kind, title, ok := strings.Cut(name, ":")
	if !ok {
		return "", "", "", errors.New(parityKindsHint)
	}
	if f, t, found := strings.Cut(title, " > "); found && reParityFile.MatchString(f) {
		file, title = f, t
	}
	switch kind {
	case testKindGo:
		if !isGoTestName(title) {
			return "", "", "", errors.New("go: must be followed by a Go test function name such as TestName")
		}
	case testKindWeb, testKindE2E, testKindFlutter:
		if title == "" || title != strings.TrimSpace(title) || strings.ContainsAny(title, "\n\r") {
			return "", "", "", errors.New("the title must be one line without spaces at its ends")
		}
	default:
		return "", "", "", errors.New(parityKindsHint)
	}
	return kind, file, title, nil
}

// testsIn are the files from files that the path file names: the file
// itself or the end of its path from a folder on.
func testsIn(files []string, file string) []string {
	var out []string
	for _, f := range files {
		if f == file || strings.HasSuffix(f, "/"+file) {
			out = append(out, f)
		}
	}
	return out
}

// isGoTestName says whether go test runs a function of this name: Test,
// then nothing or a character that is not a lower-case letter.
func isGoTestName(name string) bool {
	rest, ok := strings.CutPrefix(name, "Test")
	if !ok {
		return false
	}
	for _, r := range rest {
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(r)
}

// scanParityTests finds the tests in the repository. It reads no file
// when no row names a test.
func scanParityTests(root string, data parityData) (parityTests, error) {
	tests := parityTests{testKindGo: {}, testKindWeb: {}, testKindE2E: {}, testKindFlutter: {}}
	named := false
	for _, f := range data.Features {
		named = named || len(f.Tests) > 0
	}
	if !named {
		return tests, nil
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && skipTestScanDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		kind := ""
		switch {
		case strings.HasSuffix(name, "_test.go"):
			kind = testKindGo
		case strings.HasSuffix(name, "_test.dart"):
			kind = testKindFlutter
		case strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, ".spec.js"):
			if inE2EFolder(rel) {
				kind = testKindE2E
			}
		case strings.HasSuffix(name, ".test.ts") || strings.HasSuffix(name, ".test.js"):
			if !inE2EFolder(rel) {
				kind = testKindWeb
			}
		}
		if kind == "" || (kind != testKindGo && inBuildOutput(rel)) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var names []string
		switch kind {
		case testKindGo:
			names = goTestFuncs(string(src))
		case testKindFlutter:
			names = dartTestTitles(string(src))
		default:
			names = jsTestTitles(string(src))
		}
		for _, n := range names {
			if files := tests[kind][n]; len(files) == 0 || files[len(files)-1] != rel {
				tests[kind][n] = append(files, rel)
			}
		}
		return nil
	})
	return tests, err
}

// skipTestScanDir is a folder that holds no tests of the repository's own:
// dependencies, testdata and hidden folders. Build output is no such
// folder: a Go package may be called build.
func skipTestScanDir(name string) bool {
	switch name {
	case "node_modules", "vendor", "testdata":
		return true
	}
	return strings.HasPrefix(name, ".")
}

// inBuildOutput says whether a file is in a folder that holds the output of
// a build or a test run. The tests of the web, e2e and flutter kinds are not
// searched there (copies of the sources, reports); Go packages are, because
// a Go package may be called build or dist.
func inBuildOutput(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "build", "dist", "test-results", "playwright-report":
			return true
		}
	}
	return false
}

func inE2EFolder(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		if p == "e2e" {
			return true
		}
	}
	return false
}

// goTestFuncs are the names of the test functions declared in a Go file:
// functions without a receiver whose one parameter is *testing.T. A file
// that does not parse declares none.
func goTestFuncs(src string) []string {
	file, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	var names []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !isGoTestName(fn.Name.Name) || fn.Type.TypeParams != nil {
			continue
		}
		if params := fn.Type.Params.List; len(params) == 1 && len(params[0].Names) <= 1 && isTestingT(params[0].Type) {
			names = append(names, fn.Name.Name)
		}
	}
	return names
}

// isTestingT says whether a parameter's type is *testing.T.
func isTestingT(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "T" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing"
}

// reJSTestCall is the start of a test(...) or it(...) call, with the
// modifiers that still run the test. A dot before it (re.test(...)) or a
// longer name (latest(...)) does not count.
var reJSTestCall = regexp.MustCompile(`(?:^|[^\w$.])(?:it|test)(?:\.(?:only|concurrent|sequential))?\s*\(\s*`)

// jsTestTitles are the titles of the tests declared in a JavaScript or
// TypeScript file, where the title is a single string literal. Calls in
// comments and in strings do not count.
func jsTestTitles(src string) []string {
	var titles []string
	for _, m := range reJSTestCall.FindAllStringIndex(jsCodeOnly(src), -1) {
		if title, ok := jsStringLiteral(src[m[1]:]); ok {
			titles = append(titles, title)
		}
	}
	return titles
}

// jsCodeOnly is src with every byte of a comment, and every byte inside a
// string or template literal, replaced by a space. Quotes and line breaks
// stay, so offsets match src. It does not know regular expression
// literals: a quote or "//" in one can hide the tests after it on that
// line, so the check then fails rather than finding a test that is not
// there.
func jsCodeOnly(src string) string {
	b := []byte(src)
	blank := func(from, to int) {
		for k := from; k < to && k < len(b); k++ {
			if b[k] != '\n' {
				b[k] = ' '
			}
		}
	}
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			blank(i, i+end)
			i += end
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				end = len(src) - i - 2
			}
			blank(i, i+2+end+2)
			i += 2 + end + 1
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for ; j < len(b) && src[j] != c; j++ {
				if src[j] == '\\' {
					j++
				} else if src[j] == '\n' && c != '`' {
					break
				}
			}
			blank(i+1, j)
			i = j
		}
	}
	return string(b)
}

// jsStringLiteral reads the string literal at the start of s. A template
// literal with ${...} in it is not a fixed title and does not count.
func jsStringLiteral(s string) (string, bool) {
	if s == "" || !strings.ContainsRune("'\"`", rune(s[0])) {
		return "", false
	}
	quote := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == quote:
			return b.String(), true
		case c == '\\' && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
		case c == '\n' && quote != '`':
			return "", false
		case c == '$' && quote == '`' && i+1 < len(s) && s[i+1] == '{':
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return "", false
}

// reDartTestCall is the start of a test(...) or testWidgets(...) call. A dot
// before it (expect.test(...)) or a longer name (latestTest(...)) does not
// count.
var reDartTestCall = regexp.MustCompile(`(?:^|[^\w$.])(?:test|testWidgets)\s*\(\s*`)

// reDartSkip is a skip: argument that skips the test.
var (
	reDartSkip    = regexp.MustCompile(`\bskip\s*:`)
	reDartSkipNot = regexp.MustCompile(`\bskip\s*:\s*(?:false|null)\b`)
)

// dartTestTitles are the titles of the tests declared in a Dart file, where
// the title is one string literal (or several next to each other) without
// interpolation. Calls in comments and strings, and tests with a skip:
// argument, do not count.
func dartTestTitles(src string) []string {
	code := jsCodeOnly(src)
	var titles []string
	for _, m := range reDartTestCall.FindAllStringIndex(code, -1) {
		title, ok := dartStringLiterals(src[m[1]:])
		if !ok {
			continue
		}
		end, depth := m[1], 1
		for ; end < len(code) && depth > 0; end++ {
			switch code[end] {
			case '(':
				depth++
			case ')':
				depth--
			}
		}
		if call := code[m[1]:end]; reDartSkip.MatchString(call) && !reDartSkipNot.MatchString(call) {
			continue
		}
		titles = append(titles, title)
	}
	return titles
}

// dartStringLiterals reads the string literals at the start of s and joins
// them (Dart joins literals that stand next to each other). A literal with
// $ interpolation is not a fixed title and does not count.
func dartStringLiterals(s string) (string, bool) {
	var b strings.Builder
	for n := 0; ; n++ {
		s = strings.TrimLeft(s, " \t\r\n")
		part, rest, ok := dartStringLiteral(s)
		if !ok {
			return b.String(), n > 0
		}
		b.WriteString(part)
		s = rest
	}
}

// dartStringLiteral reads one string literal ('...', "...", r'...', and the
// triple forms) at the start of s and gives the text after it.
func dartStringLiteral(s string) (text, rest string, ok bool) {
	raw := false
	if strings.HasPrefix(s, "r'") || strings.HasPrefix(s, `r"`) {
		raw, s = true, s[1:]
	}
	if s == "" || (s[0] != '\'' && s[0] != '"') {
		return "", "", false
	}
	quote := s[0]
	delim := string(quote)
	if strings.HasPrefix(s, strings.Repeat(delim, 3)) {
		delim = strings.Repeat(delim, 3)
	}
	var b strings.Builder
	for i := len(delim); i < len(s); i++ {
		c := s[i]
		switch {
		case strings.HasPrefix(s[i:], delim):
			return b.String(), s[i+len(delim):], true
		case c == '\\' && !raw && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
		case c == '$' && !raw && i+1 < len(s) && (s[i+1] == '{' || s[i+1] == '_' || unicode.IsLetter(rune(s[i+1]))):
			return "", "", false
		case c == '\n' && len(delim) == 1:
			return "", "", false
		default:
			b.WriteByte(c)
		}
	}
	return "", "", false
}

// checkParity lists what is wrong with the rows:
//   - a section or phase that is malformed or listed twice
//   - an ID that is malformed, listed twice, outside its section's rows or
//     in a section that does not match its prefix, and every ID of a
//     section's rows that is missing
//   - an empty or multi-line feature name or note
//   - a status that is not one of parityStatuses
//   - a planned or done row without a phase of the phase list, and a
//     deferred or not applicable row with a phase
//   - a done row without a test
//   - a test name that is malformed, listed twice in a row, not found in
//     the repository or shared by tests in several files without the file
//     in front of it (for every row, not only done ones)
//   - a deferred or not applicable row without a note
func checkParity(data parityData, tests parityTests) []string {
	var problems []string
	add := func(id, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s: %s: %s", parityDataPath, id, fmt.Sprintf(format, args...)))
	}

	sections := map[string]paritySection{}
	for _, s := range data.Sections {
		switch {
		case !reSectionCode.MatchString(s.Code):
			add("sections", "code %q must be capital letters", s.Code)
		case sections[s.Code].Code != "":
			add("sections", "%s is listed twice", s.Code)
		case s.Rows < 1 || s.Rows > 99:
			add("sections", "%s must have 1 to 99 rows, not %d", s.Code, s.Rows)
		case strings.TrimSpace(s.Name) == "":
			add("sections", "%s has no name", s.Code)
		}
		if sections[s.Code].Code == "" {
			sections[s.Code] = s
		}
	}
	phases := map[int]bool{}
	for _, p := range data.Phases {
		if phases[p.Phase] {
			add("phases", "phase %d is listed twice", p.Phase)
		}
		if strings.TrimSpace(p.Name) == "" {
			add("phases", "phase %d has no name", p.Phase)
		}
		phases[p.Phase] = true
	}

	seen := map[string]bool{}
	for _, f := range data.Features {
		id := f.ID
		m := reParityID.FindStringSubmatch(id)
		switch {
		case m == nil:
			id = fmt.Sprintf("%q", f.ID)
			add(id, "malformed ID: write the section's code, a hyphen and two digits (EXT-01)")
		case seen[id]:
			add(id, "listed twice")
		default:
			if s, ok := sections[m[1]]; !ok {
				add(id, "no section %s in the section list", m[1])
			} else if n, _ := strconv.Atoi(m[2]); n < 1 || n > s.Rows {
				add(id, "outside section %s, which has rows %s-01 to %s-%02d", s.Code, s.Code, s.Code, s.Rows)
			}
			if f.Section != m[1] {
				add(id, "section is %q, but the ID belongs to %s", f.Section, m[1])
			}
		}
		seen[f.ID] = true

		if !oneLine(f.Feature) {
			add(id, "feature name must be one line of text")
		}
		if f.Note != "" && !oneLine(f.Note) {
			add(id, "note must be one line of text")
		}

		switch f.Status {
		case statusPlanned, statusDone:
			if f.Phase == nil {
				add(id, "a %s row needs a phase", f.Status)
			} else if !phases[*f.Phase] {
				add(id, "phase %d is not in the phase list", *f.Phase)
			}
		case statusDeferred, statusNotApplicable:
			if f.Phase != nil {
				add(id, "a row that is %s has phase null", f.Status)
			}
			if f.Note == "" {
				add(id, "a row that is %s needs a note saying why", f.Status)
			}
		default:
			add(id, "status %q is not one of: %s", f.Status, strings.Join(parityStatuses, ", "))
		}
		if f.Status == statusDone && len(f.Tests) == 0 {
			add(id, "done without a test")
		}

		named := map[string]bool{}
		for _, t := range f.Tests {
			kind, file, title, err := parseParityTestName(t)
			files := tests[kind][title]
			if file != "" {
				files = testsIn(files, file)
			}
			switch {
			case err != nil:
				add(id, "test %q: %v", t, err)
			case named[t]:
				add(id, "test %q is listed twice", t)
			case len(files) == 0:
				add(id, "test %q does not exist in the repository", t)
			case len(files) > 1:
				add(id, "test %q is in %d files (%s): write the file in front of the name, %s:%s > %s", t, len(files), strings.Join(files, ", "), kind, files[0], title)
			}
			named[t] = true
		}
	}

	for _, s := range data.Sections {
		if s.Rows < 1 || s.Rows > 99 {
			continue
		}
		for n := 1; n <= s.Rows; n++ {
			if id := fmt.Sprintf("%s-%02d", s.Code, n); !seen[id] {
				add(id, "missing: section %s has %d rows", s.Code, s.Rows)
			}
		}
	}
	return problems
}

func oneLine(s string) bool {
	return strings.TrimSpace(s) != "" && s == strings.TrimSpace(s) && !strings.ContainsAny(s, "\n\r")
}
