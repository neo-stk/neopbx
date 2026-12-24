package faxprinter

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// WarmRenderer keeps one Windows renderer ready for the next printout:
// this program's "render" command started and Windows' PDF renderer loaded,
// which a print would otherwise wait for before its first page is drawn. Each
// renderer draws one printout and ends, and the next one starts after it,
// so a renderer never carries anything from one printout to the next. A
// renderer that is not there, has ended or does not answer leaves the
// printout to one started for it (Cold).
type WarmRenderer struct {
	// Command makes a renderer's process (ServeRender).
	Command func() *exec.Cmd
	// Cold draws a printout when no warm renderer does.
	Cold func(pdf, out string) ([]string, error)
	// Limit is how long one printout may take.
	Limit time.Duration
	// Log says which renderer drew a printout, or nil.
	Log func(string)

	mu     sync.Mutex
	next   *warmRenderer
	closed bool
	// off: no renderer waits ("Keep the fax preview ready" off); each print starts its own
	off bool
}

type warmRenderer struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

// NewWarmRenderer is the renderer of Windows' fax printer.
func NewWarmRenderer() *WarmRenderer {
	return &WarmRenderer{
		Command: func() *exec.Cmd {
			return exec.Command(selfProgram(), "render")
		},
		Cold:  RenderWithWindows,
		Limit: 5 * time.Minute,
	}
}

// selfProgram is this program's own file; the tests name another.
var selfProgram = func() string {
	self, _ := os.Executable()
	return self
}

// RenderWithWindows draws a PDF's pages with Windows' own PDF renderer, in a process of its own.
func RenderWithWindows(pdf, out string) ([]string, error) {
	if strings.ContainsAny(pdf+out, "\t\r\n") {
		return nil, errors.New("faxprinter: a path with a tab or a line break")
	}
	stdout, errOut, _ := run(pdf+"\t"+out+"\n", 5*time.Minute, selfProgram(), "render")
	return renderResult(stdout, errOut, out)
}

// Start starts the next renderer unless one waits already or the renderer
// is closed: never more than one waits.
func (w *WarmRenderer) Start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.off || w.next != nil {
		return
	}
	cmd := w.Command()
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	lines := make(chan string, 64)
	go func() {
		scan := bufio.NewScanner(out)
		scan.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for scan.Scan() {
			lines <- scan.Text()
		}
		close(lines)
		_ = cmd.Wait()
	}()
	w.next = &warmRenderer{cmd: cmd, in: in, lines: lines}
}

// SetReady turns the renderer that waits for the next print on or off. Off,
// the one that waits ends and each print starts its own, as before.
func (w *WarmRenderer) SetReady(on bool) {
	w.mu.Lock()
	w.off = !on
	if !on && w.next != nil {
		w.next.end()
		w.next = nil
	}
	w.mu.Unlock()
	if on {
		w.Start()
	}
}

// Close ends the renderer that waits; none starts after it.
func (w *WarmRenderer) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.next != nil {
		w.next.end()
		w.next = nil
	}
}

func (r *warmRenderer) end() {
	_ = r.in.Close()
	if r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
}

// Render draws a printout with the renderer that waits, or with one started
// for it, and starts the next.
func (w *WarmRenderer) Render(pdf, out string) ([]string, error) {
	w.mu.Lock()
	r := w.next
	w.next = nil
	w.mu.Unlock()
	defer w.Start()
	if r != nil {
		if result, answered := r.draw(pdf, out, w.Limit); answered {
			w.log("spool: the waiting renderer drew it")
			return result.files, result.err
		}
		r.end()
		// What it may have drawn goes: the cold renderer counts the pages it finds
		_ = os.RemoveAll(out)
		_ = os.MkdirAll(out, 0o700)
	}
	w.log("spool: a renderer started for it draws it")
	return w.Cold(pdf, out)
}

func (w *WarmRenderer) log(line string) {
	if w.Log != nil {
		w.Log(line)
	}
}

type renderResultOf struct {
	files []string
	err   error
}

// draw hands the renderer one printout; answered is false when it ended or
// went quiet before it said what it drew.
func (r *warmRenderer) draw(pdf, out string, limit time.Duration) (renderResultOf, bool) {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	// One still loading is waited for: it is ready sooner than a new one
	for ready := false; !ready; {
		select {
		case line, open := <-r.lines:
			if !open {
				return renderResultOf{}, false
			}
			ready = strings.TrimSpace(line) == "READY"
		case <-deadline.C:
			return renderResultOf{}, false
		}
	}
	// A tab or a line break in a path (no Windows path has one) would split the request: left to a cold renderer
	if strings.ContainsAny(pdf+out, "\t\r\n") {
		return renderResultOf{}, false
	}
	if _, err := io.WriteString(r.in, pdf+"\t"+out+"\n"); err != nil {
		return renderResultOf{}, false
	}
	var said []string
	for {
		select {
		case line, open := <-r.lines:
			if !open {
				if len(said) == 0 {
					return renderResultOf{}, false
				}
				files, err := renderResult(strings.Join(said, "\n"), "", out)
				return renderResultOf{files, err}, true
			}
			if strings.TrimSpace(line) != "" {
				said = append(said, line)
			}
		case <-deadline.C:
			return renderResultOf{}, false
		}
	}
}
