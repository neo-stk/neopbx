package certs

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"
)

// Bundle is a certificate with its chain and private key, checked.
type Bundle struct {
	// CertPEM is the leaf first, then the chain towards the root, as
	// phones, browsers and Asterisk want it.
	CertPEM []byte
	// KeyPEM is the private key, PKCS #8. It is written to files with mode
	// 0600 (0640 for Asterisk's copy) and never into the database, an
	// answer, a log or the audit log.
	KeyPEM []byte
	Info   Info
	// TLS is the pair for crypto/tls.
	TLS tls.Certificate
	// anchors are the authorities that check it (Manager.setTrust).
	anchors []*x509.Certificate
}

// Info describes a certificate without its key. It is what the API, the
// command line and the console show.
type Info struct {
	// Names are the DNS names and IP addresses the certificate is valid
	// for.
	Names     []string
	Subject   string
	Issuer    string
	NotBefore time.Time
	NotAfter  time.Time
	// Serial is the serial number in hex.
	Serial string
	// Fingerprint is the SHA-256 of the leaf in DER, lowercase hex.
	Fingerprint string
	// KeyType is "ECDSA P-256", "RSA 2048" and so on.
	KeyType string
	// SelfSigned is true when the leaf signed itself or the server's own
	// authority signed it (the self-signed source).
	SelfSigned bool
	// ChainLength counts the certificates in the file, the leaf included.
	ChainLength int
	// Trusted is true when the chain leads to an authority the system
	// trusts, so browsers and phones accept it.
	Trusted bool
}

// Problem is why a certificate or key is refused. Code is a stable word
// for programs and the key of the sentence people read
// ("api_errors.certificate_<code>").
type Problem struct {
	Code string
	// Detail is the technical reason, for logs and the command line. It
	// never holds key material.
	Detail string
}

func (p *Problem) Error() string { return p.Code + ": " + p.Detail }

// The codes of a Problem.
const (
	ProblemNoCertificate  = "no_certificate"
	ProblemNoKey          = "no_private_key"
	ProblemUnreadable     = "unreadable"
	ProblemKeyMismatch    = "key_mismatch"
	ProblemChain          = "chain_broken"
	ProblemExpired        = "expired"
	ProblemNotYetValid    = "not_yet_valid"
	ProblemName           = "name_mismatch"
	ProblemKeyType        = "key_type"
	ProblemNotForServers  = "not_for_servers"
	ProblemTooLarge       = "too_large"
	ProblemSeveralKeys    = "several_keys"
	ProblemCACertificate  = "ca_certificate"
	maxBundleBytes        = 64 << 10
	maxChainCertificates  = 8
	minRSABits            = 2048
	notBeforeClockSkew    = 5 * time.Minute
	defaultKeyPEMBlockTyp = "PRIVATE KEY"
)

func problem(code, format string, args ...any) error {
	return &Problem{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// AsProblem returns the Problem in err, nil when there is none.
func AsProblem(err error) *Problem {
	var p *Problem
	if errors.As(err, &p) {
		return p
	}
	return nil
}

// Parse reads a certificate chain and its private key in PEM and checks
// them:
//
//   - there is at least one certificate and exactly one private key;
//   - the key is RSA with 2048 bits or more, or ECDSA on P-256, P-384 or
//     P-521 (what phones and Asterisk's OpenSSL take);
//   - one certificate holds the key's public half: that is the leaf, and
//     it must not be a CA and must allow server authentication;
//   - the other certificates form one chain from the leaf upwards, each
//     signed by the next. A chain given in another order is put in order;
//     a certificate that belongs to no chain is refused.
//
// certPEM and keyPEM may be the same bytes (a file with both). Parse does
// not look at the time or the names; Check does.
func Parse(certPEM, keyPEM []byte) (*Bundle, error) {
	if len(certPEM) > maxBundleBytes || len(keyPEM) > maxBundleBytes {
		return nil, problem(ProblemTooLarge, "more than %d bytes", maxBundleBytes)
	}
	var certs []*x509.Certificate
	rest := certPEM
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, problem(ProblemUnreadable, "certificate %d: %v", len(certs)+1, err)
		}
		certs = append(certs, c)
		if len(certs) > maxChainCertificates {
			return nil, problem(ProblemChain, "more than %d certificates", maxChainCertificates)
		}
	}
	if len(certs) == 0 {
		return nil, problem(ProblemNoCertificate, "no PEM block of type CERTIFICATE")
	}
	key, err := parseKey(keyPEM)
	if err != nil {
		return nil, err
	}
	if err := checkKeyType(key.Public()); err != nil {
		return nil, err
	}
	leafAt := slices.IndexFunc(certs, func(c *x509.Certificate) bool { return samePublicKey(c.PublicKey, key.Public()) })
	if leafAt < 0 {
		return nil, problem(ProblemKeyMismatch, "no certificate holds the private key's public key")
	}
	leaf := certs[leafAt]
	if leaf.IsCA {
		return nil, problem(ProblemCACertificate, "the certificate of the key is a CA certificate")
	}
	if len(leaf.ExtKeyUsage) > 0 && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return nil, problem(ProblemNotForServers, "the certificate does not allow server authentication")
	}
	chain, err := orderChain(leaf, slices.Delete(slices.Clone(certs), leafAt, leafAt+1))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	ders := make([][]byte, 0, len(chain))
	for _, c := range chain {
		_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
		ders = append(ders, c.Raw)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, problem(ProblemUnreadable, "the private key: %v", err)
	}
	b := &Bundle{
		CertPEM: out.Bytes(),
		KeyPEM:  pem.EncodeToMemory(&pem.Block{Type: defaultKeyPEMBlockTyp, Bytes: keyDER}),
		Info:    infoOf(leaf, len(chain)),
		TLS:     tls.Certificate{Certificate: ders, PrivateKey: key, Leaf: leaf},
	}
	return b, nil
}

// parseKey reads the one private key in data. It takes PKCS #8, PKCS #1
// (RSA) and SEC 1 (EC) blocks.
func parseKey(data []byte) (crypto.Signer, error) {
	var found crypto.Signer
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if !strings.HasSuffix(block.Type, "PRIVATE KEY") {
			continue
		}
		if found != nil {
			return nil, problem(ProblemSeveralKeys, "more than one private key")
		}
		if strings.Contains(block.Type, "ENCRYPTED") || block.Headers["Proc-Type"] != "" {
			return nil, problem(ProblemUnreadable, "the private key is encrypted; give it without a passphrase")
		}
		var k any
		var err error
		switch block.Type {
		case "RSA PRIVATE KEY":
			k, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		case "EC PRIVATE KEY":
			k, err = x509.ParseECPrivateKey(block.Bytes)
		default:
			k, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		}
		if err != nil {
			return nil, problem(ProblemUnreadable, "the private key does not read")
		}
		s, ok := k.(crypto.Signer)
		if !ok {
			return nil, problem(ProblemKeyType, "a private key of type %T", k)
		}
		found = s
	}
	if found == nil {
		return nil, problem(ProblemNoKey, "no PEM block with a private key")
	}
	return found, nil
}

func checkKeyType(pub crypto.PublicKey) error {
	switch k := pub.(type) {
	case *rsa.PublicKey:
		if k.N.BitLen() < minRSABits {
			return problem(ProblemKeyType, "RSA with %d bits; at least %d are needed", k.N.BitLen(), minRSABits)
		}
		return nil
	case *ecdsa.PublicKey:
		switch k.Curve {
		case elliptic.P256(), elliptic.P384(), elliptic.P521():
			return nil
		}
		return problem(ProblemKeyType, "ECDSA on the curve %s", k.Curve.Params().Name)
	}
	return problem(ProblemKeyType, "a key of type %T: use RSA or ECDSA", pub)
}

func samePublicKey(a, b crypto.PublicKey) bool {
	type equaler interface{ Equal(crypto.PublicKey) bool }
	e, ok := a.(equaler)
	return ok && e.Equal(b)
}

// orderChain puts the certificates after the leaf in the order of the
// chain: each one signed by the next.
func orderChain(leaf *x509.Certificate, rest []*x509.Certificate) ([]*x509.Certificate, error) {
	chain := []*x509.Certificate{leaf}
	for len(rest) > 0 {
		last := chain[len(chain)-1]
		if isSelfSigned(last) {
			break
		}
		i := slices.IndexFunc(rest, func(c *x509.Certificate) bool {
			return bytes.Equal(last.RawIssuer, c.RawSubject) && last.CheckSignatureFrom(c) == nil
		})
		if i < 0 {
			break
		}
		chain = append(chain, rest[i])
		rest = slices.Delete(rest, i, i+1)
	}
	if len(rest) > 0 {
		return nil, problem(ProblemChain, "%d certificate(s) do not continue the chain of %q (first: %q)", len(rest), leaf.Subject.String(), rest[0].Subject.String())
	}
	return chain, nil
}

func isSelfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawIssuer, c.RawSubject) && c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) == nil
}

func infoOf(leaf *x509.Certificate, chainLen int) Info {
	sum := sha256.Sum256(leaf.Raw)
	names := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) == 0 && leaf.Subject.CommonName != "" {
		names = []string{leaf.Subject.CommonName}
	}
	return Info{
		Names:       names,
		Subject:     leaf.Subject.String(),
		Issuer:      leaf.Issuer.String(),
		NotBefore:   leaf.NotBefore.UTC(),
		NotAfter:    leaf.NotAfter.UTC(),
		Serial:      leaf.SerialNumber.Text(16),
		Fingerprint: hex.EncodeToString(sum[:]),
		KeyType:     keyType(leaf.PublicKey),
		SelfSigned:  isSelfSigned(leaf),
		ChainLength: chainLen,
	}
}

func keyType(pub crypto.PublicKey) string {
	switch k := pub.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", k.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA " + k.Curve.Params().Name
	}
	return fmt.Sprintf("%T", pub)
}

// Check refuses a certificate that is not valid at now, or that does not
// cover host when host is not empty.
func Check(b *Bundle, now time.Time, host string) error {
	leaf := b.TLS.Leaf
	if now.After(leaf.NotAfter) {
		return problem(ProblemExpired, "expired on %s", leaf.NotAfter.UTC().Format(time.RFC3339))
	}
	if now.Add(notBeforeClockSkew).Before(leaf.NotBefore) {
		return problem(ProblemNotYetValid, "valid only from %s", leaf.NotBefore.UTC().Format(time.RFC3339))
	}
	if host != "" {
		if err := leaf.VerifyHostname(host); err != nil {
			return problem(ProblemName, "not valid for %s (names: %s)", host, strings.Join(b.Info.Names, ", "))
		}
	}
	return nil
}

// Covers reports whether the certificate is valid for host.
func (b *Bundle) Covers(host string) bool {
	return host == "" || b.TLS.Leaf.VerifyHostname(host) == nil
}

// isIP reports whether name is an IP address.
func isIP(name string) bool { return net.ParseIP(name) != nil }
