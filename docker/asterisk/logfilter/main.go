// Command neopbx-asterisk-log passes Asterisk's log through, but for the two
// lines Asterisk writes for every SIP packet its address list rejects, and one
// with a caller's location. A
// blocked address that sends a hundred packets a second would turn the
// journal or the container log over within minutes. Instead it writes one
// line when an address is first rejected and one with the count once the
// address has been quiet for a minute (decisions P154, P154a).
//
// The launcher runs it between Asterisk and standard output. It reads
// Asterisk's output, never runs or evaluates any of it, and touches only
// lines that are, from start to end, Asterisk's own two lines, as Asterisk
// 24 writes them (testdata holds lines captured from it):
//
//	[<time>] NOTICE[<thread>]: acl.c:<line> ast_apply_acl_internal: SIP ACL: Rejecting '<address>' due to a failure to pass ACL '(BASELINE)'
//	[<time>] WARNING[<thread>]: res_pjsip_acl.c:<line> apply_acl: Incoming SIP message from <address>:<port> did not pass ACL test
//
// It leaves out one more line, which would write down where a caller is: the
// one res_pjsip_geolocation writes, while it is loaded, for a call with a
// location that nobody here reads (#2696):
//
//	[<time>] NOTICE[<thread>]: res_pjsip_geolocation.c:<line> handle_incoming_request:  <channel>: Message has Geolocation header '<location>' but endpoint has no geoloc_incoming_call_profile. Done.
//
// From a rejection it takes the address alone, and only when it reads as an
// IP address; what it writes names that address as the IP parser prints
// it. Every other line passes unchanged, byte for byte. It keeps at most
// maxAddresses addresses: lines of further ones pass. A line whose time is
// more than maxLag off the clock, behind or ahead, passes as well, so the
// log flows even when the filter cannot keep up; and when the filter ends,
// the launcher's cat takes over the rest of the output.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"sync"
	"time"
)

const (
	// maxAddresses bounds the table of rejected addresses
	maxAddresses = 4096
	// quiet is how long an address sends nothing before its count is written
	quiet = time.Minute
	// maxLag is how far behind the clock a rejection line may be and still
	// be counted
	maxLag = 5 * time.Second
	// maxLine is the longest line the filter looks at; longer lines pass
	maxLine = 64 << 10
)

// The two lines, anchored at the start and the end, at the source lines
// Asterisk 24 writes them from: res_pjsip_acl.c:201 writes the same text
// for the Contact ACL, with an address from the Contact header, and is
// left alone. The time is the one NeoPBX's logger.conf writes (UTC with
// milliseconds and Z). The list is "(BASELINE)" for the address list of
// res_pjsip_acl, or a named ACL.
var (
	stamp     = `^\[([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,6})?Z)\] `
	aclLine   = regexp.MustCompile(stamp + `NOTICE\[[0-9]{1,10}\]: acl\.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '([0-9A-Fa-f:.]{1,64})' due to a failure to pass ACL '(?:\(BASELINE\)|[A-Za-z0-9_.-]{1,80})'\r?$`)
	pjsipLine = regexp.MustCompile(stamp + `WARNING\[[0-9]{1,10}\]: res_pjsip_acl\.c:158 apply_acl: Incoming SIP message from ([0-9A-Fa-f:.\[\]]{1,72}) did not pass ACL test\r?$`)
	// Whatever the caller sent in the header, the line starts like this
	locationLine = regexp.MustCompile(stamp + `NOTICE\[[0-9]{1,10}\]: res_pjsip_geolocation\.c:[0-9]{1,5} handle_incoming_request:  ?[A-Za-z0-9/_.-]{1,120}: Message has Geolocation header '`)
)

type entry struct {
	count int
	last  time.Time
}

type filter struct {
	mu    sync.Mutex
	out   *bufio.Writer
	now   func() time.Time
	table map[netip.Addr]*entry
	// order is the table's addresses by first rejection, for the flush
	order []netip.Addr
	// open is set while a line is only partly written out: no line of the
	// filter's own goes in between
	open bool
}

func newFilter(out io.Writer, now func() time.Time) *filter {
	return &filter{out: bufio.NewWriterSize(out, 64<<10), now: now, table: map[netip.Addr]*entry{}}
}

// address reads the address of a rejection: 203.0.113.9, 203.0.113.9:5060,
// [2001:db8::9]:5060 or 2001:db8::9. ok is false for anything else.
func address(raw []byte) (netip.Addr, bool) {
	s := string(raw)
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), true
	}
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}

// line handles one line, with its newline if it had one.
func (f *filter) line(b []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.take(b) {
		f.write(b)
	}
}

// write passes a part of Asterisk's output on and notes whether it ended a
// line.
func (f *filter) write(b []byte) {
	if len(b) == 0 {
		return
	}
	f.out.Write(b)
	f.open = b[len(b)-1] != '\n'
}

// take reports whether the line stays out of the log: a rejection the filter
// counts, or a caller's location.
func (f *filter) take(b []byte) bool {
	if len(b) > maxLine || !bytes.HasPrefix(b, []byte("[")) {
		return false
	}
	if locationLine.Match(b) {
		return true
	}
	text := bytes.TrimSuffix(b, []byte("\n"))
	counted := true
	m := pjsipLine.FindSubmatch(text)
	if m == nil {
		if m = aclLine.FindSubmatch(text); m == nil {
			return false
		}
		// Two lines for each packet: count the other one
		counted = false
	}
	at, err := time.Parse(time.RFC3339Nano, string(m[1]))
	now := f.now()
	if err != nil || now.Sub(at) > maxLag || at.Sub(now) > maxLag {
		return false
	}
	addr, ok := address(m[2])
	if !ok {
		return false
	}
	e := f.table[addr]
	if e == nil {
		if len(f.table) >= maxAddresses {
			return false
		}
		e = &entry{}
		f.table[addr] = e
		f.order = append(f.order, addr)
		fmt.Fprintf(f.out, "[%s] NOTICE[neopbx]: SIP from %s is rejected by the address list; its messages are counted, not logged\n",
			now.UTC().Format("2006-01-02T15:04:05.000Z"), addr)
	}
	if counted {
		e.count++
	}
	e.last = now
	return true
}

// flush writes the count of every address quiet for a minute, or of all
// of them, and the output.
func (f *filter) flush(all bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.open {
		if !all {
			// Inside a line: the counts wait for its end
			f.out.Flush()
			return
		}
		// Asterisk's output ended inside a line: end it first
		f.out.WriteByte('\n')
		f.open = false
	}
	now := f.now()
	kept := f.order[:0]
	for _, addr := range f.order {
		e := f.table[addr]
		if all || now.Sub(e.last) >= quiet {
			messages := "messages"
			if e.count == 1 {
				messages = "message"
			}
			fmt.Fprintf(f.out, "[%s] NOTICE[neopbx]: SIP from %s: %d %s rejected by the address list\n",
				now.UTC().Format("2006-01-02T15:04:05.000Z"), addr, e.count, messages)
			delete(f.table, addr)
			continue
		}
		kept = append(kept, addr)
	}
	f.order = kept
	f.out.Flush()
}

// run copies in to the filter until in ends. The output is written out
// whenever no more input is waiting, and once a second with the counts.
func (f *filter) run(in io.Reader, tick <-chan time.Time) error {
	r := bufio.NewReaderSize(in, 256<<10)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-tick:
				f.flush(false)
			case <-done:
				return
			}
		}
	}()
	// long is set inside a line longer than the buffer: its parts pass
	// as they are, none is read as a line of its own
	long := false
	for {
		b, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull || (long && len(b) > 0) {
			f.mu.Lock()
			f.write(b)
			f.mu.Unlock()
			long = err == bufio.ErrBufferFull
			if long {
				continue
			}
		} else if len(b) > 0 {
			f.line(b)
		}
		if err != nil {
			f.flush(true)
			if err == io.EOF {
				return nil
			}
			return err
		}
		if r.Buffered() == 0 {
			f.mu.Lock()
			f.out.Flush()
			f.mu.Unlock()
		}
	}
}

func main() {
	f := newFilter(os.Stdout, time.Now)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	if err := f.run(os.Stdin, t.C); err != nil {
		fmt.Fprintln(os.Stderr, "neopbx-asterisk-log:", err)
		os.Exit(1)
	}
}
