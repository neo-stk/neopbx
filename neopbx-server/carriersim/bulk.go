package carriersim

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
)

// BulkRegistrar is the provider side of a registration for a block of
// numbers (RFC 6140), in front of the simulator's registration trunk. It
// takes a REGISTER only in the form the RFC asks for (BulkRegisterProblem)
// and answers any other with the refusal itself, so a line that registers
// the ordinary way stays out. The simulator checks the password. A call to
// one of the block's numbers goes to the contact as section 5.2 builds it:
// the number called as its user, without the bnc parameter.
//
// It passes the SIP packets of one phone system over UDP; the audio goes
// between the phone system and the simulator directly.
type BulkRegistrar struct {
	front, back *net.UDPConn
	wg          sync.WaitGroup

	mu       sync.Mutex
	peer     *net.UDPAddr
	contact  string
	accepted []string
	refused  []string
	called   []string
}

// NewBulkRegistrar starts a registrar for a block of numbers on ip, an
// address of this process in the sandbox. Point the line's host and port
// there; Close ends it.
func (s *Sim) NewBulkRegistrar(ip string) (*BulkRegistrar, error) {
	own := net.ParseIP(ip)
	if own == nil {
		return nil, fmt.Errorf("carriersim: %q is no address", ip)
	}
	to, err := net.ResolveUDPAddr("udp4", s.Addr())
	if err != nil {
		return nil, err
	}
	front, err := net.ListenUDP("udp4", &net.UDPAddr{IP: own})
	if err != nil {
		return nil, err
	}
	back, err := net.DialUDP("udp4", &net.UDPAddr{IP: own}, to)
	if err != nil {
		front.Close()
		return nil, err
	}
	b := &BulkRegistrar{front: front, back: back}
	b.wg.Add(2)
	go b.fromPBX()
	go b.toPBX()
	return b, nil
}

// Port is the port the line sends to.
func (b *BulkRegistrar) Port() int { return b.front.LocalAddr().(*net.UDPAddr).Port }

// Close ends the registrar.
func (b *BulkRegistrar) Close() {
	b.front.Close()
	b.back.Close()
	b.wg.Wait()
}

// Accepted are the REGISTER requests that had the right form, in order.
func (b *BulkRegistrar) Accepted() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.accepted...)
}

// Refused says for each refused REGISTER what was wrong with it, in order.
func (b *BulkRegistrar) Refused() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.refused...)
}

// Called are the Request-URIs of the calls sent to the phone system.
func (b *BulkRegistrar) Called() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.called...)
}

func (b *BulkRegistrar) fromPBX() {
	defer b.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, from, err := b.front.ReadFromUDP(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		b.mu.Lock()
		b.peer = from
		b.mu.Unlock()
		if strings.HasPrefix(msg, "REGISTER ") {
			if problem := BulkRegisterProblem(msg); problem != "" {
				b.mu.Lock()
				b.refused = append(b.refused, problem)
				b.mu.Unlock()
				_, _ = b.front.WriteToUDP([]byte(refuseRegister(msg, problem)), from)
				continue
			}
			uri, _, _ := contactURI(sipHeaders(msg, "Contact")[0])
			b.mu.Lock()
			b.contact = uri
			b.accepted = append(b.accepted, msg)
			b.mu.Unlock()
			// The registrar met what these ask for; the simulator behind it
			// is an ordinary one
			msg = dropHeaders(msg, "Require", "Proxy-Require")
		}
		_, _ = b.back.Write([]byte(msg))
	}
}

func (b *BulkRegistrar) toPBX() {
	defer b.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, err := b.back.Read(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		b.mu.Lock()
		if line, rest, ok := strings.Cut(msg, "\r\n"); ok && !strings.HasPrefix(line, "SIP/2.0 ") {
			// Only the registered contact has the parameter: a request to
			// it starts something new, one in a call goes to the call's own
			// contact
			if f := strings.Fields(line); len(f) == 3 && hasParam(f[1], "bnc") {
				uri := calledContact(b.contact, uriUserPart(f[1]))
				if f[0] == "INVITE" {
					b.called = append(b.called, uri)
				}
				msg = f[0] + " " + uri + " " + f[2] + "\r\n" + rest
			}
		}
		peer := b.peer
		b.mu.Unlock()
		if peer != nil {
			_, _ = b.front.WriteToUDP([]byte(msg), peer)
		}
	}
}

// BulkRegisterProblem says what keeps a REGISTER from being one for a block
// of numbers as RFC 6140 section 5 asks for it, "" when nothing does.
func BulkRegisterProblem(msg string) string {
	contacts := sipHeaders(msg, "Contact")
	if len(contacts) != 1 {
		return fmt.Sprintf("%d Contact headers, want one", len(contacts))
	}
	uri, _, ok := contactURI(contacts[0])
	switch {
	case !ok:
		return "the Contact has no SIP address in angle brackets"
	case !hasParam(uri, "bnc"):
		return "the Contact has no bnc parameter"
	case strings.Contains(uri, "@"):
		return "the Contact has a user next to bnc"
	case hasParam(uri, "user"):
		return "the Contact has a user parameter next to bnc"
	case !hasOption(msg, "Require", "gin"):
		return "Require does not name gin"
	case !hasOption(msg, "Proxy-Require", "gin"):
		return "Proxy-Require does not name gin"
	case !hasOption(msg, "Supported", "path"):
		return "Supported does not name path"
	}
	return ""
}

var reBlockNumber = regexp.MustCompile(`^\+[0-9]{1,15}$`)

// calledContact is the contact of one number of a registered block (RFC
// 6140, 5.2): the number in E.164 as its user and no bnc parameter, every
// other parameter as it was registered.
func calledContact(contact, number string) string {
	scheme, rest, _ := strings.Cut(contact, ":")
	parts := strings.Split(rest, ";")
	kept := parts[:1]
	for _, p := range parts[1:] {
		if name, _, _ := strings.Cut(p, "="); !strings.EqualFold(name, "bnc") {
			kept = append(kept, p)
		}
	}
	if !reBlockNumber.MatchString(number) {
		// No number of the block: nothing the RFC gives a contact for
		return scheme + ":" + strings.Join(kept, ";")
	}
	return scheme + ":" + number + "@" + strings.Join(kept, ";")
}

// sipHeaders are the values of a header of a SIP message, in order.
func sipHeaders(msg, name string) []string {
	var out []string
	head, _, _ := strings.Cut(msg, "\r\n\r\n")
	for _, line := range strings.Split(head, "\r\n")[1:] {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

// hasOption reports whether a header of option tags names one.
func hasOption(msg, header, option string) bool {
	for _, v := range sipHeaders(msg, header) {
		for _, tag := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tag), option) {
				return true
			}
		}
	}
	return false
}

func dropHeaders(msg string, names ...string) string {
	head, body, _ := strings.Cut(msg, "\r\n\r\n")
	lines := strings.Split(head, "\r\n")
	kept := lines[:1]
next:
	for _, line := range lines[1:] {
		k, _, _ := strings.Cut(line, ":")
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(k), n) {
				continue next
			}
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\r\n") + "\r\n\r\n" + body
}

// contactURI is the address in a Contact's angle brackets and what follows.
func contactURI(contact string) (uri, params string, ok bool) {
	_, rest, ok := strings.Cut(contact, "<")
	if !ok {
		return "", "", false
	}
	uri, params, ok = strings.Cut(rest, ">")
	return uri, params, ok && (strings.HasPrefix(uri, "sip:") || strings.HasPrefix(uri, "sips:"))
}

func hasParam(uri, name string) bool {
	for _, p := range strings.Split(uri, ";")[1:] {
		if k, _, _ := strings.Cut(p, "="); strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

func uriUserPart(uri string) string {
	_, rest, _ := strings.Cut(uri, ":")
	user, _, ok := strings.Cut(rest, "@")
	if !ok {
		return ""
	}
	return user
}

// refuseRegister answers a REGISTER with 400 and the reason.
func refuseRegister(msg, reason string) string {
	out := []string{"SIP/2.0 400 " + reason}
	for _, h := range []string{"Via", "From", "To", "Call-ID", "CSeq"} {
		for _, v := range sipHeaders(msg, h) {
			if h == "To" && !strings.Contains(v, ";tag=") {
				v += ";tag=bulk-registrar"
			}
			out = append(out, h+": "+v)
		}
	}
	return strings.Join(append(out, "Content-Length: 0", "", ""), "\r\n")
}
