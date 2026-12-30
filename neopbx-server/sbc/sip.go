package sbc

import (
	"bytes"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Message is a SIP message read just far enough for the tunnel: the start
// line, the headers in order and the body. The tunnel never makes its own
// transactions; it reads who a request is from, the SDP, and the end of a
// call, and writes the SDP back.
type Message struct {
	// Request is true for a request, false for a response.
	Request bool
	// Method of a request, upper case.
	Method string
	// RequestURI of a request.
	RequestURI string
	// Status and Reason of a response.
	Status int
	Reason string

	startLine string
	headers   []header
	Body      []byte
}

type header struct {
	name, value string
}

// compact maps the compact header forms of RFC 3261 7.3.3 to full names.
var compact = map[string]string{
	"i": "Call-ID", "m": "Contact", "e": "Content-Encoding", "l": "Content-Length",
	"c": "Content-Type", "f": "From", "s": "Subject", "k": "Supported", "t": "To", "v": "Via",
}

// ErrNotSIP is a message that is no SIP message.
var ErrNotSIP = errors.New("sbc: not a SIP message")

// ParseMessage reads one SIP message.
func ParseMessage(b []byte) (*Message, error) {
	head, body, ok := bytes.Cut(b, []byte("\r\n\r\n"))
	if !ok {
		if head, body, ok = bytes.Cut(b, []byte("\n\n")); !ok {
			return nil, ErrNotSIP
		}
	}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	m := &Message{startLine: strings.TrimSpace(lines[0])}
	parts := strings.SplitN(m.startLine, " ", 3)
	if len(parts) < 3 {
		return nil, ErrNotSIP
	}
	if strings.HasPrefix(parts[0], "SIP/2.0") {
		code, err := strconv.Atoi(parts[1])
		if err != nil || code < 100 || code > 699 {
			return nil, ErrNotSIP
		}
		m.Status, m.Reason = code, parts[2]
	} else {
		if parts[2] != "SIP/2.0" || parts[0] == "" {
			return nil, ErrNotSIP
		}
		m.Request, m.Method, m.RequestURI = true, strings.ToUpper(parts[0]), parts[1]
	}
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(m.headers) > 0 {
			m.headers[len(m.headers)-1].value += " " + strings.TrimSpace(line)
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil, ErrNotSIP
		}
		name = strings.TrimSpace(name)
		if full, ok := compact[strings.ToLower(name)]; ok {
			name = full
		}
		m.headers = append(m.headers, header{name: name, value: strings.TrimSpace(value)})
	}
	if n, err := strconv.Atoi(m.Header("Content-Length")); err == nil && n >= 0 && n < len(body) {
		body = body[:n]
	}
	m.Body = append([]byte(nil), body...)
	return m, nil
}

// Header is the first value of a header, "" when there is none.
func (m *Message) Header(name string) string {
	for _, h := range m.headers {
		if strings.EqualFold(h.name, name) {
			return h.value
		}
	}
	return ""
}

// Drop takes a header out, however its name is written.
func (m *Message) Drop(name string) {
	m.headers = slices.DeleteFunc(m.headers, func(h header) bool { return strings.EqualFold(h.name, name) })
}

// Headers are all values of a header.
func (m *Message) Headers(name string) []string {
	var out []string
	for _, h := range m.headers {
		if strings.EqualFold(h.name, name) {
			out = append(out, h.value)
		}
	}
	return out
}

// CallID is the Call-ID.
func (m *Message) CallID() string { return m.Header("Call-ID") }

// CSeqMethod is the method of the CSeq header.
func (m *Message) CSeqMethod() string {
	f := strings.Fields(m.Header("CSeq"))
	if len(f) < 2 {
		return ""
	}
	return strings.ToUpper(f[1])
}

// cseq is the number of the CSeq header, 0 without one.
func (m *Message) cseq() uint64 {
	f := strings.Fields(m.Header("CSeq"))
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseUint(f[0], 10, 32)
	return n
}

// callMethod is a request's method, or that of the request a response
// answers.
func (m *Message) callMethod() string {
	if m.Request {
		return m.Method
	}
	return m.CSeqMethod()
}

// negotiates reports whether the message carries an offer or an answer of
// a call. The SDP of others, such as a phone's answer to OPTIONS, only
// lists what it could do.
func (m *Message) negotiates() bool {
	switch m.callMethod() {
	case "INVITE", "ACK", "PRACK", "UPDATE":
		return m.HasSDP()
	}
	return false
}

// FromUser is the user part of From's URI.
func (m *Message) FromUser() string { return URIUser(m.Header("From")) }

// AuthUsers are the usernames of the Authorization and
// Proxy-Authorization headers: every username parameter of each, since a
// parser that takes the last of two would see another user than one that
// takes the first. A header without one gives "".
func (m *Message) AuthUsers() []string {
	var out []string
	for _, v := range append(m.Headers("Authorization"), m.Headers("Proxy-Authorization")...) {
		names := digestParams(v, "username")
		if len(names) == 0 {
			names = []string{""}
		}
		out = append(out, names...)
	}
	return out
}

// HasSDP reports whether the body is SDP.
func (m *Message) HasSDP() bool {
	ct := strings.ToLower(m.Header("Content-Type"))
	return len(m.Body) > 0 && strings.HasPrefix(strings.TrimSpace(ct), "application/sdp")
}

// Bytes writes the message with Content-Length set to the body's length.
func (m *Message) Bytes() []byte {
	var b bytes.Buffer
	b.WriteString(m.startLine)
	b.WriteString("\r\n")
	for _, h := range m.headers {
		if strings.EqualFold(h.name, "Content-Length") {
			continue
		}
		b.WriteString(h.name)
		b.WriteString(": ")
		b.WriteString(h.value)
		b.WriteString("\r\n")
	}
	b.WriteString("Content-Length: ")
	b.WriteString(strconv.Itoa(len(m.Body)))
	b.WriteString("\r\n\r\n")
	b.Write(m.Body)
	return b.Bytes()
}

// URIUser is the user of the first SIP URI in a header value such as
// `"Alice" <sip:dev-5@pbx.example.com>;tag=1`; "" when the URI has none.
func URIUser(v string) string {
	// A quoted display name may hold a '<' of its own; Asterisk reads the
	// URI after it, and so must the trust rule.
	if v = strings.TrimSpace(v); strings.HasPrefix(v, `"`) {
		end := 1
		for end < len(v) && v[end] != '"' {
			if v[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(v) {
			return ""
		}
		v = v[end+1:]
	}
	if i := strings.IndexByte(v, '<'); i >= 0 {
		v = v[i+1:]
		if j := strings.IndexByte(v, '>'); j >= 0 {
			v = v[:j]
		}
	}
	lower := strings.ToLower(v)
	switch {
	case strings.HasPrefix(lower, "sip:"):
		v = v[4:]
	case strings.HasPrefix(lower, "sips:"):
		v = v[5:]
	default:
		return ""
	}
	at := strings.IndexByte(v, '@')
	if at < 0 {
		return ""
	}
	user := v[:at]
	if i := strings.IndexByte(user, ';'); i >= 0 {
		user = user[:i]
	}
	if i := strings.IndexByte(user, ':'); i >= 0 {
		user = user[:i] // user:password
	}
	return user
}

// DigestParam is a parameter of a Digest credentials header, unquoted; the
// first when the header names it more than once.
func DigestParam(v, name string) string {
	if all := digestParams(v, name); len(all) > 0 {
		return all[0]
	}
	return ""
}

// digestParams are the values of every parameter of that name.
func digestParams(v, name string) []string {
	var out []string
	v = strings.TrimSpace(v)
	if len(v) >= 6 && strings.EqualFold(v[:6], "Digest") {
		v = v[6:]
	}
	for len(v) > 0 {
		v = strings.TrimLeft(v, " ,\t")
		eq := strings.IndexByte(v, '=')
		if eq < 0 {
			return out
		}
		key := strings.TrimSpace(v[:eq])
		v = strings.TrimLeft(v[eq+1:], " \t")
		var val string
		if strings.HasPrefix(v, `"`) {
			end := 1
			for end < len(v) && v[end] != '"' {
				if v[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(v) {
				return out
			}
			val, v = v[1:end], v[end+1:]
		} else {
			end := strings.IndexByte(v, ',')
			if end < 0 {
				end = len(v)
			}
			val, v = strings.TrimSpace(v[:end]), v[end:]
		}
		if strings.EqualFold(key, name) {
			out = append(out, val)
		}
	}
	return out
}

// PointContactsAt replaces the host and port of the URI in every Contact
// header with hostport and keeps the user and the parameters. The gateway
// does it to what Asterisk sends a phone, so the phone sends the requests
// of a dialog (ACK, BYE, re-INVITE) to the gateway instead of Asterisk's
// own address, which the office cannot reach. A REGISTER's answer lists
// the phone's own bindings and is left alone by the caller.
func (m *Message) PointContactsAt(hostport string) {
	for i, h := range m.headers {
		if strings.EqualFold(h.name, "Contact") {
			m.headers[i].value = pointURIAt(h.value, hostport)
		}
	}
}

// pointURIAt rewrites the host of one Contact value: `<sip:u@h:p;x>;y`,
// `"Name" <sips:h>` or a bare `sip:u@h:p;y`. A value without a SIP URI
// (`*`) stays as it is.
func pointURIAt(v, hostport string) string {
	start, end := 0, len(v)
	if i := strings.IndexByte(v, '<'); i >= 0 {
		j := strings.IndexByte(v[i:], '>')
		if j < 0 {
			return v
		}
		start, end = i+1, i+j
	}
	uri := v[start:end]
	lower := strings.ToLower(uri)
	scheme := 0
	switch {
	case strings.HasPrefix(lower, "sip:"):
		scheme = 4
	case strings.HasPrefix(lower, "sips:"):
		scheme = 5
	default:
		return v
	}
	hostAt := scheme
	if at := strings.IndexByte(uri, '@'); at >= 0 {
		hostAt = at + 1
	}
	// The host ends at the URI's parameters or headers; in a bare URI the
	// header's own parameters start at the same ';'.
	hostEnd := len(uri)
	if i := strings.IndexAny(uri[hostAt:], ";?"); i >= 0 {
		hostEnd = hostAt + i
	}
	return v[:start] + uri[:hostAt] + hostport + uri[hostEnd:] + v[end:]
}

// SetViaTransport names the transport of the first Via, the hop between
// the two ends of the tunnel: a phone on TCP answers over the transport
// that Via names, and Asterisk's end is always UDP.
func (m *Message) SetViaTransport(transport string) {
	for i, h := range m.headers {
		if !strings.EqualFold(h.name, "Via") {
			continue
		}
		proto, rest, ok := strings.Cut(h.value, " ")
		if j := strings.LastIndexByte(proto, '/'); ok && j > 0 {
			m.headers[i].value = proto[:j+1] + transport + " " + rest
		}
		return
	}
}

// SetContactTransport names the transport in the URI of every Contact, so
// a phone sends a call's later requests over it.
func (m *Message) SetContactTransport(transport string) {
	for i, h := range m.headers {
		if !strings.EqualFold(h.name, "Contact") {
			continue
		}
		start, end := strings.IndexByte(h.value, '<'), strings.IndexByte(h.value, '>')
		if start < 0 || end < start {
			if start >= 0 || strings.TrimSpace(h.value) == "*" {
				continue
			}
			// A bare URI's parameters would be the header's: it gets brackets
			uri, params, more := strings.Cut(h.value, ";")
			h.value = "<" + uri + ">"
			if more {
				h.value += ";" + params
			}
			start, end = 0, len(uri)+1
		}
		uri := h.value[start+1 : end]
		headers := ""
		if q := strings.IndexByte(uri, '?'); q >= 0 {
			uri, headers = uri[:q], uri[q:]
		}
		parts := strings.Split(uri, ";")
		kept := parts[:1]
		for _, p := range parts[1:] {
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(p)), "transport=") {
				kept = append(kept, p)
			}
		}
		m.headers[i].value = h.value[:start+1] + strings.Join(kept, ";") + ";transport=" + transport + headers + h.value[end:]
	}
}

// Response is a response to the request without a body, for the answers
// the tunnel gives itself (403 for a refused request, 503 while the
// tunnel is down). It copies Via, From, To, Call-ID and CSeq and adds a
// tag to To when it has none.
func Response(req *Message, status int, reason string) []byte {
	return ResponseWith(req, status, reason, nil, nil)
}

// ResponseWith is Response with more header lines and an SDP body.
func ResponseWith(req *Message, status int, reason string, headers []string, sdp []byte) []byte {
	var b bytes.Buffer
	b.WriteString("SIP/2.0 ")
	b.WriteString(strconv.Itoa(status))
	b.WriteByte(' ')
	b.WriteString(reason)
	b.WriteString("\r\n")
	for _, v := range req.Headers("Via") {
		b.WriteString("Via: " + v + "\r\n")
	}
	b.WriteString("From: " + req.Header("From") + "\r\n")
	to := req.Header("To")
	if !strings.Contains(strings.ToLower(to), ";tag=") {
		to += ";tag=nsbc" + strconv.FormatUint(uint64(SessionID(req.CallID(), 0)), 16)
	}
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Call-ID: " + req.CallID() + "\r\n")
	b.WriteString("CSeq: " + req.Header("CSeq") + "\r\n")
	b.WriteString("Server: neopbx-sbc\r\n")
	for _, h := range headers {
		b.WriteString(h + "\r\n")
	}
	if len(sdp) > 0 {
		b.WriteString("Content-Type: application/sdp\r\n")
	}
	b.WriteString("Content-Length: " + strconv.Itoa(len(sdp)) + "\r\n\r\n")
	b.Write(sdp)
	return b.Bytes()
}

// URI is the first URI of a header value such as `"Alice" <sip:a@b;x>;tag=1`,
// "" without one.
func URI(v string) string {
	inQuote, esc := false, false
	for i := 0; i < len(v); i++ {
		switch {
		case esc:
			esc = false
		case inQuote && v[i] == '\\':
			esc = true
		case v[i] == '"':
			inQuote = !inQuote
		case !inQuote && v[i] == '<':
			u, _, ok := strings.Cut(v[i+1:], ">")
			if !ok {
				return ""
			}
			u = strings.TrimSpace(u)
			low := strings.ToLower(u)
			if strings.HasPrefix(low, "sip:") || strings.HasPrefix(low, "sips:") {
				return u
			}
			return ""
		}
	}
	v, _, _ = strings.Cut(v, ";")
	v = strings.TrimSpace(v)
	low := strings.ToLower(v)
	if !strings.HasPrefix(low, "sip:") && !strings.HasPrefix(low, "sips:") {
		return ""
	}
	return v
}

// CSeqNumber is the number of the CSeq header, 0 without one.
func (m *Message) CSeqNumber() uint64 { return m.cseq() }

// Dialled is the number a request is for, "" when it names none.
func Dialled(m *Message) string {
	n, err := url.PathUnescape(URIUser(m.RequestURI))
	if err != nil || len(n) > 64 {
		return ""
	}
	return n
}

// GivenUpHeader marks a CANCEL whose phone has its answer from the gateway already: it
// would confirm no answer of the server's any more, so a call that was answered meanwhile
// is to end too. Only the gateway writes it: it takes the header out of what phones send,
// and says so with CanGiveUp.
const GivenUpHeader = "X-NeoPBX-Given-Up"

// Cancel is the CANCEL of a phone for its INVITE, from a gateway that gave the call up.
func Cancel(invite *Message) []byte {
	seq, _, _ := strings.Cut(strings.TrimSpace(invite.Header("CSeq")), " ")
	var b bytes.Buffer
	b.WriteString("CANCEL " + invite.RequestURI + " SIP/2.0\r\n")
	b.WriteString("Via: " + invite.Header("Via") + "\r\n")
	b.WriteString("Max-Forwards: 70\r\n")
	for _, v := range invite.Headers("Route") {
		b.WriteString("Route: " + v + "\r\n")
	}
	b.WriteString("From: " + invite.Header("From") + "\r\n")
	b.WriteString("To: " + invite.Header("To") + "\r\n")
	b.WriteString("Call-ID: " + invite.CallID() + "\r\n")
	b.WriteString("CSeq: " + seq + " CANCEL\r\n")
	b.WriteString(GivenUpHeader + ": yes\r\n")
	b.WriteString("Content-Length: 0\r\n\r\n")
	return b.Bytes()
}

// Redacted is the message for a log: the values of Authorization and
// Proxy-Authorization are cut, the body is left out.
func (m *Message) Redacted() string {
	var b strings.Builder
	b.WriteString(m.startLine)
	for _, h := range m.headers {
		v := h.value
		if strings.EqualFold(h.name, "Authorization") || strings.EqualFold(h.name, "Proxy-Authorization") {
			v = "Digest username=\"" + DigestParam(v, "username") + "\", ..."
		}
		b.WriteString(" | " + h.name + ": " + v)
	}
	if len(m.Body) > 0 {
		b.WriteString(" | (" + strconv.Itoa(len(m.Body)) + " bytes of body)")
	}
	return b.String()
}
