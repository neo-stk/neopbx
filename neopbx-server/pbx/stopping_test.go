package pbx

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
)

// An apply that the server's stop cuts short is no failure: it logs no
// ERROR and sets no last error, since the next start applies the change.
// A failure while the server runs still does both.
func TestAnApplyCutShortByTheStopIsNoFailure(t *testing.T) {
	h := newHarness(t)
	var buf bytes.Buffer
	before := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(before) })

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.svc.applyModel(ctx, "change", Model{}, context.Canceled); err == nil {
		t.Fatal("an apply cut short reported success")
	}
	if strings.Contains(buf.String(), "ERROR") {
		t.Errorf("an apply cut short by the stop logged an error:\n%s", buf.String())
	}
	if st := h.status(); st.Config.LastError != nil {
		t.Errorf("an apply cut short by the stop set the last error %+v", st.Config.LastError)
	}

	buf.Reset()
	if _, err := h.svc.applyModel(t.Context(), "change", Model{}, errors.New("the settings are unreadable")); err == nil {
		t.Fatal("a failed apply reported success")
	}
	if !strings.Contains(buf.String(), "ERROR: Asterisk's configuration was not applied") {
		t.Errorf("a failure while running logged no error:\n%s", buf.String())
	}
	if st := h.status(); st.Config.LastError == nil {
		t.Error("a failure while running set no last error")
	}
}
