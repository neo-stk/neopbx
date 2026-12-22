package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// A backup is signed with a key from the server secret, so a server knows
// its own backups again after they lay on a target: the checksums in the
// manifest find damage, but whoever can write to the target could write a
// matching manifest too. The signature covers what a restore relies on,
// the payload by its checksum. Backups from before it have none, and a
// backup of a server whose secret this one does not have cannot be
// checked; there only the passphrase says that its payload is genuine.

// signature signs m with a server secret.
func signature(secret string, m *Manifest) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "neopbx backup signature v1\n%q\n%q\n%q\n%q\n%d\n%q\n%q\n%t\n%q\n%q\n%d\n%q\n%d\n%d\n",
		m.ID, m.Kind, m.CreatedAt.UTC().Format(time.RFC3339Nano), m.ProductVersion, m.SchemaVersion, m.Database.Dialect,
		m.Database.File, m.Encrypted, m.SecretFingerprint, m.Payload.File, m.Payload.SizeBytes, m.Payload.SHA256,
		m.FilesCount, m.FilesBytes)
	return hex.EncodeToString(mac.Sum(nil))
}

// checkSignature refuses a signed backup whose signature is wrong. secret
// is the one the backup names by its fingerprint, "" when this server does
// not have it.
func checkSignature(secret string, m *Manifest) error {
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
