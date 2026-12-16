//go:build windows

package faxprinter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The administrator's step's printer work through the spooler's own API
// (P146c (1)): printers, ports, access lists and jobs, each value passed as
// data, never as text a shell or PowerShell reads.

var (
	procEnumPrinters = winspool.NewProc("EnumPrintersW")
	procAddPrinter   = winspool.NewProc("AddPrinterW")
	procGetPrinter   = winspool.NewProc("GetPrinterW")
	procSetPrinter   = winspool.NewProc("SetPrinterW")
	procEnumPorts    = winspool.NewProc("EnumPortsW")
	procXcvData      = winspool.NewProc("XcvDataW")
)

const (
	printerEnumLocal       = 0x2
	printerAllAccess       = 0xF000C
	serverAccessAdminister = 0x1
)

// printerInfo2 is PRINTER_INFO_2W.
type printerInfo2 struct {
	ServerName         *uint16
	PrinterName        *uint16
	ShareName          *uint16
	PortName           *uint16
	DriverName         *uint16
	Comment            *uint16
	Location           *uint16
	DevMode            uintptr
	SepFile            *uint16
	PrintProcessor     *uint16
	Datatype           *uint16
	Parameters         *uint16
	SecurityDescriptor uintptr
	Attributes         uint32
	Priority           uint32
	DefaultPriority    uint32
	StartTime          uint32
	UntilTime          uint32
	Status             uint32
	Jobs               uint32
	AveragePPM         uint32
}

// portInfo1 is PORT_INFO_1W.
type portInfo1 struct{ Name *uint16 }

type winSpooler struct{}

func newSpooler() stepSpooler { return winSpooler{} }

// denied marks Windows' "access denied" for the step's exit code.
func denied(err error) error {
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return fmt.Errorf("%w: %v", errStepDenied, err)
	}
	return err
}

func (winSpooler) Printers() ([]stepPrinter, error) {
	var count uint32
	buf, err := sized(func(b *byte, size uint32, needed *uint32) (uintptr, error) {
		r, _, e := procEnumPrinters.Call(printerEnumLocal, 0, 2, uintptr(unsafe.Pointer(b)), uintptr(size), uintptr(unsafe.Pointer(needed)), uintptr(unsafe.Pointer(&count)))
		return r, e
	})
	if err != nil {
		return nil, fmt.Errorf("the printers: %w", denied(err))
	}
	if count == 0 {
		return nil, nil
	}
	infos := unsafe.Slice((*printerInfo2)(unsafe.Pointer(&buf[0])), count)
	out := make([]stepPrinter, 0, count)
	for _, p := range infos {
		out = append(out, stepPrinter{Name: windows.UTF16PtrToString(p.PrinterName), Port: windows.UTF16PtrToString(p.PortName)})
	}
	return out, nil
}

func (winSpooler) Descriptor(name string) (string, error) { return printerDescriptor(name) }

// SetDescriptor sets a printer's owner and access list from SDDL: a
// printer from before may have another owner, who could change the access
// list whatever it says (P146c (4)).
func (winSpooler) SetDescriptor(name, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if setsOwner(owner != nil, runsElevated()) {
		info |= windows.OWNER_SECURITY_INFORMATION
	}
	if err := windows.SetNamedSecurityInfo(name, windows.SE_PRINTER, info, owner, nil, dacl, nil); err != nil {
		return fmt.Errorf("the access list of %q: %w", name, denied(err))
	}
	return nil
}

func (winSpooler) PortExists(port string) (bool, error) {
	var count uint32
	buf, err := sized(func(b *byte, size uint32, needed *uint32) (uintptr, error) {
		r, _, e := procEnumPorts.Call(0, 1, uintptr(unsafe.Pointer(b)), uintptr(size), uintptr(unsafe.Pointer(needed)), uintptr(unsafe.Pointer(&count)))
		return r, e
	})
	if err != nil {
		return false, fmt.Errorf("the ports: %w", denied(err))
	}
	if count == 0 {
		return false, nil
	}
	for _, p := range unsafe.Slice((*portInfo1)(unsafe.Pointer(&buf[0])), count) {
		if strings.EqualFold(windows.UTF16PtrToString(p.Name), port) {
			return true, nil
		}
	}
	return false, nil
}

// xcv sends a command with a port's name to the local port monitor, the
// way Windows' own tools add and delete a file port.
func xcv(command, port string) error {
	monitor, err := openSpoolPrinter(",XcvMonitor Local Port", serverAccessAdminister)
	if err != nil {
		return denied(errors.Unwrap(err))
	}
	defer monitor.Close()
	cmd, err := windows.UTF16PtrFromString(command)
	if err != nil {
		return err
	}
	data, err := windows.UTF16FromString(port)
	if err != nil {
		return err
	}
	var needed, status uint32
	r, _, e := procXcvData.Call(uintptr(monitor.h), uintptr(unsafe.Pointer(cmd)), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2),
		0, 0, uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&status)))
	if r == 0 {
		return fmt.Errorf("%s %q: %w", command, port, denied(e))
	}
	if status != 0 && windows.Errno(status) != windows.ERROR_ALREADY_EXISTS {
		return fmt.Errorf("%s %q: %w", command, port, denied(windows.Errno(status)))
	}
	return nil
}

func (winSpooler) AddPort(port string) error    { return xcv("AddPort", port) }
func (winSpooler) DeletePort(port string) error { return xcv("DeletePort", port) }

// AddPrinter adds a printer on Windows' own "Microsoft Print To PDF" driver
// with the given access list from its first moment.
func (winSpooler) AddPrinter(name, port, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	ptr := func(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
	info := printerInfo2{
		PrinterName:        ptr(name),
		PortName:           ptr(port),
		DriverName:         ptr("Microsoft Print To PDF"),
		PrintProcessor:     ptr("winprint"),
		Datatype:           ptr("RAW"),
		SecurityDescriptor: uintptr(unsafe.Pointer(sd)),
	}
	h, _, e := procAddPrinter.Call(0, 2, uintptr(unsafe.Pointer(&info)))
	if h == 0 {
		return fmt.Errorf("add %q: %w", name, denied(e))
	}
	procClosePrinter.Call(h)
	return nil
}

// SetPort points a printer at another port, its queue and access list kept.
func (winSpooler) SetPort(name, port string) error {
	p, err := openSpoolPrinter(name, printerAllAccess)
	if err != nil {
		return denied(errors.Unwrap(err))
	}
	defer p.Close()
	buf, err := sized(func(b *byte, size uint32, needed *uint32) (uintptr, error) {
		r, _, e := procGetPrinter.Call(uintptr(p.h), 2, uintptr(unsafe.Pointer(b)), uintptr(size), uintptr(unsafe.Pointer(needed)))
		return r, e
	})
	if err != nil {
		return fmt.Errorf("read %q: %w", name, denied(err))
	}
	info := *(*printerInfo2)(unsafe.Pointer(&buf[0]))
	info.PortName, _ = windows.UTF16PtrFromString(port)
	// The access list stays as it is
	info.SecurityDescriptor = 0
	if r, _, e := procSetPrinter.Call(uintptr(p.h), 2, uintptr(unsafe.Pointer(&info)), 0); r == 0 {
		return fmt.Errorf("point %q at its port: %w", name, denied(e))
	}
	return nil
}

func (winSpooler) Jobs(name string) ([]stepJob, error) {
	p, err := openSpoolPrinter(name, printerAllAccess)
	if err != nil {
		return nil, denied(errors.Unwrap(err))
	}
	defer p.Close()
	jobs, err := p.Jobs()
	if err != nil {
		return nil, denied(err)
	}
	out := make([]stepJob, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, stepJob{ID: j.ID, User: j.User})
	}
	return out, nil
}

func (winSpooler) DeleteJob(name string, id uint32) error {
	p, err := openSpoolPrinter(name, printerAllAccess)
	if err != nil {
		return denied(errors.Unwrap(err))
	}
	defer p.Close()
	return denied(p.ControlJob(id, jobControlDelete))
}

func (winSpooler) DeletePrinter(name string) error {
	p, err := openSpoolPrinter(name, accessDelete)
	if err != nil {
		return denied(errors.Unwrap(err))
	}
	defer p.Close()
	if r, _, e := procDeletePrinter.Call(uintptr(p.h)); r == 0 {
		return fmt.Errorf("delete %q: %w", name, denied(e))
	}
	return nil
}

type winAccount struct{}

func newStepAccount() stepAccount { return winAccount{} }

// Profile is the account's profile folder from Windows' list of profiles.
// %SystemDrive% is the only variable taken, and from Windows' own folder,
// not from the environment, which the program's starter may set.
func (winAccount) Profile(sid string) (string, error) {
	if !sidRE.MatchString(sid) {
		return "", errors.New("not a security identifier")
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	profile, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil {
		return "", err
	}
	return expandProfile(profile)
}

// expandProfile expands %SystemDrive% in a profile path with the drive of
// Windows' own folder; any other variable is refused.
func expandProfile(profile string) (string, error) {
	if strings.Contains(strings.ToLower(profile), "%systemdrive%") {
		windir, err := windows.GetSystemWindowsDirectory()
		if err != nil {
			return "", err
		}
		drive := filepath.VolumeName(windir)
		for {
			i := strings.Index(strings.ToLower(profile), "%systemdrive%")
			if i < 0 {
				break
			}
			profile = profile[:i] + drive + profile[i+len("%systemdrive%"):]
		}
	}
	if strings.Contains(profile, "%") || !filepath.IsAbs(profile) {
		return "", fmt.Errorf("a profile path Windows did not give whole: %s", profile)
	}
	return filepath.Clean(profile), nil
}

// User is the account's name, without its domain.
func (winAccount) User(sid string) (string, error) {
	s, err := windows.StringToSid(sid)
	if err != nil {
		return "", err
	}
	name, _, _, err := s.LookupAccount("")
	return name, err
}

// PlainFolders checks each folder from the profile down: there, a folder,
// and no reparse point (a junction or a link the account placed).
func (winAccount) PlainFolders(profile string, parts []string) error {
	path := profile
	for _, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return fmt.Errorf("not a plain folder of the account: %s", path)
		}
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(p)
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("not a plain folder of the account: %s", path)
		}
	}
	return nil
}
