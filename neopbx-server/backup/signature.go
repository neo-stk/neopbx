package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// A backup is signed with a key derived from the server secret, so a server
// knows its own backups again after they lay on a target: the checksums in
// the manifest find damage, but whoever can write to the target could write
// a matching manifest too. The signature covers every field of the
// manifest, and the payload by its checksum. Backups from before it have
// none (unsignedSchema). One of a server whose secret this one does not have
// is checked once its passphrase gave the secret it holds (stage).

// unsignedSchema is the last migration of a server that did not sign its
// backups yet: version 1.0.0 has 101 migrations, 1.1.0 signs and has 131. The
// database in the backup holds its migrations too, and stage compares them.
const unsignedSchema = 118

// signatureKey is the key of the signatures, for nothing else.
func signatureKey(secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("neopbx backup signature key v1"))
	return mac.Sum(nil)
}

// signature signs m with a server secret.
func signature(secret string, m *Manifest) string {
	mac := hmac.New(sha256.New, signatureKey(secret))
	fmt.Fprintf(mac, "%q\n%d\n%q\n%q\n%q\n%q\n%q\n%d\n%q\n%q\n%q\n%t\n%q\n%q\n%q\n%d\n%d\n%q\n%d\n%q\n",
		m.Format, m.FormatVersion, m.ID, m.Name, m.Kind, m.CreatedAt.UTC().Format(time.RFC3339Nano), m.ProductVersion,
		m.SchemaVersion, m.Database.Dialect, m.Database.File, m.Database.Tool, m.Encrypted, m.SecretFingerprint,
		m.Contents, m.LeftOut, m.FilesCount, m.FilesBytes, m.Payload.File, m.Payload.SizeBytes, m.Payload.SHA256)
	if m.ServerID != "" {
		// One without it is signed as before
		fmt.Fprintf(mac, "%q\n", m.ServerID)
	}
	if !m.OverdueAt.IsZero() {
		fmt.Fprintf(mac, "overdue_at %q\n", m.OverdueAt.UTC().Format(time.RFC3339Nano))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// checkSignature refuses a signed backup whose signature is wrong, and an
// encrypted one that lacks the signature its server made: the passphrase
// protects the payload, the signature the manifest beside it. One without a
// passphrase and a signature is restored only by its name (confirmed). secret
// is the one the backup names by its fingerprint, "" when this server does
// not have it.
func checkSignature(secret string, m *Manifest) error {
	if m.Encrypted && m.Signature == "" && m.SchemaVersion > unsignedSchema {
		return fmt.Errorf("%w: its signature is missing", ErrCorrupt)
	}
	if m.Signature == "" || secret == "" {
		return nil
	}
	if !hmac.Equal([]byte(signature(secret, m)), []byte(m.Signature)) {
		return fmt.Errorf("%w: its signature does not match", ErrCorrupt)
	}
	return nil
}

// secretFor is the secret a backup names by its fingerprint: this
// server's, or one an earlier restore replaced; "" when it has neither.
// With NEOPBX_SECRET set only that one counts, as a restore could not
// write another.
func secretFor(env Env, m *Manifest) string {
	if have := installSecret(env); Fingerprint(have) == m.SecretFingerprint {
		return have
	}
	if env.Config.Secret != "" {
		return ""
	}
	return keptSecret(env.Config.DataDir, m.SecretFingerprint)
}
