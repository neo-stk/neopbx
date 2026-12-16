package faxprinter

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"io"
	"math/rand/v2"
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
	if len(lines) != 1 || !strings.Contains(lines[0], "is not only S-1-5-21-1's: O:BAG:SYD:") || len(f.scripts) != 2 {
		t.Fatalf("logged %q after %d set-ups", lines, len(f.scripts))
	}
	sddl, _ = PrinterSDDL("S-1-5-21-1")
	c.Apply(true, true)
	if len(lines) != 1 || len(f.scripts) != 2 {
		t.Fatalf("a printer that is the account's: logged %q after %d set-ups", lines, len(f.scripts))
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
	f.apply = func(f *fakePrinters, script string, admin bool) error {
		if !admin {
			return ErrNeedsAdmin
		}
		sddl, _ = PrinterSDDL("S-1-5-21-1")
		return nil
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

// P146b (3): the step's failures reach the app as codes it says in the
// person's language; Windows' own words go into the log only.
func TestAFailedStepGivesTheAppACodeAndTheLogItsWords(t *testing.T) {
	for out, code := range map[string]string{
		"FAILED name_taken":                         "name_taken",
		"FAILED profile_mismatch":                   "profile_mismatch",
		"FAILED step The RPC server is unavailable": "step",
		"FAILED The spooler is gone":                "step",
	} {
		err := readResult(out, "", 1)
		if st := statusOf(err); st.State != StateFailed || st.Message != code {
			t.Errorf("%q: %+v", out, st)
		}
	}
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	f := &fakePrinters{apply: func(*fakePrinters, string, bool) error {
		return readResult("FAILED step The RPC server is unavailable", "", 1)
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
	// The remove step too: a printer the account may not delete goes to the administrator's step, whose
	// words reach the log while the app says the printer is still there
	f = &fakePrinters{rows: []winPrinter{{PrinterName, spool}}, apply: func(*fakePrinters, string, bool) error {
		return readResult("FAILED step The printer is in use", "", 1)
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
	f.apply = func(*fakePrinters, string, bool) error {
		return readResult("CANCELLED The operation was canceled by the user", "", 1)
	}
	lines = nil
	if st := c.Apply(false, true); st.State != StateStuck {
		t.Fatalf("a closed prompt: %+v", st)
	}
	if !errors.Is(readResult("CANCELLED The operation was canceled by the user", "", 1), ErrCancelled) {
		t.Error("a closed prompt with Windows' words is not a closed prompt")
	}
	if !strings.Contains(strings.Join(lines, "\n"), "The operation was canceled by the user") {
		t.Fatalf("the log of a closed prompt: %q", lines)
	}
}

// The elevated steps fit on a Windows command line: the add and remove
// scripts went past it once encoded twice. The script goes in once,
// compressed, and comes out the same.
func TestTheElevatedStepsFitOnACommandLine(t *testing.T) {
	r := Registration{SID: "S-1-5-21-1326781838-1725453237-3268527573-500", User: "runneradmin", Queue: PrinterName}
	spool := `C:\Users\runneradmin\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	remove, err := windowsRemoveScript(spool, r)
	if err != nil {
		t.Fatal(err)
	}
	add, err := Windows{Spool: spool}.addScript(r)
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"add": add, "remove": remove} {
		outer, err := elevatedCommand(script)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := len(encodedCommand(outer)); n > maxCommandLine/2 {
			t.Errorf("%s: the command line is %d long, with little room to grow", name, n)
		}
		// Inside the outer command's quoted string, as PowerShell reads it back
		_, packed, _ := strings.Cut(outer, "FromBase64String(''")
		packed, _, _ = strings.Cut(packed, "''")
		raw, err := base64.StdEncoding.DecodeString(packed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		z, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := io.ReadAll(z)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := strings.Replace(script, "Write-Output 'OK'", "Write-Output 'OK'; exit 0", 1) + "\nexit 1"; string(got) != want {
			t.Errorf("%s: the elevated PowerShell runs another script", name)
		}
	}
	// One that would not fit is refused, not handed to Windows (random text packs no smaller)
	rng := rand.New(rand.NewPCG(1, 2))
	big := make([]byte, 40000)
	for i := range big {
		big[i] = "abcdefghijklmnopqrstuvwxyz0123456789"[rng.IntN(36)]
	}
	if _, err := elevatedCommand(string(big)); err == nil {
		t.Error("a script too long for the command line was not refused")
	}
}
