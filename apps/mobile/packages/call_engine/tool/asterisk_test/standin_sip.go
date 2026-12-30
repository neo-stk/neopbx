package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

// standinSIP is the SIP side of a phone system on runners that can't run Asterisk (Windows, macOS): a
// registrar on a WebSocket that hands each message to the phone it is for. The audio goes from phone to
// phone, protected as a browser's (DTLS-SRTP over ICE). It knows no users' rules, mixes and records nothing;
// it takes every registration, so it listens on this machine alone.
//
// It puts its own address into every Contact, as Asterisk does, so a phone sends everything here.
type standinSIP struct {
	ln net.Listener

	mu sync.Mutex
	// phones by the number they are called by
	phones map[string]*standinPhone
	// contacts by the user part of the Contact they gave: requests within a call name it
	contacts map[string]standinContact
	// requests on their way, by the branch this side gave them: where the answer goes
	asked map[string]*standinPhone
}

type standinPhone struct {
	mu   sync.Mutex
	conn net.Conn
}

type standinContact struct {
	phone *standinPhone
	uri   string
}

// appNumber is what the app is called by: its user name is its device's.
const appNumber = "200"

func startStandinSIP(listen string) (*standinSIP, error) {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, err
	}
	s := &standinSIP{ln: ln, phones: map[string]*standinPhone{}, contacts: map[string]standinContact{}, asked: map[string]*standinPhone{}}
	up := ws.HTTPUpgrader{Protocol: func(p string) bool { return p == "sip" }}
	go func() {
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { //nolint:gosec // this machine only
			conn, _, _, err := up.Upgrade(r, w)
			if err != nil {
				return
			}
			s.serve(&standinPhone{conn: conn})
		}))
	}()
	return s, nil
}

func (s *standinSIP) addr() string { return s.ln.Addr().String() }
func (s *standinSIP) close()       { _ = s.ln.Close() }

// registered reports whether a phone with that number is there.
func (s *standinSIP) registered(number string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phones[number] != nil
}

func (p *standinPhone) send(m *sipText) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = wsutil.WriteServerText(p.conn, []byte(m.String()))
}

func (s *standinSIP) serve(p *standinPhone) {
	defer func() {
		_ = p.conn.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		for n, q := range s.phones {
			if q == p {
				delete(s.phones, n)
			}
		}
	}()
	for {
		raw, op, err := wsutil.ReadClientData(p.conn)
		if err != nil {
			return
		}
		if op != ws.OpText && op != ws.OpBinary {
			continue
		}
		// An empty line or two keeps the connection open
		if m := parseSIPText(string(raw)); m != nil {
			s.route(p, m)
		}
	}
}

func (s *standinSIP) route(from *standinPhone, m *sipText) {
	if m.request() {
		s.request(from, m)
		return
	}
	// An answer goes back the way its request came
	branch := viaBranch(m.get("Via"))
	s.mu.Lock()
	to := s.asked[branch]
	s.mu.Unlock()
	if to == nil {
		return
	}
	m.drop("Via")
	s.ownContact(from, m)
	to.send(m)
}

func (s *standinSIP) request(from *standinPhone, m *sipText) {
	if m.method() == "REGISTER" {
		s.register(from, m)
		return
	}
	user := uriUser(m.uri())
	s.mu.Lock()
	to, uri := s.phones[user], ""
	if c, ok := s.contacts[user]; ok {
		to, uri = c.phone, c.uri
	} else if to != nil {
		for _, c := range s.contacts {
			if c.phone == to {
				uri = c.uri
			}
		}
	}
	// The same for a request, its CANCEL and the ACK of its refusal, which carry the same branch
	branch := "z9hG4bKstandin" + strings.TrimPrefix(viaBranch(m.get("Via")), "z9hG4bK")
	if to != nil {
		s.asked[branch] = from
	}
	s.mu.Unlock()
	if to == nil {
		if m.method() != "ACK" {
			from.send(m.answer(404, "Not Found"))
		}
		return
	}
	m.setURI(uri)
	m.drop("Route")
	s.ownContact(from, m)
	m.prepend("Via", fmt.Sprintf("SIP/2.0/WS %s;branch=%s", s.addr(), branch))
	to.send(m)
}

func (s *standinSIP) register(from *standinPhone, m *sipText) {
	user := uriUser(m.get("To"))
	number := user
	if strings.HasPrefix(user, "dev-") {
		number = appNumber
	}
	contact := m.get("Contact")
	gone := strings.Contains(contact, "expires=0") || strings.TrimSpace(m.get("Expires")) == "0"
	s.mu.Lock()
	if gone {
		delete(s.phones, number)
	} else {
		s.phones[number] = from
		s.contacts[uriUser(contact)] = standinContact{phone: from, uri: bareURI(contact)}
	}
	s.mu.Unlock()
	res := m.answer(200, "OK")
	if !gone {
		res.prepend("Contact", "<"+bareURI(contact)+">;expires=300")
	}
	from.send(res)
}

// ownContact keeps where the sender of m is reached and puts this side's address there.
func (s *standinSIP) ownContact(from *standinPhone, m *sipText) {
	contact := m.get("Contact")
	if contact == "" || !strings.Contains(contact, "sip:") && !strings.Contains(contact, "sips:") {
		return
	}
	user := uriUser(contact)
	s.mu.Lock()
	s.contacts[user] = standinContact{phone: from, uri: bareURI(contact)}
	s.mu.Unlock()
	m.set("Contact", fmt.Sprintf("<sip:%s@%s;transport=ws>", user, s.addr()))
}

// sipText is a SIP message as its lines: enough to hand it on.
type sipText struct {
	start   string
	headers [][2]string
	body    string
}

func parseSIPText(raw string) *sipText {
	head, body, ok := strings.Cut(raw, "\r\n\r\n")
	if !ok {
		return nil
	}
	lines := strings.Split(head, "\r\n")
	m := &sipText{start: lines[0], body: body}
	for _, l := range lines[1:] {
		// A folded line belongs to the one before
		if n := len(m.headers); n > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) {
			m.headers[n-1][1] += " " + strings.TrimSpace(l)
			continue
		}
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			return nil
		}
		m.headers = append(m.headers, [2]string{strings.TrimSpace(name), strings.TrimSpace(value)})
	}
	return m
}

func (m *sipText) String() string {
	var b strings.Builder
	b.WriteString(m.start + "\r\n")
	for _, h := range m.headers {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	return b.String() + "\r\n" + m.body
}

func (m *sipText) request() bool { return !strings.HasPrefix(m.start, "SIP/2.0 ") }

func (m *sipText) method() string {
	method, _, _ := strings.Cut(m.start, " ")
	return method
}

func (m *sipText) uri() string {
	_, rest, _ := strings.Cut(m.start, " ")
	uri, _, _ := strings.Cut(rest, " ")
	return uri
}

func (m *sipText) setURI(uri string) { m.start = m.method() + " " + uri + " SIP/2.0" }

var sipShort = map[string]string{"v": "Via", "f": "From", "t": "To", "i": "Call-ID", "m": "Contact"}

func sameHeader(have, want string) bool {
	if long, ok := sipShort[strings.ToLower(have)]; ok {
		have = long
	}
	return strings.EqualFold(have, want)
}

func (m *sipText) get(name string) string {
	for _, h := range m.headers {
		if sameHeader(h[0], name) {
			return h[1]
		}
	}
	return ""
}

func (m *sipText) set(name, value string) {
	for i, h := range m.headers {
		if sameHeader(h[0], name) {
			m.headers[i][1] = value
			return
		}
	}
}

// drop removes the first header of that name.
func (m *sipText) drop(name string) {
	for i, h := range m.headers {
		if sameHeader(h[0], name) {
			m.headers = append(m.headers[:i], m.headers[i+1:]...)
			return
		}
	}
}

func (m *sipText) prepend(name, value string) {
	m.headers = append([][2]string{{name, value}}, m.headers...)
}

// answer is this side's own answer to the request m.
func (m *sipText) answer(code int, reason string) *sipText {
	res := &sipText{start: fmt.Sprintf("SIP/2.0 %d %s", code, reason)}
	for _, h := range m.headers {
		switch {
		case sameHeader(h[0], "To") && !strings.Contains(h[1], ";tag="):
			res.headers = append(res.headers, [2]string{"To", h[1] + ";tag=standin"})
		case sameHeader(h[0], "Via"), sameHeader(h[0], "From"), sameHeader(h[0], "To"), sameHeader(h[0], "Call-ID"), sameHeader(h[0], "CSeq"):
			res.headers = append(res.headers, h)
		}
	}
	res.headers = append(res.headers, [2]string{"Content-Length", "0"})
	return res
}

func viaBranch(via string) string {
	_, rest, _ := strings.Cut(via, "branch=")
	if i := strings.IndexAny(rest, ";, "); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// bareURI is the address in a header such as "Anna" <sip:200@host;transport=ws>;expires=60.
func bareURI(v string) string {
	if _, rest, ok := strings.Cut(v, "<"); ok {
		uri, _, _ := strings.Cut(rest, ">")
		return uri
	}
	uri, _, _ := strings.Cut(v, ";")
	return strings.TrimSpace(uri)
}

func uriUser(v string) string {
	_, rest, ok := strings.Cut(bareURI(v), ":")
	if !ok {
		return ""
	}
	user, _, ok := strings.Cut(rest, "@")
	if !ok {
		return ""
	}
	user, _, _ = strings.Cut(user, ";")
	return user
}
