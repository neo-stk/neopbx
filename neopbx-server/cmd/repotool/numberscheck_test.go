package main

import (
	"os/exec"
	"slices"
	"testing"
)

func TestNumbersCheckTellsSomebodysNumberFromAMadeUpOne(t *testing.T) {
	c, err := newNumberChecker()
	if err != nil {
		t.Fatal(err)
	}
	// The numbers here are put together so that this file passes the check
	// itself.
	de := "+49 " + "30 "
	for line, want := range map[string][]string{
		// Somebody's numbers, in the ways they are written.
		`"` + de + `1234567"`:                      {de + "1234567"},
		"tel:0" + "30 1234567":                     {"0" + "30 1234567"},
		"(0" + "30) 123456-7":                      {"0" + "30) 123456-7"},
		"00" + "49 30 1234567":                     {"00" + "49 30 1234567"},
		"%2B" + "4930" + "1234567":                 {"%2B" + "4930" + "1234567"},
		"+49 (0)" + "30 1234567":                   {"+49 (0)" + "30 1234567"},
		"Sprintf(+49" + "305551%04d":               {"+49" + "305551"},
		"+49 " + "170 1234567":                     {"+49 " + "170 1234567"},
		`From: "49" + "`:                           nil,
		"sip:" + "4930" + "1234567@pbx":            {"4930" + "1234567"},
		`"` + "49170" + "1234567" + `"`:            {"49170" + "1234567"},
		`"493023125000" sip:4917139200` + `42@pbx`: nil,
		// Without a leading 0 or a country code: a North American number,
		// and digits where a phone number stands (#2607).
		"call (212) " + "664-7665":               {"(212) " + "664-7665"},
		"212-" + "664-7665":                      {"212-" + "664-7665"},
		"212." + "664.7665":                      {"212." + "664.7665"},
		`"number": "212` + `6647665"`:            {"212" + "6647665"},
		`From: "30` + `1234567",`:                {"30" + "1234567"},
		`caller_id = '1212` + `6647665'`:         {"1212" + "6647665"},
		"(212) 555-0123, 1 212 555 0123":         nil,
		`"number": "2125550123"`:                 nil,
		`Number: "23125000", to: "493023125000"`: nil,
		`"number": "999999999"`:                  nil,
		`"extension": "2126647665", "id": "2126647665", "at": 1734567890123, "number": "20126"`: nil,
		"1531 228 1622 1577 248 1570": nil,
		"10.212.664.7665":             nil,
		// Reserved, unassignable and published numbers.
		"+49 30 23125 000 to 999": nil,
		"040 66969123":            nil,
		"+493023125%03d":          nil,
		"0044 20 7946 0123":       nil,
		"+12025550123":            nil,
		"(0)5121 0123456":         nil,
		"0800 111 0 111":          nil,
		"+49 (0)800 111 0 111":    nil,
		// Not phone numbers at all.
		"on 02-12-2026":              nil,
		"sha0123456701234567abc":     nil,
		"version 1.0" + "30.1234567": nil,
		"offset +01:00":              nil,
	} {
		if got := c.findings(line); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestNumbersCheckNamesFileLineAndNumber(t *testing.T) {
	root := t.TempDir()
	number := "+49" + "301234567"
	writeTree(t, root, map[string]string{
		"a/b.txt": "made up: +493023125000\nreal: " + number + "\n",
		// Published help lines and their sources are meant to be there.
		"neopbx-server/numbering/countries/xx.json": number + "\n",
		"image.bin": "\x00 " + number + "\n",
	})
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runCommand(numbersCheck, root).want(t, 1, "", "Example numbers check failed. These could be somebody's line:\n"+
		"  a/b.txt:2: "+number+"\n"+
		"Take +49 30 23125 000 to 999, or another number of "+numbersTable+".\n")
}
