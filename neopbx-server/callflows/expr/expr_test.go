package expr

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWebhookStringRoundTrip(t *testing.T) {
	const value = "line\n\v\x00\"\\"
	raw, err := json.Marshal(map[string]any{"order": Str(value)})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded["order"] != value {
		t.Fatalf("decoded %q: %v", decoded, err)
	}
}

type mapEnv struct {
	vars map[string]Value
	now  time.Time
}

func (m mapEnv) Lookup(name string) (Value, bool) { v, ok := m.vars[name]; return v, ok }
func (m mapEnv) Now() time.Time                   { return m.now }

func testEnv() mapEnv {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	return mapEnv{vars: map[string]Value{
		"caller.number": Str("+493023125017"),
		"caller.name":   Str("Ben Schulz"),
		"tries":         Num(2),
		"vip":           Boolean(true),
		"answer":        Str("42"),
		"empty":         Str(""),
	}, now: time.Date(2027, 3, 7, 18, 5, 0, 0, berlin)} // a Sunday
}

func testTypes(name string) (Type, bool) {
	switch name {
	case "caller.number", "caller.name", "empty":
		return String, true
	case "tries":
		return Number, true
	case "vip":
		return Bool, true
	case "answer":
		return Any, true
	}
	return Any, false
}

func TestEvaluation(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"1 + 2 * 3", "7"},
		{"(1 + 2) * 3", "9"},
		{"7 / 2", "3.5"},
		{"7 % 4", "3"},
		{"-tries + 5", "3"},
		{"10 - 2 - 3", "5"},
		{"'a' + 'b'", "ab"},
		{`"Hello " + caller.name`, "Hello Ben Schulz"},
		{"'tries: ' + tries", "tries: 2"},
		{"tries == 2", "true"},
		{"tries != 2", "false"},
		{"tries >= 2 && vip", "true"},
		{"tries > 2 || !vip", "false"},
		{"tries > 2 or not vip", "false"},
		{"tries < 3 and vip", "true"},
		{"'abc' < 'abd'", "true"},
		{"answer == 42", "true"},
		{"answer == '42'", "true"},
		{"len(caller.name)", "10"},
		{"upper('abc') + lower('DEF')", "ABCdef"},
		{"trim('  x ')", "x"},
		{"digits('+49 (30) 231-25')", "493023125"},
		{"contains(caller.number, '23125')", "true"},
		{"starts_with(caller.number, '+4930')", "true"},
		{"ends_with(caller.number, '18')", "false"},
		{"substr('Fernhill', 0, 4)", "Fern"},
		{"substr('Fernhill', 4, 100)", "hill"},
		{"substr('Fernhill', -3, 2)", "Fe"},
		{"substr('Fernhill', 20, 2)", ""},
		{"replace('a-b-c', '-', '+')", "a+b+c"},
		{"number('3.25') * 2", "6.5"},
		{"number(answer) + 1", "43"},
		{"is_number('12')", "true"},
		{"is_number('x12')", "false"},
		{"string(1.5) + '!'", "1.5!"},
		{"round(2.5) + floor(2.7) + ceil(2.1) + abs(-1)", "9"},
		{"min(3, tries) + max(3, tries)", "5"},
		{"if(vip, 'gold', 'blue')", "gold"},
		{"if(tries > 5, 1, 2)", "2"},
		{"hour() * 100 + minute()", "1805"},
		{"weekday()", "7"},
		{"day() + month() + year()", "2037"},
		{"today()", "2027-03-07"},
		{"time_of_day() >= '18:00'", "true"},
		{"empty == ''", "true"},
		{"1.5 + 1.5", "3"},
		{`"say \"hi\"\n"`, "say \"hi\"\n"},
	} {
		e, err := Parse(tc.src)
		if err != nil {
			t.Errorf("%s: %v", tc.src, err)
			continue
		}
		if _, err := e.Check(testTypes); err != nil {
			t.Errorf("%s: check: %v", tc.src, err)
		}
		v, err := e.Eval(testEnv())
		if err != nil {
			t.Errorf("%s: %v", tc.src, err)
			continue
		}
		if v.Text() != tc.want {
			t.Errorf("%s = %q, want %q", tc.src, v.Text(), tc.want)
		}
	}
}

func TestShortCircuitSkipsTheOtherSide(t *testing.T) {
	// The right side would fail; && and || must not evaluate it.
	for _, src := range []string{"false && 1 / 0 == 1", "true || 1 / 0 == 1", "if(true, 1, 1 / 0)"} {
		if _, err := MustParse(src).Eval(testEnv()); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
}

func TestParseErrorsNameWhatAndWhere(t *testing.T) {
	for _, tc := range []struct {
		src  string
		code string
		pos  int
	}{
		{"", CodeEmpty, -1},
		{"1 +", CodeUnexpectedEnd, 3},
		{"1 + * 2", CodeUnexpected, 4},
		{"(1 + 2", CodeUnexpectedEnd, 6},
		{"'abc", CodeUnterminated, 0},
		{`'a\qb'`, CodeBadEscape, 2},
		{"1.", CodeBadNumber, 0},
		{"12abc", CodeBadNumber, 0},
		{"a $ b", CodeUnexpected, 2},
		{"1 < 2 < 3", CodeUnexpected, 6},
		{"a == b == c", CodeUnexpected, 7},
		{"len(1, ", CodeUnexpectedEnd, 7},
		{"caller.", CodeUnexpectedEnd, 7},
		{"caller.1", CodeUnexpected, 6},
		{"and", CodeUnexpected, 0},
		{"1 2", CodeUnexpected, 2},
		{strings.Repeat("(", MaxDepth+5) + "1" + strings.Repeat(")", MaxDepth+5), CodeTooDeep, -2},
		{strings.Repeat("-", 100) + "1", CodeTooDeep, -2},
		{strings.Repeat("1+", MaxLength), CodeTooLong, -1},
	} {
		_, err := Parse(tc.src)
		e, ok := AsError(err)
		if !ok {
			t.Errorf("%q: got %v, want %s", tc.src, err, tc.code)
			continue
		}
		if e.Code != tc.code || (tc.pos != -2 && e.Pos != tc.pos) {
			t.Errorf("%q: got %s at %d, want %s at %d", tc.src, e.Code, e.Pos, tc.code, tc.pos)
		}
	}
}

func TestCheckFindsTypeAndNameErrors(t *testing.T) {
	for _, tc := range []struct {
		src  string
		code string
		arg  string
	}{
		{"nobody + 1", CodeUnknownName, "nobody"},
		{"secret.key", CodeSecret, "secret.key"},
		{"shout('x')", CodeUnknownFunction, "shout"},
		{"len()", CodeArgs, "len"},
		{"len(1)", CodeType, ""},
		{"tries == 'two'", CodeType, "=="},
		{"vip + 1", CodeType, "+"},
		{"caller.name * 2", CodeType, "*"},
		{"!tries", CodeType, "!"},
		{"-caller.name", CodeType, "-"},
		{"tries && vip", CodeType, "&&"},
		{"vip < true", CodeType, "<"},
		{"tries < 'x'", CodeType, "<"},
		{"if(vip, 1, 'x')", CodeType, ""},
		{"if(tries, 1, 2)", CodeType, ""},
	} {
		e := MustParse(tc.src)
		_, err := e.Check(testTypes)
		pe, ok := AsError(err)
		if !ok || pe.Code != tc.code || (tc.arg != "" && pe.Arg != tc.arg) {
			t.Errorf("%s: got %v, want %s %q", tc.src, err, tc.code, tc.arg)
		}
	}
}

func TestCheckGivesTheResultType(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want Type
	}{
		{"1 + 2", Number}, {"'a' + 1", String}, {"tries > 1", Bool}, {"answer", Any},
		{"answer + 1", Any}, {"if(vip, answer, 2)", Number}, {"if(vip, 'x', answer)", String}, {"today()", String},
	} {
		got, err := MustParse(tc.src).Check(testTypes)
		if err != nil || got != tc.want {
			t.Errorf("%s: %v %v, want %v", tc.src, got, err, tc.want)
		}
	}
}

func TestRuntimeErrors(t *testing.T) {
	for _, tc := range []struct{ src, code string }{
		{"1 / 0", CodeDivZero},
		{"1 % 0", CodeDivZero},
		{"number('twelve')", CodeNotANumber},
		{"answer * 'x'", CodeType},
		{"nobody", CodeUnknownName},
		{"replace('" + strings.Repeat("a", 3000) + "', 'a', '" + strings.Repeat("b", 30) + "')", CodeStringTooLong},
	} {
		_, err := MustParse(tc.src).Eval(testEnv())
		if e, ok := AsError(err); !ok || e.Code != tc.code {
			t.Errorf("%s: got %v, want %s", tc.src, err, tc.code)
		}
	}
}

func TestStringsCannotGrowWithoutBound(t *testing.T) {
	env := testEnv()
	env.vars["big"] = Str(strings.Repeat("x", MaxString-2))
	if _, err := MustParse("big + 'abc'").Eval(env); err == nil {
		t.Fatal("a string longer than MaxString was made")
	}
	if v, err := MustParse("big + 'ab'").Eval(env); err != nil || len(v.Text()) != MaxString {
		t.Fatalf("%v", err)
	}
}

func TestALongTextIsCutBetweenCharacters(t *testing.T) {
	if got, want := clip("a"+strings.Repeat("ä", 30)), "a"+strings.Repeat("ä", 19)+"…"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestCanonicalFormParsesToTheSameTree(t *testing.T) {
	for _, src := range []string{"1 + 2 * -3", "not a.b or c and d == 'x\"y'", "f(1, (2), g())", "1.25 % 2"} {
		e, err := Parse(src)
		if err != nil {
			// f and g are unknown, which only Check refuses.
			t.Fatalf("%s: %v", src, err)
		}
		again, err := Parse(e.String())
		if err != nil || again.String() != e.String() {
			t.Errorf("%s: %q then %q (%v)", src, e.String(), again.String(), err)
		}
	}
	for src, want := range map[string]string{
		"a or b and not c":    "a || b && !c",
		"(a or b) and c":      "(a || b) && c",
		"(a - b) - c":         "a - b - c",
		"a - (b - c)":         "a - (b - c)",
		"(1 < 2) == true":     "1 < 2 == true",
		"(a == b) != c":       "(a == b) != c",
		"-(a + b) * 2":        "-(a + b) * 2",
		"0%0%0%0%0%0%0%0%0%0": "0 % 0 % 0 % 0 % 0 % 0 % 0 % 0 % 0 % 0",
	} {
		if got := MustParse(src).String(); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
}

func TestNamesListsTheVariablesOnce(t *testing.T) {
	got := strings.Join(MustParse("a + b.c * a - len(d)").Names(), ",")
	if got != "a,b.c,d" {
		t.Errorf("%s", got)
	}
}

func TestTemplates(t *testing.T) {
	tpl, err := ParseTemplate("https://crm.example/lookup?n={{caller.number}}&k={{secret.api_key}}&t={{tries + 1}}", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := tpl.Check(testTypes); err != nil {
		t.Fatal(err)
	}
	secret := func(n string) (string, bool) { return map[string]string{"api_key": "s3cr&t"}[n], n == "api_key" }
	got, err := tpl.Render(testEnv(), secret, url.QueryEscape)
	if err != nil || got != "https://crm.example/lookup?n=%2B493023125017&k=s3cr%26t&t=3" {
		t.Fatalf("%q %v", got, err)
	}
	shown, _ := tpl.Render(testEnv(), nil, nil)
	if strings.Contains(shown, "s3cr") || !strings.Contains(shown, SecretMask) {
		t.Fatalf("the secret shows: %q", shown)
	}
	if got := strings.Join(tpl.Secrets(), ","); got != "api_key" {
		t.Errorf("secrets %q", got)
	}
	if _, err := ParseTemplate("Hello {{secret.api_key}}", false); err == nil {
		t.Error("a secret was taken where none may be")
	}
	if _, err := ParseTemplate("Hello {{caller.name", false); err == nil {
		t.Error("an open brace was taken")
	}
	_, err = ParseTemplate("ab {{1 +}}", false)
	if e, ok := AsError(err); !ok || e.Code != CodeUnexpectedEnd || e.Pos != 8 {
		t.Errorf("position of a mistake in a template: %v", err)
	}
	plain, _ := ParseTemplate("no braces", false)
	if s, _ := plain.Render(testEnv(), nil, nil); s != "no braces" {
		t.Error(s)
	}
}

func TestConvert(t *testing.T) {
	for _, tc := range []struct {
		in   Value
		to   Type
		want string
		fail bool
	}{
		{Str(" 12 "), Number, "12", false},
		{Str("x"), Number, "", true},
		{Num(3), String, "3", false},
		{Str("true"), Bool, "true", false},
		{Str("False"), Bool, "false", false},
		{Str("yes"), Bool, "true", false},
		{Num(0), Bool, "false", false},
		{Boolean(true), Number, "1", false},
	} {
		v, err := Convert(tc.in, tc.to)
		if (err != nil) != tc.fail || (!tc.fail && v.Text() != tc.want) {
			t.Errorf("%v to %v: %v %v", tc.in, tc.to, v.Text(), err)
		}
	}
}
