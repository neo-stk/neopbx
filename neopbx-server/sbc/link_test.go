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
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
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
