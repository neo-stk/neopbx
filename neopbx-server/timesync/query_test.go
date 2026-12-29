package timesync

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

// timeServer answers every question with the packets that reply makes from
// the question and the right answer to it, whose clock is off by offset.
func timeServer(t *testing.T, offset time.Duration, reply func(question, right []byte) [][]byte) (address string, questions chan []byte) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	questions = make(chan []byte, 9)
	go func() {
		for {
			q := make([]byte, 100)
			n, from, err := conn.ReadFrom(q)
			if err != nil {
				return
			}
			q = q[:n]
			questions <- q
			right := make([]byte, packetSize)
			right[0], right[1] = 4<<3|modeServer, 2
			copy(right[offOrigin:], q[offTransmit:])
			now := ntpTime(time.Now().Add(offset))
			binary.BigEndian.PutUint64(right[offReceive:], now)
			binary.BigEndian.PutUint64(right[offTransmit:], now)
			for _, p := range reply(q, right) {
				conn.WriteTo(p, from)
			}
		}
	}()
	return conn.LocalAddr().String(), questions
}

func changed(p []byte, at int, with ...byte) []byte {
	p = bytes.Clone(p)
	copy(p[at:], with)
	return p
}

func TestAQuestionAndItsAnswer(t *testing.T) {
	for _, offset := range []time.Duration{62 * time.Second, -312460 * time.Millisecond, 0} {
		address, questions := timeServer(t, offset, func(_, right []byte) [][]byte { return [][]byte{right} })
		var nonces [2][]byte
		for i := range nonces {
			a, err := query(t.Context(), address)
			if err != nil || a.stratum != 2 || (a.offset-offset).Abs() > time.Second {
				t.Errorf("a server %s off: %+v, %v", offset, a, err)
			}
			q := <-questions
			nonces[i] = q[offTransmit:]
			if len(q) != packetSize || q[0] != 0x23 || !bytes.Equal(q[1:offTransmit], make([]byte, offTransmit-1)) {
				t.Errorf("the question %x", q)
			}
		}
		if bytes.Equal(nonces[0], nonces[1]) {
			t.Error("two questions carry the same number")
		}
	}
}

func TestAServerWithoutTheTimeIsRefused(t *testing.T) {
	for name, bad := range map[string]func([]byte) []byte{
		"not synchronized": func(p []byte) []byte { return changed(p, 0, 3<<6|4<<3|modeServer) },
		"kiss of death":    func(p []byte) []byte { return changed(p, 1, 0) },
		"stratum 16":       func(p []byte) []byte { return changed(p, 1, 16) },
		"no transmit time": func(p []byte) []byte { return changed(p, offTransmit, make([]byte, 8)...) },
		"no receive time":  func(p []byte) []byte { return changed(p, offReceive, make([]byte, 8)...) },
	} {
		address, _ := timeServer(t, 0, func(_, right []byte) [][]byte { return [][]byte{bad(right)} })
		if a, err := query(t.Context(), address); !errors.Is(err, errNoTime) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
	}
}

// Packets that do not answer the question change nothing: the right answer
// behind them counts, and without it the question goes unanswered.
func TestForeignPacketsAreNotTheAnswer(t *testing.T) {
	foreign := func(q, right []byte) [][]byte {
		wrongTime := changed(right, offTransmit, 0xff, 0, 0, 0)
		return [][]byte{
			changed(wrongTime, offOrigin, 1, 2, 3, 4, 5, 6, 7, 8), // a guessed number
			changed(wrongTime, offOrigin, make([]byte, 8)...),     // none
			changed(wrongTime, 0, 4<<3|5),                         // a broadcast
			wrongTime[:packetSize-1],
			q, // the question itself
			{},
		}
	}
	address, _ := timeServer(t, 0, func(q, right []byte) [][]byte { return append(foreign(q, right), right) })
	if a, err := query(t.Context(), address); err != nil || a.offset.Abs() > time.Second {
		t.Errorf("the right answer after foreign packets: %+v, %v", a, err)
	}
	address, _ = timeServer(t, 0, foreign)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if a, err := query(ctx, address); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("foreign packets alone: %+v, %v", a, err)
	}
}

func TestTheOffsetFromTheFourTimes(t *testing.T) {
	packet := func(arrived, left time.Time) []byte {
		p := make([]byte, packetSize)
		p[0], p[1] = 4<<3|modeServer, 1
		binary.BigEndian.PutUint64(p[offReceive:], ntpTime(arrived))
		binary.BigEndian.PutUint64(p[offTransmit:], ntpTime(left))
		return p
	}
	eraEnds := time.Date(2036, 2, 7, 6, 28, 16, 0, time.UTC)
	for _, tc := range []struct {
		name string
		sent time.Time
		want time.Duration
	}{
		{"behind", time.Date(2026, 12, 29, 12, 0, 0, 1000, time.UTC), 1500 * time.Millisecond},
		{"ahead", time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC), -1500 * time.Millisecond},
		{"across the end of NTP's era", eraEnds.Add(-time.Second), 3 * time.Second},
		{"back across it", eraEnds.Add(time.Second), -3 * time.Second},
		{"a clock that starts in 1970", time.Unix(5, 0), 56 * 365 * 24 * time.Hour},
	} {
		// 40 ms there, 10 ms in the server, 40 ms back
		arrived := tc.sent.Add(tc.want + 40*time.Millisecond)
		a, err := read(packet(arrived, arrived.Add(10*time.Millisecond)), tc.sent, tc.sent.Add(90*time.Millisecond))
		if err != nil || (a.offset-tc.want).Abs() > time.Microsecond {
			t.Errorf("%s: %s, %v, want %s", tc.name, a.offset, err, tc.want)
		}
	}
}
