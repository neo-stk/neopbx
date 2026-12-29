package widget

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Challenger is the seam for what a visitor's browser must do before the
// server opens a session or takes an offline message: a CAPTCHA, a
// proof of work, anything that costs a script more than a person.
//
// The built-in one is ProofOfWork. Google's reCAPTCHA (inventory INT-11)
// is not built in: it loads Google's script into the company's page and
// sends the visitor's address and browser data to Google, which a
// company in the EU must ask the visitor about first, and it needs an
// account at Google. A server that wants it or another service (hCaptcha,
// Friendly Captcha, a self-hosted one) adds a Challenger with the
// service's check; the widget then shows the service's challenge in place
// of the proof of work.
type Challenger interface {
	// Kind is the name the widget's configuration carries
	// ("proof_of_work").
	Kind() string
	// Issue makes a challenge for one widget.
	Issue(widgetID int64) (Challenge, error)
	// Verify checks the answer to a challenge of the widget. Each
	// challenge counts once.
	Verify(widgetID int64, token, answer string) error
}

// Challenge is what the browser gets: the kind, an opaque token, and for
// the proof of work the number of leading zero bits the hash must have.
type Challenge struct {
	Kind      string    `json:"kind"`
	Token     string    `json:"token"`
	Bits      int       `json:"bits"`
	ExpiresAt time.Time `json:"-"`
}

// ProofOfWork is the built-in Challenger: the browser must find a number
// n such that SHA-256 of "<token>:<n>" starts with Bits zero bits. With 18
// bits a browser needs about a quarter of a million hashes, well under a
// second in the widget's own hash function; a script that wants a
// thousand sessions must do the same work a thousand times, on top of the
// limits per address. The token is signed with a key of the process, so
// the server keeps no state until an answer comes; each answered token
// is remembered until it expires, so it counts once.
type ProofOfWork struct {
	Bits int
	TTL  time.Duration
	Now  func() time.Time

	key  []byte
	mu   sync.Mutex
	used map[string]time.Time
	// swept is when the expired tokens last left used
	swept time.Time
}

// DefaultPoWBits is the work of the built-in challenge.
const DefaultPoWBits = 18

// NewProofOfWork returns the built-in challenge with a fresh key.
func NewProofOfWork(bits int) *ProofOfWork {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(err)
	}
	return &ProofOfWork{Bits: bits, TTL: 10 * time.Minute, Now: time.Now, key: key, used: map[string]time.Time{}}
}

// Kind is "proof_of_work".
func (p *ProofOfWork) Kind() string { return ChallengeProofOfWork }

func (p *ProofOfWork) sign(payload string) string {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Issue makes a token "<widget>.<expiry>.<bits>.<nonce>.<mac>".
func (p *ProofOfWork) Issue(widgetID int64) (Challenge, error) { return p.IssueHarder(widgetID, 0) }

// IssueHarder is Issue with extra bits: each doubles the work.
func (p *ProofOfWork) IssueHarder(widgetID int64, extra int) (Challenge, error) {
	if extra < 0 {
		extra = 0
	}
	bits := p.Bits + extra
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return Challenge{}, err
	}
	exp := p.Now().Add(p.TTL).UTC().Truncate(time.Second)
	payload := strconv.FormatInt(widgetID, 10) + "." + strconv.FormatInt(exp.Unix(), 10) + "." + strconv.Itoa(bits) + "." +
		base64.RawURLEncoding.EncodeToString(nonce)
	return Challenge{Kind: ChallengeProofOfWork, Token: payload + "." + p.sign(payload), Bits: bits, ExpiresAt: exp}, nil
}

// Verify checks the signature, the widget, the expiry, that the token was
// not answered before, and the work.
func (p *ProofOfWork) Verify(widgetID int64, token, answer string) error {
	return p.VerifyHarder(widgetID, token, answer, 0)
}

// VerifyHarder is Verify, and refuses a token issued with fewer than
// extra bits on top of Bits.
func (p *ProofOfWork) VerifyHarder(widgetID int64, token, answer string, extra int) error {
	if len(token) > 200 || len(answer) == 0 || len(answer) > 20 {
		return ErrChallengeFailed
	}
	for _, r := range answer {
		if r < '0' || r > '9' {
			return ErrChallengeFailed
		}
	}
	i := strings.LastIndexByte(token, '.')
	if i < 0 {
		return ErrChallengeFailed
	}
	payload, mac := token[:i], token[i+1:]
	if !hmac.Equal([]byte(mac), []byte(p.sign(payload))) {
		return ErrChallengeFailed
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 4 || parts[0] != strconv.FormatInt(widgetID, 10) {
		return ErrChallengeFailed
	}
	exp, err1 := strconv.ParseInt(parts[1], 10, 64)
	bits, err2 := strconv.Atoi(parts[2])
	now := p.Now()
	if err1 != nil || err2 != nil || now.Unix() > exp || bits < p.Bits+max(extra, 0) || bits > 40 {
		return ErrChallengeFailed
	}
	if !LeadingZeroBits(sha256.Sum256([]byte(token+":"+answer)), bits) {
		return ErrChallengeFailed
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, seen := p.used[parts[3]]; seen {
		return ErrChallengeFailed
	}
	// Expired tokens leave at most once a minute
	if len(p.used) > 50000 && now.Sub(p.swept) >= time.Minute {
		p.swept = now
		for k, t := range p.used {
			if now.After(t) {
				delete(p.used, k)
			}
		}
	}
	p.used[parts[3]] = time.Unix(exp, 0)
	return nil
}

// LeadingZeroBits reports whether a hash starts with at least bits zero
// bits.
func LeadingZeroBits(sum [32]byte, bits int) bool {
	if bits <= 0 {
		return true
	}
	if bits > 64 {
		return false
	}
	v := binary.BigEndian.Uint64(sum[:8])
	return v>>(64-bits) == 0
}

// SolveProofOfWork finds an answer to a token, for tests and the command
// line's tools.
func SolveProofOfWork(token string, bits int) string {
	for n := 0; ; n++ {
		s := strconv.Itoa(n)
		if LeadingZeroBits(sha256.Sum256([]byte(token+":"+s)), bits) {
			return s
		}
	}
}

// noChallenge is the Challenger of a widget whose challenge is off.
type noChallenge struct{}

func (noChallenge) Kind() string { return ChallengeOff }
func (noChallenge) Issue(int64) (Challenge, error) {
	return Challenge{Kind: ChallengeOff}, nil
}
func (noChallenge) Verify(int64, string, string) error { return nil }
