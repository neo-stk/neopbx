package astconf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A standby server's lines do not sign in, and nothing else of them changes:
// the failsafe still places emergency calls over them.
func TestSigningTheLinesOutLeavesTheRest(t *testing.T) {
	files, err := Render(sampleConfig())
	if err != nil {
		t.Fatal(err)
	}
	was := files[FilePJSIPTrunks]
	dir := t.TempDir()
	path := filepath.Join(dir, FilePJSIPTrunks)
	if there, err := SignLinesOut(dir); there || err != nil {
		t.Errorf("without lines: %v, %v", there, err)
	}
	if err := os.WriteFile(path, was, FilePerm); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if there, err := SignLinesOut(dir); !there || err != nil {
			t.Fatalf("%v, %v", there, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	count := func(data []byte, typ string) int { return strings.Count(string(data), "\ntype = "+typ+"\n") }
	if count(was, "registration") == 0 || count(got, "registration") != 0 {
		t.Errorf("%d lines sign in, %d did before", count(got, "registration"), count(was, "registration"))
	}
	for _, typ := range []string{"endpoint", "aor", "auth", "identify"} {
		if count(got, typ) != count(was, typ) {
			t.Errorf("%d of %d sections %s are left", count(got, typ), count(was, typ), typ)
		}
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != FilePerm {
		t.Errorf("the file's mode: %v, %v", st, err)
	}
}

// The time a line has been on its second server is of no use to the server that
// takes over, and goes whole.
func TestSigningTheLinesOutForgetsTheSecondServer(t *testing.T) {
	conf := "[trk-7]\ntype = endpoint\n\n[trk-7]\ntype = registration\nline = yes\n\n; " + secondSinceComment +
		"2026-12-01T08:00:00Z\n[trk-7-2]\ntype = registration\nline = yes\n\n[trk-7]\ntype = identify\n"
	if len(SecondServersSince([]byte(conf))) != 1 {
		t.Fatal("the line is not on its second server")
	}
	if got, want := string(WithoutRegistrations([]byte(conf))), "[trk-7]\ntype = endpoint\n\n[trk-7]\ntype = identify\n"; got != want {
		t.Errorf("left: %q", got)
	}
}

// A server that another one took over from writes its lines without sign-ins,
// as SignLinesOut left them, so the next configuration changes nothing.
func TestLinesOutLeavesOnlyTheSignInsOut(t *testing.T) {
	cfg := sampleConfig()
	was, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.LinesOut = true
	got, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range was {
		if name == FilePJSIPTrunks {
			data = WithoutRegistrations(data)
		}
		if string(got[name]) != string(data) {
			t.Errorf("%s differs", name)
		}
	}
}
