package engine

import (
	"context"
	"testing"
)

// With one line per number (MagentaZuhause, 1&1), a call goes out first
// over the line that owns the extension's own number and shows it; other
// extensions keep the rule's order (#1076).
func TestTheLineWithTheExtensionsNumberGoesFirst(t *testing.T) {
	r := &Routing{
		Plan: germany(t),
		Trunks: map[string]Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125001", Numbers: []string{"+493023125001"}},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125002", Numbers: []string{"+493023125002"}},
		},
		Outbound: []OutboundRule{{ID: "r1", TrunkIDs: []string{"1", "2"}}},
	}
	dir := NewMemoryDirectory()
	for _, c := range []struct {
		own   string
		first string
		shows string
	}{
		{own: "+493023125002", first: "2", shows: "+493023125002"},
		{own: "+493023125001", first: "1", shows: "+493023125001"},
		{own: "", first: "1", shows: "+493023125001"},
	} {
		d, err := Decide(context.Background(), dir, r, Extension{ID: "a", Number: "201", OutboundCallerID: c.own}, Device{}, "040 66969123", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Trunks) != 2 || d.Trunks[0].TrunkID != c.first || d.Trunks[0].CallerIDE164 != c.shows {
			t.Errorf("own number %q: trunks %+v, want %s first showing %s", c.own, d.Trunks, c.first, c.shows)
		}
	}
}
