package certs

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"slices"
	"time"
)

// SelfSignedDays is how long a self-signed certificate is valid. The
// manager makes a new one when less than a third of that is left.
const SelfSignedDays = 365

// SelfSigned makes a certificate that signs itself, as servers had it
// before they got an authority of their own (Store.SelfSigned). Tests use it.
func SelfSigned(host string, now time.Time) (*Bundle, error) {
	return selfSigned([]string{host}, now, nil)
}

// selfSigned makes the certificate for the first contact: ECDSA P-256,
// valid for the hosts (when given), localhost and 127.0.0.1 from an hour before
// now for SelfSignedDays, signed by the authority, or by itself without
// one. Browsers warn about it, and phones check it once they have the
// authority; it keeps the traffic encrypted until a certificate everybody
// trusts is there.
func selfSigned(hosts []string, now time.Time, by *authority) (*Bundle, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("make the key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, fmt.Errorf("make the serial number: %w", err)
	}
	var names []string
	for _, h := range append(slices.Clone(hosts), "localhost", "127.0.0.1") {
		if h != "" && !slices.Contains(names, h) {
			names = append(names, h)
		}
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: names[0], Organization: []string{"NeoPBX"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(0, 0, SelfSignedDays),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	parent, signer := tmpl, crypto.Signer(key)
	if by != nil {
		parent, signer = by.cert, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, signer)
	if err != nil {
		return nil, fmt.Errorf("sign the certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if by != nil {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: by.cert.Raw})...)
	}
	b, err := Parse(certPEM, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		return nil, err
	}
	b.Info.SelfSigned = true
	return b, nil
}
