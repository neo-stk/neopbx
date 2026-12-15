package faxprinter

import (
	"errors"
	"testing"
)

// The account's printer is ready only with a descriptor that can be read
// and lets nobody but the account, the system and its app containers print
// (P149a): Windows' default, which an elevated step cut off before its last
// line leaves, and the administrators' rights left by a cut-off step send
// the account to the set-up step, which sets the account's descriptor.
func TestOnlyADescriptorThatLetsTheAccountAlonePrintIsReady(t *testing.T) {
	const sid = "S-1-5-21-1-2-3-1001"
	account, err := PrinterSDDL(sid)
	if err != nil {
		t.Fatal(err)
	}
	windowsDefault := "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRC;;;WD)(A;CIIO;GX;;;WD)(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)(A;;LCSWDTSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)"
	before := "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;" + sid + ")(A;CIIO;GX;;;" + sid + ")(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)"
	for _, c := range []struct {
		name, sddl string
		ok         bool
	}{
		{"the account's", account, true},
		{"Windows' default, every account prints", windowsDefault, false},
		{"the administrators' rights left", account + "(A;;LCSWSDRCWDWO;;;BA)", false},
		{"as Windows writes a mask", account + "(A;;0xf000c;;;S-1-5-32-544)", false},
		{"another account prints", account + "(A;;SWRC;;;S-1-5-21-9)", false},
		{"the descriptor from before", before, false},
		{"the account may not delete it", "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;;SWRC;;;" + sid + ")", false},
		// Windows writes a mask that equals a file or registry shorthand as that shorthand
		{"every account with KR", account + "(A;;KR;;;WD)", false},
		{"the users with KX", account + "(A;;KX;;;BU)", false},
		{"every account with FA", account + "(A;;FA;;;WD)", false},
		// Entries the check does not read as plain allow or deny count as letting another print
		{"an object entry", account + "(OA;;SW;;;;WD)", false},
		{"a conditional entry", account + "(XA;;SW;;;WD;(Member_of {SID(BA)}))", false},
		{"a right it does not know", account + "(A;;ZZ;;;WD)", false},
		{"cut off", account[:len(account)-4], false},
		{"no DACL", "O:BAG:SY", false},
		// A deny for others takes nothing away from the account's
		{"a deny for every account", account + "(D;;SW;;;WD)", true},
		{"the system with FA", account + "(A;;FA;;;SY)", true},
	} {
		if got := OnlyAccountPrints(c.sddl, sid); got != c.ok {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	old := `C:\Users\clara\AppData\Roaming\NeoPBX\fax-printer\spool\printout.pdf`
	var sddl string
	var readErr error
	rows := []winPrinter{{Name: "NeoPBX Fax", Port: spool}}
	w := Windows{Spool: spool, lister: func() []winPrinter { return rows },
		descriptor: func(string) (string, error) { return sddl, readErr }}
	for _, c := range []struct {
		name  string
		sddl  string
		err   error
		state string
	}{
		{"the account's", account, nil, StateReady},
		{"Windows' default", windowsDefault, nil, StateMissing},
		{"the administrators' rights left", account + "(A;;LCSWSDRCWDWO;;;BA)", nil, StateMissing},
		{"a descriptor that cannot be read", "", errors.New("access denied"), StateMissing},
	} {
		sddl, readErr = c.sddl, c.err
		if st, _ := w.State(Registration{SID: sid}); st != c.state {
			t.Errorf("%s: %s", c.name, st)
		}
	}
	// A printer from before on its earlier port: ready with the account's descriptor (it works until the
	// administrator's move), set up again with the descriptor from before, which lets the administrators print
	rows = []winPrinter{{Name: "NeoPBX Fax", Port: old}}
	moving := Windows{Spool: old, Target: spool, lister: w.lister, descriptor: w.descriptor}
	sddl, readErr = account, nil
	if st, _ := moving.State(Registration{SID: sid}); st != StateReady {
		t.Errorf("the printer from before with the account's descriptor: %s", st)
	}
	sddl = before
	if st, _ := moving.State(Registration{SID: sid}); st != StateMissing {
		t.Errorf("the printer from before with the descriptor from before: %s", st)
	}
}
