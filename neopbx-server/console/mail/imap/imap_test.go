package imap_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/imap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/imaptest"
)

func TestTheClientReadsAndFlagsMails(t *testing.T) {
	for _, starttls := range []bool{false, true} {
		srv := imaptest.Start(t, imaptest.Options{User: "fax@example.com", Password: `p"w\ü`, StartTLS: starttls})
		a := srv.Add([]byte("Subject: one\r\n\r\nfirst\r\n"))
		b := srv.Add([]byte("Subject: two\r\n\r\nsecond\r\n"))
		security := imap.SecurityTLS
		if starttls {
			security = imap.SecurityStartTLS
		}
		c, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: security, RootCAs: srv.Roots})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Login("fax@example.com", "wrong"); !errors.Is(err, imap.ErrLogin) {
			t.Fatalf("wrong password: %v", err)
		}
		if err := c.Login("fax@example.com", `p"w\ü`); err != nil {
			t.Fatalf("login: %v", err)
		}
		if _, err := c.Select("Faxes"); !errors.Is(err, imap.ErrFolder) {
			t.Fatalf("missing folder: %v", err)
		}
		mb, err := c.Select("INBOX")
		if err != nil || mb.Exists != 2 || mb.UIDValidity != 7 {
			t.Fatalf("select %+v %v", mb, err)
		}
		uids, err := c.SearchUnseen()
		if err != nil || len(uids) != 2 || uids[0] != a || uids[1] != b {
			t.Fatalf("search %v %v", uids, err)
		}
		sizes, err := c.Sizes(uids)
		if err != nil || sizes[a] != len("Subject: one\r\n\r\nfirst\r\n") {
			t.Fatalf("sizes %v %v", sizes, err)
		}
		raw, err := c.Fetch(b, false)
		if err != nil || !strings.Contains(string(raw), "second") {
			t.Fatalf("fetch %q %v", raw, err)
		}
		head, err := c.Fetch(b, true)
		if err != nil || strings.Contains(string(head), "second") || !strings.Contains(string(head), "Subject: two") {
			t.Fatalf("header %q %v", head, err)
		}
		if err := c.Flag(a, `\Seen`, `\Deleted`); err != nil {
			t.Fatal(err)
		}
		if err := c.Expunge([]uint32{a}); err != nil {
			t.Fatal(err)
		}
		if err := c.Logout(); err != nil {
			t.Fatal(err)
		}
		if left := srv.Mails(); len(left) != 1 || left[0].UID != b || left[0].Seen {
			t.Fatalf("left %+v", left)
		}
	}
}

func TestALiteralOverTheLimitEndsTheConnection(t *testing.T) {
	srv := imaptest.Start(t, imaptest.Options{User: "u", Password: "p"})
	uid := srv.Add([]byte("Subject: big\r\n\r\n" + strings.Repeat("x", 4096)))
	c, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: imap.SecurityTLS, RootCAs: srv.Roots, MaxLiteral: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("u", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(uid, false); !errors.Is(err, imap.ErrTooLarge) {
		t.Fatalf("fetch over the limit: %v", err)
	}
}

func TestTheCertificateIsChecked(t *testing.T) {
	srv := imaptest.Start(t, imaptest.Options{User: "u", Password: "p"})
	if _, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: imap.SecurityTLS}); err == nil {
		t.Fatal("a certificate of no known authority was taken")
	}
	plain := imaptest.Start(t, imaptest.Options{User: "u", Password: "p", StartTLS: true})
	if _, err := imap.Dial(context.Background(), imap.Options{Host: plain.Host, Port: plain.Port, Security: imap.SecurityStartTLS}); err == nil {
		t.Fatal("STARTTLS with a certificate of no known authority was taken")
	}
}

func TestLinkLocalAddressesAreRefused(t *testing.T) {
	for _, host := range []string{"169.254.169.254", "64:ff9b::a9fe:a9fe", "64:ff9b:1:a9fe:a9:fe00::"} {
		if _, err := imap.Dial(t.Context(), imap.Options{Host: host, Port: 993, Security: imap.SecurityTLS}); !errors.Is(err, imap.ErrAddress) {
			t.Errorf("metadata address %s: %v", host, err)
		}
	}
}

func TestAnAnswerOverItsRoomEndsTheConnection(t *testing.T) {
	// Many literals under the limit add up: 8 MiB in one answer.
	srv := imaptest.Start(t, imaptest.Options{User: "u", Password: "p", Flood: 8 << 10})
	c, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: imap.SecurityTLS, RootCAs: srv.Roots, MaxLiteral: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("u", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SearchUnseen(); !errors.Is(err, imap.ErrTooLarge) {
		t.Fatalf("an answer of 8 MiB: %v", err)
	}
}

// With UIDPLUS only the mails the client took go: a mail another program
// flagged \Deleted stays (#790).
func TestExpungeRemovesOnlyTheGivenMails(t *testing.T) {
	srv := imaptest.Start(t, imaptest.Options{User: "u", Password: "p", UIDPlus: true})
	taken := srv.Add([]byte("Subject: fax\r\n\r\nx\r\n"))
	other := srv.Add([]byte("Subject: someone's\r\n\r\nx\r\n"))
	srv.MarkDeleted(other)
	c, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: imap.SecurityTLS, RootCAs: srv.Roots})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Login("u", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select("INBOX"); err != nil {
		t.Fatal(err)
	}
	if err := c.Flag(taken, `\Seen`, `\Deleted`); err != nil {
		t.Fatal(err)
	}
	if err := c.Expunge([]uint32{taken}); err != nil {
		t.Fatal(err)
	}
	if left := srv.Mails(); len(left) != 1 || left[0].UID != other {
		t.Fatalf("left %+v", left)
	}
}

// Folder names outside ASCII go in modified UTF-7 (RFC 3501, 5.1.3).
func TestFolderNamesAreSentInModifiedUTF7(t *testing.T) {
	for in, want := range map[string]string{
		"INBOX":              "INBOX",
		"Faxe & Briefe":      "Faxe &- Briefe",
		"Eingänge":           "Eing&AOQ-nge",
		"~peter/mail/台北/日本語": "~peter/mail/&U,BTFw-/&ZeVnLIqe-",
		"Sales&Ops-Fax":      "Sales&-Ops-Fax",
	} {
		if got := imap.EncodeFolder(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	// Each folder as the server names it, and how an admin may enter it:
	// as a mail program shows it, or in the encoded form (#2566). The last
	// name reads as modified UTF-7 too, and the server has it as it reads.
	for _, x := range []struct{ folder, typed string }{
		{"Eing&AOQ-nge", "Eingänge"},
		{"Eing&AOQ-nge", "Eing&AOQ-nge"},
		{"Faxe &- Briefe", "Faxe &- Briefe"},
		{"Sales&-Ops-Fax", "Sales&Ops-Fax"},
	} {
		srv := imaptest.Start(t, imaptest.Options{User: "u", Password: "p", Folder: x.folder})
		c, err := imap.Dial(context.Background(), imap.Options{Host: srv.Host, Port: srv.Port, Security: imap.SecurityTLS, RootCAs: srv.Roots})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err := c.Login("u", "p"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Select(x.typed); err != nil {
			t.Errorf("select %q on a server with %q: %v", x.typed, x.folder, err)
		}
		if _, err := c.Select("Tom&Jerry-Show"); !errors.Is(err, imap.ErrFolder) {
			t.Errorf("a folder the server does not have: %v", err)
		}
	}
}
