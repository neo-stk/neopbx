// Package timesync monitors server clock accuracy against NTP sources.
package timesync

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

const ntpEpochOffset = 2208988800 // seconds between 1900-01-01 and 1970-01-01

// QueryNTP performs a single NTP v4 client query and returns the estimated
// offset to the remote server's clock (remote - local): positive when the
// local clock is behind.
func QueryNTP(server string, timeout time.Duration) (offset time.Duration, stratum uint8, err error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return queryNTP(net.JoinHostPort(server, "123"), timeout)
}

func queryNTP(server string, timeout time.Duration) (offset time.Duration, stratum uint8, err error) {
	addr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return 0, 0, fmt.Errorf("timesync: resolve %s: %w", server, err)
	}

	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return 0, 0, fmt.Errorf("timesync: dial %s: %w", server, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// NTP request: LI=0, VN=4, Mode=3 (client)
	req := make([]byte, 48)
	req[0] = 0x23
	// The transmit time is a number by chance: the server sends it back, so
	// an answer without it is not one to this question
	if _, err := rand.Read(req[40:48]); err != nil {
		return 0, 0, fmt.Errorf("timesync: %w", err)
	}

	t1 := time.Now()
	if _, err := conn.Write(req); err != nil {
		return 0, 0, fmt.Errorf("timesync: write: %w", err)
	}

	resp := make([]byte, 48)
	var t4 time.Time
	for {
		n, err := conn.Read(resp)
		if err != nil {
			return 0, 0, fmt.Errorf("timesync: read: %w", err)
		}
		t4 = time.Now()
		// The origin time of an answer is the question's transmit time
		if n >= 48 && bytes.Equal(resp[24:32], req[40:48]) {
			break
		}
	}

	stratum = resp[1]
	// RFC 5905: an answer of mode 4 from a server that has the time itself.
	// Stratum 0 is a refusal (kiss of death), 16 and leap indicator 3 a
	// server whose own clock is not set.
	if resp[0]&7 != 4 || stratum == 0 || stratum > 15 || resp[0]>>6 == 3 {
		return 0, stratum, errors.New("timesync: the server has no time to give")
	}

	t2 := ntpTimestampToTime(resp[32:40])
	t3 := ntpTimestampToTime(resp[40:48])
	if t2.IsZero() || t3.IsZero() {
		return 0, stratum, errors.New("timesync: invalid NTP timestamps")
	}

	// Standard NTP offset: ((t2 - t1) + (t3 - t4)) / 2
	offset = (t2.Sub(t1) + t3.Sub(t4)) / 2
	return offset, stratum, nil
}

func ntpTimestampToTime(b []byte) time.Time {
	if len(b) < 8 {
		return time.Time{}
	}
	secs := binary.BigEndian.Uint32(b[0:4])
	frac := binary.BigEndian.Uint32(b[4:8])
	if secs == 0 {
		return time.Time{}
	}
	unix := int64(secs) - ntpEpochOffset
	nano := (int64(frac) * 1e9) >> 32
	return time.Unix(unix, nano).UTC()
}
