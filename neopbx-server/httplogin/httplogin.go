// Package httplogin answers a device's request for a login: a door's camera, a
// printer.
package httplogin

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"
)

var (
	// ErrUnknown is a device that asks for a kind of login other than Digest
	// and Basic.
	ErrUnknown = errors.New("the device asks for a login the server does not know")
	// ErrUnread is a challenge that does not read.
	ErrUnread = errors.New("the device's challenge does not read")
)

// Answer is the Authorization header for a device's challenges (the values of
// WWW-Authenticate): Digest (RFC 7616, SHA-256 or MD5) when it offers it, else
// Basic.
func Answer(challenges []string, method, uri, user, password string) (string, error) {
	basic := false
	for _, algorithm := range []string{"SHA-256", "MD5"} {
		for _, c := range challenges {
			kind, rest, _ := strings.Cut(c, " ")
			if strings.EqualFold(kind, "Basic") {
				basic = true
			}
			if !strings.EqualFold(kind, "Digest") {
				continue
			}
			p := Parameters(rest)
			if a := p["algorithm"]; !strings.EqualFold(a, algorithm) && !(a == "" && algorithm == "MD5") {
				continue
			}
			return digest(p, algorithm, method, uri, user, password)
		}
	}
	if !basic {
		return "", ErrUnknown
	}
	req := http.Request{Header: http.Header{}}
	req.SetBasicAuth(user, password)
	return req.Header.Get("Authorization"), nil
}

func digest(p map[string]string, algorithm, method, uri, user, password string) (string, error) {
	sum := func(parts ...string) string {
		var h hash.Hash = md5.New() //nolint:gosec // the device chose it
		if algorithm == "SHA-256" {
			h = sha256.New()
		}
		_, _ = io.WriteString(h, strings.Join(parts, ":"))
		return hex.EncodeToString(h.Sum(nil))
	}
	for _, k := range []string{"realm", "nonce", "opaque"} {
		if strings.ContainsAny(p[k], "\"\\\r\n") {
			return "", ErrUnread
		}
	}
	a1, a2 := sum(user, p["realm"], password), sum(method, uri)
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	out := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", algorithm=%s`, quote.Replace(user), p["realm"], p["nonce"], uri, algorithm)
	if p["opaque"] != "" {
		out += fmt.Sprintf(`, opaque="%s"`, p["opaque"])
	}
	if p["qop"] == "" {
		return out + fmt.Sprintf(`, response="%s"`, sum(a1, p["nonce"], a2)), nil
	}
	auth := false
	for q := range strings.SplitSeq(p["qop"], ",") {
		auth = auth || strings.TrimSpace(q) == "auth"
	}
	if !auth {
		return "", ErrUnknown
	}
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	client := hex.EncodeToString(raw)
	return out + fmt.Sprintf(`, qop=auth, nc=00000001, cnonce="%s", response="%s"`, client, sum(a1, p["nonce"], "00000001", client, "auth", a2)), nil
}

// Parameters reads name=value pairs, quoted or not.
func Parameters(s string) map[string]string {
	out := map[string]string{}
	for s = strings.TrimLeft(s, " ,"); s != ""; s = strings.TrimLeft(s, " ,") {
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		var value string
		if strings.HasPrefix(rest, `"`) {
			value, s, _ = strings.Cut(rest[1:], `"`)
		} else {
			value, s, _ = strings.Cut(rest, ",")
		}
		out[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(value)
	}
	return out
}
