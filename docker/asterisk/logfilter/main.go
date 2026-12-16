// Command neopbx-asterisk-log passes Asterisk's log through, but for the two
// lines Asterisk writes for every SIP packet its address list rejects. A
// blocked address that sends a hundred packets a second would turn the
// journal or the container log over within minutes. Instead it writes one
// line when an address is first rejected and one with the count once the
// address has been quiet for a minute (decisions P154, P154a).
//
// The launcher runs it between Asterisk and standard output. It reads
// Asterisk's output, never runs or evaluates any of it, and touches only
// lines that start the way Asterisk's own two lines start:
//
//	[<time>] NOTICE[<thread>]: acl.c:<line> ast_apply_acl_internal: SIP ACL: Rejecting '<address>' due to a failure to pass ACL '<list>'
//	[<time>] NOTICE[<thread>]: res_pjsip/pjsip_distributor.c:<line> apply_acl: Incoming SIP message from <address> did not pass ACL test
//
// From such a line it takes the address alone, and only when it reads as an
// IP address; what it writes names that address as the IP parser prints
// it. Every other line passes unchanged, byte for byte. It keeps at most
// maxAddresses addresses: lines of further ones pass. A line more than
// maxLag behind the clock passes as well, so the log flows even when
// the filter cannot keep up; and when the filter stops, the launcher's cat
// takes over the rest of the output.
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

// The two lines, anchored at the start and the end. The time is the one
// NeoPBX's logger.conf writes (UTC with milliseconds and Z).
var (
	stamp     = `^\[([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,6})?Z)\] NOTICE\[[0-9]{1,10}\]: `
	aclLine   = regexp.MustCompile(stamp + `acl\.c:[0-9]{1,6} ast_apply_acl_internal: SIP ACL: Rejecting '([0-9A-Fa-f:.\[\]]{1,64})' due to a failure to pass ACL '[A-Za-z0-9_.-]{0,80}'\r?$`)
	pjsipLine = regexp.MustCompile(stamp + `res_pjsip/pjsip_distributor\.c:[0-9]{1,6} apply_acl: Incoming SIP message from ([0-9A-Fa-f:.\[\]]{1,64}) did not pass ACL test\r?$`)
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
		f.out.Write(b)
	}
}

// take reports whether the line is a rejection the filter counts.
func (f *filter) take(b []byte) bool {
	if len(b) > maxLine || !bytes.HasPrefix(b, []byte("[")) {
		return false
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
	if err != nil || now.Sub(at) > maxLag {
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
	now := f.now()
	kept := f.order[:0]
	for _, addr := range f.order {
		e := f.table[addr]
		if all || now.Sub(e.last) >= quiet {
			fmt.Fprintf(f.out, "[%s] NOTICE[neopbx]: SIP from %s: %d messages rejected by the address list\n",
				now.UTC().Format("2006-01-02T15:04:05.000Z"), addr, e.count)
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
			f.out.Write(b)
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
