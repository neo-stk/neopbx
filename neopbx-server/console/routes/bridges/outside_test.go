package bridges

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
)

// What lets more outside calls in over a bridge, or lets another server place
// them, takes a step-up (#2641).
func TestWhatOpensOutsideCallsOverABridge(t *testing.T) {
	on := bridges.Bridge{OutsideCalls: true, OutsideDailyMinutes: 60, OutsideCallLimit: 3, Host: "a.example", Port: 5060}
	old := on
	old.OutsideDailyMinutes, old.OutsideCallLimit = 0, 0
	for _, c := range []struct {
		name   string
		before bridges.Bridge
		change func(*bridges.Bridge)
		want   bool
	}{
		{"another host", on, func(b *bridges.Bridge) { b.Host = "b.example" }, true},
		{"another port", on, func(b *bridges.Bridge) { b.Port = 5070 }, true},
		{"more minutes", on, func(b *bridges.Bridge) { b.OutsideDailyMinutes = 61 }, true},
		{"fewer minutes", on, func(b *bridges.Bridge) { b.OutsideDailyMinutes = 59 }, false},
		{"the first limits", old, func(b *bridges.Bridge) { b.OutsideDailyMinutes, b.OutsideCallLimit = 60, 3 }, false},
		{"another name", on, func(b *bridges.Bridge) { b.Name = "Bremen" }, false},
		{"another host with outside calls off", on, func(b *bridges.Bridge) { b.Host, b.OutsideCalls = "b.example", false }, false},
	} {
		after := c.before
		c.change(&after)
		if got := opensOutside(c.before, after); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
