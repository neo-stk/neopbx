package live

import "testing"

// A provider that answers Asterisk's checks makes a line up only when the line
// does not sign in (#3106).
func TestALineThatSignsInIsNotUpByAnswersAlone(t *testing.T) {
	yes := true
	for reg, want := range map[Registration]string{
		{Reachable: &yes}:                                        TrunkUp,
		{Reachable: &yes, SignsIn: true}:                         TrunkUnknown,
		{Reachable: &yes, SignsIn: true, Status: "Registered"}:   TrunkUp,
		{Reachable: &yes, SignsIn: true, Status: "Unregistered"}: TrunkDown,
	} {
		if got := trunkState(reg); got != want {
			t.Errorf("%+v: %s, want %s", reg, got, want)
		}
	}
}
