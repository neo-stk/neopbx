package sandbox

import (
	"encoding/binary"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// ServeNames answers DNS queries on port 53 of every address of the test
// process: A and AAAA records of the names, the SRV records of
// NameServer.Serve, the NAPTR records of ServeNAPTR, and no records of any other kind or name. A container
// asks it with AsteriskSpec.DNS. Tests that run side by side share the
// server, so each takes names of its own.
func ServeNames(names map[string][]netip.Addr) (*NameServer, error) {
	return sharedNames.add(names)
}

// NameServer are the names one test added to the run's name server.
type NameServer struct {
	names map[string][]netip.Addr
	srv   map[string][]net.SRV
	naptr map[string]string
	// gone are names Set took away, still counted in asked
	gone  map[string]bool
	asked []Question
	// silent leaves every query for the names without an answer
	silent bool
}

// Question is one query a name server got: from which address, for which
// name and which kind of record.
type Question struct{ From, Name, Kind string }

// questionKinds are the kinds of records a Question names.
var questionKinds = map[uint16]string{1: "A", 28: "AAAA", 33: "SRV", 35: "NAPTR"}

// Asked are the queries for the names so far, in order, also those without
// an answer.
func (n *NameServer) Asked() []Question {
	sharedNames.mu.Lock()
	defer sharedNames.mu.Unlock()
	return slices.Clone(n.asked)
}

// ServeNAPTR gives a name a NAPTR record for SIP over UDP that leads to the
// SRV records of another name.
func (n *NameServer) ServeNAPTR(name, service string) {
	sharedNames.mu.Lock()
	defer sharedNames.mu.Unlock()
	if n.naptr == nil {
		n.naptr = map[string]string{}
	}
	n.naptr[name] = service
}

// Set changes the addresses of a name; none takes the name away, so the
// answer is that there is no such name.
func (n *NameServer) Set(name string, addrs ...netip.Addr) {
	sharedNames.mu.Lock()
	defer sharedNames.mu.Unlock()
	names := maps.Clone(n.names)
	if delete(names, name); len(addrs) > 0 {
		names[name] = addrs
	} else {
		if n.gone == nil {
			n.gone = map[string]bool{}
		}
		n.gone[name] = true
	}
	n.names = names
}

// Serve gives a name such as _sip._udp.example.invalid SRV records.
func (n *NameServer) Serve(name string, servers ...net.SRV) {
	sharedNames.mu.Lock()
	defer sharedNames.mu.Unlock()
	if n.srv == nil {
		n.srv = map[string][]net.SRV{}
	}
	n.srv[name] = servers
}

// Silence makes the server give no answer at all for the names, as one that
// cannot be reached, until it is called with false.
func (n *NameServer) Silence(silent bool) {
	sharedNames.mu.Lock()
	defer sharedNames.mu.Unlock()
	n.silent = silent
}

// Close takes the names away again.
func (n *NameServer) Close() error {
	sharedNames.remove(n)
	return nil
}

// answerNames is the answer to one DNS query, nil for one it cannot read.
func answerNames(q []byte, names func(name string, kind uint16) (nameAnswer, bool)) []byte {
	if len(q) < 17 || binary.BigEndian.Uint16(q[4:]) != 1 {
		return nil
	}
	var labels []string
	i := 12
	for i < len(q) && q[i] != 0 {
		n := int(q[i])
		if n > 63 || i+1+n >= len(q) {
			return nil
		}
		labels = append(labels, string(q[i+1:i+1+n]))
		i += 1 + n
	}
	if i+5 > len(q) {
		return nil
	}
	kind := binary.BigEndian.Uint16(q[i+1:])
	found, known := names(strings.ToLower(strings.Join(labels, ".")), kind)
	if found.silent {
		return nil
	}
	out := append([]byte(nil), q[:i+5]...)
	flags := uint16(0x8580) // an authoritative answer
	if !known {
		flags |= 3 // no such name
	}
	binary.BigEndian.PutUint16(out[2:], flags)
	count := 0
	record := func(data []byte) {
		// The question's name, the class IN and a short life
		out = append(out, 0xc0, 12)
		out = binary.BigEndian.AppendUint16(out, kind)
		out = append(out, 0, 1, 0, 0, 0, 5)
		out = binary.BigEndian.AppendUint16(out, uint16(len(data)))
		out = append(out, data...)
		count++
	}
	for _, a := range found.addrs {
		if kind == 1 && a.Is4() || kind == 28 && a.Is6() {
			record(a.AsSlice())
		}
	}
	if kind == 33 {
		for _, r := range found.srv {
			data := binary.BigEndian.AppendUint16(nil, r.Priority)
			data = binary.BigEndian.AppendUint16(data, r.Weight)
			data = binary.BigEndian.AppendUint16(data, r.Port)
			record(append(data, wireName(r.Target)...))
		}
	}
	if kind == 35 && found.naptr != "" {
		data := []byte{0, 10, 0, 10, 1, 's', 7}
		data = append(append(data, "SIP+D2U"...), 0)
		record(append(data, wireName(found.naptr)...))
	}
	binary.BigEndian.PutUint16(out[6:], uint16(count))
	binary.BigEndian.PutUint32(out[8:], 0)
	return out
}

// wireName is a name as a DNS message has it.
func wireName(name string) []byte {
	var out []byte
	for _, l := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		out = append(append(out, byte(len(l))), l...)
	}
	return append(out, 0)
}

func serveNames(c net.PacketConn, names func(from, name string, kind uint16) (nameAnswer, bool)) {
	buf := make([]byte, 1500)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		host, _, _ := net.SplitHostPort(from.String())
		asked := func(name string, kind uint16) (nameAnswer, bool) { return names(host, name, kind) }
		if a := answerNames(buf[:n], asked); a != nil {
			_, _ = c.WriteTo(a, from)
		}
	}
}

// nameAnswer is what the server has for one name.
type nameAnswer struct {
	addrs  []netip.Addr
	srv    []net.SRV
	naptr  string
	silent bool
}

// nameTable is the run's one name server: port 53 is one per process, and
// tests run side by side.
type nameTable struct {
	mu   sync.Mutex
	conn net.PacketConn
	sets []*NameServer
}

var sharedNames nameTable

func (t *nameTable) add(names map[string][]netip.Addr) (*NameServer, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		c, err := net.ListenPacket("udp4", ":53")
		if err != nil {
			return nil, err
		}
		t.conn = c
		go serveNames(c, t.lookup)
	}
	n := &NameServer{names: names}
	t.sets = append(t.sets, n)
	return n, nil
}

func (t *nameTable) remove(n *NameServer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, s := range t.sets {
		if s == n {
			t.sets = append(t.sets[:i], t.sets[i+1:]...)
			return
		}
	}
}

func (t *nameTable) lookup(from, name string, kind uint16) (nameAnswer, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sets {
		addrs, ok := s.names[name]
		srv, isSRV := s.srv[name]
		naptr := s.naptr[name]
		// A question for the SRV records of one of the names is about it
		// too, also without any
		host := name
		for _, service := range []string{"_sip._udp.", "_sip._tcp.", "_sips._tcp."} {
			host = strings.TrimPrefix(host, service)
		}
		_, about := s.names[host]
		_, was := s.gone[host]
		if ok || isSRV || naptr != "" || about || was {
			if q := (Question{from, name, questionKinds[kind]}); len(s.asked) < 100000 {
				s.asked = append(s.asked, q)
			}
			return nameAnswer{addrs, srv, naptr, s.silent}, ok || isSRV || naptr != ""
		}
	}
	return nameAnswer{}, false
}
