package ipp

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// announce is an answer of printers: each has a service, a target and the
// address of the target.
func announce(t *testing.T, list ...[4]string) []byte {
	t.Helper()
	name := func(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}}
	add := func(n string, b dnsmessage.ResourceBody) {
		m.Answers = append(m.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: name(n), Class: dnsmessage.ClassINET}, Body: b})
	}
	for _, x := range list {
		instance := x[0] + "." + x[1]
		add(x[1], &dnsmessage.PTRResource{PTR: name(instance)})
		add(instance, &dnsmessage.SRVResource{Port: 631, Target: name(x[2])})
		add(instance, &dnsmessage.TXTResource{TXT: []string{"rp=ipp/print", "ty=Fernhill LaserPage\x1b[2J"}})
		var ip [4]byte
		for i, at := 0, 0; i < len(x[3]); i++ {
			if x[3][i] == '.' {
				at++
				continue
			}
			ip[at] = ip[at]*10 + x[3][i] - '0'
		}
		add(x[2], &dnsmessage.AResource{A: ip})
	}
	raw, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestThePrintersOfTheNetwork(t *testing.T) {
	raw := announce(t,
		[4]string{"Office", "_ipp._tcp.local.", "office.local.", "192.0.2.20"},
		[4]string{"Office", "_ipps._tcp.local.", "office.local.", "192.0.2.20"},
		[4]string{"Archive", "_ipp._tcp.local.", "archive.local.", "192.0.2.21"},
		// Not addresses of a printer
		[4]string{"Cloud", "_ipp._tcp.local.", "cloud.local.", "169.254.169.254"},
		[4]string{"Self", "_ipp._tcp.local.", "self.local.", "127.0.0.1"})
	r := newRecords()
	r.read(raw)
	for n := range raw {
		// One that breaks off anywhere does no harm
		newRecords().read(raw[:n])
	}
	got := r.printers()
	if len(got) != 2 || got[0].Name != "Archive" || got[0].Address.URI() != "ipp://192.0.2.21:631/ipp/print" ||
		got[0].Find != "192.0.2.21:631/ipp/print" || got[1].Find != "192.0.2.20:631/ipp/print" || got[1].Name != "Office" || got[1].Address.URI() != "ipps://192.0.2.20:631/ipp/print" || got[1].Model != "Fernhill LaserPage [2J" {
		t.Errorf("%+v", got)
	}
}

// A printer may have any name, also one whose lower case has another length
// or that is no text.
func TestPrintersWithUnusualNamesAreListed(t *testing.T) {
	for name, want := range map[string]string{
		strings.Repeat("\u023a", 20):      strings.Repeat("\u023a", 20),
		"Lab" + strings.Repeat("\xff", 9): "Lab",
		"\u0130zmir":                      "\u0130zmir",
	} {
		r := newRecords()
		r.read(announce(t,
			[4]string{name, "_ipp._tcp.local.", "lab.local.", "192.0.2.22"},
			[4]string{"Archive", "_ipp._tcp.local.", "archive.local.", "192.0.2.21"}))
		var got []string
		for _, p := range r.printers() {
			got = append(got, p.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"Archive", want}) {
			t.Errorf("%q: %q", name, got)
		}
	}
}
