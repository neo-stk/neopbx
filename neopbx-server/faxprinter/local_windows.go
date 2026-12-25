//go:build windows

package faxprinter

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// localWindows prints through the Windows print spooler: the pages are drawn
// with GDI, which every printer driver takes.
type localWindows struct {
	// output is a file to print into instead of the printer's port (tests).
	output string
}

func newLocalSystem() localSystem { return localWindows{} }

var (
	gdi32                  = windows.NewLazySystemDLL("gdi32.dll")
	procCreateDC           = gdi32.NewProc("CreateDCW")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procStartDoc           = gdi32.NewProc("StartDocW")
	procEndDoc             = gdi32.NewProc("EndDoc")
	procAbortDoc           = gdi32.NewProc("AbortDoc")
	procStartPage          = gdi32.NewProc("StartPage")
	procEndPage            = gdi32.NewProc("EndPage")
	procGetDeviceCaps      = gdi32.NewProc("GetDeviceCaps")
	procSetStretchBltMode  = gdi32.NewProc("SetStretchBltMode")
	procStretchDIBits      = gdi32.NewProc("StretchDIBits")
	procDocumentProperties = winspool.NewProc("DocumentPropertiesW")
)

// virtualPrinters make files or notes of a print, or are ours.
var virtualPrinters = []string{"microsoft print to pdf", "microsoft xps document writer", "onenote", "microsoft shared fax", "send to onenote", "neopbx"}

// list are the printers of the system without those on some ports, which ask for
// a file or send a fax.
func (localWindows) list(flags uintptr, without ...string) ([]LocalPrinter, error) {
	var count uint32
	buf, err := sized(func(b *byte, size uint32, needed *uint32) (uintptr, error) {
		r, _, e := procEnumPrinters.Call(flags, 0, 2, uintptr(unsafe.Pointer(b)), uintptr(size), uintptr(unsafe.Pointer(needed)), uintptr(unsafe.Pointer(&count)))
		return r, e
	})
	if err != nil {
		return nil, fmt.Errorf("faxprinter: the printers: %w", err)
	}
	var out []LocalPrinter
	if count == 0 {
		return out, nil
	}
	for _, p := range unsafe.Slice((*printerInfo2)(unsafe.Pointer(&buf[0])), count) {
		name, port := windows.UTF16PtrToString(p.PrinterName), windows.UTF16PtrToString(p.PortName)
		if slices.ContainsFunc(without, func(x string) bool { return strings.EqualFold(x, port) }) {
			continue
		}
		out = append(out, LocalPrinter{Name: name, Label: ipp.Clean(name, 80), Model: ipp.Clean(windows.UTF16PtrToString(p.DriverName), 120)})
	}
	return out, nil
}

func (w localWindows) Printers(context.Context) ([]LocalPrinter, error) {
	const connections = 0x4
	list, err := w.list(printerEnumLocal|connections, "FILE:", "PORTPROMPT:", "NUL:", "SHRFAX:")
	if err != nil {
		return nil, err
	}
	out := []LocalPrinter{}
next:
	for _, p := range list {
		for _, v := range virtualPrinters {
			if strings.HasPrefix(strings.ToLower(p.Name), v) || strings.HasPrefix(strings.ToLower(p.Model), v) {
				continue next
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func (w localWindows) Ready(_ context.Context, printer string) string {
	h, err := openSpoolPrinter(printer, printerAccessUse)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PRINTER_NAME) {
			return "missing"
		}
		return "stopped"
	}
	h.Close()
	// What is wrong with the printer shows on the job: Windows keeps it until
	// the printer is ready
	return ""
}

// The parts of DEVMODEW the job sets: upright, once, on both sides or one.
const (
	devModeFieldsAt      = 72
	devModeOrientationAt = 76
	devModeCopiesAt      = 86
	devModeDuplexAt      = 94
	fieldOrientation     = 0x1
	fieldCopies          = 0x100
	fieldDuplex          = 0x1000
)

// deviceMode are the person's own settings of the printer with the sides of this
// job: what they chose for their letters, landscape or two copies, is not for
// the faxes. both is whether it prints on both sides.
func deviceMode(h *spoolPrinter, name *uint16, twoSided bool) (settings []byte, both bool) {
	size, _, _ := procDocumentProperties.Call(0, uintptr(h.h), uintptr(unsafe.Pointer(name)), 0, 0, 0)
	if int32(size) <= devModeDuplexAt+2 {
		return nil, false
	}
	mode := make([]byte, int32(size))
	const out, in = 2, 8
	if r, _, _ := procDocumentProperties.Call(0, uintptr(h.h), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&mode[0])), 0, out); int32(r) < 0 {
		return nil, false
	}
	fields := *(*uint32)(unsafe.Pointer(&mode[devModeFieldsAt]))
	set := func(field uint32, at int, value int16) {
		if fields&field != 0 {
			*(*int16)(unsafe.Pointer(&mode[at])) = value
		}
	}
	set(fieldOrientation, devModeOrientationAt, 1)
	set(fieldCopies, devModeCopiesAt, 1)
	set(fieldDuplex, devModeDuplexAt, 1)
	if both = twoSided && fields&fieldDuplex != 0; both {
		set(fieldDuplex, devModeDuplexAt, 2)
	}
	merged := make([]byte, len(mode))
	if r, _, _ := procDocumentProperties.Call(0, uintptr(h.h), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&merged[0])), uintptr(unsafe.Pointer(&mode[0])), out|in); int32(r) < 0 {
		return mode, both
	}
	return merged, both
}

// docInfo is DOCINFOW.
type docInfo struct {
	Size     int32
	Name     *uint16
	Output   *uint16
	Datatype *uint16
	Type     uint32
}

// bitmapInfo is BITMAPINFO of two colours.
type bitmapInfo struct {
	Size                uint32
	Width, Height       int32
	Planes, BitCount    uint16
	Compression         uint32
	SizeImage           uint32
	XPels, YPels        int32
	ColorsUsed, Colours uint32
	White, Black        uint32
}

func (w localWindows) Give(ctx context.Context, j LocalJob, name string, number func(uint32, bool) error) (bool, error) {
	pages, err := localPages(j)
	if err != nil {
		return false, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, err := openSpoolPrinter(j.Printer, printerAccessUse)
	if err != nil {
		return true, err
	}
	defer h.Close()
	printer, err := windows.UTF16PtrFromString(j.Printer)
	if err != nil {
		return true, err
	}
	var mode uintptr
	settings, both := deviceMode(h, printer, j.TwoSided)
	if settings != nil {
		mode = uintptr(unsafe.Pointer(&settings[0]))
	}
	driver, _ := windows.UTF16PtrFromString("WINSPOOL")
	dc, _, e := procCreateDC.Call(uintptr(unsafe.Pointer(driver)), uintptr(unsafe.Pointer(printer)), 0, mode)
	runtime.KeepAlive(settings) // mode is only its address
	if dc == 0 {
		return true, fmt.Errorf("faxprinter: the printer's page: %w", e)
	}
	defer procDeleteDC.Call(dc)
	room, err := roomOn(dc)
	if err != nil {
		return true, err
	}
	count, side := paper.Sides(pages, room.width/room.xdpi, room.height/room.ydpi)
	title, _ := windows.UTF16PtrFromString(name)
	doc := docInfo{Name: title}
	doc.Size = int32(unsafe.Sizeof(doc))
	if w.output != "" {
		doc.Output, _ = windows.UTF16PtrFromString(w.output)
	}
	id, _, e := procStartDoc.Call(dc, uintptr(unsafe.Pointer(&doc)))
	if int32(id) <= 0 {
		return true, fmt.Errorf("faxprinter: the job: %w", e)
	}
	// Until EndDoc the job can be taken back: Windows prints a job that is
	// still being written only where the printer is set to start at once, so
	// a failure from the first page on counts as unknown
	// The spooler forgets a printed job as it does a deleted one, unless it is
	// told to keep it
	kept := h.ControlJob(uint32(id), jobControlRetain) == nil
	if err := number(uint32(id), kept); err != nil {
		procAbortDoc.Call(dc)
		return true, err
	}
	for range max(1, j.Copies) {
		for n := range count {
			if ctx.Err() != nil {
				procAbortDoc.Call(dc)
				return false, ctx.Err()
			}
			one, err := side(n)
			if err == nil {
				err = drawPage(dc, room, one)
			}
			if err != nil {
				procAbortDoc.Call(dc)
				return false, err
			}
			if both && j.Copies > 1 && n == count-1 && count%2 == 1 {
				if err := drawPage(dc, room, paper.Side{}); err != nil {
					procAbortDoc.Call(dc)
					return false, err
				}
			}
		}
	}
	if r, _, e := procEndDoc.Call(dc); int32(r) <= 0 {
		return false, fmt.Errorf("faxprinter: the end of the job: %w", e)
	}
	return false, nil
}

// room is the part of the paper a printer prints on, in its dots.
type room struct{ width, height, xdpi, ydpi float64 }

func roomOn(dc uintptr) (room, error) {
	caps := func(i uintptr) float64 { r, _, _ := procGetDeviceCaps.Call(dc, i); return float64(int32(r)) }
	r := room{caps(8), caps(10), caps(88), caps(90)}
	if r.width <= 0 || r.height <= 0 || r.xdpi <= 0 || r.ydpi <= 0 {
		return r, errors.New("faxprinter: the printer has no page size")
	}
	return r, nil
}

// drawPage draws one side of a sheet; one without a page is empty.
func drawPage(dc uintptr, on room, one paper.Side) error {
	if r, _, e := procStartPage.Call(dc); int32(r) <= 0 {
		return fmt.Errorf("faxprinter: a page: %w", e)
	}
	if p := one.Page; p != nil {
		w, h := float64(p.Width)/p.XRes*on.xdpi*one.Scale, float64(p.Height)/p.YRes*on.ydpi*one.Scale
		left, top := (on.width-w)/2, (on.height-h)/2
		if one.Top {
			top = 0
		}
		stride := (p.Width + 31) / 32 * 4
		bits := make([]byte, stride*p.Height)
		for y := range p.Height {
			copy(bits[y*stride:], p.Row(y))
		}
		info := bitmapInfo{Size: 40, Width: int32(p.Width), Height: -int32(p.Height), Planes: 1, BitCount: 1, ColorsUsed: 2, White: 0xffffff}
		// Black dots win when the page gets smaller, so no thin line is lost
		const blackOnWhite, sourceCopy = 1, 0x00CC0020
		procSetStretchBltMode.Call(dc, blackOnWhite)
		r, _, e := procStretchDIBits.Call(dc, uintptr(int32(left)), uintptr(int32(top)), uintptr(int32(w)), uintptr(int32(h)),
			0, 0, uintptr(p.Width), uintptr(p.Height), uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&info)), 0, sourceCopy)
		if int32(r) <= 0 {
			return fmt.Errorf("faxprinter: drawing a page: %w", e)
		}
	}
	if r, _, e := procEndPage.Call(dc); int32(r) <= 0 {
		return fmt.Errorf("faxprinter: the end of a page: %w", e)
	}
	return nil
}

// The states of a job in the spooler (JOB_STATUS_*).
const (
	jobError        = 0x2
	jobDeleting     = 0x4
	jobPrinting     = 0x10
	jobOffline      = 0x20
	jobPaperOut     = 0x40
	jobPrinted      = 0x80
	jobDeleted      = 0x100
	jobIntervention = 0x400
	jobRestart      = 0x800
	jobComplete     = 0x1000
	jobPaused       = 0x1

	jobControlRetain  = 8
	jobControlRelease = 9
)

// find is the job of an entry in the spooler, nil when it is gone.
func (localWindows) find(h *spoolPrinter, e localEntry) (*SpoolJob, error) {
	jobs, err := h.Jobs()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		// The spooler gives a number again after a restart
		if j.Document == e.Name && (e.Job == 0 || j.ID == e.Job) {
			return &j, nil
		}
	}
	return nil, nil
}

func (w localWindows) Cancel(_ context.Context, e localEntry) (bool, error) {
	h, err := openSpoolPrinter(e.Printer, printerAccessUse)
	if errors.Is(err, windows.ERROR_INVALID_PRINTER_NAME) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer h.Close()
	j, err := w.find(h, e)
	if err != nil || j == nil {
		return false, err
	}
	// Paused, a job that has not begun does not begin any more
	paused := h.ControlJob(j.ID, jobControlPause) == nil
	if j, err = w.find(h, e); err != nil || j == nil {
		return false, err
	}
	const begun = jobPrinting | jobPrinted | jobComplete | jobDeleting | jobDeleted | jobError | jobRestart
	untouched := paused && j.Status&jobPaused != 0 && j.Status&begun == 0 && j.Printed == 0
	if windowsJobState(j.Status).State == localPrinted {
		return false, nil
	}
	return untouched, h.ControlJob(j.ID, jobControlDelete)
}

func (w localWindows) Follow(_ context.Context, e localEntry) (LocalState, bool, error) {
	h, err := openSpoolPrinter(e.Printer, printerAccessUse)
	if err != nil {
		return LocalState{}, false, err
	}
	defer h.Close()
	j, err := w.find(h, e)
	if err != nil {
		return LocalState{}, false, err
	}
	if j == nil {
		// Deleted, or printed where the spooler keeps no job
		return LocalState{localUnsure, ""}, false, nil
	}
	s := windowsJobState(j.Status)
	if s.State != localPrinted {
		return s, false, nil
	}
	if e.Kept {
		_ = h.ControlJob(j.ID, jobControlRelease)
	}
	if !e.Taken {
		// The program ended in the middle of the document: the spooler prints
		// what it has and calls that printed
		s = LocalState{localUnsure, ""}
	}
	return s, false, nil
}

func windowsJobState(status uint32) LocalState {
	switch {
	case status&(jobPrinted|jobComplete) != 0:
		return LocalState{localPrinted, ""}
	case status&(jobDeleted|jobDeleting) != 0:
		return LocalState{localFailed, "cancelled_there"}
	case status&jobPaperOut != 0:
		return LocalState{localPrinting, "no_paper"}
	case status&jobOffline != 0:
		return LocalState{localPrinting, "unreachable"}
	case status&(jobError|jobIntervention|jobPaused) != 0:
		return LocalState{localPrinting, "stopped"}
	}
	return LocalState{localPrinting, ""}
}
