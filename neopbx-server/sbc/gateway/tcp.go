package gateway

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// SIP over TCP on the LAN (#637, docs/sbc.md): a phone's connection is a
// flow like a phone's UDP address. Toward the server and Asterisk every
// flow is UDP, so the gateway names the right transport in the first Via
// both ways and in the Contacts it writes for the phone.

const (
	// maxTCPPhones is how many connections the gateway holds, and
	// maxTCPPerAddress how many of one LAN address.
	maxTCPPhones     = 1024
	maxTCPPerAddress = 32
	// tcpFirst is how long a connection may take until its first whole
	// message, tcpRest until a message that began is complete. Between
	// messages a phone may be quiet; TCP's keep-alive finds a dead one.
	tcpFirst = 30 * time.Second
	tcpRest  = 10 * time.Second
	// tcpQueue is how many messages wait for a slow phone before its
	// connection is closed.
	tcpQueue = 64
)

// tcpPhone is one connection of a phone.
type tcpPhone struct {
	conn net.Conn
	addr netip.AddrPort
	flow string
	out  chan []byte
	once sync.Once
	done chan struct{}
}

func (p *tcpPhone) close() {
	p.once.Do(func() { close(p.done); p.conn.Close() })
}

// send queues a message. A phone that does not read loses its connection
// and opens a new one: it must not hold up the site's other phones.
func (p *tcpPhone) send(raw []byte) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	select {
	case p.out <- raw:
		return true
	default:
		p.close()
		return false
	}
}

func (p *tcpPhone) writeLoop() {
	defer p.close()
	for {
		select {
		case <-p.done:
			return
		case raw := <-p.out:
			_ = p.conn.SetWriteDeadline(time.Now().Add(tcpRest))
			if _, err := p.conn.Write(raw); err != nil {
				return
			}
		}
	}
}

// tcpPhones are the connections of the phones now.
type tcpPhones struct {
	mu     sync.Mutex
	byFlow map[string]*tcpPhone
}

func (t *tcpPhones) add(p *tcpPhone) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	same := 0
	for _, o := range t.byFlow {
		if o.addr.Addr() == p.addr.Addr() {
			same++
		}
	}
	if len(t.byFlow) >= maxTCPPhones || same >= maxTCPPerAddress {
		return false
	}
	if t.byFlow == nil {
		t.byFlow = map[string]*tcpPhone{}
	}
	t.byFlow[p.flow] = p
	return true
}

func (t *tcpPhones) remove(p *tcpPhone) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byFlow[p.flow] == p {
		delete(t.byFlow, p.flow)
	}
}

// find is the connection of a flow. For a message of a call that is up
// whose connection ended (inCall), it is the one connection the same
// address has now: a phone that connected again goes on with its calls.
func (t *tcpPhones) find(flow string, inCall bool) *tcpPhone {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p := t.byFlow[flow]; p != nil || !inCall {
		return p
	}
	at, _, _ := sbc.ParseFlow(flow)
	var only *tcpPhone
	for _, p := range t.byFlow {
		if p.addr.Addr() == at.Addr() {
			if only != nil {
				return nil
			}
			only = p
		}
	}
	return only
}

func (t *tcpPhones) closeAll() {
	t.mu.Lock()
	list := make([]*tcpPhone, 0, len(t.byFlow))
	for _, p := range t.byFlow {
		list = append(list, p)
	}
	t.mu.Unlock()
	for _, p := range list {
		p.close()
	}
}

// tcpLoop takes the phones' connections on the SIP port.
func (s *lanSide) tcpLoop(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond) // out of file descriptors
			continue
		}
		go s.serveTCP(c)
	}
}

func (s *lanSide) serveTCP(c net.Conn) {
	at, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		c.Close()
		return
	}
	at = netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetKeepAliveConfig(net.KeepAliveConfig{Enable: true, Idle: 30 * time.Second, Interval: 10 * time.Second, Count: 3})
	}
	p := &tcpPhone{conn: c, addr: at, flow: sbc.TCPFlow(at), out: make(chan []byte, tcpQueue), done: make(chan struct{})}
	defer p.close()
	if !s.tcpPhones.add(p) {
		s.g.log().Errorf("too many connections; one of %s is closed", at.Addr())
		return
	}
	defer func() {
		s.tcpPhones.remove(p)
		s.mu.Lock()
		delete(s.flows, p.flow)
		s.mu.Unlock()
	}()
	go p.writeLoop()
	r := bufio.NewReaderSize(c, 8<<10) // the longest header line
	_ = c.SetReadDeadline(time.Now().Add(tcpFirst))
	for {
		raw, err := readSIP(r, func() { p.send([]byte("\r\n")) }, func() { _ = c.SetReadDeadline(time.Now().Add(tcpRest)) })
		if err != nil {
			if errors.Is(err, errNotSIPStream) {
				s.g.log().Errorf("%s sent something that is no SIP over TCP; its connection is closed", at)
			}
			return
		}
		msg, err := sbc.ParseMessage(raw)
		if err != nil {
			return
		}
		_ = c.SetReadDeadline(time.Time{})
		s.fromPhone(p.flow, msg, func(answer []byte) { p.send(answer) })
	}
}

// errNotSIPStream is a stream that holds no SIP.
var errNotSIPStream = errors.New("not SIP over TCP")

// maxSIPHead is the longest start line and headers of one message.
const maxSIPHead = 32 << 10

// readSIP reads one SIP message from a stream (RFC 3261, 18.3): the
// headers, then as many bytes as Content-Length says. ping is called for a
// keep-alive of two empty lines before a message (RFC 5626, 3.5.1), began
// once a message starts.
func readSIP(r *bufio.Reader, ping, began func()) ([]byte, error) {
	for empty := 0; ; {
		b, err := r.Peek(1)
		if err != nil {
			return nil, err
		}
		if b[0] != '\r' && b[0] != '\n' {
			break
		}
		_, _ = r.ReadByte()
		if b[0] == '\n' {
			if empty++; empty == 2 {
				empty = 0
				ping()
			}
		}
	}
	began()
	var head bytes.Buffer
	length := -1
	for {
		line, err := r.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, bufio.ErrBufferFull) {
				return nil, errNotSIPStream
			}
			return nil, err
		}
		if head.Len()+len(line) > maxSIPHead || (head.Len() == 0 && !bytes.Contains(line, []byte("SIP/2.0"))) {
			return nil, errNotSIPStream
		}
		head.Write(line)
		text := strings.TrimRight(string(line), "\r\n")
		if text == "" {
			break
		}
		name, value, ok := strings.Cut(text, ":")
		if name = strings.TrimSpace(name); ok && (strings.EqualFold(name, "Content-Length") || strings.EqualFold(name, "l")) {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			// Two lengths would let the gateway and the server each cut the
			// stream at another place
			if err != nil || n < 0 || n > sbc.MaxSIP-maxSIPHead || (length >= 0 && length != n) {
				return nil, errNotSIPStream
			}
			length = n
		}
	}
	if length < 0 {
		// RFC 3261 asks for the header on a stream; without it nobody knows
		// where the next message starts, unless there is no body
		length = 0
	}
	at := head.Len()
	raw := append(head.Bytes(), make([]byte, length)...)
	if _, err := io.ReadFull(r, raw[at:]); err != nil {
		return nil, err
	}
	return raw, nil
}
