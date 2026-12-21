package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func intp(n int) *int { return &n }

// parityFixture is a small ledger that passes the check: two sections, two
// phases, a done row for each kind of test and a not applicable row.
func parityFixture() parityData {
	return parityData{
		Sections: []paritySection{{Code: "AB", Name: "Alpha", Rows: 4}, {Code: "NA", Name: "Not applicable", Rows: 1}},
		Phases:   []parityPhase{{Phase: 0, Name: "Foundation"}, {Phase: 1, Name: "Core calling"}},
		Features: []parityFeature{
			{ID: "AB-01", Section: "AB", Feature: "Make a call", Status: statusPlanned, Phase: intp(0), Tests: []string{}},
			{ID: "AB-02", Section: "AB", Feature: "Hold a call", Status: statusDone, Phase: intp(1), Tests: []string{"go:TestHold"}},
			{ID: "AB-03", Section: "AB", Feature: "List calls", Status: statusDone, Phase: intp(1), Tests: []string{"web:lists the calls", "e2e:shows the live calls", "flutter:reads the policy file"}},
			{ID: "AB-04", Section: "AB", Feature: "Fax to a vendor service", Status: statusDeferred, Tests: []string{}, Note: "A generic part is built instead."},
			{ID: "NA-01", Section: "NA", Feature: "Licence keys", Status: statusNotApplicable, Tests: []string{}, Note: "No licence."},
		},
	}
}

// parityTestFiles are the tests the fixture's rows name, plus decoys that
// must not count.
var parityTestFiles = map[string]string{
	"neopbx-server/engine/hold_test.go":       "package engine\n\nimport \"testing\"\n\nfunc TestHold(t *testing.T) {}\n\nfunc Testhelper(t *testing.T) {}\n\n/*\nfunc TestCommentedOut(t *testing.T) {}\n*/\n",
	"neopbx-server/engine/testdata/x_test.go": "package x\n\nfunc TestOnlyInTestdata(t *testing.T) {}\n",
	"web-ui/tests/unit/calls.test.ts":         "import { it } from 'vitest';\n\nit('lists the calls', () => {});\nit.skip('is skipped', () => {});\n// it('is commented out', () => {});\n",
	"web-ui/e2e/live.spec.ts":                 "import { test } from '@playwright/test';\n\ntest.describe('live', () => {\n\ttest(\"shows the live calls\", async () => {});\n});\n",
	"web-ui/node_modules/pkg/dep.test.ts":     "it('from a dependency', () => {});\n",
	"web-ui/e2e/helpers.test.ts":              "it('in the e2e folder', () => {});\n",
	"web-ui/src/lib/outside.spec.ts":          "test('outside the e2e folder', () => {});\n",

	// a Go package called build is searched; a copy of the web tests in build output is not
	"neopbx-server/internal/build/info_test.go": "package build\n\nimport \"testing\"\n\nfunc TestBuildInfo(t *testing.T) {}\n",
	"web-ui/build/calls.test.ts":                "it('lists the calls in a build folder', () => {});\n",
	"apps/mobile/build/x_test.dart":             "void main() { test('a dart test in a build folder', () {}); }\n",

	// the same name in two files
	"neopbx-server/engine/same_test.go": "package engine\n\nimport \"testing\"\n\nfunc TestSame(t *testing.T) {}\n",
	"neopbx-server/calls/same_test.go":  "package calls_test\n\nimport \"testing\"\n\nfunc TestSame(t *testing.T) {}\n",
	"web-ui/tests/unit/a.test.ts":       "it('shows the agents', () => {});\nit('twice in this file', () => {});\nit('twice in this file', () => {});\n",
	"web-ui/tests/unit/b.test.ts":       "it('shows the agents', () => {});\n",

	"apps/mobile/test/features/desktop/policy_test.dart": "import 'package:flutter_test/flutter_test.dart';\n\nvoid main() {\n  group('policy', () {\n    test('reads the policy file', () {});\n    testWidgets('sign-in shows the server', (tester) async {});\n    test('is skipped', () {}, skip: true);\n  });\n}\n",
}

// writeParityRepo writes a repository with the fixture's files, the data as
// given and the PARITY.md --write would generate for it.
func writeParityRepo(t *testing.T, data parityData) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		parityDataPath: formatParityData(data),
		parityDocPath:  renderParity(data),
	}
	for name, content := range parityTestFiles {
		files[name] = content
	}
	writeTree(t, root, files)
	return root
}

func TestParityCheckPassesOnAGoodLedger(t *testing.T) {
	root := writeParityRepo(t, parityFixture())
	runCommand(parity, root, "--check").want(t, 0, "Parity ledger is current: 5 rows, 2 done.\n", "")
}

// TestParityCheckOnRepository runs the check on this repository, as CI does.
func TestParityCheckOnRepository(t *testing.T) {
	r := runCommand(parity, repoRoot(t), "--check")
	if r.code != 0 {
		t.Fatalf("parity --check failed (exit %d):\n%s", r.code, r.stderr)
	}
}

// TestParityRepositoryLedgerCoversTheInventory pins the row counts of the
// inventory's sections, so a section cannot shrink unnoticed.
func TestParityRepositoryLedgerCoversTheInventory(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(parityDataPath)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := parseParityData(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, s := range data.Sections {
		got[s.Code] = s.Rows
	}
	want := map[string]int{"EXT": 46, "ROLE": 14, "PHN": 36, "TRK": 42, "CALL": 32, "QUE": 38, "IVR": 30, "VM": 15,
		"FAX": 6, "CLI": 38, "CHAT": 22, "MEET": 24, "INT": 24, "REP": 31, "AI": 24, "SEC": 18, "SYS": 36, "API": 16,
		"HOST": 15, "NA": 11}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("section rows %v, want %v", got, want)
	}
	if len(data.Features) != 518 {
		t.Errorf("%d rows, want 507 plus 11 not applicable", len(data.Features))
	}
	if len(data.Phases) != 16 || data.Phases[0].Phase != 0 || data.Phases[15].Phase != 15 {
		t.Errorf("phases %v, want 0 to 15", data.Phases)
	}
}

func TestParityCheckFindsBadRows(t *testing.T) {
	cases := []struct {
		name   string
		change func(d *parityData)
		want   string
	}{
		{"missing ID", func(d *parityData) { d.Features = append(d.Features[:1], d.Features[2:]...) },
			"AB-02: missing: section AB has 4 rows"},
		{"missing last ID", func(d *parityData) { d.Sections[0].Rows = 5 },
			"AB-05: missing: section AB has 5 rows"},
		{"duplicated ID", func(d *parityData) { d.Features = append(d.Features, d.Features[0]) },
			"AB-01: listed twice"},
		{"malformed ID", func(d *parityData) { d.Features[0].ID = "AB-1" },
			`"AB-1": malformed ID`},
		{"lower case ID", func(d *parityData) { d.Features[0].ID = "ab-01" },
			`"ab-01": malformed ID`},
		{"ID outside the section", func(d *parityData) { d.Features[0].ID = "AB-05" },
			"AB-05: outside section AB, which has rows AB-01 to AB-04"},
		{"ID of an unknown section", func(d *parityData) { d.Features[0].ID, d.Features[0].Section = "ZZ-01", "ZZ" },
			"ZZ-01: no section ZZ in the section list"},
		{"section does not match the ID", func(d *parityData) { d.Features[0].Section = "NA" },
			`AB-01: section is "NA", but the ID belongs to AB`},
		{"invalid status", func(d *parityData) { d.Features[0].Status = "started" },
			`AB-01: status "started" is not one of: planned, done, deferred by owner, not applicable`},
		{"planned without a phase", func(d *parityData) { d.Features[0].Phase = nil },
			"AB-01: a planned row needs a phase"},
		{"phase not in the list", func(d *parityData) { d.Features[0].Phase = intp(16) },
			"AB-01: phase 16 is not in the phase list"},
		{"deferred with a phase", func(d *parityData) { d.Features[3].Phase = intp(1) },
			"AB-04: a row that is deferred by owner has phase null"},
		{"done without a test", func(d *parityData) { d.Features[1].Tests = nil },
			"AB-02: done without a test"},
		{"Go test that does not exist", func(d *parityData) { d.Features[1].Tests = []string{"go:TestPark"} },
			`AB-02: test "go:TestPark" does not exist in the repository`},
		{"Go test only in testdata", func(d *parityData) { d.Features[1].Tests = []string{"go:TestOnlyInTestdata"} },
			`AB-02: test "go:TestOnlyInTestdata" does not exist in the repository`},
		{"web test that does not exist", func(d *parityData) { d.Features[2].Tests = []string{"web:lists the parked calls"} },
			`AB-03: test "web:lists the parked calls" does not exist in the repository`},
		{"skipped web test", func(d *parityData) { d.Features[2].Tests = []string{"web:is skipped"} },
			`AB-03: test "web:is skipped" does not exist in the repository`},
		{"commented out web test", func(d *parityData) { d.Features[2].Tests = []string{"web:is commented out"} },
			`AB-03: test "web:is commented out" does not exist in the repository`},
		{"Go test in a comment", func(d *parityData) { d.Features[1].Tests = []string{"go:TestCommentedOut"} },
			`AB-02: test "go:TestCommentedOut" does not exist in the repository`},
		{"web test of a dependency", func(d *parityData) { d.Features[2].Tests = []string{"web:from a dependency"} },
			`AB-03: test "web:from a dependency" does not exist in the repository`},
		{"Playwright title named as a web test", func(d *parityData) { d.Features[2].Tests = []string{"web:shows the live calls"} },
			`AB-03: test "web:shows the live calls" does not exist in the repository`},
		{"web test in an e2e folder", func(d *parityData) { d.Features[2].Tests = []string{"web:in the e2e folder"} },
			`AB-03: test "web:in the e2e folder" does not exist in the repository`},
		{"Playwright test outside an e2e folder", func(d *parityData) { d.Features[2].Tests = []string{"e2e:outside the e2e folder"} },
			`AB-03: test "e2e:outside the e2e folder" does not exist in the repository`},
		{"describe title named as a test", func(d *parityData) { d.Features[2].Tests = []string{"e2e:live"} },
			`AB-03: test "e2e:live" does not exist in the repository`},
		{"planned row naming a missing test", func(d *parityData) { d.Features[0].Tests = []string{"go:TestDial"} },
			`AB-01: test "go:TestDial" does not exist in the repository`},
		{"test without a kind", func(d *parityData) { d.Features[1].Tests = []string{"TestHold"} },
			`AB-02: test "TestHold": must start with "go:", "web:", "e2e:" or "flutter:"`},
		{"test of an unknown kind", func(d *parityData) { d.Features[1].Tests = []string{"swift:holds"} },
			`AB-02: test "swift:holds": must start with "go:", "web:", "e2e:" or "flutter:"`},
		{"Go name that go test does not run", func(d *parityData) { d.Features[1].Tests = []string{"go:Testhelper"} },
			`AB-02: test "go:Testhelper": go: must be followed by a Go test function name such as TestName`},
		{"empty title", func(d *parityData) { d.Features[2].Tests = []string{"web:"} },
			`AB-03: test "web:": the title must be one line without spaces at its ends`},
		{"Flutter test that does not exist", func(d *parityData) { d.Features[2].Tests = []string{"flutter:reads nothing"} },
			`AB-03: test "flutter:reads nothing" does not exist in the repository`},
		{"skipped Flutter test", func(d *parityData) { d.Features[2].Tests = []string{"flutter:is skipped"} },
			`AB-03: test "flutter:is skipped" does not exist in the repository`},
		{"group title named as a Flutter test", func(d *parityData) { d.Features[2].Tests = []string{"flutter:policy"} },
			`AB-03: test "flutter:policy" does not exist in the repository`},
		{"Go test in a build folder is found by a wrong name", func(d *parityData) { d.Features[1].Tests = []string{"go:TestBuildInfos"} },
			`AB-02: test "go:TestBuildInfos" does not exist in the repository`},
		{"web test in build output", func(d *parityData) { d.Features[2].Tests = []string{"web:lists the calls in a build folder"} },
			`AB-03: test "web:lists the calls in a build folder" does not exist in the repository`},
		{"Flutter test in build output", func(d *parityData) { d.Features[2].Tests = []string{"flutter:a dart test in a build folder"} },
			`AB-03: test "flutter:a dart test in a build folder" does not exist in the repository`},
		{"Go name in two packages", func(d *parityData) { d.Features[1].Tests = []string{"go:TestSame"} },
			`AB-02: test "go:TestSame" is in 2 files (neopbx-server/calls/same_test.go, neopbx-server/engine/same_test.go): write the file in front of the name, go:neopbx-server/calls/same_test.go > TestSame`},
		{"title in two web files", func(d *parityData) { d.Features[2].Tests = []string{"web:shows the agents"} },
			`AB-03: test "web:shows the agents" is in 2 files (web-ui/tests/unit/a.test.ts, web-ui/tests/unit/b.test.ts)`},
		{"file that has no such test", func(d *parityData) { d.Features[2].Tests = []string{"web:b.test.ts > twice in this file"} },
			`AB-03: test "web:b.test.ts > twice in this file" does not exist in the repository`},
		{"file that does not exist", func(d *parityData) { d.Features[1].Tests = []string{"go:other/same_test.go > TestSame"} },
			`AB-02: test "go:other/same_test.go > TestSame" does not exist in the repository`},
		{"file part that is no file", func(d *parityData) { d.Features[1].Tests = []string{"go:engine > TestSame"} },
			`AB-02: test "go:engine > TestSame": go: must be followed by a Go test function name such as TestName`},
		{"test listed twice", func(d *parityData) { d.Features[1].Tests = []string{"go:TestHold", "go:TestHold"} },
			`AB-02: test "go:TestHold" is listed twice`},
		{"deferred without a note", func(d *parityData) { d.Features[3].Note = "" },
			"AB-04: a row that is deferred by owner needs a note saying why"},
		{"not applicable without a note", func(d *parityData) { d.Features[4].Note = "" },
			"NA-01: a row that is not applicable needs a note saying why"},
		{"empty feature name", func(d *parityData) { d.Features[0].Feature = " " },
			"AB-01: feature name must be one line of text"},
		{"note on two lines", func(d *parityData) { d.Features[3].Note = "One.\nTwo." },
			"AB-04: note must be one line of text"},
		{"section listed twice", func(d *parityData) { d.Sections = append(d.Sections, d.Sections[0]) },
			"sections: AB is listed twice"},
		{"phase listed twice", func(d *parityData) { d.Phases = append(d.Phases, d.Phases[0]) },
			"phases: phase 0 is listed twice"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := parityFixture()
			c.change(&data)
			r := runCommand(parity, writeParityRepo(t, data), "--check")
			if r.code != 1 {
				t.Errorf("exit code %d, want 1", r.code)
			}
			if want := "\n" + parityDataPath + ": " + c.want; !strings.Contains("\n"+r.stderr, want) {
				t.Errorf("stderr:\n%s\nwant a line:\n%s", r.stderr, want)
			}
		})
	}
}

// TestParityNameWithItsFile checks that a name with the file in front of it
// is found in that file only, and that a title repeated inside one file
// still counts as one test of that file.
func TestParityNameWithItsFile(t *testing.T) {
	data := parityFixture()
	data.Features[1].Tests = []string{"go:TestHold", "go:engine/same_test.go > TestSame", "go:neopbx-server/calls/same_test.go > TestSame", "go:neopbx-server/internal/build/info_test.go > TestBuildInfo"}
	data.Features[2].Tests = []string{"web:a.test.ts > shows the agents", "web:unit/b.test.ts > shows the agents", "web:a.test.ts > twice in this file",
		"flutter:features/desktop/policy_test.dart > reads the policy file", "flutter:sign-in shows the server"}
	runCommand(parity, writeParityRepo(t, data), "--check").want(t, 0, "Parity ledger is current: 5 rows, 2 done.\n", "")
}

func TestParityCheckFindsStaleFiles(t *testing.T) {
	t.Run("PARITY.md edited by hand", func(t *testing.T) {
		root := writeParityRepo(t, parityFixture())
		writeTree(t, root, map[string]string{parityDocPath: renderParity(parityFixture()) + "| AB-05 | Extra | done | 1 | | |\n"})
		r := runCommand(parity, root, "--check")
		if r.code != 1 || !strings.Contains(r.stderr, "docs/PARITY.md: not what docs/parity/features.json generates\n") {
			t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
		}
	})
	t.Run("PARITY.md missing", func(t *testing.T) {
		root := writeParityRepo(t, parityFixture())
		if err := os.Remove(filepath.Join(root, parityDocPath)); err != nil {
			t.Fatal(err)
		}
		r := runCommand(parity, root, "--check")
		if r.code != 1 || !strings.Contains(r.stderr, "docs/PARITY.md: not what docs/parity/features.json generates\n") {
			t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
		}
	})
	t.Run("data out of order", func(t *testing.T) {
		data := parityFixture()
		data.Features[0], data.Features[1] = data.Features[1], data.Features[0]
		root := writeParityRepo(t, data)
		writeTree(t, root, map[string]string{parityDocPath: renderParity(parityFixture())})
		r := runCommand(parity, root, "--check")
		want := "docs/parity/features.json: not in the form --write gives it (order or layout)\n"
		if r.code != 1 || !strings.Contains(r.stderr, want) || strings.Contains(r.stderr, "PARITY.md") {
			t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
		}
	})
	t.Run("data in another layout", func(t *testing.T) {
		root := writeParityRepo(t, parityFixture())
		raw := strings.ReplaceAll(formatParityData(parityFixture()), `"rows": 4}`, `"rows":4}`)
		writeTree(t, root, map[string]string{parityDataPath: raw})
		r := runCommand(parity, root, "--check")
		if r.code != 1 || !strings.Contains(r.stderr, "not in the form --write gives it") {
			t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
		}
	})
}

func TestParityRejectsUnreadableData(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown field":  `{"sections": [], "phases": [], "features": [{"id": "AB-01", "description": "x"}]}`,
		"two values":     `{"sections": []} {}`,
		"not JSON":       `sections: []`,
		"phase as words": `{"features": [{"id": "AB-01", "phase": "none"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeTree(t, root, map[string]string{parityDataPath: raw})
			r := runCommand(parity, root, "--check")
			if r.code != 1 || !strings.HasPrefix(r.stderr, "Error: docs/parity/features.json: ") {
				t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
			}
		})
	}
}

func TestParityWriteSortsAndGenerates(t *testing.T) {
	data := parityFixture()
	data.Features[0], data.Features[4] = data.Features[4], data.Features[0]
	root := t.TempDir()
	writeTree(t, root, parityTestFiles)
	writeTree(t, root, map[string]string{parityDataPath: formatParityData(data)})

	runCommand(parity, root, "--write").want(t, 0, "Parity ledger written: 5 rows, 2 done.\n", "")
	gotData, _ := os.ReadFile(filepath.Join(root, parityDataPath))
	if string(gotData) != formatParityData(parityFixture()) {
		t.Errorf("features.json after --write:\n%s", gotData)
	}
	gotDoc, _ := os.ReadFile(filepath.Join(root, parityDocPath))
	for _, line := range []string{
		"| planned | 1 |\n| done | 2 |\n| deferred by owner | 1 |\n| not applicable | 1 |\n| total | 5 |\n",
		"| 0 | Foundation | 1 | 0 |\n| 1 | Core calling | 2 | 2 |\n| none | deferred or not applicable | 2 | |\n",
		"## Alpha (AB)\n",
		"| AB-03 | List calls | done | 1 | `web:lists the calls`<br>`e2e:shows the live calls`<br>`flutter:reads the policy file` |  |\n",
		"| AB-04 | Fax to a vendor service | deferred by owner | none |  | A generic part is built instead. |\n",
	} {
		if !strings.Contains(string(gotDoc), line) {
			t.Errorf("PARITY.md lacks:\n%s\nin:\n%s", line, gotDoc)
		}
	}
	runCommand(parity, root, "--check").want(t, 0, "Parity ledger is current: 5 rows, 2 done.\n", "")
}

func TestParityWriteReportsBadRows(t *testing.T) {
	data := parityFixture()
	data.Features[1].Tests = nil
	root := t.TempDir()
	writeTree(t, root, map[string]string{parityDataPath: formatParityData(data)})
	r := runCommand(parity, root, "--write")
	if r.code != 1 || !strings.Contains(r.stderr, "AB-02: done without a test\n") {
		t.Errorf("exit %d, stderr:\n%s", r.code, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(root, parityDocPath)); err != nil {
		t.Errorf("--write did not write PARITY.md: %v", err)
	}
}

func TestParityUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"--both"}, {"--check", "--write"}} {
		runCommand(parity, t.TempDir(), args...).want(t, 2, "", parityUsage)
	}
}

func TestJSTestTitles(t *testing.T) {
	src := strings.Join([]string{
		`it('single quoted', () => {});`,
		`test("double quoted", async ({ page }) => {});`,
		"test(`template`, () => {});",
		"test(`with ${x} in it`, () => {});",
		`it.only('only', () => {});`,
		`test.concurrent('concurrent', () => {});`,
		`  test(`,
		`    'on the next line',`,
		`    () => {});`,
		`it('it\'s escaped', () => {});`,
		`it.skip('skipped', () => {});`,
		`it.todo('todo');`,
		`test.fixme('fixme', () => {});`,
		`test.describe('describe', () => {});`,
		`describe('describe too', () => {});`,
		`if (/x/.test('regex input')) {}`,
		`latest('a function', 1);`,
		`$test('dollar', 1);`,
		`test(name, () => {});`,
		`// it('commented out', () => {});`,
		`/* test('in a block comment', () => {});`,
		`   it('still in the block comment', () => {}); */`,
		`const s = "it('in a string')";`,
		"const t = `\ntest('in a template')\n`;",
		`it('after a string with // in it', () => {}); // it('trailing comment')`,
	}, "\n")
	want := []string{"single quoted", "double quoted", "template", "only", "concurrent", "on the next line", "it's escaped",
		"after a string with // in it"}
	if got := jsTestTitles(src); !reflect.DeepEqual(got, want) {
		t.Errorf("titles %q, want %q", got, want)
	}
}

func TestDartTestTitles(t *testing.T) {
	src := strings.Join([]string{
		`test('single quoted', () {});`,
		`testWidgets("double quoted", (tester) async {});`,
		`  test(`,
		`    'on the next line',`,
		`    () {});`,
		`test('it\'s escaped', () {});`,
		`test("two " 'literals', () {});`,
		`test(r'raw \n $x', () {});`,
		`test('triple', () {});`,
		`test("""triple quoted""", () {});`,
		`test('with $name in it', () {});`,
		`test('with ${name} in it', () {});`,
		`test('dollar \$ escaped', () {});`,
		`test('skipped', () {}, skip: true);`,
		`test('skipped with a reason', () {}, skip: 'later');`,
		`test('not skipped', () {}, skip: false);`,
		`testWidgets('timeout and tags', (tester) async {}, tags: ['golden'], timeout: Timeout.none);`,
		`group('a group', () {});`,
		`testGolden('a helper', () {});`,
		`test(name, () {});`,
		`expect(x.test('regex input'), true);`,
		`// test('commented out', () {});`,
		`/* test('in a block comment', () {}); */`,
		`const s = "test('in a string')";`,
	}, "\n")
	want := []string{"single quoted", "double quoted", "on the next line", "it's escaped", "two literals", `raw \n $x`, "triple",
		"triple quoted", "dollar $ escaped", "not skipped", "timeout and tags"}
	if got := dartTestTitles(src); !reflect.DeepEqual(got, want) {
		t.Errorf("titles %q, want %q", got, want)
	}
}

func TestGoTestFuncs(t *testing.T) {
	src := "package x\n\nfunc TestA(t *testing.T) {}\nfunc Test(t *testing.T) {}\nfunc Test_b(t *testing.T) {}\n" +
		"func Testlower(t *testing.T) {}\nfunc helper() {}\nfunc (s *suite) TestMethod(t *testing.T) {}\n  func TestIndented() {}\n" +
		"func BenchmarkA(b *testing.B) {}\n" +
		"/*\nfunc TestInBlockComment(t *testing.T) {}\n*/\n" +
		"var s = `\nfunc TestInRawString(t *testing.T) {}\n`\n" +
		"func TestMain(m *testing.M) {}\nfunc TestNoParam() {}\nfunc TestTwo(t *testing.T, n int) {}\n"
	want := []string{"TestA", "Test", "Test_b"}
	if got := goTestFuncs(src); !reflect.DeepEqual(got, want) {
		t.Errorf("functions %q, want %q", got, want)
	}
}
