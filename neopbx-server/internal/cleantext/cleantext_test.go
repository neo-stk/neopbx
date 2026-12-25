package cleantext

import "testing"

func TestCutKeepsWholeCharactersOnly(t *testing.T) {
	for _, x := range []struct {
		in   string
		max  int
		want string
	}{
		{"Yealink T54W", 20, "Yealink T54W"},
		{"Yealink T54W", 7, "Yealink"},
		{"a\xffb\x00c", 20, "abc"},
		{"a\xff\x00bcd", 3, "abc"},
		{"abü", 3, "ab"},
		{"abü", 4, "abü"},
		{"😀", 3, ""},
		{"", 0, ""},
	} {
		if got := Cut(x.in, x.max); got != x.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", x.in, x.max, got, x.want)
		}
	}
}
