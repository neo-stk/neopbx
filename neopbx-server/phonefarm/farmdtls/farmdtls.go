// Package farmdtls gives phones of the phone farm DTLS-SRTP, as a browser
// uses it. Only tests import it: package phonefarm is part of the server,
// through the real-network test, and this keeps the DTLS library out of
// the server's binary.
package farmdtls

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/pion/dtls/v3"
	"github.com/pion/srtp/v3"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

type stack struct {
	cert        tls.Certificate
	fingerprint string
}

// New returns a DTLS stack with a certificate of its own, for
// phonefarm.Config.DTLS.
func New() (phonefarm.DTLSStack, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "phonefarm"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &stack{cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fingerprint: fingerprint(der)}, nil
}

// fingerprint is the SHA-256 of a certificate as SDP writes it.
func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return strings.ReplaceAll(fmt.Sprintf("% X", sum[:]), " ", ":")
}

func (s *stack) Fingerprint() string { return s.fingerprint }

func (s *stack) Handshake(ctx context.Context, conn net.PacketConn, remote net.Addr, client bool, want string) (*phonefarm.DTLSSession, error) {
	cfg := &dtls.Config{
		Certificates:           []tls.Certificate{s.cert},
		SRTPProtectionProfiles: []dtls.SRTPProtectionProfile{dtls.SRTP_AES128_CM_HMAC_SHA1_80},
		ExtendedMasterSecret:   dtls.RequestExtendedMasterSecret,
		ClientAuth:             dtls.RequireAnyClientCert,
		// Certificates of calls are self-signed: the fingerprint in the
		// SDP is what vouches for them (RFC 5763).
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || !strings.EqualFold(fingerprint(raw[0]), want) {
				return errors.New("the far side's certificate does not have the fingerprint of its SDP")
			}
			return nil
		},
	}
	start := dtls.Server
	if client {
		start = dtls.Client
	}
	c, err := start(conn, remote, cfg)
	if err != nil {
		return nil, err
	}
	keys, err := shake(ctx, c, client)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return &phonefarm.DTLSSession{
		Profile:  keys.Profile,
		LocalKey: keys.Keys.LocalMasterKey, LocalSalt: keys.Keys.LocalMasterSalt,
		RemoteKey: keys.Keys.RemoteMasterKey, RemoteSalt: keys.Keys.RemoteMasterSalt,
		Close: c.Close,
	}, nil
}

// shake does the handshake and takes the SRTP keys from it.
func shake(ctx context.Context, c *dtls.Conn, client bool) (*srtp.Config, error) {
	if err := c.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	profile, ok := c.SelectedSRTPProtectionProfile()
	if !ok {
		return nil, errors.New("farmdtls: the far side agreed to no SRTP profile")
	}
	state, ok := c.ConnectionState()
	if !ok {
		return nil, errors.New("farmdtls: the handshake left no state")
	}
	keys := &srtp.Config{Profile: srtp.ProtectionProfile(profile)}
	if err := keys.ExtractSessionKeysFromDTLS(&state, client); err != nil {
		return nil, err
	}
	return keys, nil
}
