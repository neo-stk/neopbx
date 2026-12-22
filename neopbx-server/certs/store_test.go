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

// A server cut off anywhere while it writes a new pair starts with the old
// pair or the new one, and the next Save goes through (#2536).
func TestAPairWhoseWritingWasCutOffIsOldOrNew(t *testing.T) {
	now := time.Now()
	var pairs [3]*Bundle
	for i := range pairs {
		var err error
		if pairs[i], err = SelfSigned("pbx.example", now); err != nil {
			t.Fatal(err)
		}
	}
	old, next, last := pairs[0], pairs[1], pairs[2]
	t.Cleanup(func() { rename = os.Rename })
	is := func(s *Store, b *Bundle) bool {
		got, err := s.Load(SourceSelfSigned)
		if err != nil || got == nil {
			t.Fatalf("no pair after the cut: %v, %v", got, err)
		}
		return bytes.Equal(got.KeyPEM, b.KeyPEM) && bytes.Equal(got.CertPEM, b.CertPEM)
	}
	cuts := 0
	for at := 1; ; at++ {
		s := NewStore(t.TempDir())
		rename = os.Rename
		if err := s.Save(SourceSelfSigned, old); err != nil {
			t.Fatal(err)
		}
		n, cut := 0, false
		rename = func(from, to string) error {
			if n++; n == at {
				panic("cut off")
			}
			return os.Rename(from, to)
		}
		func() {
			defer func() { cut = recover() != nil }()
			_ = s.Save(SourceSelfSigned, next)
		}()
		rename = os.Rename
		if !cut {
			break
		}
		cuts++
		if !is(s, old) && !is(s, next) {
			t.Errorf("cut off before rename %d: neither the old pair nor the new one", at)
		}
		if err := s.Save(SourceSelfSigned, last); err != nil || !is(s, last) {
			t.Errorf("the Save after a cut before rename %d: %v", at, err)
		}
	}
	if cuts < 2 {
		t.Fatalf("%d renames were cut off, want the key's and the certificate's among them", cuts)
	}
}
