package astconf

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// utf8Letters does what the entry's REPLACE steps do, one class after the
// other: the bytes of a class become its letter. The letters are ASCII,
// which the first step has already replaced, so no later step changes them.
func utf8Letters(s string) string {
	b := []byte(s)
	for _, c := range utf8Classes {
		for i, x := range []byte(s) {
			if x >= c.lo && x <= c.hi {
				b[i] = c.letter
			}
		}
	}
	return string(b)
}

// The entry's check of a dialled string holds exactly for valid UTF-8
// (#1933): valid UTF-8 goes to the engine, everything else to the
// failsafe.
func TestTheEntryTellsValidUTF8(t *testing.T) {
	re := regexp.MustCompile(utf8Sequence)
	// Every byte but NUL has a class, and only one
	var seen [256]int
	for _, c := range utf8Classes {
		for b := int(c.lo); b <= int(c.hi); b++ {
			seen[b]++
		}
	}
	for b := 1; b < 256; b++ {
		if seen[b] != 1 {
			t.Fatalf("byte %#x is in %d classes", b, seen[b])
		}
	}
	check := func(s string) {
		t.Helper()
		if got, want := re.MatchString(utf8Letters(s)), utf8.ValidString(s); got != want {
			t.Fatalf("% x: the entry says %v, UTF-8 says %v", s, got, want)
		}
	}
	for _, s := range []string{"", "112", "1\u20131\u20132", "112\u2009", "1\u00ad10", "\U0001F4DE", "\uffff", "\U0010ffff", "abcdefghijxz",
		"1\xe2\x8012", "1\xff12", "\xc2", "1\xc212", "\xa0112", "\xe0\x80\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xc0\xaf",
		"\xf8\x88\x80\x80\x80", "112\xe2\x80"} {
		check(s)
	}
	// Every string of up to four bytes from the ones that matter, and random longer ones
	alphabet := []byte{'1', 'a', 'z', '%', 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc1, 0xc2, 0xdf, 0xe0, 0xe1, 0xec, 0xed,
		0xee, 0xef, 0xf0, 0xf1, 0xf3, 0xf4, 0xf5, 0xff}
	var walk func(prefix []byte, n int)
	walk = func(prefix []byte, n int) {
		check(string(prefix))
		if n == 0 {
			return
		}
		for _, c := range alphabet {
			walk(append(prefix, c), n-1)
		}
	}
	walk(nil, 4)
	rng := rand.New(rand.NewSource(1933))
	for range 200000 {
		b := make([]byte, rng.Intn(12))
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}
		check(string(b))
	}
	// The steps write each class's bytes as \xNN escapes, with the
	// backslash doubled for the argument parser
	steps := strings.Join(utf8CheckSteps("${EXTEN}"), "\n")
	for _, want := range []string{`Set(NPBX_UTF8=${EXTEN})`, `\\x80\\x81`, `\\xc2\\xc3`, `\\xed,g)`, `\\xf5\\xf6`, `\\x7f,z)`} {
		if !strings.Contains(steps, want) {
			t.Errorf("the steps lack %s:\n%s", want, steps)
		}
	}
	// The separator breaks a multibyte sequence across a join: two strings
	// whose end and start would form a valid character must read as two bad
	// letters, so a bad field cannot be hidden behind the next one.
	if !utf8.ValidString("\xc3\xa9") {
		t.Fatal("test bug: C3 A9 is é")
	}
	if re.MatchString(utf8Letters("\xc3" + utf8Sep + "\xa9")) {
		t.Error("the separator let a lead byte and a continuation byte read as one character")
	}
	if !re.MatchString(utf8Letters("abc" + utf8Sep + "112")) {
		t.Error("two valid strings joined by the separator should stay valid")
	}
}
