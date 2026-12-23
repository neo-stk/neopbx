package timesync

import (
	"encoding/binary"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestNtpTimestampToTime(t *testing.T) {
	// 2024-01-01 00:00:00 UTC ≈ NTP seconds since 1900
	b := make([]byte, 8)
	secs := uint32(1704067200 + ntpEpochOffset)
	b[0] = byte(secs >> 24)
	b[1] = byte(secs >> 16)
	b[2] = byte(secs >> 8)
	b[3] = byte(secs)
	got := ntpTimestampToTime(b)
	if got.IsZero() {
		t.Fatal("expected non-zero time")
	}
	if got.UTC().Year() != 2024 {
		t.Fatalf("year = %d", got.UTC().Year())
	}
}

func TestQueryNTPInvalidServer(t *testing.T) {
	_, _, err := QueryNTP("127.0.0.1:1", 200*time.Millisecond)
	if err == nil {
		t.Fatal("expected error for unreachable NTP")
	}
}

// Only the answer to the own question counts: one that does not send the
// question's transmit time back is passed over.
func TestAnAnswerToAnotherQuestionIsPassedOver(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	answer := func(origin []byte, at time.Time) []byte {
		b := make([]byte, 48)
		b[0], b[1] = 0x24, 2
		copy(b[24:32], origin)
		for _, field := range []int{32, 40} {
			binary.BigEndian.PutUint32(b[field:], uint32(at.Unix()+ntpEpochOffset))
		}
		return b
	}
	var right atomic.Bool
	seen := make(chan string, 2)
	go func() {
		buf := make([]byte, 48)
		for {
			_, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			seen <- string(buf[40:48])
			_, _ = conn.WriteTo(answer(make([]byte, 8), time.Now().Add(-48*time.Hour)), from)
			if right.Load() {
				_, _ = conn.WriteTo(answer(buf[40:48], time.Now()), from)
			}
		}
	}()
	if off, _, err := queryNTP(conn.LocalAddr().String(), 300*time.Millisecond); err == nil {
		t.Errorf("an answer to another question counts: %s", off)
	}
	right.Store(true)
	if off, _, err := queryNTP(conn.LocalAddr().String(), 5*time.Second); err != nil || off.Abs() > 5*time.Second {
		t.Errorf("the right answer after it: %s, %v", off, err)
	}
	if a, b := <-seen, <-seen; a == b {
		t.Error("two questions carry the same number")
	}
}
