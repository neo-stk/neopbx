package faxprinter

import "testing"

// An elevated step cut off after it took the administrators' rights leaves
// them able to print to the account's printer: the printer counts as not
// set up, so the next elevated set-up puts the account's descriptor back
// (P146a). A printer with the descriptor from before is the move's to change.
func TestAnInterruptedElevatedStepIsSetUpAgain(t *testing.T) {
	const sid = "S-1-5-21-1-2-3-1001"
	account, err := PrinterSDDL(sid)
	if err != nil {
		t.Fatal(err)
	}
	before := "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;" + sid + ")(A;CIIO;GX;;;" + sid + ")(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)"
	for _, c := range []struct {
		name, sddl string
		left       bool
	}{
		{"the account's", account, false},
		{"the rights taken", account + "(A;;LCSWSDRCWDWO;;;BA)", true},
		{"as Windows writes a mask", account + "(A;;0xf000c;;;S-1-5-32-544)", true},
		{"generic all", account + "(A;;GA;;;BA)", true},
		{"from before", before, false},
		{"another account's", account + "(A;;LCSWSDRCWDWO;;;BA)", false},
	} {
		s := sid
		if c.name == "another account's" {
			s = "S-1-5-21-9"
		}
		if got := AdminsLeftOn(c.sddl, s); got != c.left {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	sddl := account + "(A;;LCSWSDRCWDWO;;;BA)"
	w := Windows{Spool: spool, lister: func() []winPrinter { return []winPrinter{{Name: "NeoPBX Fax", Port: spool}} },
		descriptor: func(string) (string, error) { return sddl, nil }}
	if st, _ := w.State(Registration{SID: sid}); st != StateMissing {
		t.Fatalf("left with the administrators' rights: %s", st)
	}
	sddl = account
	if st, _ := w.State(Registration{SID: sid}); st != StateReady {
		t.Fatalf("the account's descriptor: %s", st)
	}
}
