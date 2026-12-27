package phonefarm

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWaitCallIdentifiesThePhoneWithoutItsLogin(t *testing.T) {
	phone := New(t, WithFailureLogs(false)).Phone("wait-timeout")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := phone.WaitCall(ctx)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), strconv.Itoa(phone.port)) || strings.Contains(err.Error(), phone.User()) {
		t.Fatal("timeout must identify the local port without the login")
	}
}

// calledFrom tells whether a function whose name contains name is on the
// calling goroutine's stack.
func calledFrom(name string) bool {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, name) {
			return true
		}
		if !more {
			return false
		}
	}
}

// TestLateRequestLeavesNoSocket plays the order behind #102. sipgo reads a
// request on the phone's socket and handles it in a goroutine of its own.
// When the phone stops, shutdown empties sipgo's socket pool first, so a
// request read just before finds no socket for its reply and sipgo opens a
// new one. Here that goroutine is held until the phone has closed
// completely; the new socket must still be closed in the end.
func TestLateRequestLeavesNoSocket(t *testing.T) {
	p, err := NewPhone(Config{User: "late"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.Close()
		_ = p.ua.Close() // tidy up after a failure
	})
	peer, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	to, err := net.ResolveUDPAddr("udp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	options := func(branch string) {
		t.Helper()
		msg := "OPTIONS sip:late@" + p.Addr() + " SIP/2.0\r\n" +
			"Via: SIP/2.0/UDP " + peer.LocalAddr().String() + ";branch=z9hG4bK" + branch + ";rport\r\n" +
			"From: <sip:peer@127.0.0.1>;tag=peer\r\nTo: <sip:late@127.0.0.1>\r\n" +
			"Call-ID: late-" + branch + "\r\nCSeq: 1 OPTIONS\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n"
		if _, err := peer.WriteTo([]byte(msg), to); err != nil {
			t.Fatal(err)
		}
	}

	// A first request: sipgo now knows the peer's address and does not
	// add it to its pool again for the next request from there.
	options("first")
	buf := make([]byte, 65535)
	if err := peer.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := peer.ReadFrom(buf); err != nil {
		t.Fatalf("no answer to OPTIONS: %v", err)
	}

	held := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var lateG string // "goroutine N [" of the held goroutine
	hook := func(q *Phone) {
		if q == p && calledFrom("serverRequestConnection") {
			once.Do(func() {
				buf := make([]byte, 64)
				lateG = strings.SplitN(string(buf[:runtime.Stack(buf, false)]), " ", 3)[1]
				lateG = "goroutine " + lateG + " ["
				close(held)
			})
			<-release
		}
	}
	debugLogHook.Store(&hook)
	defer debugLogHook.Store(nil)

	// The state shutdown leaves while the socket still reads: an empty
	// pool. The next request then finds no socket for its reply.
	p.ua.TransportLayer().Pool("udp").Clear()
	options("late")
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("sipgo did not look for a new socket")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	close(release)

	// Wait until the held goroutine has handled the request, then look
	// for sockets sipgo still holds.
	deadline := time.Now().Add(5 * time.Second)
	for {
		buf := make([]byte, 1<<20)
		if !strings.Contains(string(buf[:runtime.Stack(buf, true)]), lateG) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sipgo did not finish the request that came while the phone stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := p.ua.TransportLayer().Pool("udp").Size(); n > 0 {
		t.Fatalf("a socket sipgo opened for a request that came while the phone stopped is still open (%d pool entries)", n)
	}
}

// Once shutdown has set stopping, no new goroutine joins the phone's
// WaitGroup: shutdown may already wait on it (#146). Here a call is
// placed after stopping was set but before the phone is marked closed,
// the window a test goroutine can hit while another one closes the phone.
func TestNoCallStartsWhileThePhoneStops(t *testing.T) {
	alice, err := NewPhone(Config{User: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := NewPhone(Config{User: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Close()
	alice.mu.Lock()
	alice.stopping = true
	alice.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := alice.Dial(ctx, bob.URI())
	if err == nil {
		t.Errorf("a call started on a stopping phone: %v", c)
	}
	alice.mu.Lock()
	n := len(alice.calls)
	alice.stopping = false
	alice.mu.Unlock()
	if n != 0 {
		t.Errorf("the refused call is still listed")
	}
	if alice.goTracked(func() {}) == false {
		t.Error("a phone that is not stopping refused work")
	}
	alice.Close()
}

// A phone that closes while its own call still rings ends the call without
// waiting for an answer to a CANCEL: the CANCEL's transaction ends with
// the phone's transport, and sipgo then read the missing answer to it and
// took the whole test binary down (#74). The far side here rings and
// never answers the CANCEL, so the CANCEL is still open when the phone
// closes.
func TestClosingAPhoneWhileItsCallRingsEndsTheCall(t *testing.T) {
	peer, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	caller, err := NewPhone(Config{User: "leaving"})
	if err != nil {
		t.Fatal(err)
	}
	defer caller.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	out, err := caller.Dial(ctx, "sip:ringing@"+peer.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65535)
	if err := peer.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, from, err := peer.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	// 180 Ringing with the INVITE's Via, From, To, Call-ID and CSeq
	var ringing strings.Builder
	ringing.WriteString("SIP/2.0 180 Ringing\r\n")
	for _, line := range strings.Split(string(buf[:n]), "\r\n") {
		name, _, _ := strings.Cut(line, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "via", "from", "call-id", "cseq":
			ringing.WriteString(line + "\r\n")
		case "to":
			ringing.WriteString(line + ";tag=ringing\r\n")
		}
	}
	ringing.WriteString("Content-Length: 0\r\n\r\n")
	if _, err := peer.WriteTo([]byte(ringing.String()), from); err != nil {
		t.Fatal(err)
	}
	if err := out.WaitRinging(ctx); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() { caller.Close(); close(closed) }()
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("the phone did not close")
	}
	select {
	case <-out.inviteDone:
	case <-ctx.Done():
		t.Fatal("the call of a closed phone did not end")
	}
}

// An answer that crosses the caller's CANCEL stands (RFC 3261, 9.1): the phone
// takes it and hangs up, or the far side would stay in a call nobody ends.
func TestAnAnswerThatCrossesTheCancelIsHungUp(t *testing.T) {
	peer, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	caller, err := NewPhone(Config{User: "crossed"})
	if err != nil {
		t.Fatal(err)
	}
	defer caller.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	out, err := caller.Dial(ctx, "sip:slow@"+peer.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	// receive returns the next request of this method, answered with status and
	// body
	receive := func(method string) (req string, answer func(status, body string)) {
		buf := make([]byte, 65535)
		for {
			_ = peer.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, from, err := peer.ReadFrom(buf)
			if err != nil {
				t.Fatalf("no %s came: %v", method, err)
			}
			if req = string(buf[:n]); strings.HasPrefix(req, method+" ") {
				return req, func(status, body string) {
					var b strings.Builder
					b.WriteString("SIP/2.0 " + status + "\r\n")
					for _, line := range strings.Split(req, "\r\n") {
						name, _, _ := strings.Cut(line, ":")
						switch strings.ToLower(strings.TrimSpace(name)) {
						case "via", "from", "call-id", "cseq":
							b.WriteString(line + "\r\n")
						case "to":
							if !strings.Contains(line, ";tag=") {
								line += ";tag=slow"
							}
							b.WriteString(line + "\r\n")
						}
					}
					if body != "" {
						b.WriteString("Contact: <sip:slow@" + peer.LocalAddr().String() + ">\r\nContent-Type: application/sdp\r\n")
					}
					b.WriteString("Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body)
					if _, err := peer.WriteTo([]byte(b.String()), from); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	invite, answer := receive("INVITE")
	answer("180 Ringing", "")
	if err := out.WaitRinging(ctx); err != nil {
		t.Fatal(err)
	}
	hungUp := make(chan error, 1)
	go func() { hungUp <- out.Hangup(ctx) }()
	_, ok := receive("CANCEL")
	_, sdp, _ := strings.Cut(invite, "\r\n\r\n")
	answer("200 OK", sdp)
	ok("200 OK", "")
	receive("ACK")
	_, ok = receive("BYE")
	ok("200 OK", "")
	if err := <-hungUp; err != nil {
		t.Error(err)
	}
}

// The farm takes sipgo's panic of #74 only: a runtime error anywhere else,
// such as in our own code, is not taken.
func TestTheFarmTakesOnlySipgosCancelPanic(t *testing.T) {
	taken := func() (ok bool) {
		defer func() { ok = sipgoCancelPanic(recover()) }()
		var p *int
		_ = *p
		return false
	}()
	if taken {
		t.Fatal("a nil dereference outside sipgo's inviteCancel was taken as sipgo's panic")
	}
}
