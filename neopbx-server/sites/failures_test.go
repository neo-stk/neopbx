package sites

import (
	"fmt"
	"testing"
	"time"
)

// Failed sign-ins of gateways count by IPv4 address and IPv6 network, are
// forgotten after their time, and never fill the memory.
func TestFailedGatewaySignInsAreForgottenAndLimited(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	s := New(Options{Now: func() time.Time { return now }})
	for i := range maxFailures {
		s.failed(fmt.Sprintf("[2001:db8::%x]:4711", i+1), true)
	}
	if !s.failed("[2001:db8::ffff]:4712", false) || s.failed("[2001:db8:0:1::1]:4711", false) {
		t.Error("an IPv6 network does not count as one address")
	}
	now = now.Add(time.Second)
	host := func(i int) string { return fmt.Sprintf("10.%d.%d.%d:4711", i>>16, i>>8&255, i&255) }
	for range maxFailures {
		s.failed(host(0), true)
	}
	now = now.Add(time.Second)
	for i := range maxFailedHosts + 5 {
		if i == maxFailedHosts/2 {
			// Failed first of all, and again later than more than go at once
			now = now.Add(time.Second)
			s.failed(host(0), true)
		}
		s.failed(host(i+1), true)
	}
	if n := len(s.fails); n > maxFailedHosts || n < maxFailedHosts/2 {
		t.Errorf("%d addresses are counted, want at most %d", n, maxFailedHosts)
	}
	if s.failed("[2001:db8::1]:4711", false) || !s.failed(host(0), false) {
		t.Error("the oldest did not go first")
	}
	now = now.Add(failureWindow)
	if s.failed(host(0), false) {
		t.Error("an address is refused after its time")
	}
}
