package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Android takes an update only with a higher number, so the order of the
// numbers is the order of the versions, candidates and the change to
// versions by year included.
func TestAndroidVersionCodesGrowWithTheVersions(t *testing.T) {
	last := 0
	for _, v := range []string{"1.2.9", "1.3.0-rc.1", "1.3.0-rc.2", "1.3.0-rc.10", "1.3.0", "1.3.1-rc.1", "1.3.1", "1.10.0", "1.99.99", "2.0.0-rc.1", "27.1.0", "27.1.1", "99.12.9"} {
		code, err := androidVersionCode(v)
		if err != nil || code <= last {
			t.Errorf("%s: %d after %d, %v", v, code, last, err)
		}
		last = code
	}
	if code, _ := androidVersionCode("1.3.0"); code != 10300900 {
		t.Errorf("1.3.0 is %d; a number once given never changes", code)
	}
	for _, v := range []string{"", "1.3", "1.3.0-dev.3", "1.3.0-rc.0", "1.3.0-rc.900", "1.100.0", "1.3.100", "0.0.0", "211.0.0", "1.3.0 "} {
		if code, err := androidVersionCode(v); err == nil {
			t.Errorf("%q has the number %d", v, code)
		}
	}
}

func TestTheAndroidAppsReleaseIsSignedAndChecked(t *testing.T) {
	dir, pub, env, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatal(errText)
	}
	do := func(args ...string) (string, bool) {
		var out, errOut bytes.Buffer
		c := run(args, env, &out, &errOut)
		return out.String() + errOut.String(), c == 0
	}
	const v = "1.2.0-rc.1"
	apk := filepath.Join(dir, "neopbx-android-1.2.0-rc.1-arm64.apk")
	sign := []string{"android", "-dir", dir, "-version", v, "-commit", testCommit, "-prerelease"}
	verify := []string{"android-verify", "-dir", dir, "-key", pub, "-version", v}
	if text, ok := do(sign...); ok || !strings.Contains(text, "is not there") {
		t.Fatalf("signed without an APK: %s", text)
	}
	if err := os.WriteFile(apk, []byte("apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, ok := do(sign...); !ok {
		t.Fatal(text)
	}
	if text, ok := do(verify...); !ok {
		t.Fatal(text)
	}
	// The desktop app's list stays what it was
	if code, text := verifyDesktop(dir, pub, "1.2.0"); code != 0 {
		t.Fatalf("the desktop release beside it: %s", text)
	}
	for what, args := range map[string][]string{
		"another version":                          {"android-verify", "-dir", dir, "-key", pub, "-version", "1.2.0"},
		"another certificate":                      append(verify, "-certificate", strings.Repeat("ab", 32)),
		"a stable release signed as a pre-release": {"android", "-dir", dir, "-version", "1.2.0", "-commit", testCommit, "-prerelease"},
		"a pre-release signed as a stable one":     {"android", "-dir", dir, "-version", v, "-commit", testCommit},
	} {
		if text, ok := do(args...); ok {
			t.Errorf("%s: %s", what, text)
		}
	}
	if err := os.WriteFile(apk, []byte("apq"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, ok := do(verify...); ok {
		t.Errorf("a changed APK: %s", text)
	}
}
