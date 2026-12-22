package phonefarm

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"net"
	"strings"
)

// The farm does what a call between two hosts needs of ICE (RFC 8445): it
// names its one host candidate and answers the far side's connectivity
// checks. The side that placed the call is the controlling one: a phone
// that did checks the far side's candidates and nominates the first that
// answers; one that was called sends to the address the far side
// nominates. Only the STUN Binding method of RFC 8489 is needed for it.

// iceLogin is one side's ICE user name fragment and password.
type iceLogin struct{ ufrag, pwd string }

func newICELogin() iceLogin {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	s := base64.RawURLEncoding.EncodeToString(b)
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s) // the characters ICE allows
	return iceLogin{ufrag: s[:8], pwd: s[8:]}
}

const (
	stunCookie          = 0x2112A442
	stunHeaderLen       = 20
	stunBindingRequest  = 0x0001
	stunBindingSuccess  = 0x0101
	stunUsername        = 0x0006
	stunIntegrity       = 0x0008
	stunPriority        = 0x0024
	stunControlling     = 0x802A
	stunXORAddress      = 0x0020
	stunUseCandidate    = 0x0025
	stunFingerprint     = 0x8028
	stunIntegrityLen    = 4 + sha1.Size
	stunFingerprintMask = 0x5354554E
)

// answerCheck reads a connectivity check that came from an address and
// returns the answer, and whether the far side nominates the address with
// it. ok is false for anything but a Binding request with this side's user
// name and a correct signature.
func (l iceLogin) answerCheck(pkt []byte, from *net.UDPAddr) (answer []byte, nominated, ok bool) {
	if len(pkt) < stunHeaderLen || binary.BigEndian.Uint16(pkt) != stunBindingRequest ||
		binary.BigEndian.Uint32(pkt[4:]) != stunCookie || int(binary.BigEndian.Uint16(pkt[2:])) != len(pkt)-stunHeaderLen {
		return nil, false, false
	}
	mine, signed := false, false
	for off := stunHeaderLen; off+4 <= len(pkt) && !signed; {
		typ, n := binary.BigEndian.Uint16(pkt[off:]), int(binary.BigEndian.Uint16(pkt[off+2:]))
		if off+4+n > len(pkt) {
			return nil, false, false
		}
		v := pkt[off+4 : off+4+n]
		switch typ {
		case stunUsername:
			mine = strings.HasPrefix(string(v), l.ufrag+":")
		case stunUseCandidate:
			nominated = true
		case stunIntegrity:
			// Nothing after the signature counts but the fingerprint.
			if !hmac.Equal(v, l.sign(pkt[:off])) {
				return nil, false, false
			}
			signed = true
		}
		off += 4 + (n+3)&^3
	}
	if !mine || !signed {
		return nil, false, false
	}
	out := make([]byte, stunHeaderLen, 80)
	binary.BigEndian.PutUint16(out, stunBindingSuccess)
	copy(out[4:], pkt[4:stunHeaderLen]) // the cookie and the transaction ID
	ip, family := from.IP.To4(), byte(1)
	if ip == nil {
		ip, family = from.IP.To16(), 2
	}
	addr := []byte{0, family, 0, 0}
	binary.BigEndian.PutUint16(addr[2:], uint16(from.Port)^(stunCookie>>16))
	for i, b := range ip {
		addr = append(addr, b^out[4+i])
	}
	out = appendSTUN(out, stunXORAddress, addr)
	return l.finish(out), nominated, true
}

// finish signs a message and adds its fingerprint.
func (l iceLogin) finish(msg []byte) []byte {
	msg = appendSTUN(msg, stunIntegrity, l.sign(msg))
	binary.BigEndian.PutUint16(msg[2:], uint16(len(msg)-stunHeaderLen+8))
	sum := binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(msg)^stunFingerprintMask)
	return appendSTUN(msg, stunFingerprint, sum)
}

// check builds a connectivity check of the controlling side to the far side
// with login l, from the side with login own. id is its transaction ID.
func (l iceLogin) check(own iceLogin, id [12]byte, nominate bool) []byte {
	msg := make([]byte, stunHeaderLen, 128)
	binary.BigEndian.PutUint16(msg, stunBindingRequest)
	binary.BigEndian.PutUint32(msg[4:], stunCookie)
	copy(msg[8:], id[:])
	msg = appendSTUN(msg, stunUsername, []byte(l.ufrag+":"+own.ufrag))
	msg = appendSTUN(msg, stunPriority, []byte{0x6E, 0, 0x1E, 0xFF}) // peer reflexive, component 1
	msg = appendSTUN(msg, stunControlling, []byte("neopbxph"))
	if nominate {
		msg = appendSTUN(msg, stunUseCandidate, nil)
	}
	return l.finish(msg)
}

// answered reads the answer to a check this side sent to the far side with
// login l and returns the check's transaction ID.
func (l iceLogin) answered(pkt []byte) (id [12]byte, ok bool) {
	if len(pkt) < stunHeaderLen || binary.BigEndian.Uint16(pkt) != stunBindingSuccess {
		return id, false
	}
	for off := stunHeaderLen; off+4 <= len(pkt); {
		n := int(binary.BigEndian.Uint16(pkt[off+2:]))
		if off+4+n > len(pkt) {
			return id, false
		}
		if binary.BigEndian.Uint16(pkt[off:]) == stunIntegrity {
			copy(id[:], pkt[8:])
			return id, hmac.Equal(pkt[off+4:off+4+n], l.sign(pkt[:off]))
		}
		off += 4 + (n+3)&^3
	}
	return id, false
}

// sign is the MESSAGE-INTEGRITY of a message that ends before the
// attribute. The length in the header counts the attribute already.
func (l iceLogin) sign(msg []byte) []byte {
	head := append([]byte(nil), msg[:stunHeaderLen]...)
	binary.BigEndian.PutUint16(head[2:], uint16(len(msg)-stunHeaderLen+stunIntegrityLen))
	h := hmac.New(sha1.New, []byte(l.pwd))
	h.Write(head)
	h.Write(msg[stunHeaderLen:])
	return h.Sum(nil)
}

// appendSTUN adds an attribute, padded to four bytes, and counts it in the
// header.
func appendSTUN(msg []byte, typ uint16, v []byte) []byte {
	msg = binary.BigEndian.AppendUint16(msg, typ)
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(v)))
	msg = append(msg, v...)
	for len(msg)%4 != 0 {
		msg = append(msg, 0)
	}
	binary.BigEndian.PutUint16(msg[2:], uint16(len(msg)-stunHeaderLen))
	return msg
}
