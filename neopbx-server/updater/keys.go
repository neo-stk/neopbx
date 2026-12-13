package updater

import (
	"crypto/ed25519"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"fmt"
)

// releaseKeyPEM verifies release signatures. install/test/release.sh checks
// that install/install.sh carries the same public key.
//
//go:embed release-key.pub
var releaseKeyPEM []byte

// ParseKeys reads the PEM "PUBLIC KEY" blocks of text. Lines outside a
// block are comments.
func ParseKeys(text []byte) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	rest := text
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "PUBLIC KEY" {
			return nil, fmt.Errorf("a %q block is no public key", block.Type)
		}
		k, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("read the public key: %w", err)
		}
		pub, ok := k.(ed25519.PublicKey)
		if !ok {
			return nil, errors.New("the public key is not ed25519")
		}
		keys = append(keys, pub)
	}
	return keys, nil
}

// ReleaseKeys are the keys compiled into this build; none when the build
// has no release key yet.
func ReleaseKeys() []ed25519.PublicKey {
	keys, err := ParseKeys(releaseKeyPEM)
	if err != nil {
		// TestTheEmbeddedKeyFileReads keeps this from happening in a
		// build; a broken file must not turn into "no key, install
		// anything".
		panic("updater: release-key.pub: " + err.Error())
	}
	return keys
}

// PublicKeyPEM is the PEM form of key, as release-key.pub holds it.
func PublicKeyPEM(key ed25519.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), nil
}

// PrivateKeyPEM is the PEM form (PKCS #8) of a signing key, the form of
// the RELEASE_SIGNING_KEY secret and of "openssl genpkey -algorithm
// ed25519".
func PrivateKeyPEM(key ed25519.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// ParsePrivateKey reads a PEM "PRIVATE KEY" block holding an ed25519 key.
func ParsePrivateKey(text []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(text)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("no PEM PRIVATE KEY block")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("the private key is not ed25519")
	}
	return priv, nil
}
