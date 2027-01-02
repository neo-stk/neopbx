package ari

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
)

func TestStoredRecordingsAreReadAndDeletedOverARI(t *testing.T) {
	s := newARIServer(t)
	c := s.client(t)
	s.answer(http.MethodGet, "/recordings/stored/neopbx-vm-c1-1/file", http.StatusOK, "RIFF fake wav bytes")
	var data bytes.Buffer
	if err := c.StoredRecording(t.Context(), "neopbx-vm-c1-1", &data); err != nil || data.String() != "RIFF fake wav bytes" {
		t.Fatalf("read %q, %v", data.String(), err)
	}
	if err := c.DeleteStoredRecording(t.Context(), "neopbx-vm-c1-1"); err != nil {
		t.Fatal(err)
	}
	reqs := s.recorded()
	if len(reqs) != 2 || reqs[1].Method != http.MethodDelete || reqs[1].Path != "/recordings/stored/neopbx-vm-c1-1" {
		t.Fatalf("requests %+v", reqs)
	}
	s.answer(http.MethodGet, "/recordings/stored/gone/file", http.StatusNotFound, `{"message":"Recording not found"}`)
	if err := c.StoredRecording(t.Context(), "gone", io.Discard); !errors.Is(err, asterisk.ErrNotFound) {
		t.Fatalf("a missing recording: %v", err)
	}
}
