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
