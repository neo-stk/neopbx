package main

import (
	"maps"
	"testing"
)

// The results come from "database show neopbx-fax" (#1554).
func TestFaxResultsReadTheDatabaseListing(t *testing.T) {
	out := "/neopbx-fax/a1b2C3_d-4                      : 1797440000|SUCCESS||2|9600|yes|audio|+49 30 23125960\n" +
		"/neopbx-fax/x                               : 1797440001|FAILED|HANGUP|0|0|no|T38|\n" +
		"/other/zz                                   : nope\n" +
		"2 results found.\n"
	want := map[string]string{"a1b2C3_d-4": "1797440000|SUCCESS||2|9600|yes|audio|+49 30 23125960", "x": "1797440001|FAILED|HANGUP|0|0|no|T38|"}
	if got := parseFaxResults(out); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
