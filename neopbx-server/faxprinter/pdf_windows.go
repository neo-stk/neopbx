//go:build windows

package faxprinter

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows' own PDF renderer (Windows.Data.Pdf, in every Windows 10 and 11), called through its COM
// interfaces. The method numbers are the interfaces' order in Windows.Data.winmd, after the six
// methods every WinRT interface has.

var (
	combase                   = windows.NewLazySystemDLL("combase.dll")
	procRoInitialize          = combase.NewProc("RoInitialize")
	procRoGetFactory          = combase.NewProc("RoGetActivationFactory")
	procRoActivate            = combase.NewProc("RoActivateInstance")
	procCreateString          = combase.NewProc("WindowsCreateString")
	procDeleteString          = combase.NewProc("WindowsDeleteString")
	shcore                    = windows.NewLazySystemDLL("shcore.dll")
	procStreamOnFile          = shcore.NewProc("CreateRandomAccessStreamOnFile")
	procStreamOverStream      = shcore.NewProc("CreateRandomAccessStreamOverStream")
	procMemStream             = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream")
	iidPdfDocumentStatics     = windows.GUID{Data1: 0x433A0B5F, Data2: 0xC007, Data3: 0x4788, Data4: [8]byte{0x90, 0xF2, 0x08, 0x14, 0x3D, 0x92, 0x25, 0x99}}
	iidPdfPageRenderOptions   = windows.GUID{Data1: 0x3C98056F, Data2: 0xB7CF, Data3: 0x4C29, Data4: [8]byte{0x9A, 0x04, 0x52, 0xD9, 0x02, 0x67, 0xF4, 0x25}}
	iidRandomAccessStream     = windows.GUID{Data1: 0x905A0FE1, Data2: 0xBC53, Data3: 0x11DF, Data4: [8]byte{0x8C, 0x49, 0x00, 0x1E, 0x4F, 0xC6, 0x86, 0xDA}}
	iidAsyncInfo              = windows.GUID{Data1: 0x00000036, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidClosable               = windows.GUID{Data1: 0x30D5A829, Data2: 0x7FA4, Data3: 0x4026, Data4: [8]byte{0x83, 0xBB, 0xD7, 0x5B, 0xAE, 0x4E, 0xA9, 0x9E}}
	pdfDocumentClass          = "Windows.Data.Pdf.PdfDocument"
	pdfPageRenderOptionsClass = "Windows.Data.Pdf.PdfPageRenderOptions"
)

const (
	comQueryInterface = 0
	comRelease        = 2

	asyncStatus    = 7
	asyncErrorCode = 8
	asyncResults   = 8

	documentLoadFromStream = 8
	documentGetPage        = 6
	documentPageCount      = 7

	pageRenderWithOptions = 7
	pageSize              = 10

	optionsPutWidth  = 9
	optionsPutHeight = 11

	closableClose = 6
)

// comObject is a COM interface pointer: its first word points at its method table.
type comObject struct {
	table *[64]uintptr
}

// call calls a method and answers a failed HRESULT as an error in Windows' words. Its arguments hold
// addresses of Go's variables that Windows writes into: they stay where they are until it returns.
//
//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hresult(r)
}

func hresult(r uintptr) error {
	if int32(r) >= 0 {
		return nil
	}
	code := uint32(r)
	text := syscall.Errno(code).Error()
	if strings.HasPrefix(text, "winapi error") {
		text = "Windows' PDF renderer failed"
	}
	return fmt.Errorf("%s (0x%08X)", text, code)
}

func (o *comObject) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.table[comRelease], uintptr(unsafe.Pointer(o)))
	}
}

func (o *comObject) as(iid *windows.GUID) (*comObject, error) {
	var out *comObject
	if err := o.call(comQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	return out, nil
}

// close closes a page or a stream (IClosable) and lets it go.
func (o *comObject) close() {
	if o == nil {
		return
	}
	if c, err := o.as(&iidClosable); err == nil {
		_ = c.call(closableClose)
		c.release()
	}
	o.release()
}

// wait waits for an asynchronous call to end and says why it failed.
func (o *comObject) wait() error {
	info, err := o.as(&iidAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()
	for {
		var status int32
		if err := info.call(asyncStatus, uintptr(unsafe.Pointer(&status))); err != nil {
			return err
		}
		switch status {
		case 0:
			time.Sleep(time.Millisecond)
		case 1:
			return nil
		default:
			var code int32
			if err := info.call(asyncErrorCode, uintptr(unsafe.Pointer(&code))); err != nil {
				return err
			}
			if err := hresult(uintptr(uint32(code))); err != nil {
				return err
			}
			return fmt.Errorf("the call ended with status %d", status)
		}
	}
}

// withClass runs f with a WinRT class name as Windows takes it.
func withClass(name string, f func(uintptr) error) error {
	text, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	var h uintptr
	r, _, _ := procCreateString.Call(uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&h)))
	if err := hresult(r); err != nil {
		return err
	}
	defer func() { _, _, _ = procDeleteString.Call(h) }()
	return f(h)
}

// pdfRenderer is Windows' renderer, loaded.
type pdfRenderer struct {
	documents *comObject
}

func newPDFRenderer() (*pdfRenderer, error) {
	// Multithreaded; the thread stays this goroutine's
	runtime.LockOSThread()
	r, _, _ := procRoInitialize.Call(1)
	if err := hresult(r); err != nil {
		return nil, err
	}
	var p pdfRenderer
	err := withClass(pdfDocumentClass, func(class uintptr) error {
		r, _, _ := procRoGetFactory.Call(class, uintptr(unsafe.Pointer(&iidPdfDocumentStatics)), uintptr(unsafe.Pointer(&p.documents)))
		return hresult(r)
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// fileStream opens a file as WinRT's stream; write also writes into it, and the file is there already.
func fileStream(path string, write bool) (*comObject, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	mode := uintptr(0)
	if write {
		mode = 1
	}
	var out *comObject
	r, _, _ := procStreamOnFile.Call(uintptr(unsafe.Pointer(name)), mode, uintptr(unsafe.Pointer(&iidRandomAccessStream)), uintptr(unsafe.Pointer(&out)))
	return out, hresult(r)
}

// memoryStream is a stream in memory that starts with b.
func memoryStream(b []byte) (*comObject, error) {
	var first uintptr
	if len(b) > 0 {
		first = uintptr(unsafe.Pointer(&b[0]))
	}
	r, _, err := procMemStream.Call(first, uintptr(len(b)))
	runtime.KeepAlive(b)
	if r == 0 {
		return nil, err
	}
	stream := *(**comObject)(unsafe.Pointer(&r))
	defer stream.release()
	var out *comObject
	r, _, _ = procStreamOverStream.Call(uintptr(unsafe.Pointer(stream)), 0, uintptr(unsafe.Pointer(&iidRandomAccessStream)), uintptr(unsafe.Pointer(&out)))
	return out, hresult(r)
}

// load reads a PDF.
func (p *pdfRenderer) load(stream *comObject) (*comObject, error) {
	var op, doc *comObject
	if err := p.documents.call(documentLoadFromStream, uintptr(unsafe.Pointer(stream)), uintptr(unsafe.Pointer(&op))); err != nil {
		return nil, err
	}
	defer op.release()
	if err := op.wait(); err != nil {
		return nil, err
	}
	if err := op.call(asyncResults, uintptr(unsafe.Pointer(&doc))); err != nil {
		return nil, err
	}
	return doc, nil
}

// draw draws a page as a PNG at dpi into a stream.
func draw(page, stream *comObject, dpi float64) error {
	var size struct{ width, height float32 }
	if err := page.call(pageSize, uintptr(unsafe.Pointer(&size))); err != nil {
		return err
	}
	var any, options, action *comObject
	err := withClass(pdfPageRenderOptionsClass, func(class uintptr) error {
		r, _, _ := procRoActivate.Call(class, uintptr(unsafe.Pointer(&any)))
		return hresult(r)
	})
	if err != nil {
		return err
	}
	defer any.release()
	if options, err = any.as(&iidPdfPageRenderOptions); err != nil {
		return err
	}
	defer options.release()
	width, height, err := pagePixels(float64(size.width), float64(size.height), dpi)
	if err != nil {
		return err
	}
	if err := options.call(optionsPutWidth, uintptr(width)); err != nil {
		return err
	}
	if err := options.call(optionsPutHeight, uintptr(height)); err != nil {
		return err
	}
	if err := page.call(pageRenderWithOptions, uintptr(unsafe.Pointer(stream)), uintptr(unsafe.Pointer(options)), uintptr(unsafe.Pointer(&action))); err != nil {
		return err
	}
	defer action.release()
	return action.wait()
}

// drawFile draws a page into out\name: written under another name and named once complete, so a page
// shows the moment it is drawn and never half.
func drawFile(page *comObject, dpi float64, out, name string) error {
	part := filepath.Join(out, name[:len(name)-len(filepath.Ext(name))]+".part")
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	stream, err := fileStream(part, true)
	if err != nil {
		return err
	}
	err = draw(page, stream, dpi)
	stream.close()
	if err != nil {
		return err
	}
	return os.Rename(part, filepath.Join(out, name))
}

// warmUp draws one small page into memory: the printout's first page then draws as fast as the others.
func (p *pdfRenderer) warmUp() error {
	in, err := memoryStream(warmPDF())
	if err != nil {
		return err
	}
	defer in.close()
	doc, err := p.load(in)
	if err != nil {
		return err
	}
	defer doc.release()
	var page *comObject
	if err := doc.call(documentGetPage, 0, uintptr(unsafe.Pointer(&page))); err != nil {
		return err
	}
	defer page.close()
	out, err := memoryStream(nil)
	if err != nil {
		return err
	}
	defer out.close()
	return draw(page, out, 10)
}

// render draws a printout's pages into out, the first page small before them for the fax window. It
// answers how many there are.
func (p *pdfRenderer) render(pdf, out string, maxPages int) (int, error) {
	in, err := fileStream(pdf, false)
	if err != nil {
		return 0, err
	}
	defer in.close()
	doc, err := p.load(in)
	if err != nil {
		return 0, err
	}
	defer doc.release()
	var count uint32
	if err := doc.call(documentPageCount, uintptr(unsafe.Pointer(&count))); err != nil {
		return 0, err
	}
	if int64(count) > int64(maxPages) {
		return 0, ErrSpoolTooManyPages
	}
	one := func(i uint32, dpi float64, name string) error {
		var page *comObject
		if err := doc.call(documentGetPage, uintptr(i), uintptr(unsafe.Pointer(&page))); err != nil {
			return err
		}
		defer page.close()
		return drawFile(page, dpi, out, name)
	}
	if count > 0 {
		if err := one(0, firstPageDPI, firstPageFile); err != nil {
			return 0, err
		}
	}
	for i := range count {
		if err := one(i, SpoolDPI, fmt.Sprintf("page-%04d.png", i)); err != nil {
			return 0, err
		}
	}
	return int(count), nil
}

func newDrawer() (pdfDrawer, error) { return newPDFRenderer() }
