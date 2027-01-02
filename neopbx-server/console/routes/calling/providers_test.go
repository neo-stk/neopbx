package calling

import (
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/providers"
)

func TestTheServersCountryComesFirst(t *testing.T) {
	list := []providers.Template{
		{ID: "a-at", Country: "AT"}, {ID: "b-ch", Country: "CH"}, {ID: "c-de", Country: "DE"},
		{ID: "d-at", Country: "AT"}, {ID: "e-de", Country: "DE"},
	}
	homeFirst(list, "DE")
	var got []string
	for _, tpl := range list {
		got = append(got, tpl.ID)
	}
	want := []string{"c-de", "e-de", "a-at", "b-ch", "d-at"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}
