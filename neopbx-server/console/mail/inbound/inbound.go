// Package inbound reads a mail the server received (RFC 5322 with MIME):
// the sender, the addresses it went to, the subject, the text, the
// attachments, the receiving server's checks (Authentication-Results,
// RFC 8601) and the signs of an automatic mail that must not be answered.
//
// The mail comes from anyone, so the reader has limits: the size of the
// whole mail, the number of parts and how deep they nest. It never runs
// or renders anything; HTML parts are only told apart from text.
package inbound

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
)

// Limits bound what Parse reads.
type Limits struct {
	// MaxParts is the most MIME parts; MaxDepth how deep multiparts nest.
	MaxParts int
	MaxDepth int
	// MaxText is the most bytes of text kept.
	MaxText int
}

// DefaultLimits are the limits of a mail to the fax mailbox.
var DefaultLimits = Limits{MaxParts: 100, MaxDepth: 8, MaxText: 64 << 10}

// ErrMalformed is a mail that cannot be read.
var ErrMalformed = errors.New("inbound: the mail cannot be read")

// ErrTooComplex is a mail with more parts or deeper nesting than the
// limits.
var ErrTooComplex = errors.New("inbound: the mail has too many parts")

// Attachment is one attached file.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// AuthResult is one check of an Authentication-Results header:
// "dkim=pass header.d=example.com".
type AuthResult struct {
	Method string
	Result string
	// Props are the properties in lower case keys: "header.d",
	// "header.from", "smtp.mailfrom".
	Props map[string]string
}

// AuthHeader is one Authentication-Results header.
type AuthHeader struct {
	// ServID is the authserv-id: the server that wrote the header.
	ServID  string
	Results []AuthResult
}

// Signature is a DKIM-Signature header (RFC 6376) as far as the checks
// need it: the domain that signed, the header fields it covers and
// whether it covers only part of the body. Whether it is valid is the
// receiving server's to say (Authentication-Results).
type Signature struct {
	// Domain is d= in lower case.
	Domain string
	// Fields are the names of h= in lower case.
	Fields []string
	// BodyLength says l= is set: text added after the signed part of the
	// body keeps the signature valid.
	BodyLength bool
}

// Message is a read mail.
type Message struct {
	// MessageID is the Message-ID without angle brackets, "" for none.
	MessageID string
	// From is the sender's address in lower case; Froms counts the
	// addresses of the From line, and each further From line as one more.
	From  string
	Froms int
	// Recipients are the addresses the mail went to: Delivered-To and
	// X-Original-To (written by the receiving server) first, then To and
	// Cc, in lower case.
	Recipients []string
	// Envelope are the addresses of Delivered-To and X-Original-To; To and
	// Cc those of the header lines the sender wrote. All in lower case.
	Envelope []string
	To, Cc   []string
	// Lines counts the header lines by name in lower case.
	Lines map[string]int
	// Date is the Date line, zero when it is missing or unreadable.
	Date time.Time
	// Signatures are the DKIM-Signature lines, readable or not.
	Signatures []Signature
	Subject    string
	// Text is the first text/plain part, as UTF-8.
	Text string
	// Attachments are the parts that are files, in order. Parts marked
	// inline inside multipart/related (pictures of an HTML body) are not
	// attachments.
	Attachments []Attachment
	// Auth are the Authentication-Results headers, the top one first.
	Auth []AuthHeader
	// Automatic says the mail must not be answered: an auto-reply, a
	// bounce, a list mail.
	Automatic bool
}

// Parse reads a mail. A mail whose header is all it has (as fetched for a
// mail too large to fetch whole) gives a message without text and
// attachments.
func Parse(raw []byte, lim Limits) (*Message, error) {
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrMalformed
	}
	out := &Message{Lines: map[string]int{}}
	h := m.Header
	for k, v := range h {
		out.Lines[strings.ToLower(k)] += len(v)
	}
	if d, err := h.Date(); err == nil {
		out.Date = d
	}
	for _, v := range h["Dkim-Signature"] {
		out.Signatures = append(out.Signatures, parseSignature(v))
	}
	dec := mime.WordDecoder{CharsetReader: charsetReader}
	addresses := mail.AddressParser{WordDecoder: &dec}
	out.MessageID = strings.Trim(strings.TrimSpace(h.Get("Message-Id")), "<>")
	if list, err := addresses.ParseList(h.Get("From")); err == nil {
		out.Froms = len(list)
		if len(list) > 0 {
			out.From = strings.ToLower(list[0].Address)
		}
	}
	if len(h["From"]) > 1 {
		// A second From line: the receiving server's checks may have read
		// the other one.
		out.Froms += len(h["From"]) - 1
	}
	for _, key := range []string{"Delivered-To", "X-Original-To"} {
		for _, v := range h[key] {
			if a, err := addresses.Parse(strings.TrimSpace(v)); err == nil {
				out.Envelope = append(out.Envelope, strings.ToLower(a.Address))
			}
		}
	}
	for _, key := range []string{"To", "Cc"} {
		if list, err := addresses.ParseList(h.Get(key)); err == nil {
			for _, a := range list {
				addr := strings.ToLower(a.Address)
				if key == "To" {
					out.To = append(out.To, addr)
				} else {
					out.Cc = append(out.Cc, addr)
				}
			}
		}
	}
	out.Recipients = append(append(append([]string{}, out.Envelope...), out.To...), out.Cc...)
	if s, err := dec.DecodeHeader(h.Get("Subject")); err == nil {
		out.Subject = strings.TrimSpace(s)
	} else {
		out.Subject = strings.TrimSpace(h.Get("Subject"))
	}
	for _, v := range h["Authentication-Results"] {
		if a, ok := ParseAuthResults(v); ok {
			out.Auth = append(out.Auth, a)
		}
	}
	out.Automatic = automatic(h)
	body, err := io.ReadAll(m.Body)
	if err != nil {
		return nil, ErrMalformed
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return out, nil
	}
	w := walker{lim: lim, out: out}
	if err := w.part(textproto(h), body, 0, false); err != nil {
		return nil, err
	}
	return out, nil
}

// header is the part of a MIME header the walker reads.
type header interface {
	Get(key string) string
}

func textproto(h mail.Header) header { return h }

type walker struct {
	lim   Limits
	out   *Message
	parts int
	text  bool
}

func (w *walker) part(h header, body []byte, depth int, related bool) error {
	w.parts++
	if w.parts > w.lim.MaxParts || depth > w.lim.MaxDepth {
		return ErrTooComplex
	}
	ctype := h.Get("Content-Type")
	if ctype == "" {
		ctype = "text/plain"
	}
	media, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		media, params = "application/octet-stream", map[string]string{}
	}
	if strings.HasPrefix(media, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return ErrMalformed
		}
		mr := multipart.NewReader(bytes.NewReader(body), boundary)
		for {
			p, err := mr.NextRawPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return ErrMalformed
			}
			data, err := io.ReadAll(p)
			if err != nil {
				return ErrMalformed
			}
			if err := w.part(p.Header, data, depth+1, media == "multipart/related"); err != nil {
				return err
			}
		}
	}
	data, err := decode(h.Get("Content-Transfer-Encoding"), body)
	if err != nil {
		return ErrMalformed
	}
	disp, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	name := dparams["filename"]
	if name == "" {
		name = params["name"]
	}
	if dec, err := (&mime.WordDecoder{CharsetReader: charsetReader}).DecodeHeader(name); err == nil {
		name = dec
	}
	file := disp == "attachment" || (name != "" && disp != "inline")
	switch {
	case file:
		w.out.Attachments = append(w.out.Attachments, Attachment{Name: name, ContentType: media, Data: data})
	case media == "text/plain" && !w.text:
		w.text = true
		w.out.Text = toUTF8(params["charset"], data, w.lim.MaxText)
	case media == "text/plain", media == "text/html":
		// A second text or the HTML twin of the text is no file.
	case related || disp == "inline":
		// Pictures an HTML body shows.
	default:
		w.out.Attachments = append(w.out.Attachments, Attachment{Name: name, ContentType: media, Data: data})
	}
	return nil
}

func decode(cte string, body []byte) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, body)
		out := make([]byte, base64.StdEncoding.DecodedLen(len(clean)))
		n, err := base64.StdEncoding.Decode(out, clean)
		if err != nil {
			// Some senders leave the padding off.
			n, err = base64.RawStdEncoding.Decode(out, bytes.TrimRight(clean, "="))
		}
		return out[:n], err
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(bytes.NewReader(body)))
	}
	return body, nil
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(input), nil
}

func toUTF8(charset string, data []byte, max int) string {
	if charset != "" && !strings.EqualFold(charset, "utf-8") && !strings.EqualFold(charset, "us-ascii") {
		if r, err := charsetReader(charset, bytes.NewReader(data)); err == nil {
			if got, err := io.ReadAll(r); err == nil {
				data = got
			}
		}
	}
	if len(data) > max {
		data = data[:max]
	}
	s := strings.ToValidUTF8(string(data), "")
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// automatic reports a mail that must not be answered (RFC 3834):
// Auto-Submitted other than "no", a bulk, list or junk precedence, a list
// mail, or a bounce (an empty Return-Path).
func automatic(h mail.Header) bool {
	if v := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); v != "" && v != "no" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "list", "junk":
		return true
	}
	if h.Get("List-Id") != "" || h.Get("List-Unsubscribe") != "" || h.Get("X-Autoreply") != "" || h.Get("X-Autorespond") != "" {
		return true
	}
	if rp, ok := h["Return-Path"]; ok && len(rp) > 0 && strings.TrimSpace(rp[0]) == "<>" {
		return true
	}
	return false
}

// ParseAuthResults reads one Authentication-Results header (RFC 8601):
// "mx.example.com; dkim=pass header.d=example.com; spf=pass
// smtp.mailfrom=example.com". Comments in parentheses are left out.
// Quoted strings and quoted pairs are read as RFC 5322 says, so a ";" or
// a ")" the sender put into an address the server quotes cannot start a
// result of its own.
func ParseAuthResults(v string) (AuthHeader, bool) {
	parts := authTokens(v)
	if len(parts) == 0 || len(parts[0]) == 0 {
		return AuthHeader{}, false
	}
	out := AuthHeader{ServID: strings.ToLower(parts[0][0])}
	for _, f := range parts[1:] {
		if len(f) == 0 {
			continue
		}
		method, result, ok := strings.Cut(f[0], "=")
		if !ok {
			continue
		}
		method, _, _ = strings.Cut(method, "/")
		r := AuthResult{Method: strings.ToLower(method), Result: strings.ToLower(result), Props: map[string]string{}}
		for _, kv := range f[1:] {
			k, val, ok := strings.Cut(kv, "=")
			if !ok {
				continue
			}
			r.Props[strings.ToLower(k)] = strings.ToLower(val)
		}
		out.Results = append(out.Results, r)
	}
	return out, true
}

// authTokens splits a header into its parts at each ";" and each part
// into words at white space. Comments count as white space; a quoted
// string is part of its word without the quotes, and a backslash takes
// the next character as it is, in quotes and in comments.
func authTokens(s string) [][]string {
	var parts [][]string
	var words []string
	var w strings.Builder
	inWord := false
	endWord := func() {
		if inWord {
			words = append(words, w.String())
			w.Reset()
			inWord = false
		}
	}
	depth, quoted := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && (quoted || depth > 0):
			if i+1 < len(s) {
				i++
				if quoted {
					w.WriteByte(s[i])
				}
			}
		case quoted:
			if c == '"' {
				quoted = false
			} else {
				w.WriteByte(c)
			}
		case depth > 0:
			switch c {
			case '(':
				depth++
			case ')':
				depth--
			}
		case c == '"':
			quoted, inWord = true, true
		case c == '(':
			endWord()
			depth = 1
		case c == ';':
			endWord()
			parts = append(parts, words)
			words = nil
		case c == ' ', c == '\t', c == '\r', c == '\n':
			endWord()
		default:
			w.WriteByte(c)
			inWord = true
		}
	}
	endWord()
	return append(parts, words)
}

// parseSignature reads the tags of a DKIM-Signature line that the checks
// use (RFC 6376, 3.5): d=, h= and l=. White space inside a tag's value is
// folding and is left out.
func parseSignature(v string) Signature {
	var sg Signature
	for _, tag := range strings.Split(v, ";") {
		name, val, ok := strings.Cut(tag, "=")
		if !ok {
			continue
		}
		val = strings.Join(strings.Fields(val), "")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "d":
			sg.Domain = strings.ToLower(val)
		case "h":
			for _, f := range strings.Split(val, ":") {
				if f != "" {
					sg.Fields = append(sg.Fields, strings.ToLower(f))
				}
			}
		case "l":
			sg.BodyLength = true
		}
	}
	return sg
}

// Domain is the part of an address after the @, in lower case.
func Domain(address string) string {
	i := strings.LastIndexByte(address, '@')
	if i < 0 {
		return ""
	}
	return strings.ToLower(address[i+1:])
}
