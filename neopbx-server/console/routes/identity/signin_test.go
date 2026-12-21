package identity

import (
	"strings"
	"testing"
)

// A way back after the sign-in is a path on this server. Under a base
// path it lies under the base also once its dot segments are resolved,
// encoded or not; anything else is the console's start page. Without a
// base every path passes as it did before the base existed (#2563).
func TestSafeReturnKeepsTheWayBackOnTheConsole(t *testing.T) {
	long := "/pbx/" + strings.Repeat("a", 1000)
	cases := []struct{ raw, underBase, atRoot string }{
		{"", "/pbx/", "/"},
		{"//evil.example", "/pbx/", "/"},
		{"/\\evil.example", "/pbx/", "/"},
		{"https://evil.example/pbx/", "/pbx/", "/"},
		{"javascript:alert(1)", "/pbx/", "/"},
		{"/pbx\\evil", "/pbx/", "/"},
		{"/pbx/a\tb", "/pbx/", "/"},
		{"/pbx/a\nb", "/pbx/", "/"},
		{"/pbx/a\x0bb", "/pbx/", "/"},
		{long, "/pbx/", "/"},
		{"/pbx//evil.example", "/pbx//evil.example", "/pbx//evil.example"},
		{"/pbx/..//evil.example", "/pbx/", "/pbx/..//evil.example"},
		{"/pbx/%2e%2e/users", "/pbx/", "/pbx/%2e%2e/users"},
		{"/pbx/.%2e/users", "/pbx/", "/pbx/.%2e/users"},
		{"/pbx%2f..%2fusers", "/pbx/", "/pbx%2f..%2fusers"},
		{"/pbx/./..//evil.example", "/pbx/", "/pbx/./..//evil.example"},
		{"/pbx;/../users", "/pbx/", "/pbx;/../users"},
		{"/pbxother", "/pbx/", "/pbxother"},
		{"/users", "/pbx/", "/users"},
		{"/pbx", "/pbx", "/pbx"},
		{"/pbx/", "/pbx/", "/pbx/"},
		{"/pbx/account?tab=1", "/pbx/account?tab=1", "/pbx/account?tab=1"},
		{"/pbx/account?return=//evil.example", "/pbx/account?return=//evil.example", "/pbx/account?return=//evil.example"},
		{"/pbx/../pbx/account", "/pbx/../pbx/account", "/pbx/../pbx/account"},
	}
	for _, c := range cases {
		if got := SafeReturn(c.raw, "/pbx"); got != c.underBase {
			t.Errorf("under /pbx: %q gives %q, want %q", c.raw, got, c.underBase)
		}
		if got := SafeReturn(c.raw, ""); got != c.atRoot {
			t.Errorf("at the root: %q gives %q, want %q", c.raw, got, c.atRoot)
		}
	}
}
