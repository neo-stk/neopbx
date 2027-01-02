package main

import (
	"testing"

	"github.com/neo-stk/neopbx/relay"
)

func TestParseLimits(t *testing.T) {
	env := map[string]string{"NEOPBX_RELAY_WAKES_PER_SECOND": "1000", "NEOPBX_RELAY_SOURCE_REGISTRATIONS_PER_HOUR": " 6 "}
	got, err := parseLimits(func(k string) string { return env[k] })
	if err != nil || got != (relay.Limits{WakesPerSecond: 1000, SourceRegistrationsPerHour: 6}) {
		t.Fatalf("limits %+v, %v", got, err)
	}
	for _, bad := range []string{"0", "-5", "many", "NaN", "Inf"} {
		env["NEOPBX_RELAY_SERVER_WAKES_PER_SECOND"] = bad
		if _, err := parseLimits(func(k string) string { return env[k] }); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
