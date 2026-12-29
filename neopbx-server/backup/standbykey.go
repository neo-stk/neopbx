package backup

import (
	"crypto/hmac"
	"crypto/sha256"
)

// StandbyKey is the key an active server and its standby sign their notes on
// the backup target with (package failover). It comes from the server secret,
// which it does not give away, and serves nothing else. nil without a secret.
func StandbyKey(env Env) []byte { return standbyKey(installSecret(env)) }

// StandbyKey is the key of the server that made the staged backup.
func (s *Staged) StandbyKey() []byte { return standbyKey(s.used) }

func standbyKey(secret string) []byte {
	if secret == "" {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("neopbx standby note key v1"))
	return mac.Sum(nil)
}
