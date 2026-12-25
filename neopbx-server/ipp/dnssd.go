package ipp

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Announced is a printer that announces itself in the network (DNS-SD).
type Announced struct {
	Name, Model string
	Address     Address
	// Find is what to look for it with (Find): without the scheme for a
	// printer that offers IPP and IPPS on one port, so one whose encryption is
	// too old is still reached.
	Find string
}

// The services printers announce, IPPS first: a printer with both is listed
// with it.
var services = []string{"_ipps._tcp.local.", "_ipp._tcp.local."}

// maxAnnounced bounds what a network may answer.
const maxAnnounced = 200

// Browse asks every network of the server which printers there are and
// collects the answers for wait. Where the server's network has none, as in a
// data centre or a container, the list is empty.
func Browse(ctx context.Context, wait time.Duration) ([]Announced, error) {
	question, err := browseQuestion()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	answers := make(chan []byte)
	var reading sync.WaitGroup
	for _, c := range sockets() {
		if _, err := c.WriteToUDP(question, group); err != nil {
			c.Close()
			continue
		}
		stop := context.AfterFunc(ctx, func() { c.Close() })
		reading.Go(func() {
			defer stop()
			buf := make([]byte, 9000)
			for {
				n, _, err := c.ReadFromUDPAddrPort(buf)
				if err != nil {
					return
				}
				select {
				case answers <- slices.Clone(buf[:n]):
				case <-ctx.Done():
				}
			}
		})
	}
	go func() {
		reading.Wait()
		close(answers)
	}()
	seen := newRecords()
	for raw := range answers {
		seen.read(raw)
	}
	return seen.printers(), nil
}

// group is where mDNS asks and answers.
var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// sockets are two on each network card, so the question leaves through every
// one and not only the default. A printer answers the one with a port of its
// own directly, which a firewall may drop since the question went elsewhere;
// it answers the member of the group to the group, which firewalls let in.
func sockets() []*net.UDPConn {
	var out []*net.UDPConn
	cards, _ := net.Interfaces()
	for _, card := range cards {
		if card.Flags&net.FlagUp == 0 || card.Flags&net.FlagMulticast == 0 || card.Flags&net.FlagLoopback != 0 || len(out) >= 128 {
			continue
		}
		addrs, _ := card.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !p.Addr().Is4() {
				continue
			}
			if c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: p.Addr().AsSlice()}); err == nil {
				out = append(out, c)
			}
			if c, err := net.ListenMulticastUDP("udp4", &card, group); err == nil {
				out = append(out, c)
			}
			break
		}
	}
	return out
}

func browseQuestion() ([]byte, error) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	if err := b.StartQuestions(); err != nil {
		return nil, err
	}
	for _, s := range services {
		name, err := dnsmessage.NewName(s)
		if err != nil {
			return nil, err
		}
		if err := b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}); err != nil {
			return nil, err
		}
	}
	return b.Finish()
}

// records are what the answers said, by name in lower case.
type records struct {
	// found are the instances of a service as they were named.
	found map[string]string
	order []string
	srv   map[string]dnsmessage.SRVResource
	txt   map[string]map[string]string
	addr  map[string]netip.Addr
}

func newRecords() *records {
	return &records{found: map[string]string{}, srv: map[string]dnsmessage.SRVResource{}, txt: map[string]map[string]string{}, addr: map[string]netip.Addr{}}
}

// read takes one answer. Whatever does not read is left out.
func (r *records) read(raw []byte) {
	var p dnsmessage.Parser
	h, err := p.Start(raw)
	if err != nil || !h.Response || p.SkipAllQuestions() != nil {
		return
	}
	for section := range 3 {
		for {
			var x dnsmessage.Resource
			switch section {
			case 0:
				x, err = p.Answer()
			case 1:
				x, err = p.Authority()
			default:
				x, err = p.Additional()
			}
			if err == dnsmessage.ErrSectionDone {
				break
			}
			if err != nil || len(r.srv)+len(r.txt)+len(r.addr)+len(r.found) > 8*maxAnnounced {
				return
			}
			name := strings.ToLower(x.Header.Name.String())
			switch b := x.Body.(type) {
			case *dnsmessage.PTRResource:
				instance := b.PTR.String()
				key := strings.ToLower(instance)
				if _, ok := r.found[key]; !ok && slices.Contains(services, name) && strings.HasSuffix(key, "."+name) {
					r.found[key] = instance
					r.order = append(r.order, key)
				}
			case *dnsmessage.SRVResource:
				r.srv[name] = *b
			case *dnsmessage.TXTResource:
				t := map[string]string{}
				for _, s := range b.TXT {
					k, v, _ := strings.Cut(s, "=")
					t[strings.ToLower(k)] = v
				}
				r.txt[name] = t
			case *dnsmessage.AResource:
				r.addr[name] = netip.AddrFrom4(b.A)
			}
		}
	}
}

// printers are the ones whose address is known, by name. One that offers IPP
// and IPPS is there once.
func (r *records) printers() []Announced {
	var out []Announced
	have := map[string]bool{}
	for _, service := range services {
		for _, key := range r.order {
			label, ok := strings.CutSuffix(key, "."+service)
			srv, known := r.srv[key]
			if !ok || !known || srv.Port == 0 || have[label] || len(out) >= maxAnnounced {
				continue
			}
			ip, known := r.addr[strings.ToLower(srv.Target.String())]
			if !known || neverPrinter(ip) || ip.IsLoopback() {
				continue
			}
			t := r.txt[key]
			path := "/" + strings.TrimPrefix(t["rp"], "/")
			list, err := Candidates("ipp://" + netip.AddrPortFrom(ip, srv.Port).String() + path)
			if err != nil {
				continue
			}
			have[label] = true
			a := list[0]
			a.TLS = service == services[0]
			// Cut by its own length: the lower case of a name can be longer
			name := r.found[key]
			name = name[:len(name)-len(service)-1]
			// Whoever picks it from the list did not ask for a password without
			// encryption, so an address without it goes without its scheme
			find := a.URI()
			if !a.TLS && len(path) > 1 {
				find = netip.AddrPortFrom(ip, srv.Port).String() + path
			}
			if plain, both := r.srv[label+"."+services[1]]; both && a.TLS && plain.Port == srv.Port && len(path) > 1 {
				find = netip.AddrPortFrom(ip, srv.Port).String() + path
			}
			out = append(out, Announced{Name: Clean(unescape(name), 80), Model: Clean(t["ty"], 120), Address: a, Find: find})
		}
	}
	slices.SortStableFunc(out, func(a, b Announced) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// unescape takes the backslashes out of an instance's name.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
