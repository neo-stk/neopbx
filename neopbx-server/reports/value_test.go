package reports

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
)

// A percent cell of a PDF reads as the number the report computed: the
// values are 0 to 100, as in CSV and the API.
func TestAPercentCellReadsAsItsValue(t *testing.T) {
	x := Texts{T: func(key string, _ i18n.Vars) string { return key }, H: humanize.System(time.UTC)}
	for v, want := range map[float64]string{75: "75%", 66.66666: "66.7%", 100: "100%", 0: "0%"} {
		if got := x.Value(Column{Type: TypePercent}, v); got != want {
			t.Errorf("a percent of %v reads %q, want %q", v, got, want)
		}
	}
}

// A duration cell of a PDF rounds to the nearest second, as the console
// and CSV do: 13.6 seconds of wait read "0:14" in all three, and the total
// wait of the console's abandoned-calls fixture (52 998 ms) reads "0:53".
func TestADurationCellRoundsToTheNearestSecond(t *testing.T) {
	x := Texts{T: func(key string, _ i18n.Vars) string { return key }, H: humanize.System(time.UTC)}
	c := Column{Type: TypeDurationMS}
	for v, want := range map[int64]string{13600: "0:14", 52998: "0:53", 13400: "0:13", 13500: "0:14", 499: "0:00", 3599500: "1:00:00"} {
		if got := x.Value(c, v); got != want {
			t.Errorf("%d ms read %q in a PDF, want %q", v, got, want)
		}
	}
	if got := x.csvValue(c, int64(13600)); got != "14" {
		t.Errorf("13600 ms read %q in CSV, want 14", got)
	}
}
