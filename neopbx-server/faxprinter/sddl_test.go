package faxprinter

import (
	"errors"
	"strings"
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
		// Every generic right of a printer holds the right to print (P146b (5))
		{"generic read for every account", account + "(A;;GR;;;WD)", false},
		{"generic write for every account", account + "(A;;GW;;;WD)", false},
		{"generic read as a number", account + "(A;;0x80000000;;;S-1-1-0)", false},
		// CI then OI is not inherit-only: it applies to the printer itself
		{"flags in another order", account + "(A;CIOI;SW;;;WD)", false},
		{"inherit-only for documents", account + "(A;CIIO;SW;;;WD)", true},
		// A deny never excuses another account's allow, whichever comes first
		{"another's allow, then a deny", account + "(A;;SW;;;WD)(D;;SW;;;WD)", false},
		{"a deny, then another's allow", account + "(D;;SW;;;WD)(A;;SW;;;WD)", false},
		// Windows adds its printing capability to a new printer: it counts only within an app container
		{"the printing capability", account + "(A;;0x20008;;;S-1-15-3-1024-4044835139-2658482041-3127973164-329287231-3865880861-1938685643-461067658-1087000422)", true},
		{"an app container", account + "(A;;SWRC;;;S-1-15-2-1-2-3)", true},
		{"a SID that only starts the same", account + "(A;;SWRC;;;S-1-15-31)", false},
		// P146c (4): whoever may change the access list or take the printer over could let anyone print
		{"the users may write the access list", account + "(A;;WD;;;BU)", false},
		{"the users may take ownership", account + "(A;;WO;;;BU)", false},
		{"another account may write the access list", account + "(A;;RCWD;;;S-1-5-21-9)", false},
		{"every account with generic all", account + "(A;;GA;;;WD)", false},
		{"write the access list as a number", account + "(A;;0x40000;;;S-1-5-21-9)", false},
		{"take ownership as a number", account + "(A;;0x80000;;;S-1-5-21-9)", false},
		{"the users own it", "O:BUG:SYD:" + strings.TrimPrefix(account, "O:BAG:SYD:"), false},
		{"another account owns it", "O:S-1-5-21-9G:SYD:" + strings.TrimPrefix(account, "O:BAG:SYD:"), false},
		{"the account owns it", "O:" + sid + "G:SYD:" + strings.TrimPrefix(account, "O:BAG:SYD:"), true},
		{"the system owns it, the administrators may change it", "O:SYG:SYD:" + strings.TrimPrefix(account, "O:BAG:SYD:") + "(A;;RCWDWO;;;S-1-5-32-544)", true},
		{"for documents only, others may change them", account + "(A;OIIO;WDWO;;;BU)", true},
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
		// The printer is there but not the account's alone: set up again (P146b)
		{"Windows' default", windowsDefault, nil, StateSetUpAgain},
		{"the administrators' rights left", account + "(A;;LCSWSDRCWDWO;;;BA)", nil, StateSetUpAgain},
		{"a descriptor that cannot be read", "", errors.New("access denied"), StateSetUpAgain},
	} {
		sddl, readErr = c.sddl, c.err
		if st, _ := w.State(Registration{SID: sid}); st != c.state {
			t.Errorf("%s: %s", c.name, st)
		}
	}
	// A read the spooler refuses a moment is tried again: the printer is not taken out with its queue
	fails := 2
	w.descriptor = func(string) (string, error) {
		if fails > 0 {
			fails--
			return "", errors.New("the printer name is invalid")
		}
		return account, nil
	}
	if st, err := w.State(Registration{SID: sid}); st != StateReady || err != nil || fails != 0 {
		t.Errorf("a read refused twice: %s %v", st, err)
	}
	w.descriptor = func(string) (string, error) { return sddl, readErr }
	// A list that leaves the printer out a moment is read again
	sddl, readErr = account, nil
	lists := 0
	w.lister = func() []winPrinter {
		if lists++; lists < 3 {
			return nil
		}
		return rows
	}
	if st, err := w.State(Registration{SID: sid}); st != StateReady || err != nil || lists != 3 {
		t.Errorf("a list without the printer twice: %s %v", st, err)
	}
	w.lister = func() []winPrinter { return nil }
	if st, err := w.State(Registration{SID: sid}); st != StateMissing || !errors.Is(err, ErrNotAccounts) || !strings.Contains(err.Error(), spool) {
		t.Errorf("no printer on the spool file: %s %v", st, err)
	}
	w.lister = func() []winPrinter { return rows }
	// A printer from before on its earlier port: ready with the account's descriptor (it works until the
	// administrator's move), set up again with the descriptor from before, which lets the administrators print
	rows = []winPrinter{{Name: "NeoPBX Fax", Port: old}}
	moving := Windows{Spool: old, Target: spool, lister: w.lister, descriptor: w.descriptor}
	sddl, readErr = account, nil
	if st, _ := moving.State(Registration{SID: sid}); st != StateReady {
		t.Errorf("the printer from before with the account's descriptor: %s", st)
	}
	sddl = before
	if st, _ := moving.State(Registration{SID: sid}); st != StateSetUpAgain {
		t.Errorf("the printer from before with the descriptor from before: %s", st)
	}
}

// Why a printer that is there is set up again goes into the program's log,
// once while the reason lasts: the set-up takes the printer out with its queue.
func TestWhyAPrinterIsSetUpAgainIsLoggedOnce(t *testing.T) {
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	f := &fakePrinters{rows: []winPrinter{{PrinterName, spool}}}
	w := f.windows(spool, "")
	sddl := "O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;;SWRC;;;WD)(A;;LCSWDTSDRCWDWO;;;SY)"
	w.descriptor = func(string) (string, error) { return sddl, nil }
	var lines []string
	c := &Control{Manage: true, Reg: Registration{SID: "S-1-5-21-1", User: "clara", Queue: PrinterName}, Setup: w,
		Log: func(line string) {
			if strings.Contains(line, "set up again") {
				lines = append(lines, line)
			}
		}}
	c.Apply(true, true)
	c.Apply(true, true)
	if len(lines) != 1 || !strings.Contains(lines[0], "is not only S-1-5-21-1's: O:BAG:SYD:") || len(f.steps) != 2 {
		t.Fatalf("logged %q after %d set-ups", lines, len(f.steps))
	}
	sddl, _ = PrinterSDDL("S-1-5-21-1")
	c.Apply(true, true)
	if len(lines) != 1 || len(f.steps) != 2 {
		t.Fatalf("a printer that is the account's: logged %q after %d set-ups", lines, len(f.steps))
	}
}

// The descriptor Windows keeps for the account's printer when the account
// is the computer's own Administrator (RID 500): Windows' SDDL names it
// LA, which a check by SID does not know. Written entry by entry with full
// SIDs (aceSDDL, as printerDescriptor does), it is the account's.
func TestTheComputersAdministratorsDescriptorIsReadByFullSID(t *testing.T) {
	const sid = "S-1-5-21-305700462-3032579219-2959144209-500"
	// As Windows' own SDDL wrote it on a runner (P146a's descriptor)
	if OnlyAccountPrints("D:(A;;LCSWSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;;SWSDRC;;;LA)(A;CIIO;GX;;;LA)(A;OIIO;RPWPSDRC;;;LA)(A;;SWRC;;;AC)", sid) {
		t.Fatal("LA is taken for the account: the check would not need full SIDs")
	}
	type ace struct {
		kind, flags uint8
		mask        uint32
		sid         string
	}
	entries := []ace{
		{0, 0, 0xf000c, "S-1-5-18"},
		{0, 0x9, 0xf0030, "S-1-5-18"},
		{0, 0, 0xf0004, "S-1-5-32-544"},
		{0, 0x9, 0xf0030, "S-1-5-32-544"},
		{0, 0x9, 0x10000000, "S-1-3-0"},
		{0, 0x9, 0x10000000, "S-1-15-2-1"},
		{0, 0, 0x30008, sid},
		{0, 0xa, 0x20000000, sid},
		{0, 0x9, 0x30030, sid},
		{0, 0, 0x20008, "S-1-15-2-1"},
		{0, 0xa, 0x20000000, "S-1-15-2-1"},
	}
	build := func(es []ace) string {
		s := "D:"
		for _, e := range es {
			s += aceSDDL(e.kind, e.flags, e.mask, e.sid)
		}
		return s
	}
	if d := build(entries); !OnlyAccountPrints(d, sid) {
		t.Fatalf("the account's descriptor by full SIDs is not the account's: %s", d)
	}
	// As a runner's Windows keeps a standard account's printer from before with the account's descriptor:
	// Windows added its printing capability
	const standard = "S-1-5-21-305700462-3032579219-2959144209-1005"
	kept := "D:(A;;0x20008;;;S-1-15-3-1024-4044835139-2658482041-3127973164-329287231-3865880861-1938685643-461067658-1087000422)(A;OIIO;0xf0030;;;S-1-15-3-1024-4044835139-2658482041-3127973164-329287231-3865880861-1938685643-461067658-1087000422)(A;;0xf000c;;;S-1-5-21-305700462-3032579219-2959144209-500)(A;OIIO;0xf0030;;;S-1-5-21-305700462-3032579219-2959144209-500)(A;;0xf000c;;;S-1-5-18)(A;OIIO;0xf0030;;;S-1-5-18)(A;;0xf0004;;;S-1-5-32-544)(A;OIIO;0xf0030;;;S-1-5-32-544)(A;OIIO;0x10000000;;;S-1-3-0)(A;OIIO;0x10000000;;;S-1-15-2-1)(A;;0x30008;;;" + standard + ")(A;CIIO;0x20000000;;;" + standard + ")(A;OIIO;0x30030;;;" + standard + ")(A;;0x20008;;;S-1-15-2-1)(A;CIIO;0x20000000;;;S-1-15-2-1)"
	// The administrator who added it with Add-Printer alone prints to it as well (Windows adds them):
	// not the account's until a step sets the account's descriptor whole
	if OnlyAccountPrints(kept, standard) {
		t.Error("the administrator who added the printer prints to it, and it counts as the account's")
	}
	if !OnlyAccountPrints(strings.Replace(kept, "(A;;0xf000c;;;S-1-5-21-305700462-3032579219-2959144209-500)", "", 1), standard) {
		t.Errorf("the account's descriptor as Windows keeps it, with its printing capability: %s", kept)
	}
	// Another account that prints, and an entry whose SID is not read, are not the account's
	for name, extra := range map[string]ace{
		"another account": {0, 0, 0x20008, "S-1-5-21-9-9-9-1001"},
		"an object entry": {5, 0, 0x20008, ""},
	} {
		if d := build(append(entries[:len(entries):len(entries)], extra)); OnlyAccountPrints(d, sid) {
			t.Errorf("%s: %s", name, d)
		}
	}
	// A deny takes nothing from the account's own entry
	if d := build(append(entries[:len(entries):len(entries)], ace{1, 0, 0x8, "S-1-1-0"})); !OnlyAccountPrints(d, sid) {
		t.Errorf("a deny: %s", d)
	}
}

// P146b (2): a printer of the account that others may print to is "set up
// again" while only an administrator's step can repair it, and that step
// repairs it in place: no second printer, the same name.
func TestAPrinterOthersMayPrintToIsSetUpAgainByAnAdministrator(t *testing.T) {
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	f := &fakePrinters{rows: []winPrinter{{PrinterName, spool}}}
	shared, _ := PrinterSDDL("S-1-5-21-1")
	shared += "(A;;SWRC;;;BU)"
	sddl := shared
	f.apply = func(f *fakePrinters, _ AdminStep, admin bool) stepOutcome {
		if !admin {
			return stepOutcome{Code: StepDenied}
		}
		sddl, _ = PrinterSDDL("S-1-5-21-1")
		return stepOutcome{}
	}
	w := f.windows(spool, "")
	w.descriptor = func(string) (string, error) { return sddl, nil }
	c := &Control{Manage: true, Reg: Registration{SID: "S-1-5-21-1", User: "clara", Queue: PrinterName}, Setup: w}
	if st := c.Apply(true, false); st.State != StateSetUpAgain {
		t.Fatalf("the account's own try: %+v", st)
	}
	if st := c.Apply(true, true); st.State != StateReady || len(f.rows) != 1 {
		t.Fatalf("the administrator's step: %+v, %d printers", st, len(f.rows))
	}
	// A printer missing from the list is not one to set up again: the plain need for an administrator
	f.rows, sddl = nil, shared
	if st := c.Apply(true, false); st.State != StateNeedsAdmin {
		t.Fatalf("no printer: %+v", st)
	}
}

// P146b (3), P146c (3): each way the step can fail has its own code, which
// the app says in the person's words; "another printer has this name" is
// not "wrong profile". Windows' own words go into the log only.
func TestEachWayTheStepFailsHasItsOwnCodeAndTheLogItsWords(t *testing.T) {
	for _, c := range []struct {
		out   stepOutcome
		state string
		code  string
	}{
		{stepOutcome{Code: StepProfileMismatch}, StateFailed, "profile_mismatch"},
		{stepOutcome{Code: StepNameTaken, Words: "both of the printer's names are taken"}, StateFailed, "name_taken"},
		{stepOutcome{Code: StepFailed, Words: "The RPC server is unavailable"}, StateFailed, "step"},
		{stepOutcome{Code: StepRefused, Words: "the queue name is not one of the printer's two names"}, StateFailed, "step"},
		{stepOutcome{Code: 9}, StateFailed, "step"},
		{stepOutcome{Code: StepDenied, Words: "access denied"}, StateNeedsAdmin, ""},
		{stepOutcome{Code: stepCancelled, Words: "The operation was canceled by the user"}, StateCancelled, ""},
	} {
		if st := statusOf(stepError(c.out)); st.State != c.state || st.Message != c.code {
			t.Errorf("%+v: %+v", c.out, st)
		}
	}
	if stepError(stepOutcome{}) != nil {
		t.Error("a step that went well")
	}
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	f := &fakePrinters{apply: func(*fakePrinters, AdminStep, bool) stepOutcome {
		return stepOutcome{Code: StepFailed, Words: "The RPC server is unavailable"}
	}}
	var lines []string
	c := &Control{Manage: true, Reg: Registration{SID: "S-1-5-21-1", User: "clara", Queue: PrinterName}, Setup: f.windows(spool, ""),
		Log: func(line string) { lines = append(lines, line) }}
	if st := c.Apply(true, true); st.State != StateFailed || st.Message != "step" {
		t.Fatalf("%+v", st)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "the set-up step failed: The RPC server is unavailable") {
		t.Fatalf("the log: %q", lines)
	}
	// Through the prompt too: another printer of each name is said as such, never as the profile
	f.apply = func(*fakePrinters, AdminStep, bool) stepOutcome {
		return stepOutcome{Code: StepNameTaken, Words: "both of the printer's names are taken"}
	}
	if st := c.Apply(true, true); st.State != StateFailed || st.Message != "name_taken" {
		t.Fatalf("both names taken: %+v", st)
	}
	// The remove step: a printer the account may not delete goes to the administrator's step, whose
	// words reach the log while the app says the printer is still there
	f = &fakePrinters{rows: []winPrinter{{PrinterName, spool}}, apply: func(*fakePrinters, AdminStep, bool) stepOutcome {
		return stepOutcome{Code: StepFailed, Words: "The printer is in use"}
	}}
	w := f.windows(spool, "")
	w.deleter = func(string, string) error { return ErrNeedsAdmin }
	lines = nil
	c = &Control{Manage: true, Reg: Registration{SID: "S-1-5-21-1", User: "clara", Queue: PrinterName}, Setup: w,
		Log: func(line string) { lines = append(lines, line) }}
	if st := c.Apply(false, true); st.State != StateStuck || st.Message != "step" {
		t.Fatalf("remove: %+v", st)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "the remove step failed: The printer is in use") {
		t.Fatalf("the remove's log: %q", lines)
	}
	// A closed admin prompt: the app hears it was closed, and the log has Windows' words
	f.apply = func(*fakePrinters, AdminStep, bool) stepOutcome {
		return stepOutcome{Code: stepCancelled, Words: "The operation was canceled by the user"}
	}
	lines = nil
	if st := c.Apply(false, true); st.State != StateStuck {
		t.Fatalf("a closed prompt: %+v", st)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "The operation was canceled by the user") {
		t.Fatalf("the log of a closed prompt: %q", lines)
	}
}

// The account's own set-up writes the access list alone: Windows refuses it
// the administrators as owner, which failed the whole set-up.
func TestOnlyAStepWithTheAdministratorsRightsSetsTheOwner(t *testing.T) {
	for _, c := range []struct{ owner, raised, want bool }{
		{true, true, true},
		{true, false, false},
		{false, true, false},
		{false, false, false},
	} {
		if got := setsOwner(c.owner, c.raised); got != c.want {
			t.Errorf("owner %v, raised %v: %v", c.owner, c.raised, got)
		}
	}
}
