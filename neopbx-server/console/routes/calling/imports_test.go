package calling

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func TestAnImportMatchesADIDExactlyByA3CXMaskOrNotAtAll(t *testing.T) {
	dids := []calling.DID{{Number: "+493023125001"}, {Number: "+493023125002"}, {Number: "+493000125002"}}
	for entry, want := range map[string]int{"+49 30 23125001": 0, "*493023125002": 1, "23125002": 1, "030 23125001": 0,
		"5002": -1, "12": -1, "4,93023E+11": -1, "+493023125009": -1} {
		if got := matchDID(entry, dids); got != want {
			t.Errorf("%q: %d, want %d", entry, got, want)
		}
	}
}

func TestAnImportReadsPhoneNumbersAsSpreadsheetsLeaveThem(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]string{"+49 30 23125-001": "+493023125001", "0049 (30) 23125001": "+493023125001",
		"030/23125001": "+493023125001", "493023125001": "+493023125001", "": "",
		"4.93023E+11": "import_number_rounded", "110": "phone_number_invalid", "23125001": "phone_number_invalid", "=1+1": "phone_number_invalid"} {
		f, err := csvfile.Read([]byte("number;x\n"+cell+";y\n"), 1)
		if err != nil {
			t.Fatal(err)
		}
		f.Bind(didColumns)
		got, err := phoneCell(plan, f.Rows[0], "number")
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %s, want %s", cell, got, want)
		}
	}
}
