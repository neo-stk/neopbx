package faxprinter

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

// Windows puts the printer on Windows' own "Microsoft Print To PDF"
// driver, with no driver to download, writing each printout as a PDF into
// a file in the account's own folder (a local port named by that file),
// and lets only the account print to it (its security descriptor). The
// program takes the file and has Windows' own PDF renderer draw the pages
// (spool_windows.go).
//
// Windows' IPP class driver (Add-Printer -IppURL against the IPP printer
// of this program) was the first choice: Windows adds the printer and
// renders a printout, but its IPP port reads the printer's attributes and
// never sends the job, with nothing in the print logs (tried on the
// GitHub Windows runners, see docs/desktop-fax.md).
//
// Windows adds local printers only for administrators: the one action
// asks for elevation (UAC) once. PowerShell gets its scripts as an encoded
// command (reading a script from standard input it runs it line by line
// and leaves blocks of several lines unfinished).
type Windows struct {
	// Spool is the file the printer writes printouts to now.
	Spool string
	// Target is the spool file in the local AppData (P140): when the printer
	// still writes into the earlier folder, an administrator's step points it
	// there (P140b). "" or Spool when there is nothing to move.
	Target string

	// lister and runner stand in for PowerShell in the tests: the printer
	// list, and running a script with the account's rights or elevated
	lister func() []winPrinter
	runner func(script string, admin bool) error
	// descriptor stands in for reading a printer's access list
	descriptor func(name string) (string, error)
	// deleter stands in for deleting a printer with the account's rights
	deleter func(name, sid string) error
}

// MovePending reports a printer that still writes into the earlier folder.
func (w Windows) MovePending() bool {
	return w.Target != "" && !strings.EqualFold(w.Target, w.Spool)
}

// Moved is the set-up once the printer writes into the local folder.
func (w Windows) Moved() Setup {
	return Windows{Spool: w.target(), lister: w.lister, runner: w.runner, descriptor: w.descriptor}
}

// target is the spool file a set-up points the printer at: the local one,
// also while the printer still writes into the earlier folder. The
// elevated step accepts no other (P140).
func (w Windows) target() string {
	if w.Target != "" {
		return w.Target
	}
	return w.Spool
}

// OnTarget reports a pending move that happened elsewhere (an
// administrator's step for the account, its app in another session): the
// account's printer already writes into the local file.
func (w Windows) OnTarget(r Registration) bool {
	return w.MovePending() && Windows{Spool: w.Target}.mine(w.rows(), r) != nil
}

// Move points the account's printer at the local folder, with the
// account's own rights or, with admin, in the elevated step (asking once).
// The printer itself stays, with its queue and whatever waits in it.
func (w Windows) Move(r Registration, admin bool) error {
	to := Windows{Spool: w.Target, lister: w.lister, runner: w.runner, descriptor: w.descriptor}
	to.prepare(r)
	script, err := to.addScript(r)
	if err != nil {
		return err
	}
	if err := w.runScript(script, admin); err != nil {
		return err
	}
	if to.mine(to.rows(), r) == nil {
		return errors.New("faxprinter: the printer did not move")
	}
	return nil
}

// runScript runs a set-up script with the account's rights, or elevated
// (asking once) with admin.
func (w Windows) runScript(script string, admin bool) error {
	if w.runner != nil {
		return w.runner(script, admin)
	}
	if admin {
		return elevated(script)
	}
	return readResult(powershell(script, 2*time.Minute))
}

// rows is the printer list.
func (w Windows) rows() []winPrinter {
	if w.lister != nil {
		return w.lister()
	}
	return listPrinters()
}

// own finds the account's printer: on its spool file, or on the local one
// when a move is pending and was made elsewhere.
func (w Windows) own(rows []winPrinter, r Registration) *winPrinter {
	if p := w.mine(rows, r); p != nil {
		return p
	}
	if w.MovePending() {
		return Windows{Spool: w.Target}.mine(rows, r)
	}
	return nil
}

// PSQuote quotes a string for PowerShell.
func PSQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

var sidRE = regexp.MustCompile(`^S-1-[0-9-]+$`)

// PrinterSDDL is the security descriptor of the account's printer
// (P146a): the account prints to it (SW, PRINTER_ACCESS_USE), and so does
// the system, without which Windows does not create the printer. The
// account may manage every document on it (an inheriting ACE for documents
// with RP, JOB_ACCESS_ADMINISTER), so the program can take out the
// system's print. The administrators keep only the rights to read and
// change the descriptor and to manage documents (LC, SD, WD, WO without
// SW): Windows' own tools refuse them, and the program's elevated steps
// add full rights for them first (TakeRights). The account may also
// delete the printer (SD), so turning the printer off, signing out and
// uninstalling take it out without an administrator; it may not change
// it. App containers of the account (AC) print with it, as Windows'
// default descriptor lets them.
func PrinterSDDL(sid string) (string, error) {
	if !sidRE.MatchString(sid) {
		return "", errors.New("faxprinter: not a security identifier")
	}
	return "O:BAG:SYD:" +
		"(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)" +
		"(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)" +
		"(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)" +
		"(A;;SWRCSD;;;" + sid + ")(A;CIIO;GX;;;" + sid + ")(A;OIIO;RPWPSDRC;;;" + sid + ")" +
		"(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)", nil
}

// The account's spool file as the elevated step finds it: from the
// account's profile in the machine's registry (ProfileList, by the SID of
// the account's token), not from a folder or a file the account names.
// Nothing on the way from the profile may be a reparse point, so a
// junction the account placed cannot lead the elevated step elsewhere.
var windowsSpoolOfAccount = []string{
	"function ProfileOf($sid) {",
	"  $key = 'HKLM:\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\ProfileList\\' + $sid",
	"  (Get-ItemProperty -LiteralPath $key -ErrorAction Stop).ProfileImagePath",
	"}",
	// The port of a printer set up before the spool moved to the local AppData (P140): only ever removed
	"function OldPortOf($sid) {",
	`  Join-Path (ProfileOf $sid) 'AppData\Roaming\NeoPBX\fax-printer\spool\printout.pdf'`,
	"}",
	// $old: a printer set up under the roaming AppData may be removed too, never set up there again
	"function SpoolOf($sid, $expected, $old) {",
	"  $profile = ProfileOf $sid",
	"  $parts = @('AppData', 'Local', 'NeoPBX', 'fax-printer', 'spool')",
	`  $port = Join-Path (Join-Path $profile ($parts -join '\')) 'printout.pdf'`,
	"  if ($port -ne $expected -and $old) {",
	"    $parts = @('AppData', 'Roaming', 'NeoPBX', 'fax-printer', 'spool')",
	`    $port = Join-Path (Join-Path $profile ($parts -join '\')) 'printout.pdf'`,
	"  }",
	"  if ($port -ne $expected) { throw 'profile_mismatch' }",
	"  $path = $profile",
	"  foreach ($part in $parts) {",
	"    $path = Join-Path $path $part",
	"    $item = Get-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue",
	"    if (-not $item -or -not $item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw ('not a plain folder of the account: ' + $path) }",
	"  }",
	"  $port",
	"}",
	// Whether a printer's descriptor is the account's: it gives the account print (0x8) and delete
	// (0x10000) rights directly, and no other account the print right. Besides the account only the
	// system, the account's app containers (AC) and the administrators (whom an interrupted elevated
	// step leaves with full rights, TakeRights) may print. A printer whose descriptor cannot be read is
	// not the account's. Windows writes a descriptor's rights in its own order, so the ACEs are read,
	// not matched as text (as numbers: -band on AceFlags, an enum of bytes, fails with "Specified cast
	// is not valid"; AccessAllowed is 0, InheritOnly 8)
	"function IsAccounts($name, $sid) {",
	"  try { $sd = New-Object System.Security.AccessControl.RawSecurityDescriptor([NeoPbxPrinterRights]::Get($name)) } catch { return $false }",
	"  $direct = @($sd.DiscretionaryAcl | Where-Object { [int]$_.AceType -eq 0 -and ([int]$_.AceFlags -band 8) -eq 0 })",
	"  $others = @($direct | Where-Object { ([int64]$_.AccessMask -band 0x8) -ne 0 -and @($sid, 'S-1-5-18', 'S-1-15-2-1', 'S-1-5-32-544') -notcontains $_.SecurityIdentifier.Value -and $_.SecurityIdentifier.Value -notmatch '^S-1-15-[23]-' })",
	"  $others.Count -eq 0 -and @($direct | Where-Object { $_.SecurityIdentifier.Value -eq $sid -and ([int64]$_.AccessMask -band 0x10008) -eq 0x10008 }).Count -gt 0",
	"}",
	// The account's descriptor leaves administrators no right but to read and change it (P146a): an
	// elevated step on such a printer first adds full rights for the administrators to it, and sets the
	// account's descriptor again as its last step
	"function TakeRights($name) {",
	"  [NeoPbxPrinterRights]::Set($name, [NeoPbxPrinterRights]::Get($name) + '(A;;LCSWSDRCWDWO;;;BA)')",
	"}",
}

// printerRights reads and writes a printer's access list by its name
// (advapi32's named security info, SE_PRINTER), which needs only the
// rights to read and to change it: what the account's descriptor leaves
// the administrators (Get-Printer -Full shows no descriptor then, and
// Set-Printer is refused).
var printerRights = []string{
	"Add-Type -TypeDefinition @'",
	"using System;",
	"using System.ComponentModel;",
	"using System.Runtime.InteropServices;",
	"public static class NeoPbxPrinterRights {",
	"  [DllImport(\"advapi32.dll\", CharSet = CharSet.Unicode)] static extern uint GetNamedSecurityInfo(string name, int type, int info, IntPtr owner, IntPtr group, out IntPtr dacl, IntPtr sacl, out IntPtr sd);",
	"  [DllImport(\"advapi32.dll\", CharSet = CharSet.Unicode)] static extern uint SetNamedSecurityInfo(string name, int type, int info, IntPtr owner, IntPtr group, IntPtr dacl, IntPtr sacl);",
	"  [DllImport(\"advapi32.dll\", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool ConvertSecurityDescriptorToStringSecurityDescriptor(IntPtr sd, int revision, int info, out IntPtr text, out int length);",
	"  [DllImport(\"advapi32.dll\", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool ConvertStringSecurityDescriptorToSecurityDescriptor(string text, int revision, out IntPtr sd, out int length);",
	"  [DllImport(\"advapi32.dll\", SetLastError = true)] static extern bool GetSecurityDescriptorDacl(IntPtr sd, out bool present, out IntPtr dacl, out bool defaulted);",
	"  [DllImport(\"kernel32.dll\")] static extern IntPtr LocalFree(IntPtr p);",
	"  const int Printer = 3, Dacl = 4;",
	"  public static string Get(string name) {",
	"    IntPtr dacl, sd, text; int length;",
	"    uint r = GetNamedSecurityInfo(name, Printer, Dacl, IntPtr.Zero, IntPtr.Zero, out dacl, IntPtr.Zero, out sd);",
	"    if (r != 0) throw new Win32Exception((int)r);",
	"    try {",
	"      if (!ConvertSecurityDescriptorToStringSecurityDescriptor(sd, 1, Dacl, out text, out length)) throw new Win32Exception();",
	"      try { return Marshal.PtrToStringUni(text); } finally { LocalFree(text); }",
	"    } finally { LocalFree(sd); }",
	"  }",
	"  public static void Set(string name, string sddl) {",
	"    IntPtr sd, dacl; int length; bool present, defaulted;",
	"    if (!ConvertStringSecurityDescriptorToSecurityDescriptor(sddl, 1, out sd, out length)) throw new Win32Exception();",
	"    try {",
	"      if (!GetSecurityDescriptorDacl(sd, out present, out dacl, out defaulted) || !present) throw new Win32Exception();",
	"      uint r = SetNamedSecurityInfo(name, Printer, Dacl, IntPtr.Zero, IntPtr.Zero, dacl, IntPtr.Zero);",
	"      if (r != 0) throw new Win32Exception((int)r);",
	"    } finally { LocalFree(sd); }",
	"  }",
	"}",
	"'@",
}

// WindowsAddScript is the PowerShell that adds the printer; it prints OK,
// DENIED or FAILED and the reason. The spool folder is made before, by the
// account itself; the script takes the port from the account's profile
// and refuses when it is not the one the app writes to (spool). It names
// the printer name, or alt when another account's printer has that name.
func WindowsAddScript(name, alt, spool string, r Registration) (string, error) {
	sddl, err := PrinterSDDL(r.SID)
	if err != nil {
		return "", err
	}
	return strings.Join(append(append(append([]string{"$ErrorActionPreference = 'Stop'"}, printerRights...), windowsSpoolOfAccount...),
		"$name = "+PSQuote(name),
		"$alt = "+PSQuote(alt),
		"try {",
		"  $port = SpoolOf "+PSQuote(r.SID)+" "+PSQuote(spool)+" $false",
		"  $oldPort = OldPortOf "+PSQuote(r.SID),
		"  $user = (New-Object System.Security.Principal.SecurityIdentifier("+PSQuote(r.SID)+")).Translate([System.Security.Principal.NTAccount]).Value.Split('\\')[-1]",
		// The account's printer: one on its own spool file, the local one or the one in its roaming AppData
		// from before the move, whatever its descriptor says (only a step for this account points a printer
		// there), or one from before on a redirected AppData's file whose descriptor is the account's
		"  $own = @(Get-Printer | Where-Object { $_.Name -like 'NeoPBX Fax*' -and ($_.PortName -eq $port -or $_.PortName -eq $oldPort) }) | Select-Object -First 1",
		"  if (-not $own) { $own = @(Get-Printer -Full | Where-Object { $_.Name -like 'NeoPBX Fax*' -and $_.PortName -notlike '*\\AppData\\Local\\NeoPBX\\fax-printer\\spool\\printout.pdf' -and $_.PortName -like '*\\NeoPBX\\fax-printer\\spool\\printout.pdf' } | Where-Object { IsAccounts $_.Name "+PSQuote(r.SID)+" }) | Select-Object -First 1 }",
		"  $added = $false",
		"  if ($own) {",
		// Repaired in place (P140b, P146b): the printer stays with its queue, is pointed at the local folder
		// and gets the account's descriptor as the last line. Prints of other accounts that waited in it go:
		// none ever becomes the account's printout (P149a)
		"    $name = $own.Name",
		"    TakeRights $name",
		"    Get-PrintJob -PrinterName $name | Where-Object { $_.UserName -ne $user } | Remove-PrintJob",
		"    if ($own.PortName -ne $port) {",
		"      if (-not (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $port }",
		"      Set-Printer -Name $name -PortName $port",
		"    }",
		"  } else {",
		// The name is the plain one or the account's: never one from the account's state file
		"    if ($name -ne "+PSQuote(PrinterName)+" -and $name -ne $alt) { $name = "+PSQuote(PrinterName)+" }",
		"    if (Get-Printer -Name $name -ErrorAction SilentlyContinue) { $name = $alt }",
		// Another account's printer of either name is never touched
		"    if (Get-Printer -Name $name -ErrorAction SilentlyContinue) { throw 'name_taken' }",
		"    if (-not (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $port }",
		// With the account's descriptor from its first moment (P149a): Windows' default would let every
		// account print, should the step be cut off before its last line
		"    Add-Printer -Name $name -DriverName 'Microsoft Print To PDF' -PortName $port -PermissionSDDL "+PSQuote(sddl),
		"    $added = $true",
		"  }",
		// The port of the account's printer from before the move goes once no printer uses it
		// (the spooler lets go of a port a moment after its printer moved off it)
		"  for ($i = 0; $i -lt 10 -and (Get-PrinterPort -Name $oldPort -ErrorAction SilentlyContinue) -and -not @(Get-Printer | Where-Object { $_.PortName -eq $oldPort }); $i++) {",
		"    try { Remove-PrinterPort -Name $oldPort -ErrorAction Stop } catch { Start-Sleep -Milliseconds 500 }",
		"  }",
		// Last: the account's descriptor (P146a). A printer just added whose rights could not be set does not stay
		"  try { [NeoPbxPrinterRights]::Set($name, "+PSQuote(sddl)+") } catch { if ($added) { Remove-Printer -Name $name -ErrorAction SilentlyContinue }; throw }",
		"  Write-Output 'OK'",
		"} catch {",
		"  if ($_.Exception.Message -eq 'profile_mismatch') { Write-Output 'FAILED profile_mismatch'; exit 2 }",
		"  if ($_.Exception.Message -eq 'name_taken') { Write-Output 'FAILED name_taken'; exit 2 }",
		"  if ($_.Exception.HResult -eq -2147024891 -or $_.Exception.Message -match 'Access is denied|0x80070005|denied') { Write-Output 'DENIED' }",
		// Windows' own words go into the program's log, never to the person (P146b (3))
		"  else { Write-Output ('FAILED step ' + $_.Exception.Message) }",
		"}",
	), "\n"), nil
}

// windowsRemoveScript removes the account's printer and its port,
// elevated: a printer whose port is one of the account's spool files (from
// its profile: the local one, or the roaming one from before the move),
// whatever its descriptor lets others do (P146b (4)).
func windowsRemoveScript(spool string, r Registration) (string, error) {
	if !sidRE.MatchString(r.SID) {
		return "", errors.New("faxprinter: not a security identifier")
	}
	return strings.Join(append(append(append([]string{"$ErrorActionPreference = 'Stop'"}, printerRights...), windowsSpoolOfAccount...),
		"try {",
		"  $port = SpoolOf "+PSQuote(r.SID)+" "+PSQuote(spool)+" $true",
		"  $oldPort = OldPortOf "+PSQuote(r.SID),
		"  foreach ($p in @(Get-Printer | Where-Object { ($_.PortName -eq $port -or $_.PortName -eq $oldPort) -and $_.Name -like 'NeoPBX Fax*' })) {",
		"    TakeRights $p.Name",
		"    Remove-Printer -Name $p.Name",
		"  }",
		// The port goes when the spooler lets go of it; one left behind is taken again at the next set-up
		"  for ($i = 0; $i -lt 10 -and (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue); $i++) {",
		"    try { Remove-PrinterPort -Name $port } catch { Start-Sleep -Milliseconds 500 }",
		"  }",
		// So does a port of the account's printer from before that a move left behind, once nothing uses it
		"  for ($i = 0; $i -lt 10 -and (Get-PrinterPort -Name $oldPort -ErrorAction SilentlyContinue) -and -not @(Get-Printer | Where-Object { $_.PortName -eq $oldPort }); $i++) {",
		"    try { Remove-PrinterPort -Name $oldPort -ErrorAction Stop } catch { Start-Sleep -Milliseconds 500 }",
		"  }",
		"  Write-Output 'OK'",
		"} catch {",
		"  if ($_.Exception.Message -match 'Access is denied|0x80070005|denied') { Write-Output 'DENIED' } else { Write-Output ('FAILED step ' + $_.Exception.Message) }",
		"}",
	), "\n"), nil
}

const windowsListScript = "$ErrorActionPreference = 'SilentlyContinue'\n" +
	"Get-Printer | Where-Object { $_.Name -like 'NeoPBX Fax*' } | ForEach-Object { [pscustomobject]@{ name = $_.Name; port = $_.PortName } | ConvertTo-Json -Compress }"

func powershell(script string, timeout time.Duration) (string, string, int) {
	return run("", timeout, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodedCommand(script))
}

type winPrinter struct{ Name, Port string }

func listPrinters() []winPrinter {
	out, _, _ := powershell(windowsListScript, time.Minute)
	var rows []winPrinter
	for _, line := range strings.Split(out, "\n") {
		var v struct {
			Name string `json:"name"`
			Port string `json:"port"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &v) == nil && v.Name != "" {
			rows = append(rows, winPrinter{v.Name, v.Port})
		}
	}
	return rows
}

// Printers lists the NeoPBX Fax printers and their ports.
func (w Windows) Printers() []WinPrinter {
	var out []WinPrinter
	for _, p := range w.rows() {
		out = append(out, WinPrinter(p))
	}
	return out
}

// mine finds the account's printer: the one whose port is the account's spool file.
func (w Windows) mine(rows []winPrinter, _ Registration) *winPrinter {
	for i := range rows {
		if strings.EqualFold(rows[i].Port, w.Spool) {
			return &rows[i]
		}
	}
	return nil
}

// Pick is "NeoPBX Fax". Windows adds a printer only in an administrator's
// step, and that step, which sees every printer, names the account's
// "NeoPBX Fax (<account>)" when another account's printer has the plain
// name (WindowsAddScript): an account may not see a printer it has no
// rights on. The program reads the name back by the port (Actual).
func (w Windows) Pick(Registration) string { return PrinterName }

// Taken reports whether a printer of the account's printer's name writes elsewhere: another account's.
func (w Windows) Taken(r Registration) bool {
	for _, p := range w.rows() {
		if p.Name == r.Queue && !strings.EqualFold(p.Port, w.Spool) && !strings.EqualFold(p.Port, w.target()) {
			return true
		}
	}
	return false
}

// DisplayName is the account's printer's name, or the one it will get.
func (w Windows) DisplayName(r Registration) string {
	if r.Queue != "" {
		return r.Queue
	}
	rows := w.rows()
	if p := w.own(rows, r); p != nil {
		return p.Name
	}
	for _, p := range rows {
		if p.Name == PrinterName {
			return fmt.Sprintf("%s (%s)", PrinterName, r.User)
		}
	}
	return PrinterName
}

// State says whether the account's printer is there.
func (w Windows) State(r Registration) (string, error) {
	rows := w.rows()
	p := w.own(rows, r)
	// Get-Printer leaves out a printer it cannot read at the moment (as while the spooler starts a
	// job): the list is read again before the printer counts as gone, which sets it up anew without its queue
	for i := 0; p == nil && i < 4; i++ {
		time.Sleep(descriptorRetry)
		rows = w.rows()
		p = w.own(rows, r)
	}
	if p == nil {
		var listed []string
		for _, row := range rows {
			listed = append(listed, row.Name+" on "+row.Port)
		}
		return StateMissing, fmt.Errorf("%w: no printer writes into %s (listed: %s)", ErrNotAccounts, w.Spool, strings.Join(listed, "; "))
	}
	// Ready only with a descriptor that can be read and lets nobody but the account, the system and the
	// account's app containers print (P149a), also a printer from before on its earlier port: anything
	// else (Windows' default after a cut-off step, the administrators left with their rights, the
	// descriptor from before) is set up again, which sets the account's descriptor (and makes the move
	// of P140b)
	read := w.descriptor
	if read == nil {
		read = printerDescriptor
	}
	// The spooler refuses a read now and then while it starts a job: a set-up again would take the
	// printer out with its queue, so a read is tried a few times before it counts as unreadable
	sddl, err := read(p.Name)
	for i := 0; err != nil && i < 4; i++ {
		time.Sleep(descriptorRetry)
		sddl, err = read(p.Name)
	}
	if err != nil {
		return StateSetUpAgain, fmt.Errorf("%w: the descriptor of %q cannot be read: %v", ErrNotAccounts, p.Name, err)
	}
	if !OnlyAccountPrints(sddl, r.SID) {
		return StateSetUpAgain, fmt.Errorf("%w: the descriptor of %q is not only %s's: %s", ErrNotAccounts, p.Name, r.SID, sddl)
	}
	return StateReady, nil
}

// descriptorRetry is the wait between reads of a printer's descriptor.
var descriptorRetry = 250 * time.Millisecond

// ErrNotAccounts is why the account's printer is set up: it is not in
// the list, or its descriptor cannot be read or is not the account's.
var ErrNotAccounts = errors.New("faxprinter: the printer is set up again")

func readResult(out, errOut string, _ int) error {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	switch {
	case last == "OK":
		return nil
	case last == "DENIED":
		return ErrNeedsAdmin
	case last == "CANCELLED":
		return ErrCancelled
	case strings.HasPrefix(last, "CANCELLED "):
		// Windows' words for the closed prompt, for the log
		return fmt.Errorf("%w (%s)", ErrCancelled, strings.TrimPrefix(last, "CANCELLED "))
	}
	msg := strings.TrimSpace(strings.TrimPrefix(last, "FAILED "))
	if msg == "" {
		msg = strings.TrimSpace(errOut)
	}
	code, detail, _ := strings.Cut(msg, " ")
	switch code {
	case "profile_mismatch", "name_taken":
		return StepError{Code: code}
	}
	// Windows' own words of a step that failed are for the log (P146b (3))
	return StepError{Code: "step", Detail: strings.TrimPrefix(strings.TrimSpace(code+" "+detail), "step ")}
}

// prepare makes the spool folder as the account itself, before any
// elevated step (Windows adds a port only where its folder is), and only
// for the account the program runs as: an administrator setting the
// printer up for another account finds the folder that account's app made.
func (w Windows) prepare(r Registration) {
	if r.SID != "" && r.SID == WindowsSID() {
		_ = os.MkdirAll(filepath.Dir(w.target()), 0o700)
	}
}

// addScript is the set-up step for the local spool file, also while a move
// is pending: it points a printer from before there or adds one (P140b).
func (w Windows) addScript(r Registration) (string, error) {
	return WindowsAddScript(w.DisplayName(r), fmt.Sprintf("%s (%s)", PrinterName, r.User), w.target(), r)
}

// Add adds the printer with the account's rights.
func (w Windows) Add(r Registration) error {
	w.prepare(r)
	script, err := w.addScript(r)
	if err != nil {
		return err
	}
	return w.runScript(script, false)
}

// Actual is the name of the account's printer in the system, found by its
// port: the elevated step may have chosen it (a printer of another account
// the account cannot see may have the plain name).
func (w Windows) Actual(r Registration) string {
	if p := w.own(w.rows(), r); p != nil {
		return p.Name
	}
	return ""
}

func encodedCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// elevated runs a script that prints OK in a PowerShell that asks for elevation once.
func elevated(script string) error {
	// Already elevated: the script runs here, and its own words reach the log
	if runsElevated() {
		return readResult(powershell(script, 5*time.Minute))
	}
	outer, err := elevatedCommand(script)
	if err != nil {
		return err
	}
	return readResult(powershell(outer, 5*time.Minute))
}

// maxCommandLine is the longest command line Windows starts a program
// with (CreateProcess, in UTF-16 units).
const maxCommandLine = 32767

// elevatedCommand is the PowerShell that runs script elevated. The script
// goes in once, compressed: the outer PowerShell makes the elevated one's
// encoded command from it. Encoded inside an encoded command, the step's
// script grows about sevenfold and passes the longest command line Windows
// takes.
func elevatedCommand(script string) (string, error) {
	script = strings.Replace(script, "Write-Output 'OK'", "Write-Output 'OK'; exit 0", 1) + "\nexit 1"
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	if _, err := z.Write([]byte(script)); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	// The elevated PowerShell unpacks the script and runs it; exit in it ends that PowerShell with its code
	unpack := "$z = New-Object IO.Compression.GZipStream((New-Object IO.MemoryStream(,[Convert]::FromBase64String('" +
		base64.StdEncoding.EncodeToString(packed.Bytes()) + "'))), ([IO.Compression.CompressionMode]::Decompress); " +
		"& ([scriptblock]::Create((New-Object IO.StreamReader($z, [Text.Encoding]::UTF8)).ReadToEnd())); exit $LASTEXITCODE"
	outer := strings.Join([]string{
		"$ErrorActionPreference = 'Stop'",
		"try {",
		"  $inner = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes(" + PSQuote(unpack) + "))",
		"  $p = Start-Process -FilePath powershell.exe -Verb RunAs -WindowStyle Hidden -Wait -PassThru -ArgumentList '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-EncodedCommand',$inner",
		"  if ($p.ExitCode -eq 0) { Write-Output 'OK' } elseif ($p.ExitCode -eq 2) { Write-Output 'FAILED profile_mismatch' } else { Write-Output ('FAILED the elevated step ended with ' + $p.ExitCode) }",
		"} catch {",
		"  if ($_.Exception.Message -match 'canceled|cancelled|1223') { Write-Output ('CANCELLED ' + $_.Exception.Message) } else { Write-Output ('FAILED ' + $_.Exception.Message) }",
		"}",
	}, "\n")
	// powershell.exe -NoProfile ... -EncodedCommand <outer>, and the elevated one's with the unpacking
	if n := len(encodedCommand(outer)) + 100; n > maxCommandLine {
		return "", fmt.Errorf("faxprinter: the elevated step's command line is %d long", n)
	}
	if n := 2*2*len(unpack) + 100; n > maxCommandLine {
		return "", fmt.Errorf("faxprinter: the elevated step's own command line is %d long", n)
	}
	return outer, nil
}

// AddAsAdmin asks for elevation once and adds the printer in the elevated PowerShell.
func (w Windows) AddAsAdmin(r Registration) error {
	w.prepare(r)
	script, err := w.addScript(r)
	if err != nil {
		return err
	}
	if err := w.runScript(script, true); err != nil {
		return err
	}
	if st, _ := w.State(r); st != StateReady {
		return errors.New("faxprinter: the printer did not appear")
	}
	return nil
}

// Remove deletes the account's printer with the account's right to delete
// it (PrinterSDDL). The port stays: only an administrator may delete ports,
// and the next set-up takes it again.
func (w Windows) Remove(r Registration) error {
	p := w.own(w.rows(), r)
	if p == nil {
		return nil
	}
	del := deletePrinter
	if w.deleter != nil {
		del = w.deleter
	}
	if err := del(p.Name, r.SID); err != nil {
		return err
	}
	if w.own(w.rows(), r) != nil {
		return errors.New("faxprinter: the printer is still there")
	}
	return nil
}

// RemoveAsAdmin asks for elevation once and removes the printer and its port.
func (w Windows) RemoveAsAdmin(r Registration) error {
	p := w.own(w.rows(), r)
	if p == nil {
		return nil
	}
	// The elevated step finds the port by the account's folders, which the spool may have taken away
	w.prepare(r)
	script, err := windowsRemoveScript(p.Port, r)
	if err != nil {
		return err
	}
	if err := w.runScript(script, true); err != nil {
		return err
	}
	if w.own(w.rows(), r) != nil {
		return errors.New("faxprinter: the printer is still there")
	}
	return nil
}

// WindowsSID is the account's security identifier: on Windows Go's user id is the SID.
func WindowsSID() string {
	u, err := user.Current()
	if err != nil || !sidRE.MatchString(u.Uid) {
		return ""
	}
	return u.Uid
}
