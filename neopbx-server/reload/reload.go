// Package reload runs what a SIGHUP asks for: reading settings, certificates
// and language files again without a restart.
package reload

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Handler holds the parts of a reload.
type Handler struct {
	parts []func() error
}

// NewHandler returns a Handler without parts.
func NewHandler() *Handler { return &Handler{} }

// OnReload adds a part. The parts run one after the other in the order they
// were added. Add them all before ListenSIGHUP.
func (h *Handler) OnReload(part func() error) {
	h.parts = append(h.parts, part)
}

// ListenSIGHUP runs a reload for every SIGHUP until done is closed. It
// returns at once. Rounds never overlap: signals that come while one runs
// lead to one more round after it, so the last change on disk is always
// read.
func (h *Handler) ListenSIGHUP(done <-chan struct{}) {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		defer signal.Stop(hup)
		for {
			select {
			case <-done:
				return
			case <-hup:
				h.round()
			}
		}
	}()
}

// round runs every part, also after one that failed: a language file that
// does not read is no reason to keep an old certificate.
func (h *Handler) round() {
	logging.Logf("reload", "SIGHUP: reading the settings, the certificates and the language files again")
	began := time.Now()
	failed := 0
	for i, part := range h.parts {
		if err := part(); err != nil {
			logging.Logf("reload", "ERROR: step %d of %d failed: %v", i+1, len(h.parts), err)
			failed++
		}
	}
	if failed == 0 {
		logging.Logf("reload", "Done in %s", time.Since(began).Round(time.Millisecond))
	}
}
