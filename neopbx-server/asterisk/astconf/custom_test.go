package astconf

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeCustom writes files into dir/custom/.
func writeCustom(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, CustomDir), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		p := filepath.Join(dir, CustomDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
}

// TestApplyRefusesCustomSectionsWithNeoPBXNames checks #61: a section in
// custom/ with a name NeoPBX writes into the same configuration stops
// Apply before anything is written, and the error names file and section.
func TestApplyRefusesCustomSectionsWithNeoPBXNames(t *testing.T) {
	for _, tc := range []struct {
		name, file, body, want string
	}{
		{"device endpoint", "pjsip_extra.conf", "[dev-d2b3]\ntype = endpoint\n", "[dev-d2b3] in custom/pjsip_extra.conf line 1"},
		{"appended device", "pjsip_extra.conf", "; mine\n[dev-d1a2](+)\ncontext = mine\n", "[dev-d1a2] in custom/pjsip_extra.conf line 2"},
		{"trunk", "pjsip.conf", "[trk-t9]\ntype = aor\n", "[trk-t9]"},
		{"transport", "pjsip_x.conf", "[transport-udp]\ntype = transport\n", "[transport-udp]"},
		{"global", "pjsip_x.conf", "[global]\ntype = global\n", "[global]"},
		{"failsafe context", "extensions_x.conf", "[neopbx-failsafe-devices]\nexten => 0110,1,Goto(neopbx-failsafe-emergency,110,1)\n", "[neopbx-failsafe-devices] in custom/extensions_x.conf"},
		{"dialplan general", "extensions.conf", "[general]\nwriteprotect = no\n", "[general]"},
		{"through an include", "pjsip_inc.conf", "#include custom/more/*.conf\n", "[dev-zz] in custom/more/x.conf line 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := freshFolder(t)
			writeCustom(t, dir, map[string]string{tc.file: tc.body, "more/x.conf": "\n[dev-zz]\ntype = endpoint\n"})
			before := snapshot(t, dir)
			r := &recordingReloader{}
			changed := renderSample(t, func(c *Config) { c.Devices[1].Password = "test-only-new-password" })
			_, err := Apply(context.Background(), dir, changed, r, Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error naming %q", err, tc.want)
			}
			if !reflect.DeepEqual(snapshot(t, dir), before) || len(r.calls) != 0 {
				t.Errorf("a refused apply wrote or reloaded: %v", r.calls)
			}
			if _, err := Plan(dir, changed); err == nil {
				t.Error("Plan did not report the conflict")
			}
		})
	}
}

// TestApplyTakesCustomSectionsOfTheirOwn: other names, comments and
// sections in files Asterisk does not include are fine.
func TestApplyTakesCustomSectionsOfTheirOwn(t *testing.T) {
	dir := freshFolder(t)
	writeCustom(t, dir, map[string]string{
		"pjsip_extra.conf":     "[my-phone]\ntype = endpoint\n; [dev-d1a2]\n;--\n[trk-t1]\n--;\n[x] ;-- [dev-a] --;\n",
		"extensions_mine.conf": "[globals]\nMY_VAR = 1\n[my-context]\nexten => s,1,Hangup()\n[neopbx]\n",
		"other.conf":           "[dev-d1a2]\n",
		"pjsip.conf.backup":    "[dev-d1a2]\n",
	})
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
}

// listingReloader also lists the endpoints Asterisk runs.
type listingReloader struct {
	recordingReloader
	endpoints []string
}

func (r *listingReloader) PJSIPEndpoints(context.Context) ([]string, error) {
	return r.endpoints, nil
}

// TestApplyChecksThePJSIPReloadTookEffect: when the Reloader can list
// endpoints, a res_pjsip.so reload that left the old endpoints in place is
// an error and stays owed.
func TestApplyChecksThePJSIPReloadTookEffect(t *testing.T) {
	dir := freshFolder(t)
	without := renderSample(t, func(c *Config) {
		c.Devices = c.Devices[1:] // w9c8 goes
		c.InboundFallback.DeviceIDs = []string{"d1a2"}
		c.Hints = []Hint{{Extension: "101", DeviceIDs: []string{"d2b3"}}}
	})
	stale := &listingReloader{endpoints: []string{"dev-d1a2", "dev-d2b3", "dev-w9c8", "trk-t1", "trk-t2", "trk-t4", "trk-t4-loc", "my-phone"}}
	res, err := Apply(context.Background(), dir, without, stale, Options{})
	if err == nil || !strings.Contains(err.Error(), "still running dev-w9c8") {
		t.Fatalf("got %v, want the stale endpoint named", err)
	}
	if !reflect.DeepEqual(res.Pending, []string{"res_pjsip.so"}) {
		t.Errorf("pending %v", res.Pending)
	}
	missing := &listingReloader{endpoints: []string{"dev-d1a2", "trk-t1", "trk-t2", "trk-t4", "trk-t4-loc"}}
	if _, err := Apply(context.Background(), dir, without, missing, Options{}); err == nil || !strings.Contains(err.Error(), "missing dev-d2b3") {
		t.Fatalf("got %v, want the missing endpoint named", err)
	}
	live := &listingReloader{endpoints: []string{"dev-d1a2", "dev-d2b3", "dev-s4c5", "trk-b5", "trk-b6", "trk-t1", "trk-t2", "trk-t4", "trk-t4-loc", "my-phone"}}
	res, err = Apply(context.Background(), dir, without, live, Options{})
	if err != nil || len(res.Pending) != 0 || !reflect.DeepEqual(live.calls, []string{"res_pjsip.so"}) {
		t.Fatalf("live endpoints: %v, pending %v, calls %v", err, res.Pending, live.calls)
	}
}

func TestRenderedEndpoints(t *testing.T) {
	got := RenderedEndpoints(renderSample(t, nil))
	want := []string{"dev-d1a2", "dev-d2b3", "dev-s4c5", "dev-w9c8", "trk-b5", "trk-b6", "trk-t1", "trk-t2", "trk-t4", "trk-t4-loc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
