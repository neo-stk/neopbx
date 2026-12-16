package main

import "testing"

// Windows' notifications or their sounds off is do not disturb; values that
// are not there leave it off.
func TestDoNotDisturbIsEitherWindowsValueAtZero(t *testing.T) {
	for _, c := range []struct {
		values map[string]uint64
		want   bool
	}{
		{map[string]uint64{"NOC_GLOBAL_SETTING_TOASTS_ENABLED": 0}, true},
		{map[string]uint64{"NOC_GLOBAL_SETTING_ALLOW_NOTIFICATION_SOUND": 0}, true},
		{map[string]uint64{"NOC_GLOBAL_SETTING_TOASTS_ENABLED": 1, "NOC_GLOBAL_SETTING_ALLOW_NOTIFICATION_SOUND": 1}, false},
		{map[string]uint64{}, false},
	} {
		got := doNotDisturb(func(name string) (uint64, bool) {
			v, ok := c.values[name]
			return v, ok
		})
		if got != c.want {
			t.Errorf("%v: %v", c.values, got)
		}
	}
}
