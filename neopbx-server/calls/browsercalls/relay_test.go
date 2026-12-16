//go:build browsercalls

package browsercalls

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
)

// coturnImage is the TURN server of the relay run. It is a test tool, not
// part of NeoPBX: docs/web-caller.md shows how to run coturn next to a
// server.
const coturnImage = "mirror.gcr.io/coturn/coturn:4.7.0"

// turnSecret is the relay's shared secret (coturn's static-auth-secret);
// the console makes the browser's TURN credentials from it.
const turnSecret = "test-only-turn-secret-of-the-browser-calls"

// edgeRun is where the relay run's browser finds the console and the
// control API, on its own network.
type edgeRun struct {
	network string
	url     string
	control string
}

// startRelay makes the relay run's network: a second internal network
// with the browser, the test process (console and control API) and the
// TURN relay, but not Asterisk. The relay stands in both networks, so the
// browser's audio can reach Asterisk only through it. The console hands
// out the relay with credentials from the shared secret
// (GET /api/media/ice-servers).
func startRelay(t *testing.T, sb *sandbox.Sandbox, db *store.DB, srv consoleServer, ctl controlServer) edgeRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if ok, err := sb.Docker.ImageExists(ctx, coturnImage); err != nil {
		t.Fatal(err)
	} else if !ok {
		t.Fatalf("no image %s: docker pull %s", coturnImage, coturnImage)
	}
	network, cidr, err := sb.ExtraNetwork(ctx, "edge")
	if err != nil {
		t.Fatal(err)
	}
	selfIP, err := sandbox.FixedIP(cidr, 1)
	if err != nil {
		t.Fatal(err)
	}
	relayEdge, err := sandbox.FixedIP(cidr, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.Docker.ConnectNetwork(ctx, network, sb.Self(), selfIP); err != nil {
		t.Fatal(err)
	}
	waitForAddress(t, selfIP)

	relayMain, err := sb.NewIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mainCIDR, err := sb.Subnet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id, err := sb.Docker.CreateContainer(ctx, docker.ContainerSpec{
		Name:  sb.Name("coturn"),
		Image: coturnImage,
		Cmd: []string{"-n", "--log-file=stdout", "--no-cli", "--no-tls", "--no-dtls", "--fingerprint",
			"--realm=neopbx.test", "--use-auth-secret", "--static-auth-secret=" + turnSecret,
			"--listening-port=3478", "--relay-ip=" + relayMain, "--min-port=49160", "--max-port=49260",
			"--allowed-peer-ip=" + rangeOf(t, mainCIDR), "--no-multicast-peers"},
		Labels:  map[string]string{sandbox.LabelRun: sb.Run, "io.neopbx.sandbox.role": "coturn"},
		Network: sb.Network,
		IP:      relayMain,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if out, err := sb.Docker.Logs(context.Background(), id, 40); err == nil && t.Failed() {
			t.Logf("coturn's last lines:\n%s", out)
		}
		_ = sb.Docker.RemoveContainer(context.Background(), id)
	})
	if err := sb.Docker.ConnectNetwork(ctx, network, id, relayEdge); err != nil {
		t.Fatal(err)
	}
	if err := sb.Docker.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitForSTUN(t, net.JoinHostPort(relayEdge, "3478"))
	ctl.c.mu.Lock()
	ctl.c.relay = id
	ctl.c.mu.Unlock()

	// The console hands the browser the relay's address on its network,
	// over UDP and TCP.
	sealer, err := calling.New(db, consoleSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		s, err := mediaconf.Load(ctx, tx, sealer)
		if err != nil {
			return err
		}
		s.TURNServer = net.JoinHostPort(relayEdge, "3478")
		s.TURNSecret = turnSecret
		s.TURNTransports = []string{"udp", "tcp"}
		return mediaconf.Save(ctx, tx, sealer, s)
	}); err != nil {
		t.Fatal(err)
	}

	url, _ := serveTLS(t, srv.handler, selfIP)
	return edgeRun{network: network, url: url, control: serveHTTP(t, ctl.mux, selfIP)}
}

// rangeOf writes a CIDR range as coturn's "first-last" address range.
func rangeOf(t *testing.T, cidr string) string {
	t.Helper()
	_, n, err := net.ParseCIDR(cidr)
	if err != nil || n.IP.To4() == nil {
		t.Fatalf("range %q", cidr)
	}
	first := binary.BigEndian.Uint32(n.IP.To4())
	ones, bits := n.Mask.Size()
	last := first | (uint32(1)<<(bits-ones) - 1)
	ip := func(v uint32) string {
		b := make(net.IP, 4)
		binary.BigEndian.PutUint32(b, v)
		return b.String()
	}
	return ip(first) + "-" + ip(last)
}

// waitForAddress waits until the test process has the address on one of
// its interfaces: Docker adds it a moment after the network was joined.
func waitForAddress(t *testing.T, ip string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if strings.HasPrefix(a.String(), ip+"/") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the test process did not get %s", ip)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitForSTUN waits until the relay answers a STUN binding request.
func waitForSTUN(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if err := stunBinding(addr); err == nil {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("the TURN relay at %s does not answer STUN: %v", addr, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// stunBinding sends one STUN binding request (RFC 5389) and waits a
// moment for any answer with the same transaction.
func stunBinding(addr string) error {
	c, err := net.Dial("udp", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], 0x0001)
	binary.BigEndian.PutUint32(req[4:], 0x2112A442)
	_, _ = rand.Read(req[8:20])
	if _, err := c.Write(req); err != nil {
		return err
	}
	_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	if n < 20 || string(buf[8:20]) != string(req[8:20]) {
		return fmt.Errorf("no STUN answer")
	}
	return nil
}
