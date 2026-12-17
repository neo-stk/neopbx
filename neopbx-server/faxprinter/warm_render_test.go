//go:build !windows

package faxprinter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// fakeRenderer is a renderer as a shell script: it says READY, reads the
// request, and draws pages files into the request's folder.
const fakeRenderer = `echo READY
read line
out=$(printf '%s' "$line" | cut -f2)
: > "$out/page-0000.png"; : > "$out/page-0001.png"
echo "PAGES 2"`

type renderers struct {
	started atomic.Int32
	cold    atomic.Int32
}

func (r *renderers) warm(script string) *WarmRenderer {
	return &WarmRenderer{
		Command: func() *exec.Cmd {
			r.started.Add(1)
			return exec.Command("sh", "-c", script)
		},
		Cold: func(pdf, out string) ([]string, error) {
			r.cold.Add(1)
			files := []string{filepath.Join(out, "page-0000.png")}
			return files, os.WriteFile(files[0], nil, 0o600)
		},
		Limit: 2 * time.Second,
	}
}

func folder(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "printout")
	if err := os.MkdirAll(out, 0o700); err != nil {
		t.Fatal(err)
	}
	return out
}

// A print is drawn by the renderer that waits, and the next one starts at
// once: at most one waits.
func TestTheWarmRendererDrawsThePrintAndTheNextWaits(t *testing.T) {
	var r renderers
	w := r.warm(fakeRenderer)
	defer w.Close()
	w.Start()
	w.Start()
	if n := r.started.Load(); n != 1 {
		t.Fatalf("%d renderers wait, want 1", n)
	}
	for print := range 2 {
		files, err := w.Render(filepath.Join(t.TempDir(), "x.pdf"), folder(t))
		if err != nil || len(files) != 2 || !strings.HasSuffix(files[1], "page-0001.png") {
			t.Fatalf("print %d: %v %v", print, files, err)
		}
	}
	if r.cold.Load() != 0 {
		t.Errorf("%d prints drawn cold", r.cold.Load())
	}
	if n := r.started.Load(); n != 3 {
		t.Errorf("%d renderers started for two prints, want 3 (one waits after them)", n)
	}
}

// A renderer that ended, or one that went quiet, leaves the print to one
// started for it, and is ended.
func TestAPrintIsDrawnColdWhenTheWarmRendererEndedOrHangs(t *testing.T) {
	for name, script := range map[string]string{
		"ended":        "exit 3",
		"quiet":        "echo READY; read line; sleep 30",
		"never ready":  "sleep 30",
		"setup failed": "echo 'FAILED no PDF renderer'",
	} {
		var r renderers
		w := r.warm(script)
		w.Start()
		start := time.Now()
		files, err := w.Render(filepath.Join(t.TempDir(), "x.pdf"), folder(t))
		if err != nil || len(files) != 1 || r.cold.Load() != 1 {
			t.Errorf("%s: %v %v, %d cold", name, files, err, r.cold.Load())
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: the print waited %v", name, took)
		}
		w.Close()
	}
}

// A renderer that drew and failed says why; the printout is not drawn again
// cold, as take draws it once more itself.
func TestTheWarmRenderersFailureIsTheAnswer(t *testing.T) {
	var r renderers
	w := r.warm("echo READY; read line; echo 'FAILED The file is damaged.'")
	defer w.Close()
	w.Start()
	_, err := w.Render(filepath.Join(t.TempDir(), "x.pdf"), folder(t))
	if err == nil || !strings.Contains(err.Error(), "The file is damaged.") || r.cold.Load() != 0 {
		t.Errorf("%v, %d cold", err, r.cold.Load())
	}
}

// Closed with the program: the renderer that waits ends, and none starts.
func TestAClosedWarmRendererEndsTheOneThatWaits(t *testing.T) {
	var r renderers
	w := r.warm("echo READY; read line; sleep 30")
	w.Start()
	w.mu.Lock()
	waiting := w.next.cmd
	w.mu.Unlock()
	w.Close()
	ended := make(chan struct{})
	go func() {
		for waiting.Process.Signal(syscall.Signal(0)) == nil {
			time.Sleep(10 * time.Millisecond)
		}
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting renderer still runs after Close")
	}
	w.Start()
	if n := r.started.Load(); n != 1 {
		t.Errorf("%d renderers started, want none after Close", n)
	}
}

// A path the request line cannot carry is drawn by a renderer started for it.
func TestAPathWithATabIsDrawnCold(t *testing.T) {
	var r renderers
	w := r.warm(fakeRenderer)
	defer w.Close()
	w.Start()
	files, err := w.Render(filepath.Join(t.TempDir(), "a\tb.pdf"), folder(t))
	if err != nil || len(files) != 1 || r.cold.Load() != 1 {
		t.Errorf("%v %v, %d cold", files, err, r.cold.Load())
	}
}

// "Keep the fax preview ready" off: the renderer that waits ends, and each
// print starts its own; on again, one waits again.
func TestTheWaitingRendererFollowsTheSetting(t *testing.T) {
	var r renderers
	w := r.warm(fakeRenderer)
	defer w.Close()
	w.Start()
	w.SetReady(false)
	w.mu.Lock()
	waiting := w.next
	w.mu.Unlock()
	if waiting != nil {
		t.Fatal("a renderer waits with the setting off")
	}
	files, err := w.Render(filepath.Join(t.TempDir(), "x.pdf"), folder(t))
	if err != nil || len(files) != 1 || r.cold.Load() != 1 {
		t.Fatalf("off: %v %v, %d cold", files, err, r.cold.Load())
	}
	w.mu.Lock()
	waiting = w.next
	w.mu.Unlock()
	if waiting != nil {
		t.Fatal("a renderer started after a print with the setting off")
	}
	w.SetReady(true)
	if _, err := w.Render(filepath.Join(t.TempDir(), "x.pdf"), folder(t)); err != nil || r.cold.Load() != 1 {
		t.Fatalf("on again: %v, %d cold", err, r.cold.Load())
	}
}
