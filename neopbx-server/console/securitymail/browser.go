package securitymail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A sign-in from a browser the account has not used before mails the
// person. The browser is known by a random value in a long-lived cookie
// that the server sets at every sign-in; the store keeps its SHA-256 per
// account (known_browsers). A new address alone sends nothing: addresses
// of phones and home connections change all the time, so such mails
// would teach people to ignore them.

// BrowserCookie is the cookie's name.
const BrowserCookie = "neopbx_browser"

// browserCookieLife is how long the browser keeps the cookie: the longest
// browsers allow.
const browserCookieLife = 400 * 24 * time.Hour

var browserValue = regexp.MustCompile(`^[0-9a-f]{32}$`)

// NoteBrowser records the browser of a finished sign-in, sets its cookie
// and queues the notice when the browser is new to an account that signed
// in before. firstSignIn is true when the account never signed in before
// this one. Failures change nothing about the sign-in.
func (s *Sender) NoteBrowser(ctx context.Context, w http.ResponseWriter, r *http.Request, db *store.DB, a authn.Account,
	firstSignIn bool, secure bool, ip, baseURL string, now time.Time) {
	value := ""
	if c, err := r.Cookie(BrowserCookie); err == nil && browserValue.MatchString(c.Value) {
		value = c.Value
	} else {
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			return
		}
		value = hex.EncodeToString(raw)
	}
	http.SetCookie(w, &http.Cookie{Name: BrowserCookie, Value: value, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(browserCookieLife.Seconds())})
	sum := sha256.Sum256([]byte(value))
	hash := hex.EncodeToString(sum[:])
	err := db.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE known_browsers SET last_seen_at = ? WHERE account_id = ? AND browser_hash = ?`,
			store.TimeValue(now), a.ID, hash)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO known_browsers (account_id, browser_hash, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (account_id, browser_hash) DO NOTHING`, a.ID, hash, store.TimeValue(now), store.TimeValue(now)); err != nil {
			return err
		}
		if firstSignIn {
			return nil
		}
		_, err = s.Queue(ctx, tx, Notice{Kind: KindNewSignIn, Account: a, BaseURL: baseURL, IP: ip,
			Browser: BrowserName(r.UserAgent()), At: now})
		return err
	})
	if err == nil {
		s.Wake()
	}
}

// BrowserName is "Firefox, Windows", or what of it the user agent tells.
// The two names are the same in every language.
func BrowserName(ua string) string {
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"), strings.Contains(ua, "EdgA/"), strings.Contains(ua, "EdgiOS/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	system := ""
	switch {
	case strings.Contains(ua, "Android"):
		system = "Android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		system = "iOS"
	case strings.Contains(ua, "Windows"):
		system = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		system = "macOS"
	case strings.Contains(ua, "Linux"):
		system = "Linux"
	}
	switch {
	case browser != "" && system != "":
		return browser + ", " + system
	case browser != "":
		return browser
	}
	return system
}
