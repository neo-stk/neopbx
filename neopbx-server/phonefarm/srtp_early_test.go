package phonefarm

import (
	"encoding/binary"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// A packet that arrives before the keys counts as early; one with a broken
// tag counts as rejected and is logged as dropped, also after an early one
// (#2733).
func TestSRTPBeforeTheKeyIsNotADroppedPacket(t *testing.T) {
	var logMu sync.Mutex
	var log strings.Builder
	m, err := newMediaSession(net.IPv4(127, 0, 0, 1), 1000, 5, SDESSRTP, nil, func(format string, _ ...any) {
		logMu.Lock()
		defer logMu.Unlock()
		log.WriteString(format + "\n")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	far, err := net.DialUDP("udp", nil, m.laddr)
	if err != nil {
		t.Fatal(err)
	}
	defer far.Close()
	key := newSDESKey()
	enc, err := srtpContext(key)
	if err != nil {
		t.Fatal(err)
	}
	send := func(seq uint16, breakTag bool) {
		t.Helper()
		pkt := make([]byte, 12+160)
		pkt[0] = 2 << 6
		binary.BigEndian.PutUint16(pkt[2:], seq)
		raw, err := enc.EncryptRTP(nil, pkt, nil)
		if err != nil {
			t.Fatal(err)
		}
		if breakTag {
			raw[len(raw)-1] ^= 0xFF
		}
		if _, err := far.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(early, rejected, received int) {
		t.Helper()
		var e, r, n int
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			m.mu.Lock()
			e, r, n = m.early, m.rejected, m.stats.PacketsReceived
			m.mu.Unlock()
			if e == early && r == rejected && n == received {
				return
			}
		}
		t.Fatalf("early %d, rejected %d, received %d; want %d, %d, %d", e, r, n, early, rejected, received)
	}
	dropped := func() bool {
		logMu.Lock()
		defer logMu.Unlock()
		return strings.Contains(log.String(), "dropped an SRTP packet")
	}

	send(1, false)
	wait(1, 0, 0)
	if dropped() {
		t.Error("a packet before the keys is logged as dropped")
	}
	dec, err := srtpContext(key)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.dec = dec
	m.mu.Unlock()
	send(2, false)
	wait(1, 0, 1)
	send(3, true)
	wait(1, 1, 1)
	if !dropped() {
		t.Error("a packet with a broken tag is not logged as dropped")
	}
}
