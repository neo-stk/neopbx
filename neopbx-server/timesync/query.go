package timesync

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// An NTP packet (RFC 5905, 7.3) without extensions.
const (
	packetSize = 48
	// The first byte of a question: no leap warning, version 4, mode 3
	// (client)
	clientHeader = 4<<3 | 3
	modeServer   = 4
	// Leap indicator 3: the server's own clock is not synchronized
	leapUnknown = 3
	maxStratum  = 15

	offOrigin   = 24
	offReceive  = 32
	offTransmit = 40
)

// unixInNTP is 1970 in seconds since 1900, where NTP counts from.
const unixInNTP = 2208988800

var errNoTime = errors.New("the time server has no time to give")

// answer is what one time server said.
type answer struct {
	server  string
	stratum uint8
	// offset is the server's clock minus this one's
	offset time.Duration
}

// query asks the time server at address (host:port) once, as an SNTP client
// (RFC 5905, 14). It gives up when ctx ends.
func query(ctx context.Context, address string) (answer, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", address)
	if err != nil {
		return answer{}, err
	}
	defer conn.Close()
	if end, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(end); err != nil {
			return answer{}, err
		}
	}
	// The transmit time of a question means nothing to the server, which
	// sends it back as the origin time. A number by chance in its place shows
	// that an answer belongs to this question, and does not tell this clock.
	question := make([]byte, packetSize)
	question[0] = clientHeader
	nonce := question[offTransmit:]
	rand.Read(nonce)

	sent := time.Now()
	if _, err := conn.Write(question); err != nil {
		return answer{}, err
	}
	// Read cuts off what an answer has beyond it
	buf := make([]byte, packetSize)
	for {
		n, err := conn.Read(buf)
		// Since reads the monotonic clock: a step of the clock in between
		// does not count as the way of the packet
		received := sent.Add(time.Since(sent))
		if err != nil {
			return answer{}, err
		}
		if n < packetSize || buf[0]&7 != modeServer || string(buf[offOrigin:offReceive]) != string(nonce) {
			// Not the answer: somebody else may have sent it
			continue
		}
		return read(buf, sent, received)
	}
}

// read takes the offset from the answer to a question that left at sent and
// was answered at received.
func read(p []byte, sent, received time.Time) (answer, error) {
	arrived, left := binary.BigEndian.Uint64(p[offReceive:]), binary.BigEndian.Uint64(p[offTransmit:])
	stratum := p[1]
	// Stratum 0 is a "kiss of death": the server refuses to serve
	if p[0]>>6 == leapUnknown || stratum == 0 || stratum > maxStratum || arrived == 0 || left == 0 {
		return answer{}, errNoTime
	}
	// The mean of the two ways, halved first so that the sum has room
	return answer{stratum: stratum, offset: since(arrived, sent)/2 + since(left, received)/2}, nil
}

// since is the NTP time at minus the time t. The difference of the two in
// NTP's own form is right across the end of an era (the next is in 2036), as
// long as they are less than 68 years apart.
func since(at uint64, t time.Time) time.Duration {
	d := int64(at - ntpTime(t))
	seconds, fraction := d>>32, d&(1<<32-1)
	return time.Duration(seconds)*time.Second + time.Duration(fraction*int64(time.Second)>>32)
}

// ntpTime is t in NTP's form: seconds since 1900 in the upper 32 bits, which
// start over in each era, and the fraction of a second in the lower.
func ntpTime(t time.Time) uint64 {
	return uint64(t.Unix()+unixInNTP)<<32 | uint64(t.Nanosecond())<<32/uint64(time.Second)
}
