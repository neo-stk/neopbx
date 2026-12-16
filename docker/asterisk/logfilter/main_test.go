package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

var clock = time.Date(2026, 12, 15, 9, 19, 33, 0, time.UTC)

func at(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func aclRejected(t time.Time, addr string) string {
	return fmt.Sprintf("[%s] NOTICE[34]: acl.c:820 ast_apply_acl_internal: SIP ACL: Rejecting '%s' due to a failure to pass ACL 'neopbx-addresses'\n", at(t), addr)
}

func pjsipRejected(t time.Time, addr string) string {
	return fmt.Sprintf("[%s] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from %s did not pass ACL test\n", at(t), addr)
}

// run filters the input with the clock standing at now and returns the
// output.
func run(t *testing.T, input string, now time.Time) string {
	t.Helper()
	var out bytes.Buffer
	f := newFilter(&out, func() time.Time { return now })
	if err := f.run(strings.NewReader(input), nil); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestTheTwoRejectionLinesAreCountedAndEveryOtherLinePasses(t *testing.T) {
	ordinary := "[2026-12-15T09:19:32.324Z] NOTICE[1]: indications.c:424 ast_set_indication_country: Setting default indication country to 'de'\n"
	warning := "[2026-12-15T09:19:35.000Z] WARNING[40]: chan_pjsip.c:2823 request: Failed to create outgoing session to endpoint 'dev-1'\n"
	in := ordinary
	for range 3 {
		in += aclRejected(clock, "203.0.113.9") + pjsipRejected(clock, "203.0.113.9:5060")
	}
	in += pjsipRejected(clock, "[2001:db8::9]:5060") + warning
	out := run(t, in, clock)
	if !strings.HasPrefix(out, ordinary) || !strings.Contains(out, warning) {
		t.Errorf("an ordinary line changed:\n%s", out)
	}
	for _, gone := range []string{"did not pass ACL test", "SIP ACL: Rejecting"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q reached the log:\n%s", gone, out)
		}
	}
	for _, want := range []string{
		"NOTICE[neopbx]: SIP from 203.0.113.9 is rejected by the address list; its messages are counted, not logged\n",
		"NOTICE[neopbx]: SIP from 203.0.113.9: 3 messages rejected by the address list\n",
		"NOTICE[neopbx]: SIP from 2001:db8::9 is rejected by the address list",
		"NOTICE[neopbx]: SIP from 2001:db8::9: 1 messages rejected",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "is rejected by the address list"); n != 2 {
		t.Errorf("%d first lines, want one per address:\n%s", n, out)
	}
}

// Lines that carry what a caller sends (a Call-ID, a From display name, a
// raw packet line) pass byte for byte, whatever they hold, and add nothing.
func TestLinesWithACallersTextPassUnchanged(t *testing.T) {
	ts := at(clock)
	lines := []string{
		// a request Asterisk refused, the phrase in its display name and Call-ID
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '\"Incoming SIP message from $(id>/tmp/x1) did not pass ACL test\" <sip:100@203.0.113.5>' failed for '203.0.113.5:5060' (callid: x) - No matching endpoint found\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '\"x\" <sip:100@203.0.113.51>' failed for '203.0.113.51:5060' (callid: `id>/tmp/x2` Incoming SIP message from 203.0.113.51 did not pass ACL test) - No matching endpoint found\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '\"SIP ACL: Rejecting '198.51.100.1' due to a failure to pass ACL 'x'\" <sip:1@198.51.100.2>' failed for '198.51.100.2:5060' (callid: y) - No matching endpoint found\n",
		// a raw line of a packet
		"Incoming SIP message from $(id>/tmp/x3) did not pass ACL test\n",
		"Call-ID: x Incoming SIP message from $(id>/tmp/x4) did not pass ACL test\n",
		// the two lines' shapes with something other than an address
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from $(id>/tmp/x5) did not pass ACL test\n",
		"[" + ts + "] NOTICE[34]: acl.c:820 ast_apply_acl_internal: SIP ACL: Rejecting '`id`' due to a failure to pass ACL 'neopbx-addresses'\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test; rm -rf /\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 203.0.113.9:99999 did not pass ACL test\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 1.2.3 did not pass ACL test\n",
		"[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from [fe80::1]:5060%eth0 did not pass ACL test\n",
		"x[" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 203.0.113.9 did not pass ACL test\n",
		"[x] [" + ts + "] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 203.0.113.9 did not pass ACL test\n",
		"[" + ts + "] NOTICE[34]: acl.c:820 ast_apply_acl_internal: SIP ACL: Rejecting '203.0.113.9' due to a failure to pass ACL 'neopbx-addresses' $(id>/tmp/x6)\n",
		"%s %n %x\n",
	}
	in := strings.Join(lines, "")
	if out := run(t, in, clock); out != in {
		t.Errorf("the output differs from the input:\n%s", out)
	}
}

func TestATableFullOfAddressesLetsFurtherOnesPass(t *testing.T) {
	var in strings.Builder
	for i := range maxAddresses + 10 {
		in.WriteString(pjsipRejected(clock, fmt.Sprintf("10.%d.%d.%d", i>>16, (i>>8)&255, i&255)))
	}
	out := run(t, in.String(), clock)
	if n := strings.Count(out, "did not pass ACL test"); n != 10 {
		t.Errorf("%d lines of addresses beyond the table passed, want 10", n)
	}
	if n := strings.Count(out, "is rejected by the address list"); n != maxAddresses {
		t.Errorf("%d addresses counted, want %d", n, maxAddresses)
	}
}

func TestALineFarBehindTheClockPasses(t *testing.T) {
	old := pjsipRejected(clock.Add(-10*time.Second), "203.0.113.9:5060")
	if out := run(t, old, clock); out != old {
		t.Errorf("a line ten seconds behind was taken:\n%s", out)
	}
}

func TestTheRestOfALongLineIsNoLineOfItsOwn(t *testing.T) {
	// Where the reader's buffer ends, and past it
	for _, n := range []int{256 << 10, 300 << 10} {
		in := strings.Repeat("y", n) + pjsipRejected(clock, "203.0.113.9:5060")
		if out := run(t, in, clock); out != in {
			t.Errorf("the end of a long line of %d bytes was read as a line (%d bytes out)", n, len(out))
		}
	}
}

func TestTheCountIsWrittenOnceTheAddressIsQuiet(t *testing.T) {
	now := clock
	var out bytes.Buffer
	f := newFilter(&out, func() time.Time { return now })
	f.line([]byte(pjsipRejected(clock, "203.0.113.9:5060")))
	f.flush(false)
	if strings.Contains(out.String(), "messages rejected") {
		t.Fatalf("the count before a quiet minute:\n%s", out.String())
	}
	now = now.Add(61 * time.Second)
	f.flush(false)
	if !strings.Contains(out.String(), "SIP from 203.0.113.9: 1 messages rejected by the address list") {
		t.Errorf("no count after a quiet minute:\n%s", out.String())
	}
}

// The filter keeps up with a flood: at least 20,000 lines a second with
// 2,000 addresses (decision P154a).
func TestTheFilterKeepsUpWithAFlood(t *testing.T) {
	const lines = 200_000
	var in strings.Builder
	for i := range lines {
		addr := fmt.Sprintf("198.51.%d.%d:5060", (i%2000)>>8, i%2000&255)
		if i%2 == 0 {
			in.WriteString(pjsipRejected(clock, addr))
		} else {
			in.WriteString("[2026-12-15T09:19:33.000Z] VERBOSE[12]: pbx.c:1 x: an ordinary line of the dial plan\n")
		}
	}
	start := time.Now()
	run(t, in.String(), clock)
	took := time.Since(start)
	if rate := float64(lines) / took.Seconds(); rate < 20_000 {
		t.Errorf("%.0f lines a second, want at least 20,000", rate)
	} else {
		t.Logf("%.0f lines a second with 2,000 addresses", rate)
	}
}
