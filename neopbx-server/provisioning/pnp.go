package provisioning

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// SIP plug and play: a phone that starts sends a SUBSCRIBE with the event
// ua-profile to the multicast address 224.0.1.75, port 5060, and takes the
// URL in the body of the NOTIFY that answers it as its provisioning
// address (Snom Service Hub, "Overview SIP Plug & Play"; Yealink Auto
// Provisioning Guide V1.3, "Plug and Play (PnP) Server"). NeoPBX answers
// in the server, not in Asterisk: Asterisk has no handler for ua-profile,
// and the URL comes from the server's settings.
//
// The URL is the MAC path. The phone gets its files from there only under
// the first-contact rules, so a phone that answers PnP gets nothing until
// an admin adds it and its window is open.

// PnPGroup is the multicast address phones send their SUBSCRIBE to.
var PnPGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 1, 75), Port: 5060}

// PnPPhone is a phone that asked over SIP PnP.
type PnPPhone struct {
	MAC      string
	Vendor   string
	Model    string
	Firmware string
	Address  string
	At       time.Time
	// since is when the phone came onto the list
	since time.Time
	// answered is when the phone last answered the NOTIFY, zero for one that
	// did not: only who receives at Address can
	answered time.Time
}

// PnP answers SIP PnP and remembers who asked.
type PnP struct {
	// URL is the URL to hand out, "" while there is none (the base URL is
	// not set): then the SUBSCRIBE gets no NOTIFY.
	URL func(ctx context.Context) string
	// Inside says whether an address is in the server's networks: only
	// those are listed and answered. nil takes every address.
	Inside func(ctx context.Context, ip netip.Addr) bool
	Now    func() time.Time

	mu    sync.Mutex
	seen  map[string]PnPPhone
	state string
	// asked counts the packets of the minute from askedAt on per sender
	asked      map[string]int
	askedAt    time.Time
	askedTotal int
	// told are the NOTIFYs that wait for their answer, by Call-ID and tag
	told map[string]PnPPhone
}

// What the list keeps: anyone on the network can send an announcement and
// make up its MAC address, so it holds pnpMax phones, pnpPerAddress of one
// sender, and forgets a phone after pnpKeep. When it is full, the sender
// with the most entries loses its oldest, so a flood pushes out itself and
// not the phones of others. When every sender has one entry, the first
// half of the list stays and the oldest of the later half goes: the phones
// that were there first are kept, and a new phone is always listed.
//
// All that is for announcements nobody stands behind. A phone that answered
// the NOTIFY is there: it stays for pnpHold whatever arrives, and only goes
// before that by its own newer entry or when the list is switched off.
const (
	pnpMax        = 500
	pnpPerAddress = 16
	pnpKeep       = 24 * time.Hour
	pnpHold       = 10 * time.Minute
	// pnpAnswer is how long a NOTIFY waits for its answer (timer F of
	// RFC 3261)
	pnpAnswer = 32 * time.Second
	// pnpText is how much of a vendor, model or version is kept
	pnpText = 64
	// pnpPerMinute announcements are read in a minute, enough for an office
	// that gets its power back, and pnpPerMinuteAddress of one sender. More
	// are dropped without an answer: a sender's address can be made up, so
	// an answer may reach somebody who did not ask
	pnpPerMinute        = 1200
	pnpPerMinuteAddress = 20
)

// allow counts a packet and reports whether it is within the limits.
func (p *PnP) allow(address string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now := p.now(); p.asked == nil || now.Sub(p.askedAt) >= time.Minute {
		p.asked, p.askedAt, p.askedTotal = map[string]int{}, now, 0
	}
	if p.askedTotal >= pnpPerMinute || p.asked[address] >= pnpPerMinuteAddress {
		return false
	}
	p.askedTotal++
	p.asked[address]++
	return true
}

func (p *PnP) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// What the listener does (State).
const (
	PnPOff       = "off"
	PnPStarting  = "starting"
	PnPListening = "listening"
	// PnPBlocked: another program holds UDP port 5060, as Asterisk does on
	// the host's network (#226), or the group cannot be joined
	PnPBlocked = "blocked"
)

// SetState is told by who runs the listener. Turning it off empties the
// list, which is also how an admin gets rid of made-up phones.
func (p *PnP) SetState(state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = state
	if state == PnPOff {
		p.seen, p.told = nil, nil
	}
}

// State is what the listener does, for the setting on: a setting that just
// came on is starting until the listener follows it.
func (p *PnP) State(on bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !on:
		return PnPOff
	case p.state == "" || p.state == PnPOff:
		return PnPStarting
	}
	return p.state
}

// Seen lists the phones that asked, newest first.
func (p *PnP) Seen() []PnPPhone {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expire()
	out := make([]PnPPhone, 0, len(p.seen))
	for _, ph := range p.seen {
		out = append(out, ph)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].MAC < out[j].MAC
	})
	return out
}

func (p *PnP) remember(ph PnPPhone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen == nil {
		p.seen = map[string]PnPPhone{}
	}
	p.expire()
	ph.Vendor, ph.Model, ph.Firmware = pnpClean(ph.Vendor), pnpClean(ph.Model), pnpClean(ph.Firmware)
	ph.since = ph.At
	if old, ok := p.seen[ph.MAC]; ok {
		if ph.answered.IsZero() && p.held(old) {
			// Anyone can announce this phone: what is known of it stays
			// until it answers again
			return
		}
		ph.since = old.since
		if ph.answered.IsZero() && ph.Address == old.Address {
			ph.answered = old.answered
		}
	}
	p.seen[ph.MAC] = ph
	if n := p.count(ph.Address); n <= pnpPerAddress && len(p.seen) <= pnpMax {
		return
	} else if n > pnpPerAddress {
		p.drop(ph, func(x PnPPhone) bool { return x.Address == ph.Address })
		return
	}
	p.drop(ph, func(PnPPhone) bool { return true })
}

// held reports whether the phone answered so lately that it stays.
func (p *PnP) held(ph PnPPhone) bool { return p.now().Sub(ph.answered) < pnpHold }

func (p *PnP) count(address string) int {
	n := 0
	for _, x := range p.seen {
		if x.Address == address {
			n++
		}
	}
	return n
}

// drop takes one phone among those off the list to make room for ph: one
// that never answered if there is one, else one that answered longer than
// pnpHold ago, else ph itself.
func (p *PnP) drop(ph PnPPhone, among func(PnPPhone) bool) {
	var silent, past []PnPPhone
	from := map[string]int{}
	for _, x := range p.seen {
		switch {
		case !among(x) || p.held(x):
		case x.answered.IsZero():
			silent = append(silent, x)
			from[x.Address]++
		default:
			past = append(past, x)
		}
	}
	byAge := func(a, b PnPPhone) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.MAC, b.MAC)) }
	if len(silent) == 0 {
		if len(past) > 0 {
			ph = slices.MinFunc(past, byAge)
		}
		delete(p.seen, ph.MAC)
		return
	}
	loses := silent[0].Address
	for address, n := range from {
		if n > from[loses] || n == from[loses] && address < loses {
			loses = address
		}
	}
	if from[loses] == 1 {
		slices.SortFunc(silent, func(a, b PnPPhone) int {
			return cmp.Or(a.since.Compare(b.since), cmp.Compare(a.MAC, b.MAC))
		})
		delete(p.seen, silent[len(silent)/2].MAC)
		return
	}
	delete(p.seen, slices.MinFunc(slices.DeleteFunc(silent, func(x PnPPhone) bool { return x.Address != loses }), byAge).MAC)
}

// expect keeps ph until it answers the NOTIFY of the dialog key.
func (p *PnP) expect(key string, ph PnPPhone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, x := range p.told {
		if ph.At.Sub(x.At) > pnpAnswer {
			delete(p.told, k)
		}
	}
	if p.told == nil {
		p.told = map[string]PnPPhone{}
	}
	p.told[key] = ph
}

// Answered takes a packet that came back to the socket the NOTIFYs leave
// from. The answer to one carries the random tag of its From, which only the
// receiver of the NOTIFY knows, so its sender is where it said it is.
func (p *PnP) Answered(packet []byte, from *net.UDPAddr) {
	status, rest, ok := bytes.Cut(packet, []byte("\n"))
	if !ok || !bytes.HasPrefix(status, []byte("SIP/2.0 2")) {
		return
	}
	// The headers read like a request's
	m, err := parseSIP(append([]byte("ANSWER sip:pnp SIP/2.0\r\n"), rest...))
	if err != nil {
		return
	}
	_, tag, _ := strings.Cut(m.get("from"), ";tag=")
	tag, _, _ = strings.Cut(tag, ";")
	key := pnpDialog(m.get("call-id"), tag)
	p.mu.Lock()
	ph, ok := p.told[key]
	if ok = ok && ph.Address == from.IP.String(); ok {
		delete(p.told, key)
	}
	p.mu.Unlock()
	if ph.answered = p.now(); ok && ph.answered.Sub(ph.At) <= pnpAnswer {
		p.remember(ph)
	}
}

func pnpDialog(callID, tag string) string { return callID + "\x00" + tag }

// expire forgets the phones that last asked longer than pnpKeep ago.
func (p *PnP) expire() {
	before := p.now().Add(-pnpKeep)
	for mac, x := range p.seen {
		if x.At.Before(before) {
			delete(p.seen, mac)
		}
	}
}

// pnpClean makes what a phone says about itself safe to show: printable
// characters, at most pnpText of them.
func pnpClean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.ToValidUTF8(s, "") {
		if !unicode.IsPrint(r) {
			continue
		}
		if n++; n > pnpText {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// DiscoveredModel is the catalog model a phone found by SIP PnP says it
// is, nil when the catalog has none. It only fills in a form: an admin
// confirms it.
func (c *Catalog) DiscoveredModel(vendor, model string) *Model {
	plain := func(s string) string {
		return strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s))
	}
	want := plain(model)
	if want == "" {
		return nil
	}
	for _, v := range c.vendors {
		if plain(vendor) != plain(v.Name) && plain(vendor) != plain(v.ID) {
			continue
		}
		var found *Model
		for _, m := range v.Models {
			for _, name := range []string{m.Name, m.UserAgentModel} {
				// Yealink writes SIP-T54W, Snom snomD385
				if w := plain(name); want == w || want == "SIP"+w || want == plain(v.ID)+w {
					if want == plain(m.Name) || found == nil {
						found = m
					}
				}
			}
		}
		return found
	}
	return nil
}

// sipMessage is a parsed SIP request: the request line and the headers by
// their full lower-case names.
type sipMessage struct {
	method, uri string
	headers     map[string][]string
}

// compact SIP header names (RFC 3261 section 7.3.3, RFC 6665 for o).
var compactHeaders = map[string]string{"v": "via", "f": "from", "t": "to", "i": "call-id", "m": "contact", "l": "content-length", "o": "event", "c": "content-type"}

func parseSIP(packet []byte) (sipMessage, error) {
	sc := bufio.NewScanner(bytes.NewReader(packet))
	sc.Buffer(make([]byte, 0, 4096), 65536)
	if !sc.Scan() {
		return sipMessage{}, errors.New("empty")
	}
	parts := strings.Fields(sc.Text())
	if len(parts) != 3 || parts[2] != "SIP/2.0" {
		return sipMessage{}, errors.New("not a SIP request")
	}
	m := sipMessage{method: parts[0], uri: parts[1], headers: map[string][]string{}}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if full, ok := compactHeaders[name]; ok {
			name = full
		}
		m.headers[name] = append(m.headers[name], strings.TrimSpace(value))
	}
	return m, nil
}

func (m sipMessage) get(name string) string {
	if v := m.headers[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// eventParam reads a parameter of the Event header: vendor="Snom".
func eventParam(event, name string) string {
	for _, p := range strings.Split(event, ";")[1:] {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if ok && strings.EqualFold(k, name) {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// macOfPnP reads the MAC from the From user, MAC%3a00135E874B49.
func macOfPnP(from string) string {
	start := strings.Index(from, "sip:")
	if start < 0 {
		return ""
	}
	user, _, _ := strings.Cut(from[start+4:], "@")
	if u, err := url.PathUnescape(user); err == nil {
		user = u
	}
	user = strings.TrimPrefix(strings.TrimPrefix(user, "MAC:"), "mac:")
	mac, _ := NormalizeMAC(user)
	return mac
}

// Handle answers one packet: the 200 OK to the SUBSCRIBE, then a NOTIFY
// with the URL to the phone's Contact. local is the address the answers
// leave from; send writes a packet to an address.
// Packets that are not a ua-profile SUBSCRIBE, come from outside the
// server's networks or are too many (allow) are dropped without answer.
func (p *PnP) Handle(ctx context.Context, packet []byte, from, local *net.UDPAddr, send func([]byte, *net.UDPAddr) error) error {
	m, err := parseSIP(packet)
	if err != nil || m.method != "SUBSCRIBE" {
		return nil
	}
	event := m.get("event")
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(event, ";", 2)[0]), "ua-profile") {
		return nil
	}
	mac := macOfPnP(m.get("from"))
	if mac == "" {
		return nil
	}
	if !p.allow(from.IP.String()) {
		return nil
	}
	if ip, ok := netip.AddrFromSlice(from.IP); p.Inside != nil && !(ok && p.Inside(ctx, ip)) {
		return nil
	}
	ph := PnPPhone{MAC: mac, Vendor: eventParam(event, "vendor"), Model: eventParam(event, "model"),
		Firmware: eventParam(event, "version"), Address: from.IP.String(), At: p.now().UTC()}
	p.remember(ph)
	tag := randomToken(8)
	var b strings.Builder
	b.WriteString("SIP/2.0 200 OK\r\n")
	for _, via := range m.headers["via"] {
		b.WriteString("Via: " + withReceived(via, from) + "\r\n")
	}
	to := m.get("to")
	// A SUBSCRIBE that names a dialog itself chose its tag, so an answer to
	// the NOTIFY would prove nothing
	if !strings.Contains(to, ";tag=") {
		to += ";tag=" + tag
		p.expect(pnpDialog(m.get("call-id"), tag), ph)
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\nExpires: 0\r\nContent-Length: 0\r\n\r\n",
		m.get("from"), to, m.get("call-id"), m.get("cseq"))
	if err := send([]byte(b.String()), from); err != nil {
		return err
	}
	target := pnpTarget(m.get("contact"), from)
	u := ""
	if p.URL != nil {
		u = p.URL(ctx)
	}
	if u == "" || target == nil {
		return nil
	}
	b.Reset()
	fmt.Fprintf(&b, "NOTIFY sip:%s SIP/2.0\r\n", target.String())
	fmt.Fprintf(&b, "Via: SIP/2.0/UDP %s;branch=z9hG4bK%s;rport\r\n", local.String(), randomToken(10))
	fmt.Fprintf(&b, "Max-Forwards: 70\r\nTo: %s\r\nFrom: %s\r\nCall-ID: %s\r\nCSeq: 1 NOTIFY\r\n", m.get("from"), to, m.get("call-id"))
	fmt.Fprintf(&b, "Event: %s\r\nSubscription-State: terminated;reason=timeout\r\nContent-Type: application/url\r\n", event)
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(u), u)
	return send([]byte(b.String()), target)
}

// withReceived adds received and fills rport on the top Via, as RFC 3261
// and RFC 3581 ask, so the answer goes back the way the request came.
func withReceived(via string, from *net.UDPAddr) string {
	via = strings.Replace(via, ";rport;", ";rport="+strconv.Itoa(from.Port)+";", 1)
	if strings.HasSuffix(via, ";rport") {
		via += "=" + strconv.Itoa(from.Port)
	}
	return via + ";received=" + from.IP.String()
}

// pnpTarget is where the NOTIFY goes: the Contact's port on the sender's
// address. A Contact that names another host is not followed, so a forged
// SUBSCRIBE cannot make the server send packets to a third party; a phone
// on the local network names its own address.
func pnpTarget(contact string, from *net.UDPAddr) *net.UDPAddr {
	if i := strings.Index(contact, "sip:"); i >= 0 {
		hostport := contact[i+4:]
		if j := strings.IndexAny(hostport, ">;"); j >= 0 {
			hostport = hostport[:j]
		}
		if k := strings.LastIndex(hostport, "@"); k >= 0 {
			hostport = hostport[k+1:]
		}
		host, port, err := net.SplitHostPort(hostport)
		if err != nil {
			host, port = hostport, "5060"
		}
		if ip := net.ParseIP(host); ip != nil && ip.Equal(from.IP) {
			if n, err := strconv.Atoi(port); err == nil && n > 0 && n < 65536 {
				return &net.UDPAddr{IP: ip, Port: n}
			}
		}
	}
	return from
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Serve reads packets from conn until ctx ends and answers them. Answers
// go out from out, a unicast socket, so the phone sees an address it can
// answer, and its answer comes back there.
func (p *PnP) Serve(ctx context.Context, conn net.PacketConn, out *net.UDPConn) error {
	go func() {
		<-ctx.Done()
		_ = conn.Close()
		_ = out.SetReadDeadline(time.Now())
	}()
	go func() {
		buf := make([]byte, 65536)
		for ctx.Err() == nil {
			n, from, err := out.ReadFromUDP(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			p.Answered(buf[:n], from)
		}
	}()
	buf := make([]byte, 65536)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		from, ok := addr.(*net.UDPAddr)
		if !ok {
			continue
		}
		local := &net.UDPAddr{IP: localIPFor(from.IP), Port: out.LocalAddr().(*net.UDPAddr).Port}
		send := func(b []byte, to *net.UDPAddr) error { _, err := out.WriteToUDP(b, to); return err }
		if err := p.Handle(ctx, append([]byte(nil), buf[:n]...), from, local, send); err != nil {
			logging.Logf("provisioning", "WARN: SIP PnP answer to %s: %v", from, err)
		}
	}
}

// localIPFor is the address this host uses to reach ip.
func localIPFor(ip net.IP) net.IP {
	c, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: ip, Port: 9})
	if err != nil {
		return net.IPv4zero
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}

// ListenPnP joins the PnP group on an interface ("" for the system's
// choice) and opens the unicast socket the answers leave from.
func ListenPnP(iface string) (net.PacketConn, *net.UDPConn, error) {
	var ifi *net.Interface
	if iface != "" {
		var err error
		if ifi, err = net.InterfaceByName(iface); err != nil {
			return nil, nil, err
		}
	}
	in, err := net.ListenMulticastUDP("udp4", ifi, PnPGroup)
	if err != nil {
		return nil, nil, err
	}
	out, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		in.Close()
		return nil, nil, err
	}
	return in, out, nil
}
