// Package auth holds the sign-in primitives that need no database:
// password hashes, the password rule, TOTP codes, recovery codes, the
// sealing of second-factor secrets, and the permission names and built-in
// roles with their defaults, ranks and ceilings.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

// PasswordIterations is the PBKDF2-HMAC-SHA256 cost of a new password
// hash, the OWASP figure for this function.
const PasswordIterations = 600_000

const (
	saltLength = 16
	keyLength  = 32
	// hashScheme starts every stored hash:
	//	pbkdf2-sha256$<iterations>$<hex salt>$<hex hash>
	hashScheme = "pbkdf2-sha256"
	// maxIterations caps what a stored hash may ask for, so a damaged row
	// cannot make a check run for minutes.
	maxIterations = 10_000_000
)

// The password rule, the same on every path that sets a password: at
// least MinPasswordLength and at most MaxPasswordLength characters,
// counted in UTF-16 units as the browser counts them. Nothing else is
// checked.
const (
	MinPasswordLength = 8
	MaxPasswordLength = 128
)

// The refusals of CheckNewPassword.
var (
	ErrPasswordTooShort = errors.New("the password is shorter than 8 characters")
	ErrPasswordTooLong  = errors.New("the password is longer than 128 characters")
)

// PasswordLength is the length of password in UTF-16 units.
func PasswordLength(password string) int {
	n := 0
	for _, r := range password {
		if r >= 0x10000 && r <= utf8.MaxRune {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// CheckNewPassword returns ErrPasswordTooShort or ErrPasswordTooLong when
// password breaks the rule.
func CheckNewPassword(password string) error {
	switch n := PasswordLength(password); {
	case n < MinPasswordLength:
		return ErrPasswordTooShort
	case n > MaxPasswordLength:
		return ErrPasswordTooLong
	}
	return nil
}

// cost is the cost of new hashes: PasswordIterations, lower only in tests
// (UseTestCost).
var cost atomic.Int64

func init() { cost.Store(PasswordIterations) }

// UseTestCost lowers the cost of new hashes to 1,000 rounds so tests that
// sign in many times run fast. It panics outside a test binary.
func UseTestCost() {
	if !testing.Testing() {
		panic("auth: UseTestCost outside a test")
	}
	cost.Store(1000)
}

// spent counts the rounds this process did for passwords.
var spent atomic.Int64

// SpentRounds is how many rounds the process did for passwords so far: what a
// check costs, however busy the machine is (tests).
func SpentRounds() int64 { return spent.Load() }

// derive does the work of a password hash.
func derive(password string, salt []byte, iterations, length int) ([]byte, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, length)
	if err == nil {
		spent.Add(int64(iterations))
	}
	return key, err
}

// HashPassword makes the stored form of a password at
// PasswordIterations.
func HashPassword(password string) (string, error) {
	return HashPasswordFrom(rand.Reader, int(cost.Load()), password)
}

// HashPasswordFrom is HashPassword with the salt from random and the given
// cost. Tests pass a lower cost; NeedsRehash reports such a hash.
func HashPasswordFrom(random io.Reader, iterations int, password string) (string, error) {
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(random, salt); err != nil {
		return "", fmt.Errorf("auth: make a salt: %w", err)
	}
	key, err := derive(password, salt, iterations, keyLength)
	if err != nil {
		return "", fmt.Errorf("auth: hash the password: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s", hashScheme, iterations, hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

// VerifyPassword reports whether password fits the stored hash. The
// comparison takes the same time wherever the two differ. Any other stored
// form (an empty one, bcrypt, text) never fits.
func VerifyPassword(stored, password string) bool {
	iterations, salt, want, ok := parseHash(stored)
	if !ok {
		return false
	}
	got, err := derive(password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(want, got) == 1
}

// SpendPasswordTime does the work of one password check at the current
// cost and throws it away. A sign-in for an unknown account calls it, so
// it is not told apart by its time.
func SpendPasswordTime(password string) {
	salt := []byte(strings.Repeat("x", saltLength))
	_, _ = derive(password, salt, int(cost.Load()), keyLength)
}

// NeedsRehash reports a stored hash made with fewer iterations than new
// hashes get, or one that does not read.
func NeedsRehash(stored string) bool {
	iterations, _, _, ok := parseHash(stored)
	return !ok || iterations < int(cost.Load())
}

func parseHash(stored string) (iterations int, salt, key []byte, ok bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return 0, nil, nil, false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 || iterations > maxIterations {
		return 0, nil, nil, false
	}
	if salt, err = hex.DecodeString(parts[2]); err != nil || len(salt) == 0 {
		return 0, nil, nil, false
	}
	if key, err = hex.DecodeString(parts[3]); err != nil || len(key) == 0 {
		return 0, nil, nil, false
	}
	return iterations, salt, key, true
}

// RandomPassword is a password of n letters and digits from an alphabet
// without look-alikes, for the reset-password command.
func RandomPassword(n int) (string, error) {
	return randomText(n, "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789")
}

// randomText is n characters drawn evenly from alphabet.
func randomText(n int, alphabet string) (string, error) {
	out := make([]byte, n)
	limit := 256 - 256%len(alphabet)
	buf := make([]byte, 1)
	for i := 0; i < n; {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		if int(buf[0]) >= limit {
			continue
		}
		out[i] = alphabet[int(buf[0])%len(alphabet)]
		i++
	}
	return string(out), nil
}

// RandomText is n characters drawn evenly from alphabet (at most 256
// characters long), for tokens and ids.
func RandomText(n int, alphabet string) (string, error) {
	return randomText(n, alphabet)
}

// HashToken is the hex SHA-256 of a random token, the form a session, an
// API token, a challenge or a password link is looked up by. The tokens
// are random, so a plain hash is enough.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewToken is a random token of 32 bytes as 64 hex characters.
func NewToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}
