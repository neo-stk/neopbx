package sms

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
)

// SevenAPI is seven's address for sending.
const SevenAPI = "https://gateway.seven.io/api/sms"

// SevenWindow is how old a webhook's timestamp may be (seven's own rule).
const SevenWindow = 30 * time.Second

// NonceStore remembers the nonces of signed webhooks.
type NonceStore interface {
	Seen(ctx context.Context, nonce string) (bool, error)
}

// Seven is the provider seven.io, from its public documentation:
//
//   - sending: POST https://gateway.seven.io/api/sms with the header
//     X-Api-Key and the form fields to, text, from and foreign_id; with
//     "Accept: application/json" it answers {"success": "100",
//     "messages": [{"id": "...", "success": true, "error": null}]}, where
//     "100" is accepted and every other code a refusal;
//   - webhooks: JSON {"webhook_event": "sms_mo" | "dlr", "data": {...}}.
//     sms_mo carries data.id, data.sender, data.system (the number it was
//     sent to), data.text, data.time; dlr carries data.msg_id and
//     data.status (DELIVERED, NOTDELIVERED, BUFFERED, TRANSMITTED,
//     ACCEPTED, EXPIRED, REJECTED, FAILED);
//   - the signature: X-Signature is the lowercase hex HMAC-SHA256, with
//     the signing key, of X-Timestamp, X-Nonce, the method, the full
//     address and the hex MD5 of the body, each on its own line. The
//     timestamp may be 30 seconds old and a nonce counts once.
type Seven struct {
	APIKey     string
	SigningKey string
	URL        string
	Client     *http.Client
	Now        func() time.Time
	Nonces     NonceStore
}

// Name is "seven".
func (p *Seven) Name() string { return ProviderSeven }

type sevenAnswer struct {
	Success  json.RawMessage `json:"success"`
	Messages []struct {
		ID        json.RawMessage `json:"id"`
		Success   bool            `json:"success"`
		Error     *string         `json:"error"`
		ErrorText *string         `json:"error_text"`
	} `json:"messages"`
}

// codeOf reads a code seven writes as a string or a number.
func codeOf(raw json.RawMessage) string {
	s := strings.Trim(string(raw), `" `)
	return s
}

// sevenPermanent are seven's codes a retry does not fix: a refused
// sender or number, a refused text, a blocked or unsubscribed recipient,
// a key without rights, a text it sent to that number in the last three
// minutes already.
var sevenPermanent = map[string]bool{"201": true, "202": true, "301": true, "305": true, "401": true,
	"402": true, "403": true, "407001": true, "407002": true, "407003": true, "407004": true, "407005": true,
	"900": true, "901": true, "902": true, "903": true}

// sevenUnclear is seven's code for an error during sending. It does not say
// that nothing went out.
const sevenUnclear = "600"

// sevenRefusal is the error of a code that is not "100".
func sevenRefusal(code string) error {
	err := fmt.Errorf("seven: code %s", cutText(code, 60))
	switch {
	case sevenPermanent[code]:
		return channel.Permanent(err)
	case code == sevenUnclear:
		return channel.Unknown(err)
	}
	return err
}

// Send posts one SMS to seven. Once the request is on its way, only an
// answer of seven's says that nobody got the text.
func (p *Seven) Send(ctx context.Context, from, to, text string) (string, error) {
	form := url.Values{}
	form.Set("to", strings.TrimPrefix(to, "+"))
	form.Set("text", text)
	if from != "" {
		form.Set("from", strings.TrimPrefix(from, "+"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Api-Key", p.APIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "NeoPBX")
	var onItsWay atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{WroteHeaders: func() { onItsWay.Store(true) }}))
	resp, err := p.Client.Do(req)
	if err != nil {
		if onItsWay.Load() {
			return "", channel.Unknown(err)
		}
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", channel.Permanent(fmt.Errorf("seven: HTTP %d", resp.StatusCode))
	case resp.StatusCode >= 500 && resp.StatusCode != http.StatusServiceUnavailable:
		return "", channel.Unknown(fmt.Errorf("seven: HTTP %d", resp.StatusCode))
	case resp.StatusCode >= 300:
		return "", fmt.Errorf("seven: HTTP %d", resp.StatusCode)
	case err != nil:
		return "", channel.Unknown(err)
	}
	var a sevenAnswer
	code := strings.TrimSpace(string(body))
	// Without JSON seven answers the bare code, which reads as JSON too
	if json.Unmarshal(body, &a) == nil {
		code = codeOf(a.Success)
	}
	if _, err := strconv.Atoi(code); err != nil {
		return "", channel.Unknown(fmt.Errorf("seven: answer %q", cutText(string(body), 60)))
	}
	if code != "100" {
		return "", sevenRefusal(code)
	}
	if len(a.Messages) == 0 {
		// Accepted all the same: delivery reports just find no message
		return "", nil
	}
	m := a.Messages[0]
	if !m.Success {
		reason := "refused"
		if m.Error != nil {
			reason = *m.Error
		}
		return "", channel.Permanent(fmt.Errorf("seven: %s", reason))
	}
	return codeOf(m.ID), nil
}

func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// SevenSignature is the signature seven puts on a request.
func SevenSignature(key, timestamp, nonce, method, address string, body []byte) string {
	sum := md5.Sum(body)
	msg := strings.Join([]string{timestamp, nonce, method, address, hex.EncodeToString(sum[:])}, "\n")
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

type sevenWebhook struct {
	Event string          `json:"webhook_event"`
	Data  json.RawMessage `json:"data"`
}

type sevenInbound struct {
	ID     json.RawMessage `json:"id"`
	Sender string          `json:"sender"`
	System string          `json:"system"`
	Text   string          `json:"text"`
	Time   json.RawMessage `json:"time"`
}

type sevenReport struct {
	MsgID     json.RawMessage `json:"msg_id"`
	Status    string          `json:"status"`
	Timestamp json.RawMessage `json:"timestamp"`
}

// sevenStates turns seven's report into a delivery state; the states in
// between leave the message at sent.
var sevenStates = map[string]channel.State{
	"DELIVERED": channel.Delivered, "NOTDELIVERED": channel.Failed, "EXPIRED": channel.Failed,
	"REJECTED": channel.Failed, "FAILED": channel.Failed,
	"TRANSMITTED": channel.Sent, "ACCEPTED": channel.Sent, "BUFFERED": channel.Sent,
}

func unixOf(raw json.RawMessage, now time.Time) time.Time {
	f, err := strconv.ParseFloat(codeOf(raw), 64)
	if err != nil || f <= 0 {
		return now
	}
	return time.Unix(int64(f), 0).UTC()
}

// Webhook checks the signature (when a signing key is set, which the
// console asks for) and reads the event.
func (p *Seven) Webhook(r *http.Request, address string, body []byte) ([]Event, error) {
	now := p.Now()
	if p.SigningKey != "" {
		sig, ts, nonce := r.Header.Get("X-Signature"), r.Header.Get("X-Timestamp"), r.Header.Get("X-Nonce")
		if sig == "" || ts == "" || nonce == "" || len(nonce) > 128 {
			return nil, ErrSignature
		}
		sec, err := strconv.ParseInt(ts, 10, 64)
		if err != nil {
			return nil, ErrSignature
		}
		at := time.Unix(sec, 0)
		if now.Sub(at) > SevenWindow || at.Sub(now) > SevenWindow {
			return nil, ErrSignature
		}
		want := SevenSignature(p.SigningKey, ts, nonce, r.Method, address, body)
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(want)) != 1 {
			return nil, ErrSignature
		}
		if p.Nonces != nil {
			seen, err := p.Nonces.Seen(r.Context(), nonce)
			if err != nil {
				return nil, err
			}
			if seen {
				return nil, ErrReplay
			}
		}
	}
	var w sevenWebhook
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, err
	}
	switch w.Event {
	case "sms_mo":
		var d sevenInbound
		if err := json.Unmarshal(w.Data, &d); err != nil {
			return nil, err
		}
		return []Event{{Inbound: &channel.Inbound{Channel: Name, To: d.System, From: channel.Identity{Channel: Name, Address: d.Sender},
			Text: d.Text, ProviderID: codeOf(d.ID), At: unixOf(d.Time, now)}}}, nil
	case "dlr":
		var d sevenReport
		if err := json.Unmarshal(w.Data, &d); err != nil {
			return nil, err
		}
		state, ok := sevenStates[strings.ToUpper(d.Status)]
		if !ok {
			return nil, nil
		}
		reason := ""
		if state == channel.Failed {
			reason = strings.ToLower(d.Status)
		}
		return []Event{{Status: &channel.Status{Channel: Name, ProviderID: codeOf(d.MsgID), State: state, Reason: reason,
			At: unixOf(d.Timestamp, now)}}}, nil
	}
	// Other events (RCS, voice) are not for this channel.
	return nil, nil
}
