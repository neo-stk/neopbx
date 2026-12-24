package sandbox

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
)

// ServeNames answers DNS queries on port 53 of every address of the test
// process: A and AAAA records of the names, and no records of any other kind
// or name. A container asks it with AsteriskSpec.DNS. Tests that run
// side by side share the server, so each takes names of its own.
func ServeNames(names map[string][]netip.Addr) (*NameServer, error) {
	return sharedNames.add(names)
}

// NameServer are the names one test added to the run's name server.
type NameServer struct {
	names map[string][]netip.Addr
}

// Close takes the names away again.
func (n *NameServer) Close() error {
	sharedNames.remove(n)
	return nil
}

// answerNames is the answer to one DNS query, nil for one it cannot read.
func answerNames(q []byte, names func(string) ([]netip.Addr, bool)) []byte {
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
	addrs, known := names(strings.ToLower(strings.Join(labels, ".")))
	out := append([]byte(nil), q[:i+5]...)
	flags := uint16(0x8580) // an authoritative answer
	if !known {
		flags |= 3 // no such name
	}
	binary.BigEndian.PutUint16(out[2:], flags)
	count := 0
	for _, a := range addrs {
		if kind == 1 && a.Is4() || kind == 28 && a.Is6() {
			// The question's name, the class IN and a short life
			out = append(out, 0xc0, 12)
			out = binary.BigEndian.AppendUint16(out, kind)
			out = append(out, 0, 1, 0, 0, 0, 5)
			out = binary.BigEndian.AppendUint16(out, uint16(len(a.AsSlice())))
			out = append(out, a.AsSlice()...)
			count++
		}
	}
	binary.BigEndian.PutUint16(out[6:], uint16(count))
	binary.BigEndian.PutUint32(out[8:], 0)
	return out
}

func serveNames(c net.PacketConn, names func(string) ([]netip.Addr, bool)) {
	buf := make([]byte, 1500)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		if a := answerNames(buf[:n], names); a != nil {
			_, _ = c.WriteTo(a, from)
		}
	}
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

func (t *nameTable) lookup(name string) ([]netip.Addr, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sets {
		if a, ok := s.names[name]; ok {
			return a, true
		}
	}
	return nil, false
}
