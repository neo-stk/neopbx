package relay_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/relay"
	"github.com/neodeskapp/neopbx/relay/protocol"
	"github.com/neodeskapp/neopbx/relay/pushfake"
)

// sender signs wakes for one registered server and sends them from one
// address, as the reverse proxy in front of the relay would report it.
type sender struct {
	t     *testing.T
	h     http.Handler
	cred  protocol.Credential
	from  string
	epoch string
}

// do runs one request through the relay as if it came from the trusted proxy.
func do(t *testing.T, h http.Handler, req *http.Request) *http.Response {
	t.Helper()
	req.RemoteAddr = "127.0.0.1:40000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func register(t *testing.T, h http.Handler, from string) (protocol.Credential, int) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, protocol.RegisterPath, nil)
	req.Header.Set("X-Forwarded-For", from)
	resp := do(t, h, req)
	var cred protocol.Credential
	if resp.StatusCode == http.StatusCreated {
		if err := protocol.Decode(resp.Body, &cred); err != nil {
			t.Fatal(err)
		}
	}
	return cred, resp.StatusCode
}

func (s *sender) wake(kind protocol.Kind, now time.Time) protocol.Result {
	s.t.Helper()
	platform := protocol.Android
	w := protocol.Wake{Token: strings.Repeat("c", 64), Platform: platform, Kind: kind, Handle: protocol.Handle()}
	body, _ := json.Marshal(w)
	for range 2 {
		stamp, nonce := now.UTC().Format(protocol.TimestampFormat), protocol.Handle()
		req := httptest.NewRequestWithContext(s.t.Context(), http.MethodPost, protocol.WakePath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", s.from)
		req.Header.Set("X-Neopbx-Server", s.cred.ServerID)
		req.Header.Set("X-Neopbx-Timestamp", stamp)
		req.Header.Set("X-Neopbx-Nonce", nonce)
		req.Header.Set("X-Neopbx-Epoch", s.epoch)
		req.Header.Set("X-Neopbx-Signature", protocol.Signature(s.cred.Key, s.cred.ServerID, stamp, nonce, s.epoch, body))
		resp := do(s.t, s.h, req)
		var answer protocol.Answer
		if err := protocol.Decode(resp.Body, &answer); err != nil {
			s.t.Fatal(err)
		}
		if answer.Result == protocol.StaleEpoch {
			s.epoch = answer.Epoch
			continue
		}
		return answer.Result
	}
	return protocol.StaleEpoch
}

// A party with addresses in many networks registers as many server ids as the
// relay lets it and sends call and chat wakes as fast as it can. An honest
// phone system on its own address sends an incoming call wake every half
// second, always after the flood in the same instant. Every one must arrive.
func TestFloodingPartyCannotTakeHonestCallWakes(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fake, fcm := pushfake.Google(t, clock)
	svc, err := relay.New(relay.Options{
		MasterKey:      make([]byte, 32),
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		FCM:            fcm,
		Now:            clock,
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()

	honestCred, code := register(t, h, "192.0.2.10")
	if code != http.StatusCreated {
		t.Fatalf("honest registration: HTTP %d", code)
	}
	honest := &sender{t: t, h: h, cred: honestCred, from: "192.0.2.10"}

	var flood []*sender
	for network := range 12 {
		from := fmt.Sprintf("198.18.%d.1", network)
		for {
			cred, code := register(t, h, from)
			if code != http.StatusCreated {
				break
			}
			flood = append(flood, &sender{t: t, h: h, cred: cred, from: from})
		}
	}
	if len(flood) < 24 {
		t.Fatalf("flooding party registered only %d ids", len(flood))
	}

	floodSent, floodLimited := 0, 0
	var missed []string
	step := 250 * time.Millisecond
	for i := range 64 {
		for n, s := range flood {
			for k := range 4 {
				kind := protocol.IncomingCall
				if (n+k)%2 == 1 {
					kind = protocol.Message
				}
				switch s.wake(kind, now) {
				case protocol.Sent:
					floodSent++
				case protocol.Limited:
					floodLimited++
				}
			}
		}
		if i%2 == 0 {
			if res := honest.wake(protocol.IncomingCall, now); res != protocol.Sent {
				missed = append(missed, fmt.Sprintf("%s at %s", res, now.Format(time.TimeOnly)))
			}
		}
		now = now.Add(step)
	}
	if len(missed) > 0 {
		t.Fatalf("honest call wakes refused while the flood ran (%d of 32): %v", len(missed), missed)
	}
	if floodLimited == 0 {
		t.Fatal("the flood was never limited")
	}
	// The flood may use the capacity nobody else needs, but no more than the
	// relay's whole budget over the run.
	if budget := 600 + int(16*time.Second/time.Second)*300; floodSent > budget {
		t.Fatalf("flood delivered %d wakes, more than the relay's budget of %d", floodSent, budget)
	}
	if got := len(fake.Requests()); got != floodSent+32 {
		t.Fatalf("provider got %d wakes, want %d", got, floodSent+32)
	}
}

// New phone systems of many addresses register as fast as the relay lets
// them: 1000 IPv6 /64 of one /48, 3000 /48 of one /32 and one address in each
// of 200 IPv4 networks. Meanwhile a phone system in a network of its own, IPv4
// or IPv6, registers every ten seconds and gets its id each time.
func TestRegistrationsAreSharedByNetwork(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	svc, err := relay.New(relay.Options{
		MasterKey:      make([]byte, 32),
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Now:            func() time.Time { return now },
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := svc.Handler()
	var many []string
	for i := range 1000 {
		many = append(many, fmt.Sprintf("2001:db8:1:%x::1", i))
	}
	for i := range 3000 {
		many = append(many, fmt.Sprintf("2001:db9:%x::1", i))
	}
	for i := range 200 {
		many = append(many, fmt.Sprintf("198.18.%d.1", i))
	}
	registered := 0
	for second := 0; second < 60; second += 2 {
		for _, from := range many {
			for range 5 {
				if _, code := register(t, h, from); code != http.StatusCreated {
					break
				}
				registered++
			}
		}
		if second%10 == 0 {
			for _, from := range []string{fmt.Sprintf("192.0.%d.10", second), fmt.Sprintf("2001:dba:%x::1", second)} {
				if _, code := register(t, h, from); code != http.StatusCreated {
					t.Errorf("second %d: a phone system of another network got HTTP %d", second, code)
				}
			}
		}
		now = now.Add(2 * time.Second)
	}
	if registered == 0 || registered > 3600+60*20 {
		t.Errorf("the relay gave %d ids in a minute, want at most its budget", registered)
	}
}
