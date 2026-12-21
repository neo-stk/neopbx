package certs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A pair whose certificate cannot be written leaves the key the folder
// had, so the key and the certificate never belong to two pairs; a pair
// that is written replaces both (#2536).
func TestASavedPairIsWholeOrNotThere(t *testing.T) {
	s := NewStore(t.TempDir())
	now := time.Now()
	old, err := SelfSigned("pbx.example", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(SourceSelfSigned, old); err != nil {
		t.Fatal(err)
	}
	next, err := SelfSigned("pbx.example", now)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Path(), string(SourceSelfSigned))
	// The certificate's place is taken by a folder with a file in it, so
	// its rename fails after the key's
	cert := filepath.Join(dir, CertFile)
	if err := os.Remove(cert); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cert, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(SourceSelfSigned, next); err == nil {
		t.Fatal("the save went through over a folder")
	}
	if key, _ := os.ReadFile(filepath.Join(dir, KeyFile)); !bytes.Equal(key, old.KeyPEM) {
		t.Error("a failed save left the new key beside a certificate that is not its own")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Errorf("a failed save left %v", left)
	}
	if err := os.RemoveAll(cert); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(SourceSelfSigned, next); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(SourceSelfSigned); err != nil || got == nil || !bytes.Equal(got.KeyPEM, next.KeyPEM) || !bytes.Equal(got.CertPEM, next.CertPEM) {
		t.Errorf("the saved pair reads %v, %v", got, err)
	}
}
