package phonefarm

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Direction is an SDP media direction attribute.
type Direction string

// The four SDP directions.
const (
	SendRecv Direction = "sendrecv"
	SendOnly Direction = "sendonly"
	RecvOnly Direction = "recvonly"
	Inactive Direction = "inactive"
)

// reverse is the direction the answerer uses for an offered direction.
func (d Direction) reverse() Direction {
	switch d {
	case SendOnly:
		return RecvOnly
	case RecvOnly:
		return SendOnly
	case Inactive:
		return Inactive
	}
	return SendRecv
}

// held tells whether the side that sent this direction put the call on hold.
func (d Direction) held() bool { return d == SendOnly || d == Inactive }

// sdpFormat is one payload type of an audio m-line.
type sdpFormat struct {
	pt    uint8
	name  string // encoding name as written, such as PCMU or telephone-event
	clock int
}

// sdpAudio is what the farm reads from and writes to SDP: one audio stream.
type sdpAudio struct {
	sessionID   uint64
	version     uint64
	addr        net.IP
	port        int
	formats     []sdpFormat
	direction   Direction
	ptime       int
	unsupported string // set when the SDP asks for something the farm cannot do (DTLS)
	// profile is the m-line's transport: RTP/AVP, or RTP/SAVP for SRTP.
	profile string
	// crypto are the SDES keys (a=crypto) of an RTP/SAVP stream.
	crypto []sdpCrypto
}

// srtp tells whether the stream uses SRTP.
func (s *sdpAudio) srtp() bool { return s.profile == "RTP/SAVP" }

// The payload types the farm offers for RFC 4733 events: at 8 kHz, and at
// Opus's 48 kHz next to it when it offers Opus, as browsers do.
const (
	telephoneEventPT   = 101
	telephoneEventPT48 = 110
)

func (s *sdpAudio) marshal() []byte {
	var b strings.Builder
	ip := s.addr.String()
	family := "IP4"
	if s.addr.To4() == nil {
		family = "IP6"
	}
	fmt.Fprintf(&b, "v=0\r\n")
	fmt.Fprintf(&b, "o=phonefarm %d %d IN %s %s\r\n", s.sessionID, s.version, family, ip)
	fmt.Fprintf(&b, "s=phonefarm\r\n")
	fmt.Fprintf(&b, "c=IN %s %s\r\n", family, ip)
	fmt.Fprintf(&b, "t=0 0\r\n")
	pts := make([]string, len(s.formats))
	for i, f := range s.formats {
		pts[i] = strconv.Itoa(int(f.pt))
	}
	profile := s.profile
	if profile == "" {
		profile = "RTP/AVP"
	}
	fmt.Fprintf(&b, "m=audio %d %s %s\r\n", s.port, profile, strings.Join(pts, " "))
	for _, c := range s.crypto {
		fmt.Fprintf(&b, "a=crypto:%s\r\n", c.marshal())
	}
	for _, f := range s.formats {
		channels := ""
		if strings.EqualFold(f.name, string(Opus)) {
			channels = "/2" // always, also for mono (RFC 7587)
		}
		fmt.Fprintf(&b, "a=rtpmap:%d %s/%d%s\r\n", f.pt, f.name, f.clock, channels)
		if strings.EqualFold(f.name, "telephone-event") {
			fmt.Fprintf(&b, "a=fmtp:%d 0-16\r\n", f.pt)
		}
	}
	if s.ptime > 0 {
		fmt.Fprintf(&b, "a=ptime:%d\r\n", s.ptime)
	}
	fmt.Fprintf(&b, "a=%s\r\n", s.direction)
	return []byte(b.String())
}

// staticFormats are the static payload types SDP may use without rtpmap.
var staticFormats = map[uint8]sdpFormat{
	0: {pt: 0, name: "PCMU", clock: 8000},
	8: {pt: 8, name: "PCMA", clock: 8000},
	9: {pt: 9, name: "G722", clock: 8000},
}

// parseSDP reads the first audio stream of an SDP body.
func parseSDP(body []byte) (*sdpAudio, error) {
	s := &sdpAudio{direction: SendRecv}
	var sessionAddr, mediaAddr net.IP
	inAudio, seenAudio := false, false
	var order []uint8
	maps := map[uint8]sdpFormat{}
	sessionDir, mediaDir := Direction(""), Direction("")
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimRight(line, "\r")
		if len(line) < 2 || line[1] != '=' {
			continue
		}
		key, val := line[0], line[2:]
		switch key {
		case 'o':
			f := strings.Fields(val)
			if len(f) >= 3 {
				s.sessionID, _ = strconv.ParseUint(f[1], 10, 64)
				s.version, _ = strconv.ParseUint(f[2], 10, 64)
			}
		case 'c':
			f := strings.Fields(val)
			if len(f) == 3 {
				ip := net.ParseIP(strings.SplitN(f[2], "/", 2)[0])
				if inAudio {
					mediaAddr = ip
				} else if !seenAudio {
					sessionAddr = ip
				}
			}
		case 'm':
			inAudio = false
			f := strings.Fields(val)
			if seenAudio || len(f) < 4 || f[0] != "audio" {
				continue
			}
			inAudio, seenAudio = true, true
			port, err := strconv.Atoi(f[1])
			if err != nil {
				return nil, fmt.Errorf("phonefarm: bad audio port in SDP: %q", line)
			}
			s.port = port
			s.profile = f[2]
			if f[2] != "RTP/AVP" && f[2] != "RTP/SAVP" {
				s.unsupported = "media profile " + f[2]
			}
			for _, p := range f[3:] {
				n, err := strconv.Atoi(p)
				if err != nil || n < 0 || n > 127 {
					continue
				}
				order = append(order, uint8(n))
			}
		case 'a':
			if !inAudio && seenAudio {
				continue
			}
			name, rest, _ := strings.Cut(val, ":")
			switch name {
			case "rtpmap":
				f := strings.Fields(rest)
				if len(f) != 2 {
					continue
				}
				n, err := strconv.Atoi(f[0])
				if err != nil {
					continue
				}
				enc := strings.Split(f[1], "/")
				clock := 8000
				if len(enc) > 1 {
					clock, _ = strconv.Atoi(enc[1])
				}
				maps[uint8(n)] = sdpFormat{pt: uint8(n), name: enc[0], clock: clock}
			case "ptime":
				s.ptime, _ = strconv.Atoi(rest)
			case "crypto":
				if c, ok := parseCrypto(rest); ok {
					s.crypto = append(s.crypto, c)
				}
			case string(SendRecv), string(SendOnly), string(RecvOnly), string(Inactive):
				if inAudio {
					mediaDir = Direction(name)
				} else {
					sessionDir = Direction(name)
				}
			}
		}
	}
	if !seenAudio {
		return nil, fmt.Errorf("phonefarm: SDP has no audio stream")
	}
	for _, pt := range order {
		if f, ok := maps[pt]; ok {
			s.formats = append(s.formats, f)
		} else if f, ok := staticFormats[pt]; ok {
			s.formats = append(s.formats, f)
		}
	}
	s.addr = mediaAddr
	if s.addr == nil {
		s.addr = sessionAddr
	}
	if s.addr == nil {
		return nil, fmt.Errorf("phonefarm: SDP has no connection address")
	}
	switch {
	case mediaDir != "":
		s.direction = mediaDir
	case sessionDir != "":
		s.direction = sessionDir
	}
	// A zero port or the address 0.0.0.0 is the old way to say inactive.
	if s.port == 0 || s.addr.IsUnspecified() {
		s.direction = Inactive
	}
	return s, nil
}

// findEvent returns the telephone-event format to use with a codec of the
// given clock rate: the one with that rate, else the first one.
func (s *sdpAudio) findEvent(clock int) (sdpFormat, bool) {
	for _, f := range s.formats {
		if strings.EqualFold(f.name, "telephone-event") && f.clock == clock {
			return f, true
		}
	}
	return s.find("telephone-event")
}

// find returns the format with the given encoding name.
func (s *sdpAudio) find(name string) (sdpFormat, bool) {
	for _, f := range s.formats {
		if strings.EqualFold(f.name, name) {
			return f, true
		}
	}
	return sdpFormat{}, false
}
