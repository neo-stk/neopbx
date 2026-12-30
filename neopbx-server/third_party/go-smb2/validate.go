package smb2

// This file is NeoPBX's.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"

	"github.com/cloudsoda/go-smb2/internal/smb2"
)

// ErrNegotiation is a first exchange of messages, which nothing protects, that
// did not reach both sides as it was sent.
var ErrNegotiation = errors.New("somebody between here and the server changed what the two agreed on")

const fsctlValidateNegotiateInfo = 0x00140204

// negotiation is what one side said in the first messages.
type negotiation struct {
	capabilities uint32
	guid         [16]byte
	securityMode uint16
	dialects     []uint16
}

func (n negotiation) request() []byte {
	b := binary.LittleEndian.AppendUint32(nil, n.capabilities)
	b = append(b, n.guid[:]...)
	b = binary.LittleEndian.AppendUint16(b, n.securityMode)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(n.dialects)))
	for _, d := range n.dialects {
		b = binary.LittleEndian.AppendUint16(b, d)
	}
	return b
}

// response is the same for a server, which names one dialect.
func (n negotiation) response() []byte {
	b := binary.LittleEndian.AppendUint32(nil, n.capabilities)
	b = append(b, n.guid[:]...)
	b = binary.LittleEndian.AppendUint16(b, n.securityMode)
	return binary.LittleEndian.AppendUint16(b, n.dialects[0])
}

type rawInput []byte

func (r rawInput) Size() int       { return len(r) }
func (r rawInput) Encode(p []byte) { copy(p, r) }

// validateNegotiation asks the server again, signed now, what the two said in
// the first messages (MS-SMB2 3.2.5.5). In SMB 3.1.1 the keys depend on them, so
// there is nothing to ask. A server that is too old to know the question says no
// with a signed answer; one that heard something else ends the connection.
func (tc *treeConn) validateNegotiation(ctx context.Context) error {
	if !tc.requireSigning || tc.dialect == smb2.SMB311 {
		return nil
	}
	want := tc.answered.response()
	req := &smb2.IoctlRequest{
		CtlCode:           fsctlValidateNegotiateInfo,
		FileId:            sentinelFileId,
		MaxOutputResponse: uint32(len(want)),
		Flags:             1, // SMB2_0_IOCTL_IS_FSCTL
		Input:             rawInput(tc.offered.request()),
	}
	req.CreditCharge = 1
	res, err := tc.sendRecvUnborrowed(ctx, smb2.SMB2_IOCTL, req)
	var line *TransportError
	var refused *ResponseError
	switch {
	case errors.As(err, &line):
		return ErrNegotiation
	case errors.As(err, &refused):
		return nil
	case err != nil:
		return err
	}
	r := smb2.IoctlResponseDecoder(res)
	if r.IsInvalid() || !bytes.Equal(r.Output(), want) {
		return ErrNegotiation
	}
	return nil
}
