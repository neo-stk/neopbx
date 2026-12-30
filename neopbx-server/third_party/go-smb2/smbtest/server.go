// Package smbtest is a small SMB 2.1 or 3.0.2 server for tests of NeoPBX: it signs one
// account in and opens any share, and leaves out what a test names. It holds no
// files. This package is NeoPBX's.
package smbtest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"net"

	"github.com/cloudsoda/go-smb2/internal/crypto/ccm"
	"github.com/cloudsoda/go-smb2/internal/crypto/cmac"
	"github.com/cloudsoda/go-smb2/internal/erref"
	"github.com/cloudsoda/go-smb2/internal/ntlm"
	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/internal/spnego"
)

// Way is how the server treats a person.
type Way string

const (
	// Proper signs what it has to.
	Proper Way = "proper"
	// Guest opens a session for anybody and calls it a guest's.
	Guest Way = "guest"
	// Nameless does so without saying it.
	Nameless Way = "nameless"
	// Early opens the session at once, without a look at the password.
	Early Way = "early"
	// Unsigned signs the sign-in and nothing after it.
	Unsigned Way = "unsigned"
	// Changed says it heard something else in the first message.
	Changed Way = "changed"
	// Silent says nothing after the sign-in.
	Silent Way = "silent"
	// Encrypts speaks SMB 3.0.2, can encrypt and does not ask for it. It ends
	// the connection when something comes in the clear after the sign-in.
	Encrypts Way = "encrypts"
	// Clear is the same, but answers in the clear, signed.
	Clear Way = "clear"
)

const sessionID = 7

// Serve answers one connection until it ends.
func Serve(conn net.Conn, way Way, user, password string) {
	defer conn.Close()
	auth := ntlm.NewServer("NAS")
	auth.AddAccount(user, password)
	var key, offered []byte
	three := way == Encrypts || way == Clear
	dialect, can := uint16(smb2.SMB210), uint32(0)
	if three {
		dialect, can = smb2.SMB302, smb2.SMB2_GLOBAL_CAP_ENCRYPTION
	}
	for {
		p, err := read(conn)
		if err != nil {
			return
		}
		sealed := false
		if three && key != nil {
			if p = open(key, p); p == nil {
				return
			}
			sealed = way == Encrypts
		}
		in := smb2.PacketCodec(p)
		if in.IsInvalid() {
			return
		}
		header := smb2.PacketHeader{MessageId: in.MessageId(), SessionId: sessionID, TreeId: 1, CreditRequestResponse: 32, Flags: smb2.SMB2_FLAGS_SERVER_TO_REDIR}
		var out smb2.Packet
		sign := key != nil && way != Guest && way != Nameless
		switch in.Command() {
		case smb2.SMB2_NEGOTIATE:
			header.SessionId = 0
			offered = append([]byte{}, p...)
			out = &smb2.NegotiateResponse{PacketHeader: header, SecurityMode: smb2.SMB2_NEGOTIATE_SIGNING_ENABLED, DialectRevision: dialect, Capabilities: can,
				MaxTransactSize: 1 << 16, MaxReadSize: 1 << 16, MaxWriteSize: 1 << 16, SystemTime: &smb2.Filetime{}, ServerStartTime: &smb2.Filetime{}}
		case smb2.SMB2_SESSION_SETUP:
			body := smb2.SessionSetupRequestDecoder(in.Data()).SecurityBuffer()
			if first, err := spnego.DecodeNegTokenInit(body); err == nil && len(first.MechToken) > 0 {
				challenge, err := auth.Challenge(first.MechToken)
				if err != nil {
					return
				}
				token, err := spnego.EncodeNegTokenResp(1, spnego.NlmpOid, challenge, nil)
				if err != nil {
					return
				}
				if way != Early {
					header.Status = uint32(erref.STATUS_MORE_PROCESSING_REQUIRED)
				}
				out = &smb2.SessionSetupResponse{PacketHeader: header, SecurityBuffer: token}
				break
			}
			last, err := spnego.DecodeNegTokenResp(body)
			if err != nil {
				return
			}
			known := auth.Authenticate(last.ResponseToken) == nil
			answer := &smb2.SessionSetupResponse{}
			switch {
			case way == Guest:
				answer.SessionFlags = smb2.SMB2_SESSION_FLAG_IS_GUEST
			case way == Nameless:
			case !known:
				header.Status = uint32(erref.STATUS_LOGON_FAILURE)
			default:
				key, sign = auth.Session().SessionKey(), true
			}
			answer.PacketHeader = header
			out = answer
		case smb2.SMB2_TREE_CONNECT:
			if way == Silent {
				_, _ = io.Copy(io.Discard, conn)
				return
			}
			out = &smb2.TreeConnectResponse{PacketHeader: header, ShareType: 1, MaximalAccess: 0x1f01ff}
		case smb2.SMB2_IOCTL:
			// What the client said first, as in the negotiation: the answer to it
			answer := make([]byte, 24)
			binary.LittleEndian.PutUint32(answer, can)
			binary.LittleEndian.PutUint16(answer[20:], smb2.SMB2_NEGOTIATE_SIGNING_ENABLED)
			binary.LittleEndian.PutUint16(answer[22:], dialect)
			if way == Changed || len(offered) == 0 {
				answer[0] ^= smb2.SMB2_GLOBAL_CAP_ENCRYPTION
			}
			out = ioctl(header, answer)
		default:
			out = &smb2.ErrorResponse{PacketHeader: header}
			out.Header().Command = in.Command()
			out.Header().Status = uint32(erref.STATUS_NOT_SUPPORTED)
		}
		b := make([]byte, out.Size())
		out.Encode(b)
		if sign && (way != Unsigned || in.Command() == smb2.SMB2_SESSION_SETUP) {
			o := smb2.PacketCodec(b)
			o.SetFlags(o.Flags() | smb2.SMB2_FLAGS_SIGNED)
			o.SetSignature(signature(three, key, b))
		}
		if sealed {
			b = seal(key, b)
		}
		if _, err := conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)); err != nil {
			return
		}
	}
}

// signature signs a message: with HMAC in SMB 2, with CMAC in SMB 3.
func signature(three bool, key, b []byte) []byte {
	h := hmac.New(sha256.New, key)
	if three {
		h = cmac.New(block(derived(key, "SMB2AESCMAC\x00", "SmbSign\x00")))
	}
	h.Write(b)
	return h.Sum(nil)[:16]
}

// derived is a key of SMB 3.0 (NIST SP 800-108, counter mode).
func derived(key []byte, label, context string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("\x00\x00\x00\x01" + label + "\x00" + context + "\x00\x00\x00\x80"))
	return h.Sum(nil)[:16]
}

func block(key []byte) cipher.Block {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	return b
}

func sealer(key []byte, context string) cipher.AEAD {
	a, err := ccm.NewCCMWithNonceAndTagSizes(block(derived(key, "SMB2AESCCM\x00", context)), 11, 16)
	if err != nil {
		panic(err)
	}
	return a
}

// open is the message in an encrypted one, nil when it was not encrypted.
func open(key, p []byte) []byte {
	t := smb2.TransformCodec(p)
	if t.IsInvalid() {
		return nil
	}
	out, err := sealer(key, "ServerIn \x00").Open(nil, t.Nonce(11), append(append([]byte{}, t.EncryptedData()...), t.Signature()...), t.AssociatedData())
	if err != nil {
		return nil
	}
	return out
}

func seal(key, b []byte) []byte {
	out := make([]byte, 52, 52+len(b)+16)
	t := smb2.TransformCodec(out)
	t.SetProtocolId()
	if err := t.GenerateNonce(11); err != nil {
		panic(err)
	}
	t.SetOriginalMessageSize(uint32(len(b)))
	t.SetFlags(smb2.Encrypted)
	t.SetSessionId(sessionID)
	body := sealer(key, "ServerOut\x00").Seal(nil, t.Nonce(11), b, t.AssociatedData())
	t.SetSignature(body[len(b):])
	return append(out, body[:len(b)]...)
}

func read(r io.Reader) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	p := make([]byte, binary.BigEndian.Uint32(size[:])&0xffffff)
	_, err := io.ReadFull(r, p)
	return p, err
}

// ioctlAnswer is an IOCTL response, which the library only reads.
type ioctlAnswer struct {
	smb2.ErrorResponse
	output []byte
}

func ioctl(h smb2.PacketHeader, output []byte) smb2.Packet {
	h.Command = smb2.SMB2_IOCTL
	return &ioctlAnswer{smb2.ErrorResponse{PacketHeader: h}, output}
}

func (a *ioctlAnswer) Size() int { return 64 + 48 + len(a.output) }

func (a *ioctlAnswer) Encode(p []byte) {
	header := make([]byte, a.ErrorResponse.Size())
	a.ErrorResponse.Encode(header)
	copy(p, header[:64])
	b := p[64:]
	clear(b[:48])
	binary.LittleEndian.PutUint16(b, 49)
	binary.LittleEndian.PutUint32(b[4:], 0x00140204)
	binary.LittleEndian.PutUint32(b[32:], 64+48)
	binary.LittleEndian.PutUint32(b[36:], uint32(len(a.output)))
	copy(b[48:], a.output)
}
