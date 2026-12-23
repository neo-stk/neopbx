package identity

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Authority is the certificate authority saved for the directory
// connection.
type Authority struct {
	// Host is the directory's.
	Host string
	// Subject and NotAfter are the saved certificate that ends last: while
	// an old and a new authority are saved together, the new one counts.
	Subject  string
	NotAfter time.Time
}

// DirectoryAuthority is the authority the directory's certificate is
// checked against, nil while the directory is off, its connection has no
// TLS or does not check the certificate, or the system's authorities are
// used.
func DirectoryAuthority(ctx context.Context, q store.Querier) (*Authority, error) {
	d, err := LoadDirectory(ctx, q)
	if err != nil || !d.Enabled || d.SkipVerify || d.Security == ldap.SecurityNone || d.CACertificate == "" {
		return nil, err
	}
	var last *x509.Certificate
	for rest := []byte(d.CACertificate); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err == nil && (last == nil || c.NotAfter.After(last.NotAfter)) {
			last = c
		}
	}
	if last == nil {
		return nil, nil
	}
	return &Authority{Host: d.Host, Subject: last.Subject.String(), NotAfter: last.NotAfter}, nil
}
