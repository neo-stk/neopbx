//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// waitRecords waits until the carrier simulator's records satisfy done.
// Asterisk writes them beside the call, so they can follow what the
// phones saw. The wait has a context of its own: the calls before it
// take nothing from it.
func waitRecords(t *testing.T, p *calls.PBX, done func([]carriersim.Record) bool) []carriersim.Record {
	t.Helper()
	recs, err := p.Carrier.WaitRecords(p.Context(), done)
	must(t, err)
	return recs
}

// answeredEmergencies accepts records that hold n emergency calls that
// were answered and are over, and none that is still up: what a test
// waits for after it placed n of them, heard the sink on each and hung
// up. The simulator logs the answer after it answered, so a call hung up
// before its tone may have no such line.
func answeredEmergencies(n int) func([]carriersim.Record) bool {
	return func(recs []carriersim.Record) bool {
		answered := 0
		for _, r := range recs {
			if !r.Emergency() {
				continue
			}
			if !r.Ended() {
				return false
			}
			if r.Answered() {
				answered++
			}
		}
		return answered >= n
	}
}

// placedCalls accepts records that hold n calls the server placed to the
// number as the simulator records it, or to any with "". With 0 it accepts
// what is there: for tests that say no call was placed.
func placedCalls(n int, number string) func([]carriersim.Record) bool {
	return func(recs []carriersim.Record) bool {
		placed := 0
		for _, r := range recs {
			if r.Source == "pbx" && (number == "" || r.Number == number) {
				placed++
			}
		}
		return placed >= n
	}
}
