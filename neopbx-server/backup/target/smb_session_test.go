package target_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/cloudsoda/go-smb2/smbtest"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// The server has to show that it knows this person: every answer is signed with
// a key from their password, and a session for a guest is none.
func TestAShareOpensOnlyInASessionOfThePerson(t *testing.T) {
	t.Parallel()
	for way, want := range map[smbtest.Way]string{
		smbtest.Proper:   "",
		smbtest.Guest:    "did not accept the sign-in as Anna",
		smbtest.Nameless: "did not accept the sign-in as Anna",
		smbtest.Early:    "did not accept the sign-in as Anna",
		smbtest.Unsigned: "signature",
		smbtest.Changed:  "changed what the two agreed on",
		smbtest.Encrypts: "",
		smbtest.Clear:    "unencrypted answer",
	} {
		t.Run(string(way), func(t *testing.T) {
			t.Parallel()
			tg, err := target.OpenBackups(t.Context(), smbAt(t, way, "a password"), target.Options{Timeout: 10 * time.Second})
			if err == nil {
				defer tg.Close()
			}
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Fatalf("%v, want %q", err, want)
			}
			// From SMB 3 on it is encrypted, though the server does not ask for it
			if want == "" && tg.OpenLine() != (way != smbtest.Encrypts) {
				t.Errorf("readable on the way: %v", tg.OpenLine())
			}
		})
	}
	if _, err := target.Open(t.Context(), smbAt(t, smbtest.Proper, "another one"), target.Options{Timeout: 10 * time.Second}); err == nil {
		t.Error("signed in with a wrong password")
	}
}

// smbAt starts a server that knows Anna by "a password", and answers the
// settings of a target on it that tries the given one.
func smbAt(t *testing.T, way smbtest.Way, password string) target.Settings {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go smbtest.Serve(c, way, "Anna", "a password")
		}
	}()
	return target.Settings{Kind: target.KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "Anna", Password: password, AllowedNetworks: []string{"127.0.0.1"}}
}
