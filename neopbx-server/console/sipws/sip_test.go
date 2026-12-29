package sipws

import (
	"strings"
	"testing"
)

func sipMsg(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n") + "\r\n\r\n")
}

// What the browser may send on the socket of dev-web1, and what it may not.
func TestOnlyTheDevicesOwnRequestsPass(t *testing.T) {
	const me = "dev-web1"
	cases := []struct {
		name string
		msg  []byte
		want error
	}{
		{"register as itself", sipMsg("REGISTER sip:pbx.example SIP/2.0", `From: "Ada" <sip:dev-web1@pbx.example>;tag=a1`, "To: <sip:dev-web1@pbx.example>", "Call-ID: x"), nil},
		{"compact headers", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "f: <sip:dev-web1@pbx.example>;tag=a1", "t: <sip:202@pbx.example>"), nil},
		{"credentials of itself", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>",
			`Authorization: Digest algorithm=MD5, username="dev-web1", realm="neopbx", nonce="n", uri="sip:pbx.example", response="r"`), nil},
		{"a keep-alive answer", []byte("\r\n"), nil},
		{"a keep-alive ping", []byte("\r\n\r\n"), nil},
		{"many line breaks", []byte("\r\n\r\n\r\n\r\n\r\n"), errNotSIP},
		{"an empty message", []byte(""), errNotSIP},
		{"a response", sipMsg("SIP/2.0 200 OK", "From: <sip:202@pbx.example>;tag=x", "To: <sip:dev-other@pbx.example>;tag=y"), nil},
		{"a request inside a dialog Asterisk opened", sipMsg("BYE sip:asterisk@127.0.0.1 SIP/2.0", "From: <sip:dev-web1@127.0.0.1>;tag=b", `To: "202" <sip:202@pbx.example>;tag=a`), nil},
		{"in-dialog with another From", sipMsg("INFO sip:asterisk SIP/2.0", "From: <sip:somebody@pbx.example>;tag=b", "To: <sip:202@pbx.example>;tag=a"), nil},
		{"register as another device", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web2@pbx.example>;tag=a", "To: <sip:dev-web2@pbx.example>"), errFromUser},
		{"call as another device", sipMsg("INVITE sip:110@pbx.example SIP/2.0", "From: <sip:dev-desk1@pbx.example>;tag=a", "To: <sip:110@pbx.example>"), errFromUser},
		{"From without a URI user", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:pbx.example>;tag=a", "To: <sip:202@pbx.example>"), errFromUser},
		{"a display name that hides the user", sipMsg("INVITE sip:202@pbx.example SIP/2.0", `From: "<sip:dev-web1@x>" <sip:dev-web2@pbx.example>;tag=a`, "To: <sip:202@pbx.example>"), errFromUser},
		{"a tag only in the To display name", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web2@pbx.example>;tag=a", `To: "x;tag=1" <sip:202@pbx.example>`), errFromUser},
		{"credentials of another device", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>",
			`Authorization: Digest username="dev-web2", realm="neopbx", nonce="n", uri="sip:pbx.example", response="r"`), errAuthUser},
		{"proxy credentials of another device", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:202@pbx.example>;tag=z",
			`Proxy-Authorization: Digest username="dev-web2", realm="neopbx"`), errAuthUser},
		{"credentials that are not Digest", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>",
			"Authorization: Basic ZGV2LXdlYjE6eA=="), errAuthUser},
		{"a method a web caller does not use", sipMsg("PUBLISH sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>"), errMethod},
		{"not SIP", []byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"), errNotSIP},
		{"without From", sipMsg("OPTIONS sip:pbx.example SIP/2.0", "To: <sip:pbx.example>"), errMissingFrom},
		{"without To", sipMsg("OPTIONS sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a"), errMissingTo},
		{"From twice", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web2@pbx.example>;tag=a", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:202@pbx.example>"), errTwice},
		{"To twice", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web2@pbx.example>;tag=a", "To: <sip:202@pbx.example>", "t: <sip:202@pbx.example>;tag=x"), errTwice},
		{"a header behind a bare LF", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a\nFrom: <sip:dev-web2@pbx.example>;tag=a", "To: <sip:202@pbx.example>"), errLineEnd},
		{"credentials behind a bare CR", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>",
			`X-Note: a`+"\r"+`Authorization: Digest username="dev-web2", realm="neopbx"`), errLineEnd},
		{"a body with bare line feeds", []byte("MESSAGE sip:202@pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:202@pbx.example>\r\nContent-Length: 18\r\n\r\nline one\nline two\r"), nil},
		{"the Contact of a client", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", `Contact: <sip:q1w2@abc.invalid;transport=ws>;+sip.instance="<urn:uuid:1>";expires=300`), nil},
		{"a Contact that brings a header", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", "Contact: <sip:q1w2@abc.invalid;transport=ws?X-NeoPBX-Callback=stays>"), errContact},
		{"a short Contact that brings a header", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", "m : <sip:q1w2@abc.invalid>, <sip:q1w2@abc.invalid?X-NeoPBX-Callback=stays>"), errContact},
		{"a folded Contact that brings a header", sipMsg("SIP/2.0 200 OK", "Contact:", " <sip:q1w2@abc.invalid?X-NeoPBX-Callback=stays>"), errContact},
		{"an answer whose Contact brings a header", sipMsg("SIP/2.0 302 Moved Temporarily", "From: <sip:202@pbx.example>;tag=x", "To: <sip:dev-web1@pbx.example>;tag=y", "Contact: <sip:203@pbx.example?X-NeoPBX-Callback=stays>"), errContact},
		{"an escaped question mark in the user part of a Contact", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", "Contact: <sip:q1w2%3fX-NeoPBX-Callback%3dstays@abc.invalid;transport=ws>"), errContact},
		{"an escaped question mark in a URI parameter of a Contact", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", "Contact: <sip:q1w2@abc.invalid;transport=ws;x=%3FX-NeoPBX-Callback%3dstays>"), errContact},
		{"an escaped question mark in a URI with a host only of a Contact", sipMsg("REGISTER sip:pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", "To: <sip:dev-web1@pbx.example>", "Contact: <sip:abc.invalid;x=%3fX-NeoPBX-Callback%3dstays>"), errContact},
		{"a transfer to a call that waits", sipMsg("REFER sip:asterisk SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=b", "To: <sip:202@pbx.example>;tag=a", "Contact: <sip:q1w2@abc.invalid>", "Refer-To: <sip:203@pbx.example?Replaces=x>"), nil},
		{"a folded header", sipMsg("INVITE sip:202@pbx.example SIP/2.0", "From: <sip:dev-web1@pbx.example>;tag=a", " ;x=y", "To: <sip:202@pbx.example>"), errHeaderFolded},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := checkFromBrowser(c.msg, me); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// A frame holds one whole message, from a device and from a guest.
func TestAFrameHoldsOneMessage(t *testing.T) {
	const ok, from, bye = "SIP/2.0 200 OK\r\n", "From: <sip:x@y>;tag=1\r\n", "BYE sip:x@y SIP/2.0\r\n\r\n"
	for _, c := range []struct {
		name, frame string
		want        error
	}{
		{"with its body", ok + "Content-Length: 4\r\n\r\nv=0\n", nil},
		{"a body in bytes, not letters", ok + "l : 3\t\r\n\r\nü1", nil},
		{"line breaks behind it", ok + "Content-Length: 0\r\n\r\n\r\n\r\n", nil},
		{"a header like the short form", ok + "Location: x\r\nContent-Type: a/b\r\n\r\n", nil},
		{"a second message", ok + "Content-Length: 0\r\n\r\n" + bye, errFrame},
		{"a second message behind line breaks", ok + "Content-Length: 0\r\n\r\n\r\n\r\n" + bye, errFrame},
		{"a second message behind a body", ok + "l: 4\r\n\r\nv=0\n" + bye, errFrame},
		{"a body without its length", ok + from + "\r\n" + bye, errFrame},
		{"a body shorter than its length", ok + "Content-Length: 9\r\n\r\nv=0\n", errFrame},
		{"two lengths", ok + "Content-Length: 25\r\nL: 0\r\n\r\n" + bye, errTwice},
		{"a length that is no number", ok + "Content-Length: -1\r\n\r\n" + bye, errNotSIP},
		{"a length on the next line", ok + "Content-Length:\r\n 0\r\n\r\n" + bye, errNotSIP},
		{"a length behind a bare LF", ok + "X: a\nContent-Length: 0\r\n\r\n" + bye, errLineEnd},
		{"an empty line of bare LFs", ok + "Content-Length: 0\r\nX: a\n\r\n" + bye, errLineEnd},
	} {
		if got := checkFromBrowser([]byte(c.frame), "dev-web1"); got != c.want {
			t.Errorf("%s, a device: %v, want %v", c.name, got, c.want)
		}
		if got := checkFromGuest([]byte(c.frame), guestUser); got != c.want {
			t.Errorf("%s, a guest: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDigestUsernameReadsQuotedAndPlainValues(t *testing.T) {
	for in, want := range map[string]string{
		`Digest username="dev-a", realm="neopbx"`:            "dev-a",
		`Digest realm="a,b", username="dev-b"`:               "dev-b",
		`Digest realm="say \"hi\"", username=dev-c, nonce=x`: "dev-c",
		`digest  username = "dev-d"`:                         "dev-d",
	} {
		if got, ok := digestUsername(in); !ok || got != want {
			t.Errorf("%s: got %q %v, want %q", in, got, ok, want)
		}
	}
	if _, ok := digestUsername(`Digest realm="neopbx"`); ok {
		t.Error("a credential without a username was read")
	}
}
