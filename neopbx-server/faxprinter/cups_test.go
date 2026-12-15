package faxprinter

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// fakeCUPSD answers on a Unix socket as cupsd does: 401 with PeerCred
// first, then the request with the account the client names. It keeps the
// queues it was given.
type fakeCUPSD struct {
	mu       sync.Mutex
	queues   map[string]map[string]string
	admins   map[string]bool
	auths    []string
	everyone bool
	// jobs are the times of the jobs waiting in each queue
	jobs            map[string][]int32
	states          []int32
	jobIDs          []int32
	before          func(uint16) int
	afterCount      func()
	failDeleteAfter int
}

func (f *fakeCUPSD) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m, err := Decode(body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.before != nil {
		if code := f.before(m.Code); code != 0 {
			w.WriteHeader(code)
			return
		}
	}
	user := m.Find(tagOperation, "requesting-user-name").str()
	answer := func(status uint16, groups ...Group) {
		w.Header().Set("Content-Type", "application/ipp")
		_, _ = w.Write(Encode(&Message{Major: 2, Code: status, RequestID: m.RequestID,
			Groups: append([]Group{{Tag: tagOperation, Attrs: []Attr{aCharset("attributes-charset", "utf-8"), aLang("attributes-natural-language", "en")}}}, groups...)}))
	}
	if m.Code == cupsGetPrinters {
		var groups []Group
		for name, q := range f.queues {
			// cupsd leaves out the queues the named account may not print to
			if user != "" && q["requesting-user-name-allowed"] != user {
				continue
			}
			// cupsd shows other accounts the address without its password
			uri := q["device-uri"]
			if i, j := strings.Index(uri, "//"), strings.Index(uri, "@"); i >= 0 && j > i {
				uri = uri[:i+2] + uri[j+1:]
			}
			attrs := []Attr{aName("printer-name", name), aText("printer-info", q["printer-info"]), aURI("device-uri", uri),
				aName("requesting-user-name-allowed", q["requesting-user-name-allowed"])}
			if hold := q["job-hold-until-default"]; hold != "" {
				attrs = append(attrs, aKw("job-hold-until-default", hold))
			}
			groups = append(groups, Group{Tag: tagPrinter, Attrs: attrs})
		}
		answer(statusOK, groups...)
		return
	}
	if m.Code == opGetJobs {
		queue := strings.TrimPrefix(m.Find(tagOperation, "printer-uri").str(), "ipp://localhost/printers/")
		var groups []Group
		for i, at := range f.jobs[queue] {
			id := int32(i + 1)
			if i < len(f.jobIDs) {
				id = f.jobIDs[i]
			}
			attrs := []Attr{aInt("job-id", id)}
			if i < len(f.states) {
				attrs = append(attrs, aEnum("job-state", f.states[i]))
			}
			if at > 0 {
				attrs = append(attrs, aInt("time-at-creation", at))
			}
			groups = append(groups, Group{Tag: tagJob, Attrs: attrs})
		}
		if f.afterCount != nil {
			f.afterCount()
		}
		answer(statusOK, groups...)
		return
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		w.Header().Set("WWW-Authenticate", "PeerCred")
		w.WriteHeader(401)
		return
	}
	f.auths = append(f.auths, auth)
	if auth != "PeerCred "+user || !f.admins[user] {
		w.WriteHeader(403)
		return
	}
	queue := strings.TrimPrefix(m.Find(tagOperation, "printer-uri").str(), "ipp://localhost/printers/")
	switch m.Code {
	case cupsAddModifyPrinter:
		if m.Find(tagOperation, "ppd-name").str() != "everywhere" {
			answer(statusBadRequest)
			return
		}
		q := map[string]string{}
		for _, a := range m.jobGroupOf(tagPrinter) {
			q[a.Name] = a.str()
			if b, ok := a.first().(bool); ok && !b {
				q[a.Name] = "false"
			}
		}
		f.queues[queue] = q
		answer(statusOK)
	case cupsDeletePrinter:
		if f.failDeleteAfter > 0 && len(f.queues) <= f.failDeleteAfter {
			answer(statusBadRequest)
			return
		}
		if _, ok := f.queues[queue]; !ok {
			answer(statusNotFound)
			return
		}
		delete(f.queues, queue)
		answer(statusOK)
	}
}

func (m *Message) jobGroupOf(tag byte) []Attr {
	for _, g := range m.Groups {
		if g.Tag == tag {
			return g.Attrs
		}
	}
	return nil
}

// adminsOf is a CUPS client for which the fake's administrators administer the computer.
func adminsOf(f *fakeCUPSD, sock string) *CUPS {
	return &CUPS{Socket: sock, IsAdmin: func(u string) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.admins[u] }}
}

func startCUPSD(t *testing.T) (*fakeCUPSD, string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "cups.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no Unix sockets here:", err)
	}
	f := &fakeCUPSD{queues: map[string]map[string]string{}, admins: map[string]bool{"clara": true}}
	srv := &http.Server{Handler: f}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return f, sock
}

// A printer whose state the app asks for often (the program at sign-in)
// leaves no connection to cupsd open: cupsd takes only so many clients, and
// then no one on the computer can print.
func TestCUPSRequestsLeaveNoConnectionOpen(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "cups.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skip("no Unix sockets here:", err)
	}
	var mu sync.Mutex
	open := map[net.Conn]bool{}
	f := &fakeCUPSD{queues: map[string]map[string]string{}, admins: map[string]bool{"clara": true}}
	srv := &http.Server{Handler: f, ConnState: func(c net.Conn, state http.ConnState) {
		mu.Lock()
		defer mu.Unlock()
		if state == http.StateClosed || state == http.StateHijacked {
			delete(open, c)
		} else {
			open[c] = true
		}
	}}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	c := adminsOf(f, sock)
	reg := Registration{User: "clara", Port: 23456, Secret: testSecret, Queue: "NeoPBX_Fax"}
	for range 20 {
		_, _ = c.State(reg)
	}
	left := 0
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		left = len(open)
		mu.Unlock()
		if left == 0 {
			return
		}
	}
	t.Fatalf("%d connections to cupsd still open after 20 looks", left)
}

func TestCUPSGetsTheQueueOverItsSocketWithTheSecretAsThePasswordForItsAccountOnly(t *testing.T) {
	f, sock := startCUPSD(t)
	c := adminsOf(f, sock)
	reg := Registration{User: "clara", Port: 23456, Secret: testSecret}
	if st, _ := c.State(reg); st != StateMissing {
		t.Fatalf("before: %s", st)
	}
	if err := c.Add(Registration{User: reg.User, Port: reg.Port, Secret: reg.Secret, Queue: c.Pick(reg)}); err != nil {
		t.Fatal(err)
	}
	reg.Queue = "NeoPBX_Fax"
	// Her own queue's name is hers to pick again
	if c.Pick(reg) != "NeoPBX_Fax" {
		t.Fatalf("a second pick: %q", c.Pick(reg))
	}
	if reg.Queue != "NeoPBX_Fax" {
		t.Fatalf("the first account's queue is %q", reg.Queue)
	}
	q := f.queues["NeoPBX_Fax"]
	want := map[string]string{"device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "printer-info": "NeoPBX Fax",
		"requesting-user-name-allowed": "clara", "printer-is-shared": "false", "printer-error-policy": "retry-job",
		// cupsd checks the account of a job instead of believing lp -U
		"printer-op-policy": "authenticated"}
	for k, v := range want {
		if q[k] != v {
			t.Errorf("%s = %q, want %q", k, q[k], v)
		}
	}
	if f.auths[0] != "PeerCred clara" {
		t.Errorf("authenticated as %q", f.auths[0])
	}
	if st, _ := c.State(reg); st != StateReady {
		t.Fatalf("after: %s", st)
	}
	// A second account gets its own queue and its own name, and may not add one without the admin group
	bob := Registration{User: "bob", Port: 23457, Secret: testSecret}
	bob.Queue = c.Pick(bob)
	if bob.Queue != "NeoPBX_Fax_bob" {
		t.Fatalf("bob's queue is %q", bob.Queue)
	}
	if err := c.Add(bob); err != ErrNeedsAdmin {
		t.Fatalf("bob: %v", err)
	}
	f.admins["bob"] = true
	if err := c.Add(bob); err != nil {
		t.Fatal(err)
	}
	if f.queues["NeoPBX_Fax_bob"]["printer-info"] != "NeoPBX Fax (bob)" {
		t.Errorf("bob's printer is %q", f.queues["NeoPBX_Fax_bob"]["printer-info"])
	}
	if err := c.Remove(reg); err != nil || f.queues["NeoPBX_Fax"] != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := c.Remove(reg); err != nil {
		t.Fatalf("remove again: %v", err)
	}
}

// An account's queue name from before its sign-out may be another
// account's queue by its next sign-in: the account picks another name and
// never changes or removes that queue, so neither gets the other's printouts.
func TestAQueueNameAnotherAccountTookIsNeverChangedOrRemoved(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["bob"] = true
	c := adminsOf(f, sock)
	clara := &Control{Setup: c, Reg: Registration{User: "clara", Port: 23456, Secret: testSecret}, Manage: true}
	if st := clara.Apply(true, false); st.State != StateReady || clara.Reg.Queue != "NeoPBX_Fax" {
		t.Fatalf("clara in: %+v %q", st, clara.Reg.Queue)
	}
	clara.Apply(false, false)
	if clara.Reg.Queue != "NeoPBX_Fax" {
		t.Fatalf("clara keeps the name %q", clara.Reg.Queue)
	}
	bob := &Control{Setup: c, Reg: Registration{User: "bob", Port: 23457, Secret: testSecret}, Manage: true}
	if st := bob.Apply(true, false); st.State != StateReady || bob.Reg.Queue != "NeoPBX_Fax" {
		t.Fatalf("bob in: %+v %q", st, bob.Reg.Queue)
	}
	bobs := func() map[string]string { return f.queues["NeoPBX_Fax"] }
	// Clara's app at a start while she is signed out, and at her sign-in
	clara.Apply(false, false)
	if bobs() == nil {
		t.Fatal("clara's sign-out removed bob's queue")
	}
	if st := clara.Apply(true, false); st.State != StateReady || clara.Reg.Queue != "NeoPBX_Fax_clara" {
		t.Fatalf("clara in again: %+v %q", st, clara.Reg.Queue)
	}
	if bobs()["requesting-user-name-allowed"] != "bob" || !strings.Contains(bobs()["device-uri"], ":23457/") {
		t.Fatalf("bob's queue is now %v", bobs())
	}
	if q := f.queues["NeoPBX_Fax_clara"]; q["requesting-user-name-allowed"] != "clara" {
		t.Fatalf("clara's queue %v", q)
	}
	// Accounts a.b and a_b share NeoPBX_Fax_a_b: the second gets a number
	f.admins["a.b"], f.admins["a_b"] = true, true
	for _, user := range []string{"a.b", "a_b"} {
		r := Registration{User: user, Port: 23458, Secret: testSecret}
		r.Queue = c.Pick(r)
		if err := c.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	if f.queues["NeoPBX_Fax_a_b"]["requesting-user-name-allowed"] != "a.b" || f.queues["NeoPBX_Fax_a_b_2"]["requesting-user-name-allowed"] != "a_b" {
		t.Fatalf("a.b and a_b: %v %v", f.queues["NeoPBX_Fax_a_b"], f.queues["NeoPBX_Fax_a_b_2"])
	}
}

func TestCUPSQueueNames(t *testing.T) {
	if QueueName("jonas.weber@fernhill") != "NeoPBX_Fax_jonas_weber_fernhill" {
		t.Error(QueueName("jonas.weber@fernhill"))
	}
}

func TestWindowsCreatesPrinterWithAccountPermissions(t *testing.T) {
	reg := Registration{SID: "S-1-5-21-1"}
	script, err := WindowsAddScript(PrinterName, "NeoPBX Fax (clara)", "printout.pdf", reg)
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := PrinterSDDL(reg.SID)
	if err != nil {
		t.Fatal(err)
	}
	// P146a: the account's descriptor leaves the administrator no right to change the printer, so it is set
	// once, as the step's last thing, after adding or re-pointing; a printer just added whose rights could
	// not be set goes again
	last := "  try { [NeoPbxPrinterRights]::Set($name, " + PSQuote(descriptor) + ") } catch { if ($added) { Remove-Printer -Name $name -ErrorAction SilentlyContinue }; throw }\n  Write-Output 'OK'"
	if !strings.Contains(script, last) {
		t.Fatalf("the descriptor is not set last: %s", script)
	}
	// P149a: and the printer has it from the moment it is added, so a step cut off between the two never
	// leaves Windows' default, which lets every account print
	if !strings.Contains(script, "Add-Printer -Name $name -DriverName 'Microsoft Print To PDF' -PortName $port -PermissionSDDL "+PSQuote(descriptor)+"\n") {
		t.Fatalf("the printer is added without the account's descriptor: %s", script)
	}
	// Every change to an existing printer takes the administrators' rights first
	for _, change := range []string{"Get-PrintJob -PrinterName $name |", "Set-Printer -Name $name -PortName $port"} {
		i := strings.Index(script, change)
		if i < 0 || !strings.Contains(script[max(0, i-400):i], "TakeRights ") {
			t.Fatalf("%q without taking the rights first: %s", change, script)
		}
	}
}

func TestWindowsReportsRedirectedProfileBeforeCheckingFolders(t *testing.T) {
	script, err := WindowsAddScript(PrinterName, "NeoPBX Fax (clara)", `D:\other\printout.pdf`, Registration{SID: "S-1-5-21-1"})
	if err != nil {
		t.Fatal(err)
	}
	check := strings.Index(script, "if ($port -ne $expected) { throw 'profile_mismatch' }")
	if check < 0 || check > strings.Index(script, "Get-Item -LiteralPath") || !strings.Contains(script, "Write-Output 'FAILED profile_mismatch'; exit 2") {
		t.Fatal("a redirected profile must give a specific error even if the local spool folder is missing")
	}
	status := statusOf(readResult("FAILED profile_mismatch\r\n", "", 2))
	if status.State != StateFailed || status.Message != "profile_mismatch" {
		t.Fatalf("redirected profile: %+v", status)
	}
}

// psBalanced reports whether a PowerShell script's brackets pair up outside
// its quoted strings: a script that does not parse runs nothing at all.
func psBalanced(script string) error {
	var stack []rune
	pairs := map[rune]rune{')': '(', '}': '{', ']': '['}
	var quote rune
	for i, r := range script {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '(' || r == '{' || r == '[':
			stack = append(stack, r)
		case pairs[r] != 0:
			if len(stack) == 0 || stack[len(stack)-1] != pairs[r] {
				return fmt.Errorf("unpaired %q at %d: %q", r, i, script[max(0, i-60):min(len(script), i+20)])
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 || quote != 0 {
		return fmt.Errorf("%d brackets open, quote %q", len(stack), quote)
	}
	return nil
}

func TestTheWindowsScriptsParse(t *testing.T) {
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	reg := Registration{SID: "S-1-5-21-1", User: "o'brien"}
	add, err := WindowsAddScript("NeoPBX Fax", "NeoPBX Fax (o'brien)", spool, reg)
	if err != nil {
		t.Fatal(err)
	}
	remove, err := windowsRemoveScript(spool, reg)
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"add": add, "remove": remove, "list": windowsListScript} {
		if err := psBalanced(script); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyTheAccountMayPrintToItsWindowsPrinter(t *testing.T) {
	sddl, err := PrinterSDDL("S-1-5-21-1-2-3-1001")
	// The account prints and may delete its printer (SD), nothing more (P146a): besides it only the system
	// prints, which Windows needs for the printer to exist; the administrators manage it without printing
	if err != nil || !strings.Contains(sddl, "(A;;SWRCSD;;;S-1-5-21-1-2-3-1001)") || strings.Contains(sddl, ";;;WD)") ||
		!strings.Contains(sddl, "(A;;LCSWSDRCWDWO;;;SY)") || !strings.Contains(sddl, "(A;;LCSDRCWDWO;;;BA)") {
		t.Fatalf("%s %v", sddl, err)
	}
	for _, ace := range regexp.MustCompile(`\(A;([A-Z]*);([A-Z]*);;;([A-Z]+|S-[0-9-]+)\)`).FindAllStringSubmatch(sddl, -1) {
		if ace[1] == "" && strings.Contains(ace[2], "SW") && ace[3] != "S-1-5-21-1-2-3-1001" && ace[3] != "AC" && ace[3] != "SY" {
			t.Fatalf("%s may print: %s", ace[3], sddl)
		}
	}
	// The account manages the documents on its printer, so the program can take out another's print
	if !strings.Contains(sddl, "(A;OIIO;RPWPSDRC;;;S-1-5-21-1-2-3-1001)") {
		t.Fatalf("the account may not manage the documents: %s", sddl)
	}
	if _, err := PrinterSDDL("S-1-5-21; rm"); err == nil {
		t.Error("a bad identifier")
	}
	spool := `C:\Users\clara\AppData\Local\NeoPBX\fax-printer\spool\printout.pdf`
	script, err := WindowsAddScript("NeoPBX Fax", "NeoPBX Fax (o'brien)", spool, Registration{SID: "S-1-5-21-1", User: "o'brien", Port: 23456, Secret: testSecret})
	if err != nil || !strings.Contains(script, "'NeoPBX Fax (o''brien)'") || !strings.Contains(script, "-DriverName 'Microsoft Print To PDF' -PortName $port") ||
		!strings.Contains(script, "[NeoPbxPrinterRights]::Set($name, ") {
		t.Fatal(script)
	}
	remove, err := windowsRemoveScript(spool, Registration{SID: "S-1-5-21-1"})
	if err != nil {
		t.Fatal(err)
	}
	// P140: set-up only ever into the local AppData; removal also takes a printer from before, in the roaming one
	if !strings.Contains(script, "$port = SpoolOf 'S-1-5-21-1' "+PSQuote(spool)+" $false") || !strings.Contains(remove, "$port = SpoolOf 'S-1-5-21-1' "+PSQuote(spool)+" $true") ||
		!strings.Contains(script, "$parts = @('AppData', 'Local', 'NeoPBX', 'fax-printer', 'spool')") ||
		!strings.Contains(script, "  if ($port -ne $expected -and $old) {\n    $parts = @('AppData', 'Roaming', 'NeoPBX', 'fax-printer', 'spool')") {
		t.Fatalf("where the elevated step lets the printer write: %s", script)
	}
	// The port of the printer from before goes with the set-up, once no printer uses it
	if !strings.Contains(script, "$oldPort = OldPortOf 'S-1-5-21-1'") || !strings.Contains(script, "-and -not @(Get-Printer | Where-Object { $_.PortName -eq $oldPort }); $i++) {\n    try { Remove-PrinterPort -Name $oldPort") {
		t.Fatal(script)
	}
	for what, s := range map[string]string{"add": script, "remove": remove} {
		// The elevated step takes the port from the account's profile, refuses junctions, and only acts
		// when the app writes there: neither the folder the app names nor its state can steer it
		if !strings.Contains(s, `HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`) || !strings.Contains(s, "$port = SpoolOf 'S-1-5-21-1' "+PSQuote(spool)) ||
			!strings.Contains(s, "[IO.FileAttributes]::ReparsePoint") || !strings.Contains(s, "if ($port -ne $expected) { throw") {
			t.Fatalf("%s: %s", what, s)
		}
		// It makes no folder: the account's own process does, before elevating
		if strings.Contains(s, "New-Item") || strings.Contains(s, "CreateDirectory") {
			t.Fatalf("%s makes a folder elevated", what)
		}
	}
	// A name the account's state file holds is not the elevated step's to give
	if spoofed, _ := WindowsAddScript("Office printer", "NeoPBX Fax (o'brien)", spool, Registration{SID: "S-1-5-21-1"}); !strings.Contains(spoofed,
		"if ($name -ne 'NeoPBX Fax' -and $name -ne $alt) { $name = 'NeoPBX Fax' }") {
		t.Fatal(spoofed)
	}
	// Another account's printer of the same name is never replaced: the account's gets the other name,
	// and when that is taken too the step stops with a code the app says in the person's words
	if !strings.Contains(script, "if (Get-Printer -Name $name -ErrorAction SilentlyContinue) { $name = $alt }") ||
		!strings.Contains(script, "if (Get-Printer -Name $name -ErrorAction SilentlyContinue) { throw 'name_taken' }") {
		t.Fatal(script)
	}
	// The account's printer is found by its own ports, whatever its descriptor (P146b): repaired in place
	// with the queue kept, never removed and added again; other accounts' prints in it go
	if !strings.Contains(script, "($_.PortName -eq $port -or $_.PortName -eq $oldPort)") || strings.Contains(script, "Remove-Printer -Name $name }") ||
		!strings.Contains(script, "Where-Object { $_.UserName -ne $user } | Remove-PrintJob") {
		t.Fatal(script)
	}
	// Removal goes by the account's ports, never by a name, also for a printer others may print to (P146b (4))
	if !strings.Contains(remove, "($_.PortName -eq $port -or $_.PortName -eq $oldPort)") || strings.Contains(remove, "IsAccounts $p.Name") ||
		strings.Contains(remove, "Get-Printer -Name") {
		t.Fatal(remove)
	}
	// #1722 A3: every elevated step, removal too, tries the old port again once nothing uses it
	if !strings.Contains(remove, "$oldPort = OldPortOf 'S-1-5-21-1'") || !strings.Contains(remove, "-and -not @(Get-Printer | Where-Object { $_.PortName -eq $oldPort }); $i++) {\n    try { Remove-PrinterPort -Name $oldPort") {
		t.Fatalf("the removal leaves the old port: %s", remove)
	}
	// #1722 A6: the step takes only a NeoPBX Fax printer, and an inherit-only ACE of the account does not make
	// a printer on a redirected AppData's file the account's
	if !strings.Contains(script, "$own = @(Get-Printer | Where-Object { $_.Name -like 'NeoPBX Fax*' -and ") ||
		!strings.Contains(script, "$own = @(Get-Printer -Full | Where-Object { $_.Name -like 'NeoPBX Fax*' -and ") ||
		!strings.Contains(script, "[int]$_.AceType -eq 0 -and ([int]$_.AceFlags -band 8) -eq 0 }") {
		t.Fatalf("the step's choice of printer: %s", script)
	}
	if !strings.Contains(remove, "    TakeRights $p.Name\n    Remove-Printer -Name $p.Name") {
		t.Fatalf("the elevated removal does not take the rights it needs first: %s", remove)
	}
	// P140b, P146b: the account's printer is pointed at the local folder in place, never deleted and added
	// again; one on a redirected AppData's file only when its descriptor is the account's
	repoint := "    $name = $own.Name\n    TakeRights $name\n" +
		"    Get-PrintJob -PrinterName $name | Where-Object { $_.UserName -ne $user } | Remove-PrintJob\n" +
		"    if ($own.PortName -ne $port) {\n      if (-not (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $port }\n" +
		"      Set-Printer -Name $name -PortName $port\n    }"
	if !strings.Contains(script, repoint) || !strings.Contains(script, "| Where-Object { IsAccounts $_.Name 'S-1-5-21-1' }) | Select-Object -First 1 }") ||
		!strings.Contains(script, "$_.PortName -like '*\\NeoPBX\\fax-printer\\spool\\printout.pdf' }") ||
		!strings.Contains(script, "$_.PortName -notlike '*\\AppData\\Local\\NeoPBX\\fax-printer\\spool\\printout.pdf'") {
		t.Fatalf("the repair: %s", script)
	}
	// A descriptor that cannot be read, or that lets another account print, is not the account's
	if !strings.Contains(script, "} catch { return $false }") || !strings.Contains(script, "@($sid, 'S-1-5-18', 'S-1-15-2-1', 'S-1-5-32-544') -notcontains $_.SecurityIdentifier.Value") {
		t.Fatalf("the descriptor check: %s", script)
	}
	// A printer the step repairs is never removed: only one it just added whose rights could not be set
	if strings.Count(script, "Remove-Printer -Name") != 1 || !strings.Contains(script, "if ($added) { Remove-Printer -Name $name") {
		t.Fatalf("a repaired printer could be removed: %s", script)
	}
	if _, err := windowsRemoveScript(spool, Registration{SID: "S-1-5; rm"}); err == nil {
		t.Error("a bad identifier for removal")
	}
}

func TestTheAppDecidesWhetherThePrinterIsInTheSystem(t *testing.T) {
	f, sock := startCUPSD(t)
	var told []bool
	c := &Control{Setup: adminsOf(f, sock), Reg: Registration{User: "clara", Port: 23456, Secret: testSecret}, Manage: true,
		OnRegistered: func(in bool, queue string) error {
			told = append(told, in)
			if queue != "NeoPBX_Fax" {
				t.Errorf("told the queue %q", queue)
			}
			return nil
		}}
	if st := c.Apply(true, false); st.State != StateReady || st.Name != PrinterName {
		t.Fatalf("in: %+v", st)
	}
	if st := c.Apply(false, false); st.State != StateOff {
		t.Fatalf("out: %+v", st)
	}
	if len(told) != 2 || !told[0] || told[1] {
		t.Fatalf("told %v", told)
	}
	none := &Control{Setup: &CUPS{}, Manage: true}
	if st := none.Apply(true, false); st.State != StateNoSpooler {
		t.Fatalf("no CUPS: %+v", st)
	}
}

func TestPowerShellGetsItsScriptAsUTF16Base64(t *testing.T) {
	// "$a" in UTF-16LE is 24 00 61 00
	if got := encodedCommand("$a"); got != "JABhAA==" {
		t.Fatal(got)
	}
}

func TestSpooledPrintoutKeepsAcceptanceTimeBeforeRendering(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	events, done := jobs.Subscribe()
	defer done()
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	started := make(chan struct{})
	resume := make(chan struct{})
	first := true
	spool := &Spool{File: filepath.Join(dir, "printout.pdf"), Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			if first {
				first = false
				close(started)
				<-resume
			}
			file := filepath.Join(out, "page-0000.png")
			return []string{file}, os.WriteFile(file, page, 0o600)
		}}
	stop := make(chan struct{})
	defer close(stop)
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	go spool.Run(stop)
	write := func() {
		t.Helper()
		if err := os.WriteFile(spool.File, []byte("%PDF"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first document not taken")
	}
	before := time.Now()
	write()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(spool.File); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second document not taken")
		}
	}
	time.Sleep(10 * time.Millisecond)
	signedIn := time.Now()
	release()
	for range 2 {
		select {
		case <-events:
		case <-time.After(10 * time.Second):
			t.Fatal("missing printout")
		}
	}
	list := jobs.List()
	if len(list) != 2 || list[1].Received.Before(before) || !list[1].Received.Before(signedIn) {
		t.Fatalf("expected two printouts accepted before sign-in, got %+v", list)
	}
}

func TestASpooledPDFBecomesAPrintoutAndLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	ev, done := jobs.Subscribe()
	defer done()
	page := pngPage(t, framedPage(8.27, 11.69, SpoolDPI, 1))
	sp := &Spool{File: filepath.Join(dir, "printout.pdf"), Dir: filepath.Join(dir, "taken"), Jobs: jobs,
		Render: func(pdf, out string) ([]string, error) {
			f := filepath.Join(out, "page-0000.png")
			return []string{f}, os.WriteFile(f, page, 0o600)
		}}
	// A printout and its pages that a program which ended while drawing left behind
	if err := os.MkdirAll(filepath.Join(sp.Dir, "printout-1-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"printout-1-1.pdf", filepath.Join("printout-1-1", "page-0000.png")} {
		if err := os.WriteFile(filepath.Join(sp.Dir, f), []byte("left"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stop := make(chan struct{})
	defer close(stop)
	go sp.Run(stop)
	if err := os.WriteFile(sp.File, []byte("%PDF-1.4 the spooler's printout"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-ev:
		if e.Type != "printouts" {
			t.Fatalf("event %+v", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no printout")
	}
	list := jobs.List()
	if len(list) != 1 || len(list[0].Pages) != 1 || list[0].Pages[0].Width != document.FaxWidth {
		t.Fatalf("%d printouts", len(list))
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	deeper, _ := filepath.Glob(filepath.Join(dir, "*", "*", "*"))
	left = append(left, deeper...)
	if _, err := os.Stat(sp.File); !os.IsNotExist(err) || len(left) != 0 {
		t.Fatalf("left behind: %v %v", err, left)
	}
}

func pngPage(t *testing.T, p testPage) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, p.width, p.height))
	for y := 0; y < p.height; y++ {
		for x := 0; x < p.width; x++ {
			img.Pix[y*img.Stride+x] = p.at(x, y)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The queue's address gets a new secret each time it goes into CUPS; at
// sign-out the secret is gone from the printer, its state and its server.
func TestTheSecretIsNewEachTimeTheQueueGoesInAndGoneWhenItIsOut(t *testing.T) {
	f, sock := startCUPSD(t)
	s, _ := startServer(t, 10<<20)
	s.SetSecret("")
	kept := testSecret
	var made []string
	c := &Control{Setup: adminsOf(f, sock), Reg: Registration{User: "clara", Port: 23456}, Manage: true,
		Fresh: func() string {
			secret := NewSecret()
			made = append(made, secret)
			return secret
		},
		SetSecret: func(secret string) { kept = secret; s.SetSecret(secret) }}
	doc := request(opPrintJob, []Attr{aName("job-name", "Offer")}, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	basic := func(secret string) map[string]string {
		return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("fax:"+secret))}
	}
	if res := post(t, s, "/ipp/print", doc, basic("")); res.StatusCode != 401 {
		t.Fatalf("an empty password before the printer is in: %d", res.StatusCode)
	}
	for round := range 2 {
		if st := c.Apply(true, false); st.State != StateReady {
			t.Fatalf("round %d: %+v", round, st)
		}
		if len(made) != round+1 || f.queues["NeoPBX_Fax"]["device-uri"] != "ipp://fax:"+kept+"@127.0.0.1:23456/ipp/print" {
			t.Fatalf("round %d: %d secrets, the queue has %q", round, len(made), f.queues["NeoPBX_Fax"]["device-uri"])
		}
		if res := post(t, s, "/ipp/print", doc, basic(kept)); res.StatusCode != 200 {
			t.Fatalf("round %d: the queue's secret: %d", round, res.StatusCode)
		}
		// Already in: the secret stays
		c.Apply(true, false)
		if len(made) != round+1 {
			t.Fatalf("round %d: a new secret for a queue that is there", round)
		}
		old := kept
		if st := c.Apply(false, false); st.State != StateOff || kept != "" || c.Reg.Secret != "" {
			t.Fatalf("round %d: out %+v, kept %q", round, st, kept)
		}
		for _, secret := range []string{old, ""} {
			if res := post(t, s, "/ipp/print", doc, basic(secret)); res.StatusCode != 401 {
				t.Fatalf("round %d: a job with %q after sign-out: %d", round, secret, res.StatusCode)
			}
		}
	}
	if made[0] == made[1] {
		t.Fatal("the same secret twice")
	}
}

// fakeSetup is a system whose printer the account may add but not remove.
type fakeSetup struct {
	in, mayRemove bool
	asAdmin       int
}

func (f *fakeSetup) Pick(Registration) string        { return PrinterName }
func (f *fakeSetup) Taken(Registration) bool         { return false }
func (f *fakeSetup) DisplayName(Registration) string { return PrinterName }
func (f *fakeSetup) State(Registration) (string, error) {
	if f.in {
		return StateReady, nil
	}
	return StateMissing, nil
}
func (f *fakeSetup) Add(Registration) error        { f.in = true; return nil }
func (f *fakeSetup) AddAsAdmin(Registration) error { f.in = true; return nil }
func (f *fakeSetup) Remove(Registration) error {
	if !f.mayRemove {
		return ErrNeedsAdmin
	}
	f.in = false
	return nil
}
func (f *fakeSetup) RemoveAsAdmin(Registration) error { f.asAdmin++; f.in = false; return nil }

// A printer the account may not remove is never reported as off: the app
// hears it is stuck, and the admin prompt takes it out.
func TestAPrinterThatCannotBeRemovedIsSaidToBeStuck(t *testing.T) {
	f := &fakeSetup{}
	var told []bool
	c := &Control{Setup: f, Manage: true, OnRegistered: func(in bool, _ string) error { told = append(told, in); return nil }}
	c.Apply(true, false)
	st := c.Apply(false, false)
	if st.State != StateStuck || st.Name != PrinterName || !f.in || len(told) != 1 {
		t.Fatalf("refused removal: %+v, in %v, told %v", st, f.in, told)
	}
	if st := c.Apply(false, true); st.State != StateOff || f.in || f.asAdmin != 1 || len(told) != 2 || told[1] {
		t.Fatalf("removal as admin: %+v, in %v, told %v", st, f.in, told)
	}
}

// fakeSpooler holds jobs as Windows' spooler holds the fax printer's: a
// released job is written into the one file, over whatever is there.
type fakeSpooler struct {
	mu          sync.Mutex
	submitted   map[uint32]time.Time
	snapshotErr error
	file        string
	jobs        []uint32
	content     map[uint32]string
	// linger keeps a written job in the queue, paused again, until Done
	// takes it out, as Windows keeps a restarted job a while
	linger bool
	// stays keeps a job in the queue also after Done, as a job Windows is
	// slow to delete
	stays bool
	done  map[uint32]bool
	// slow writes a job in two parts, as a restarted job is written
	slow    bool
	printed map[uint32]bool
	// holds counts the calls that hold the queue
	holds int
	// removed is how many prints of another account the queue took out
	removed int
}

func (f *fakeSpooler) Removed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.removed
	f.removed = 0
	return n
}

func (f *fakeSpooler) Printed(id uint32) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.printed[id], nil
}

func (f *fakeSpooler) Done(id uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.done == nil {
		f.done = map[uint32]bool{}
	}
	f.done[id] = true
	for i, j := range f.jobs {
		if f.stays {
			break
		}
		if j == id {
			f.jobs = append(f.jobs[:i:i], f.jobs[i+1:]...)
		}
	}
	return nil
}

func (f *fakeSpooler) Hold(uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holds++
	return nil
}

func (f *fakeSpooler) held() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.holds
}

func (f *fakeSpooler) HoldAll() error { return nil }

func (f *fakeSpooler) Snapshot() (map[uint32]time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entries := make(map[uint32]time.Time)
	for id := range f.content {
		entries[id] = f.submitted[id]
	}
	return entries, f.snapshotErr
}

func (f *fakeSpooler) Waiting() ([]uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint32(nil), f.jobs...), nil
}

func (f *fakeSpooler) Has(id uint32) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.content[id] != "", nil
}

func (f *fakeSpooler) Release(id uint32) error {
	f.mu.Lock()
	for i, j := range f.jobs {
		if j == id {
			f.jobs = append(f.jobs[:i:i], f.jobs[i+1:]...)
		}
	}
	f.mu.Unlock()
	go func() {
		time.Sleep(30 * time.Millisecond)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.slow {
			half := len(f.content[id]) / 2
			_ = os.WriteFile(f.file, []byte(f.content[id][:half]), 0o600)
			f.mu.Unlock()
			time.Sleep(60 * time.Millisecond)
			f.mu.Lock()
			if w, err := os.OpenFile(f.file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
				_, _ = w.WriteString(f.content[id][half:])
				_ = w.Close()
			}
		} else {
			_ = os.WriteFile(f.file, []byte(f.content[id]), 0o600)
		}
		if f.printed == nil {
			f.printed = map[uint32]bool{}
		}
		f.printed[id] = true
		if f.linger && (!f.done[id] || f.stays) {
			f.jobs = append(f.jobs, id)
			return
		}
		delete(f.content, id)
	}()
	return nil
}

// Three documents printed in a row while the app was closed come out as
// three printouts, in the order they were printed (#1115).
func TestThreePrintoutsInARowAreThreePrintouts(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(8.27, 11.69, SpoolDPI, 1))
	var mu sync.Mutex
	var drawn []string
	jobs := NewJobs()
	ev, done := jobs.Subscribe()
	defer done()
	file := filepath.Join(dir, "spool", "printout.pdf")
	q := &fakeSpooler{file: file, jobs: []uint32{7, 8, 9}, content: map[uint32]string{7: "%PDF first", 8: "%PDF second", 9: "%PDF third"}}
	sp := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: q, Tick: 5 * time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			b, _ := os.ReadFile(pdf)
			mu.Lock()
			drawn = append(drawn, string(b))
			mu.Unlock()
			f := filepath.Join(out, "page-0000.png")
			return []string{f}, os.WriteFile(f, page, 0o600)
		}}
	stop, ended := make(chan struct{}), make(chan struct{})
	go func() { sp.Run(stop); close(ended) }()
	for range 3 {
		select {
		case <-ev:
		case <-time.After(10 * time.Second):
			t.Fatalf("%d printouts", len(jobs.List()))
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(jobs.List()) != 3 || strings.Join(drawn, ",") != "%PDF first,%PDF second,%PDF third" {
		t.Fatalf("%d printouts, drawn %q", len(jobs.List()), drawn)
	}
	// Between jobs the spooler finds no folder to write into and keeps what
	// is printed, even if the program is gone without a word (a crash)
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatalf("the spool folder is there while no job is released: %v", err)
	}
	// The printer's set-up makes the folder: it stays while Windows adds the port, and goes once set up
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(filepath.Dir(file)); err != nil {
		t.Fatalf("the folder went during the set-up: %v", err)
	}
	sp.Tidy()
	deadline := time.Now().Add(2 * time.Second)
	for _, err := os.Stat(filepath.Dir(file)); err == nil && time.Now().Before(deadline); _, err = os.Stat(filepath.Dir(file)) {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatalf("the folder stayed after the set-up: %v", err)
	}
	close(stop)
	<-ended
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Fatalf("the spool folder is still there: %v", err)
	}
}

// retryingSpooler retries jobs that failed while the spool folder was away
// as soon as it is back, one after the other into the one file, unless
// they are held.
type retryingSpooler struct {
	*fakeSpooler
	held bool
}

func (r *retryingSpooler) HoldAll() error {
	r.mu.Lock()
	r.held = true
	r.mu.Unlock()
	return nil
}

func (r *retryingSpooler) retry(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(time.Millisecond):
		}
		r.mu.Lock()
		if _, err := os.Stat(filepath.Dir(r.file)); err == nil && !r.held {
			for _, id := range r.jobs {
				_ = os.WriteFile(r.file, []byte(r.content[id]), 0o600)
				delete(r.content, id)
			}
			r.jobs = nil
		}
		r.mu.Unlock()
	}
}

// Two documents printed while the app was closed failed to be written (no
// spool folder): when the spool starts they are held before the folder is
// back, and come out as two printouts.
func TestJobsPrintedWhileTheAppWasClosedComeOutOneByOne(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	jobs := NewJobs()
	ev, done := jobs.Subscribe()
	defer done()
	file := filepath.Join(dir, "spool", "printout.pdf")
	q := &retryingSpooler{fakeSpooler: &fakeSpooler{file: file, jobs: []uint32{3, 4}, content: map[uint32]string{3: "%PDF one", 4: "%PDF two"}}}
	stop := make(chan struct{})
	defer close(stop)
	go q.retry(stop)
	var drawn []string
	sp := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: q, Tick: 5 * time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			data, err := os.ReadFile(pdf)
			if err != nil {
				return nil, err
			}
			drawn = append(drawn, string(data))
			f := filepath.Join(out, "page-0000.png")
			return []string{f}, os.WriteFile(f, page, 0o600)
		}}
	go sp.Run(stop)
	for range 2 {
		select {
		case <-ev:
		case <-time.After(5 * time.Second):
			t.Fatalf("%d printouts of 2", len(jobs.List()))
		}
	}
	if len(jobs.List()) != 2 || strings.Join(drawn, ",") != "%PDF one,%PDF two" {
		t.Fatalf("%d printouts, drawn %q", len(jobs.List()), drawn)
	}
}

// The spooler may keep a job a while after its printout was written: the
// spool takes it out of the queue and never lets it print twice.
func TestAPrintoutIsTakenOnceEvenIfTheSpoolerKeepsItsJob(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(8.27, 11.69, SpoolDPI, 1))
	var mu sync.Mutex
	var drawn []string
	jobs := NewJobs()
	file := filepath.Join(dir, "spool", "printout.pdf")
	q := &fakeSpooler{file: file, jobs: []uint32{1, 2}, content: map[uint32]string{1: "%PDF one", 2: "%PDF two"}, linger: true, stays: true, slow: true}
	sp := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: q, Tick: 5 * time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			b, _ := os.ReadFile(pdf)
			mu.Lock()
			drawn = append(drawn, string(b))
			mu.Unlock()
			f := filepath.Join(out, "page-0000.png")
			return []string{f}, os.WriteFile(f, page, 0o600)
		}}
	stop := make(chan struct{})
	defer close(stop)
	go sp.Run(stop)
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(drawn) }
	for deadline := time.Now().Add(20 * time.Second); count() < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	// Time for a second release of a kept job to show
	time.Sleep(time.Second)
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(drawn, ",") != "%PDF one,%PDF two" {
		t.Fatalf("drawn %q", drawn)
	}
}

// What waits in the account's queue at the program's start: the app
// offers it with how many and since when.
func TestTheProgramKnowsWhatWaitsInItsQueue(t *testing.T) {
	f, sock := startCUPSD(t)
	f.jobs = map[string][]int32{"NeoPBX_Fax": {1796900000, 1796800000}, "NeoPBX_Fax_bob": {1796700000}}
	c := &CUPS{Socket: sock}
	n, since, err := c.Waiting(Registration{User: "clara", Queue: "NeoPBX_Fax"})
	if err != nil || n != 2 || since.Unix() != 1796800000 {
		t.Fatalf("%d since %v: %v", n, since, err)
	}
	if n, _, _ := c.Waiting(Registration{User: "clara"}); n != 0 {
		t.Fatalf("no queue: %d", n)
	}
}

// At sign-in, with no app yet: Windows' jobs stay held in the spooler,
// the app is opened, and the jobs print once it is there.
func TestWindowsJobsWaitInTheSpoolerUntilAnAppIsThere(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(8.27, 11.69, SpoolDPI, 1))
	jobs := NewJobs()
	file := filepath.Join(dir, "spool", "printout.pdf")
	q := &fakeSpooler{file: file, jobs: []uint32{5}, content: map[uint32]string{5: "%PDF waited"}}
	var mu sync.Mutex
	ready, knocks := false, 0
	sp := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: q, Tick: 5 * time.Millisecond,
		Ready: func() bool { mu.Lock(); defer mu.Unlock(); return ready },
		Knock: func() bool { mu.Lock(); knocks++; mu.Unlock(); return true },
		Render: func(pdf, out string) ([]string, error) {
			f := filepath.Join(out, "page-0000.png")
			return []string{f}, os.WriteFile(f, page, 0o600)
		}}
	stop := make(chan struct{})
	defer close(stop)
	go sp.Run(stop)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	if knocks == 0 || len(jobs.List()) != 0 || len(q.jobs) != 1 {
		t.Fatalf("without an app: %d knocks, %d printouts, %d held", knocks, len(jobs.List()), len(q.jobs))
	}
	ready = true
	mu.Unlock()
	for deadline := time.Now().Add(5 * time.Second); len(jobs.List()) == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if len(jobs.List()) != 1 {
		t.Fatal("the job did not print once the app was there")
	}
}

func TestWindowsWakesTheAppIfItLeftWhileTheSpoolerWasWriting(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "spool", "printout.pdf")
	queue := &fakeSpooler{file: file, jobs: []uint32{11}, content: map[uint32]string{11: "%PDF"}}
	woke, rendered := make(chan struct{}), make(chan struct{})
	spool := &Spool{Queue: queue, Jobs: NewJobs(), File: file, Dir: filepath.Join(dir, "taken"), Tick: time.Millisecond,
		Ready: func() bool {
			queue.mu.Lock()
			defer queue.mu.Unlock()
			return len(queue.jobs) != 0
		},
		Knock: func() bool { closeOnce(woke); return true },
		Render: func(string, string) ([]string, error) {
			close(rendered)
			return nil, ErrSpoolTooManyPages
		}}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	select {
	case <-woke:
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	case <-rendered:
		t.Fatal("converted a file after the app disconnected without waking it")
	case <-time.After(5 * time.Second):
		t.Fatal("a released job did not wake the app")
	}
}

// A file that waits for the app at sign-in keeps every other job held, so
// none writes over it.
func TestWindowsHoldsNewPrintsWhileAFileWaitsForTheApp(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "spool", "printout.pdf")
	if err := os.Mkdir(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF waits"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Released by the program for one of the account's jobs: a file nobody released is deleted (P149a)
	if err := os.WriteFile(filepath.Join(dir, "released"), []byte(fmt.Sprintf("%d %d", 4, time.Now().UnixNano())), 0o600); err != nil {
		t.Fatal(err)
	}
	queue := &fakeSpooler{file: file}
	knocked := make(chan struct{})
	spool := &Spool{Queue: queue, Jobs: NewJobs(), File: file, Dir: filepath.Join(dir, "taken"), Tick: time.Millisecond,
		Ready: func() bool { return false }, Knock: func() bool { closeOnce(knocked); return true },
		Render: func(string, string) ([]string, error) { return nil, ErrSpoolTooManyPages }}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	<-knocked
	before := queue.held()
	time.Sleep(200 * time.Millisecond)
	if holds := queue.held() - before; holds < 10 {
		t.Fatalf("%d holds in 200 ms while the file waited for the app", holds)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the file went without an app: %v", err)
	}
}

func TestUndatedCUPSJobCannotMeanEmpty(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.jobs = map[string][]int32{"NeoPBX_Fax": {0}}
	control := Control{Setup: adminsOf(queues, socket), Reg: Registration{User: "clara", Queue: "NeoPBX_Fax"}}
	if got := control.Waiting(); got != nil {
		t.Fatalf("reported a known queue without an oldest time: %+v", got)
	}
}

func TestSwitchOffRemovesEveryQueueForTheAccount(t *testing.T) {
	for _, saved := range []string{"NeoPBX_Fax", "NeoPBX_Fax_missing", ""} {
		queues, socket := startCUPSD(t)
		for name, port := range map[string]string{"NeoPBX_Fax": "23456", "NeoPBX_Fax_clara": "23457"} {
			queues.queues[name] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:" + port + "/ipp/print"}
		}
		queues.queues["NeoPBX_Fax_bob"] = map[string]string{"requesting-user-name-allowed": "bob", "device-uri": "ipp://127.0.0.1:23458/ipp/print", "job-hold-until-default": "indefinite"}
		registered := true
		secret := testSecret
		cups := adminsOf(queues, socket)
		control := Control{Setup: cups, Manage: true, Reg: Registration{User: "clara", Queue: saved, Secret: secret},
			OnRegistered: func(in bool, _ string) error { registered = in; return nil }, SetSecret: func(value string) { secret = value }}
		queues.failDeleteAfter = 2
		if got := control.Apply(false, true); got.State != StateStuck || !registered || secret != testSecret {
			t.Errorf("saved %q: partial removal reported %s, registered %t, retained %t", saved, got.State, registered, secret == testSecret)
		}
		queues.mu.Lock()
		queues.failDeleteAfter = 0
		queues.mu.Unlock()
		if got := control.Apply(false, true); got.State != StateOff || registered || secret != "" {
			t.Errorf("saved %q: retry reported %s, registered %t", saved, got.State, registered)
		}
		remaining, err := cups.Queues("clara")
		if err != nil || len(remaining) != 1 || !remaining[0].For("bob") {
			t.Errorf("saved %q: wrong queues left: %v, %v", saved, remaining, err)
		}
	}
}

// closeOnce closes a channel unless it is closed.
func closeOnce(c chan struct{}) {
	select {
	case <-c:
	default:
		close(c)
	}
}
