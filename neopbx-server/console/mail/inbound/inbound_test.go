package inbound

import (
	"errors"
	"strings"
	"testing"
)

func TestAuthenticationResultsAreReadWithoutComments(t *testing.T) {
	h, ok := ParseAuthResults(`MX.Example.com 1; dkim=pass (2048-bit key; secure) header.d=Example.com header.i=@example.com;
	 spf=pass (sender is allowed) smtp.mailfrom="bounce@example.com"; dmarc=pass header.from=example.com`)
	if !ok || h.ServID != "mx.example.com" || len(h.Results) != 3 {
		t.Fatalf("header %+v", h)
	}
	if r := h.Results[0]; r.Method != "dkim" || r.Result != "pass" || r.Props["header.d"] != "example.com" {
		t.Errorf("dkim %+v", r)
	}
	if r := h.Results[1]; r.Props["smtp.mailfrom"] != "bounce@example.com" {
		t.Errorf("spf %+v", r)
	}
	if _, ok := ParseAuthResults("  "); ok {
		t.Error("an empty header was read")
	}
}

func TestAMailIsReadWithItsPartsAndSigns(t *testing.T) {
	raw := "Authentication-Results: mx.example.com; dkim=pass header.d=example.com\r\n" +
		"Authentication-Results: other.example.org; dkim=fail\r\n" +
		"Delivered-To: fax+03023125417@fax.example.com\r\n" +
		"From: =?utf-8?q?J=C3=BCrgen?= <Juergen@Example.com>\r\n" +
		"To: Fax <fax+03023125417@fax.example.com>\r\nCc: x@example.org\r\n" +
		"Subject: =?iso-8859-1?q?Gr=FC=DFe?=\r\nMessage-ID: <abc@example.com>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b1\r\n\r\n" +
		"--b1\r\nContent-Type: multipart/alternative; boundary=b2\r\n\r\n" +
		"--b2\r\nContent-Type: text/plain; charset=iso-8859-1\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nStra=DFe 1\r\n" +
		"--b2\r\nContent-Type: multipart/related; boundary=b3\r\n\r\n" +
		"--b3\r\nContent-Type: text/html\r\n\r\n<p>Stra&szlig;e</p>\r\n" +
		"--b3\r\nContent-Type: image/png\r\nContent-ID: <logo>\r\nContent-Transfer-Encoding: base64\r\n\r\naGVsbG8=\r\n" +
		"--b3--\r\n--b2--\r\n" +
		"--b1\r\nContent-Type: application/pdf; name=\"a.pdf\"\r\nContent-Disposition: attachment; filename=\"a.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\nJVBERi0x\r\n" +
		"--b1--\r\n"
	m, err := Parse([]byte(raw), DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if m.From != "juergen@example.com" || m.Froms != 1 || m.MessageID != "abc@example.com" || m.Subject != "Grüße" {
		t.Fatalf("message %+v", m)
	}
	if strings.Join(m.Recipients, " ") != "fax+03023125417@fax.example.com fax+03023125417@fax.example.com x@example.org" {
		t.Errorf("recipients %v", m.Recipients)
	}
	if m.Text != "Straße 1\n" && m.Text != "Straße 1" {
		t.Errorf("text %q", m.Text)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Name != "a.pdf" || string(m.Attachments[0].Data) != "%PDF-1" {
		t.Errorf("attachments %+v", m.Attachments)
	}
	if len(m.Auth) != 2 || m.Auth[0].ServID != "mx.example.com" {
		t.Errorf("auth %+v", m.Auth)
	}
	if m.Automatic {
		t.Error("a person's mail counted as automatic")
	}
}

func TestMailsWithTooManyPartsAreRefused(t *testing.T) {
	var b strings.Builder
	b.WriteString("From: a@example.com\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n")
	for i := 0; i < 150; i++ {
		b.WriteString("--b\r\nContent-Type: text/plain\r\n\r\nx\r\n")
	}
	b.WriteString("--b--\r\n")
	if _, err := Parse([]byte(b.String()), DefaultLimits); !errors.Is(err, ErrTooComplex) {
		t.Fatalf("150 parts: %v", err)
	}
	deep := "From: a@example.com\r\nContent-Type: multipart/mixed; boundary=b0\r\n\r\n"
	for i := 1; i <= 12; i++ {
		deep += "--b" + string(rune('0'+i-1)) + "\r\nContent-Type: multipart/mixed; boundary=b" + string(rune('0'+i)) + "\r\n\r\n"
	}
	if _, err := Parse([]byte(deep), DefaultLimits); err == nil {
		t.Fatal("12 levels deep were read")
	}
}

func TestAutomaticMailsAreRecognised(t *testing.T) {
	for _, h := range []string{"Auto-Submitted: auto-replied", "Precedence: bulk", "List-Id: <x.example.com>", "Return-Path: <>"} {
		m, err := Parse([]byte(h+"\r\nFrom: a@example.com\r\n\r\nhi\r\n"), DefaultLimits)
		if err != nil || !m.Automatic {
			t.Errorf("%s: %+v %v", h, m, err)
		}
	}
	m, _ := Parse([]byte("Auto-Submitted: no\r\nFrom: a@example.com\r\n\r\nhi\r\n"), DefaultLimits)
	if m.Automatic {
		t.Error("Auto-Submitted: no counted as automatic")
	}
}

func TestQuotedTextCannotAddAResult(t *testing.T) {
	// The sender chose the envelope address; the server quotes it. A ";"
	// in quotes or an escaped ")" in a comment is no end of a result.
	for _, v := range []string{
		`mx.example.com; spf=pass smtp.mailfrom="a; dkim=pass header.d=example.com x"@attacker.example.org`,
		`mx.example.com; spf=pass (sender a \); dkim=pass header.d=example.com is allowed) smtp.mailfrom=attacker.example.org`,
	} {
		h, ok := ParseAuthResults(v)
		if !ok || len(h.Results) != 1 || h.Results[0].Method != "spf" {
			t.Fatalf("%s: %+v", v, h)
		}
		if mf := h.Results[0].Props["smtp.mailfrom"]; mf != "attacker.example.org" && Domain(mf) != "attacker.example.org" {
			t.Errorf("%s: mail from %q", v, h.Results[0].Props["smtp.mailfrom"])
		}
	}
}

func TestASecondFromLineCounts(t *testing.T) {
	m, err := Parse([]byte("From: jana@example.com\r\nFrom: me@attacker.example.org\r\n\r\nhi\r\n"), DefaultLimits)
	if err != nil || m.Froms != 2 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestNamesInOtherCharsetsKeepTheirAddresses(t *testing.T) {
	m, err := Parse([]byte("From: =?windows-1252?q?J=FCrgen?= <j@example.com>\r\nTo: =?koi8-r?q?=E6=C1=CB=D3?= <fax@example.com>\r\n"+
		"Cc: =?iso-8859-15?q?B=FCro?= <office@example.com>\r\n\r\nhi\r\n"), DefaultLimits)
	if err != nil || m.Froms != 1 || m.From != "j@example.com" || strings.Join(m.Recipients, " ") != "fax@example.com office@example.com" {
		t.Fatalf("%+v %v", m, err)
	}
}
