package sbc

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/quic-go/quic-go"
)

// selfSigned makes a certificate for "pbx.test" that no root vouches for.
func selfSigned(t *testing.T) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "pbx.test"}, DNSNames: []string{"pbx.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf
}

// exercise sends a frame each way, media each way, and a stream from the
// gateway's end that the server's end echoes.
func exercise(t *testing.T, gw, srv Link) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := gw.WriteFrame(Frame{Type: FrameHello, Body: []byte(`{"secret":"x"}`)}); err != nil {
		t.Fatal(err)
	}
	f, err := srv.ReadFrame()
	if err != nil || f.Type != FrameHello || string(f.Body) != `{"secret":"x"}` {
		t.Fatalf("server read %v %v", f, err)
	}
	if err := srv.WriteFrame(SIPFrame("192.0.2.1:5060", []byte("SIP"))); err != nil {
		t.Fatal(err)
	}
	if f, err = gw.ReadFrame(); err != nil || f.Type != FrameSIP {
		t.Fatalf("gateway read %v %v", f, err)
	}
	// Datagrams may be lost; send until one arrives.
	got := make(chan []byte, 1)
	go func() {
		d, err := srv.ReadMedia(ctx)
		if err == nil {
			got <- d
		}
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
wait:
	for {
		gw.SendMedia(Datagram(9, false, []byte("rtp")))
		select {
		case d := <-got:
			if id, _, p, _ := ParseDatagram(d); id != 9 || string(p) != "rtp" {
				t.Fatalf("media %v", d)
			}
			break wait
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("no media arrived")
		}
	}
	go func() {
		kind, c, err := srv.AcceptStream(ctx)
		if err != nil || kind != KindProvHTTPS {
			return
		}
		defer c.Close()
		io.Copy(c, io.LimitReader(c, 5))
	}()
	c, err := gw.OpenStream(ctx, KindProvHTTPS)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("hello"))
	buf, err := io.ReadAll(c)
	if err != nil || string(buf) != "hello" {
		t.Fatalf("stream echo %q %v", buf, err)
	}
	c.Close()
	gw.Close("bye")
	select {
	case <-srv.Done():
	case <-ctx.Done():
		t.Fatal("the server's end did not see the close")
	}
}

func TestQUICLimitsTheGatewayHello(t *testing.T) {
	for _, size := range []int{4096, 4097} {
		var wire bytes.Buffer
		if err := WriteFrame(&wire, Frame{Type: FrameHello, Body: make([]byte, size)}); err != nil {
			t.Fatal(err)
		}
		link := &quicLink{reader: bufio.NewReader(&wire)}
		frame, err := link.ReadHello()
		if size == 4097 {
			if !errors.Is(err, ErrFrameTooLarge) || link.reader.Buffered()+wire.Len() != size {
				t.Errorf("oversized hello: error %v, unread bytes %d", err, link.reader.Buffered()+wire.Len())
			}
			continue
		}
		if err != nil || len(frame.Body) != size {
			t.Fatalf("hello at the limit: %d bytes, %v", len(frame.Body), err)
		}
		if err := WriteFrame(&wire, Frame{Type: FrameStats, Body: make([]byte, 4097)}); err != nil {
			t.Fatal(err)
		}
		if frame, err := link.Activate().ReadFrame(); err != nil || len(frame.Body) != 4097 {
			t.Errorf("normal frame: %d bytes, %v", len(frame.Body), err)
		}
	}
}

func TestLinkOverQUICWithAPinnedCertificate(t *testing.T) {
	cert, leaf := selfSigned(t)
	ln, err := quic.ListenAddr("127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{ALPN}}, QUICConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan Link, 1)
	go func() {
		conn, err := ln.Accept(context.Background())
		if err != nil {
			return
		}
		l, err := AcceptQUIC(context.Background(), conn)
		if err == nil {
			accepted <- l.Activate()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Without the pin the self-signed certificate is refused.
	if _, err := DialQUIC(ctx, ln.Addr().String(), ClientTLS("pbx.test", nil, nil)); err == nil {
		t.Fatal("an untrusted certificate was accepted")
	}
	gw, err := DialQUIC(ctx, ln.Addr().String(), ClientTLS("pbx.test", nil, func() []string { return []string{PinOf(leaf)} }))
	if err != nil {
		t.Fatal(err)
	}
	srv := <-accepted
	if gw.Transport() != "quic" {
		t.Fatal(gw.Transport())
	}
	exercise(t, gw, srv)
}

func TestLinkOverAWebSocket(t *testing.T) {
	accepted := make(chan Link, 1)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != SocketPath {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		l := NewWSLink(NewWebSocketConn(c, nil))
		accepted <- l
		<-l.Done()
	}))
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gw, err := DialWebSocket(ctx, hs.URL, hs.Client())
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, gw, <-accepted)
	if _, err := gw.ReadFrame(); err == nil {
		t.Fatal("a closed link still reads")
	}
}

// A provisioning connection nobody reads holds up only itself: SIP, audio and
// the other connections of the site go on, and it gets all its bytes once it
// is read.
func TestAStreamNobodyReadsHoldsUpOnlyItself(t *testing.T) {
	gw, pending := Pipe()
	srv := pending.Activate()
	defer gw.Close("")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	open := func() (phone, server net.Conn) {
		t.Helper()
		phone, err := gw.OpenStream(ctx, KindProvHTTP)
		if err != nil {
			t.Fatal(err)
		}
		_, server, err = srv.AcceptStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return phone, server
	}
	slow, file := open()
	const size = 6 * streamWindow
	sent := make(chan error, 1)
	go func() {
		_, err := file.Write(make([]byte, size))
		sent <- err
		file.Close()
	}()
	// Full: the file's writer waits for the phone
	s := file.(*wsStream)
	s.mu.Lock()
	for !s.granted || s.sent < s.room {
		s.mu.Unlock()
		if ctx.Err() != nil {
			t.Fatal("the stream did not fill")
		}
		runtime.Gosched()
		s.mu.Lock()
	}
	s.mu.Unlock()

	if err := srv.WriteFrame(Frame{Type: FramePong, Body: make([]byte, 8)}); err != nil {
		t.Fatal(err)
	}
	if err := srv.SendMedia(Datagram(1, false, []byte("rtp"))); err != nil {
		t.Fatal(err)
	}
	if _, err := gw.ReadMedia(ctx); err != nil {
		t.Fatalf("audio behind a slow download: %v", err)
	}
	if f, err := gw.ReadFrame(); err != nil || f.Type != FramePong {
		t.Fatalf("a frame behind a slow download: %v %v", f, err)
	}
	other, page := open()
	go func() { _, _ = page.Write([]byte("ok")); page.Close() }()
	if b, err := io.ReadAll(other); err != nil || string(b) != "ok" {
		t.Fatalf("another connection: %q %v", b, err)
	}

	if n, err := io.Copy(io.Discard, slow); err != nil || n != size {
		t.Errorf("the slow phone read %d of %d bytes: %v", n, size, err)
	}
	if err := <-sent; err != nil {
		t.Error(err)
	}
}

// A writer that waits for room ends with its deadline and with the reader.
func TestAWaitingWriterEnds(t *testing.T) {
	gw, pending := Pipe()
	srv := pending.Activate()
	defer gw.Close("")
	for name, end := range map[string]func(phone, server net.Conn){
		"deadline":         func(_, server net.Conn) { _ = server.SetWriteDeadline(time.Now().Add(time.Millisecond)) },
		"the reader left":  func(phone, _ net.Conn) { phone.Close() },
		"the writer's end": func(_, server net.Conn) { server.Close() },
	} {
		phone, err := gw.OpenStream(t.Context(), KindProvHTTP)
		if err != nil {
			t.Fatal(err)
		}
		_, server, err := srv.AcceptStream(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := server.Write(make([]byte, 2*streamWindow)); done <- err }()
		end(phone, server)
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: all was written", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the writer still waits", name)
		}
	}
}

// An end from before the grants sends without waiting: too much unread ends
// its connection, and the link goes on.
func TestAnOlderEndWithoutGrantsCannotFillTheLink(t *testing.T) {
	gw, pending := Pipe()
	srv := pending.Activate().(*wsLink)
	defer gw.Close("")
	c, err := gw.OpenStream(t.Context(), KindProvHTTP)
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 4+16<<10)
	copy(body, []byte{0, 0, 0, 1})
	for range streamMost/(16<<10) + 1 {
		if err := srv.WriteFrame(Frame{Type: FrameStreamData, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.WriteFrame(Frame{Type: FramePong, Body: make([]byte, 8)}); err != nil {
		t.Fatal(err)
	}
	if f, err := gw.ReadFrame(); err != nil || f.Type != FramePong {
		t.Fatalf("a frame behind the stream: %v %v", f, err)
	}
	if _, err := io.Copy(io.Discard, c); err == nil {
		t.Error("the stream did not end")
	}
}

// However many connections nobody reads, the tunnel holds a limited amount for
// them, SIP goes on, and their room is free again once they close.
func TestUnreadStreamsShareOneLimit(t *testing.T) {
	gw, pending := Pipe()
	srv := pending.Activate().(*wsLink)
	defer gw.Close("")
	const streams, each, limit = 100, 256 << 10, 16 << 20
	var phones []net.Conn
	body := make([]byte, 4+16<<10)
	for i := range streams {
		c, err := gw.OpenStream(t.Context(), KindProvHTTP)
		if err != nil {
			t.Fatal(err)
		}
		phones = append(phones, c)
		binary.BigEndian.PutUint32(body, uint32(i+1))
		for range each / (16 << 10) {
			if err := srv.WriteFrame(Frame{Type: FrameStreamData, Body: body}); err != nil {
				t.Fatal(err)
			}
		}
	}
	pass := func() {
		t.Helper()
		if err := srv.WriteFrame(SIPFrame("192.0.2.1:5060", []byte("SIP"))); err != nil {
			t.Fatal(err)
		}
		if f, err := gw.ReadFrame(); err != nil || f.Type != FrameSIP {
			t.Fatalf("SIP behind the streams: %v %v", f, err)
		}
	}
	pass()
	held := 0
	for _, c := range phones {
		s := c.(*wsStream)
		s.mu.Lock()
		held += len(s.in)
		s.mu.Unlock()
	}
	if held > limit || held < limit-each {
		t.Errorf("%d bytes are held for the streams", held)
	}

	for _, c := range phones {
		c.Close()
	}
	c, err := gw.OpenStream(t.Context(), KindProvHTTP)
	if err != nil {
		t.Fatal(err)
	}
	binary.BigEndian.PutUint32(body, streams+1)
	if err := srv.WriteFrame(Frame{Type: FrameStreamData, Body: body}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, make([]byte, 16<<10)); err != nil {
		t.Errorf("a stream after the others closed: %v", err)
	}
	pass()
}

// An end opens a limited number of streams and waits for its turn; one that
// opens more all the same gets them closed.
func TestOpenStreamsAreLimited(t *testing.T) {
	gw, pending := Pipe()
	srv := pending.Activate()
	defer gw.Close("")
	var first net.Conn
	for i := range linkStreams {
		c, err := gw.OpenStream(t.Context(), KindProvHTTP)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = c
		}
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := gw.OpenStream(over, KindProvHTTP); !errors.Is(err, context.Canceled) {
		t.Fatalf("one stream more: %v", err)
	}
	first.Close()
	if _, err := gw.OpenStream(t.Context(), KindProvHTTP); err != nil {
		t.Fatalf("after one closed: %v", err)
	}

	// The other end, which has closed none, takes linkStreams more
	last := uint32(1 << 20)
	for range linkStreams {
		last++
		if err := gw.WriteFrame(Frame{Type: FrameStreamOpen, Body: append(binary.BigEndian.AppendUint32(nil, last), KindProvHTTP)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := gw.WriteFrame(Frame{Type: FramePing, Body: make([]byte, 8)}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ReadFrame(); err != nil {
		t.Fatal(err)
	}
	s := srv.(*wsLink)
	s.mu.Lock()
	defer s.mu.Unlock()
	// The one the gateway closed is gone from the list and counts until this
	// end closes it too
	if n := len(s.streams); n != 2*linkStreams-1 {
		t.Errorf("the other end holds %d streams", n)
	}
	if s.streams[last] != nil {
		t.Error("a stream over the limit was taken")
	}
}
