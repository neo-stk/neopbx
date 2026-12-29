// Package sbc holds what the remote site gateway (neopbx-sbc) and the
// server's end of its tunnel share (docs/sbc.md): the frames on the
// tunnel, the link over QUIC or a WebSocket, the pairing code, and the
// reading and rewriting of SIP and SDP that lets audio pass through.
//
// The package imports nothing of the server, so the gateway's binary stays
// small.
package sbc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
)

// The frame types (docs/sbc.md, "Frames").
const (
	FrameHello       byte = 1  // gateway to server: JSON Hello
	FrameWelcome     byte = 2  // server to gateway: JSON Welcome
	FrameConfig      byte = 3  // server to gateway: JSON Welcome with new settings or pins
	FrameSIP         byte = 4  // both: flow id and one SIP message
	FrameMedia       byte = 5  // both, WebSocket only: one RTP or RTCP packet (see Datagram)
	FrameStats       byte = 6  // gateway to server: JSON Stats
	FrameRefused     byte = 7  // server to gateway: JSON Refusal
	FrameStreamOpen  byte = 8  // WebSocket only: a stream id and its kind
	FrameStreamData  byte = 9  // WebSocket only: a stream id and bytes
	FrameStreamClose byte = 10 // WebSocket only: a stream id
	FramePing        byte = 11 // both: 8 bytes, the time, and perhaps more
	FramePong        byte = 12 // both: the bytes of the ping
	FrameDiscovered  byte = 13 // gateway to server: JSON Discovered (SIP plug and play)
	// WebSocket only: a stream id and how many more bytes its reader has room
	// for. An end from before it ignores the frame and sends none.
	FrameStreamWindow byte = 14
	// WebSocket only: why this end closes the tunnel, as text. QUIC says it
	// itself.
	FrameEnd byte = 15
	// both: JSON LineMessage, the site's own emergency line. An end from before
	// it ignores the frame.
	FrameLine byte = 16
)

// MaxFrame is the largest frame body: 24 bits of length.
const MaxFrame = 1<<24 - 1

const MaxHello = 4 << 10

// MaxSIP is the largest SIP message the tunnel carries. UDP limits a SIP
// message to 65535 bytes anyway.
const MaxSIP = 65535

// ErrFrameTooLarge is a frame over MaxFrame.
var ErrFrameTooLarge = errors.New("sbc: frame too large")

// Frame is one message on the tunnel.
type Frame struct {
	Type byte
	Body []byte
}

// WriteFrame writes one frame: type, three bytes of length, body.
func WriteFrame(w io.Writer, f Frame) error {
	if len(f.Body) > MaxFrame {
		return ErrFrameTooLarge
	}
	buf := make([]byte, 4+len(f.Body))
	buf[0] = f.Type
	buf[1] = byte(len(f.Body) >> 16)
	buf[2] = byte(len(f.Body) >> 8)
	buf[3] = byte(len(f.Body))
	copy(buf[4:], f.Body)
	_, err := w.Write(buf)
	return err
}

// ReadFrame reads one frame; a body over limit (at most MaxFrame) is an
// error, so a peer cannot make the reader hold 16 MB.
func ReadFrame(r io.Reader, limit int) (Frame, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return Frame{}, err
	}
	n := int(head[1])<<16 | int(head[2])<<8 | int(head[3])
	if n > limit {
		return Frame{}, ErrFrameTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return Frame{}, err
	}
	return Frame{Type: head[0], Body: body}, nil
}

// DecodeFrame reads a frame from one WebSocket message.
func DecodeFrame(msg []byte) (Frame, error) {
	if len(msg) < 4 {
		return Frame{}, io.ErrUnexpectedEOF
	}
	n := int(msg[1])<<16 | int(msg[2])<<8 | int(msg[3])
	if n != len(msg)-4 {
		return Frame{}, fmt.Errorf("sbc: frame length %d in a message of %d bytes", n, len(msg)-4)
	}
	return Frame{Type: msg[0], Body: msg[4:]}, nil
}

// EncodeFrame is the frame as one WebSocket message.
func EncodeFrame(f Frame) []byte {
	buf := make([]byte, 4+len(f.Body))
	buf[0] = f.Type
	buf[1] = byte(len(f.Body) >> 16)
	buf[2] = byte(len(f.Body) >> 8)
	buf[3] = byte(len(f.Body))
	copy(buf[4:], f.Body)
	return buf
}

// SIPFrame is a SIP message of a flow. The flow is the phone's address on
// the LAN ("192.168.1.20:5060").
func SIPFrame(flow string, msg []byte) Frame {
	body := make([]byte, 2+len(flow)+len(msg))
	binary.BigEndian.PutUint16(body, uint16(len(flow)))
	copy(body[2:], flow)
	copy(body[2+len(flow):], msg)
	return Frame{Type: FrameSIP, Body: body}
}

// ParseSIPFrame splits a SIP frame's body into its flow and message.
func ParseSIPFrame(body []byte) (flow string, msg []byte, err error) {
	if len(body) < 2 {
		return "", nil, io.ErrUnexpectedEOF
	}
	n := int(binary.BigEndian.Uint16(body))
	if n == 0 || n > 64 || len(body) < 2+n {
		return "", nil, errors.New("sbc: bad flow in a SIP frame")
	}
	return string(body[2 : 2+n]), body[2+n:], nil
}

// Datagram is one RTP or RTCP packet of a media session: the session id,
// a flag (1 for RTCP) and the packet. On QUIC it is a datagram, on the
// WebSocket the body of a FrameMedia.
func Datagram(session uint32, rtcp bool, packet []byte) []byte {
	b := make([]byte, 5+len(packet))
	binary.BigEndian.PutUint32(b, session)
	if rtcp {
		b[4] = 1
	}
	copy(b[5:], packet)
	return b
}

// ParseDatagram splits a datagram.
func ParseDatagram(b []byte) (session uint32, rtcp bool, packet []byte, err error) {
	if len(b) < 5 {
		return 0, false, nil, io.ErrUnexpectedEOF
	}
	return binary.BigEndian.Uint32(b), b[4] == 1, b[5:], nil
}

// The kinds of a stream: a provisioning connection over HTTPS or plain
// HTTP. On QUIC the first byte of a stream names its kind; KindControl is
// the stream of frames.
const (
	KindControl   byte = 0
	KindProvHTTPS byte = 1
	KindProvHTTP  byte = 2
)

// tcpFlow ends the id of a phone's TCP connection; the id of a phone on UDP
// is its address alone. The server keeps flows apart by the whole id.
const tcpFlow = "/tcp"

// TCPFlow is the flow id of a phone's TCP connection.
func TCPFlow(at netip.AddrPort) string { return at.String() + tcpFlow }

// ParseFlow reads a flow id: the phone's address on the LAN and whether it
// is a TCP connection.
func ParseFlow(id string) (at netip.AddrPort, tcp, ok bool) {
	addr, tcp := strings.CutSuffix(id, tcpFlow)
	at, err := netip.ParseAddrPort(addr)
	return at, tcp, err == nil
}
