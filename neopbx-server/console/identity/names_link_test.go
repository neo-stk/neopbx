package identity

import "testing"

// A name a directory or a sign-in provider sends with a link is not
// stored: the account keeps the name it has (P151).
func TestNamesWithALinkAreNotTaken(t *testing.T) {
	for display, want := range map[string][2]string{
		"Mia Weber":                      {"Mia", "Weber"},
		"Mia https://elsewhere.example":  {"", ""},
		"Reset at elsewhere.example/now": {"", ""},
		"Mia www.elsewhere.example":      {"", ""},
		"J.Robert Weber":                 {"J.Robert", "Weber"},
		"Dr. Jörg Müller":                {"Dr. Jörg", "Müller"},
	} {
		if first, last := names(display); first != want[0] || last != want[1] {
			t.Errorf("names(%q) = %q, %q, want %q, %q", display, first, last, want[0], want[1])
		}
	}
}
