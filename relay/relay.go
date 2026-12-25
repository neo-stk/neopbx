// Package relay handles mobile wakes without call or message content.
package relay

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/relay/protocol"
)

const (
	pastWindow   = 30 * time.Second
	futureWindow = 5 * time.Second
)

type Options struct {
	MasterKey       []byte
	RegistrationKey string
	TrustedProxies  []netip.Prefix
	Limits          Limits
	APNS            Delivery
	FCM             Delivery
	Now             func() time.Time
	Log             *slog.Logger
}

type Service struct {
	o              Options
	epoch          string
	registerIP     limiter
	registerGlobal *registrations
	wakes          *admission
	nonces         nonceSet
	inFlight       chan struct{}
	metrics        metrics
}

func New(o Options) (*Service, error) {
	if len(o.MasterKey) != 32 {
		return nil, errors.New("relay requires a 32-byte master key")
	}
	o.MasterKey = bytes.Clone(o.MasterKey)
	o.TrustedProxies = slices.Clone(o.TrustedProxies)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	o.Limits = o.Limits.withDefaults()
	wakes := newAdmission(o.Limits)
	// Every admitted wake can hold a nonce until its timestamp leaves the window.
	nonces := int(wakes.globalCap+o.Limits.WakesPerSecond*(pastWindow+futureWindow).Seconds()) + 1024
	return &Service{o: o, epoch: protocol.Handle(), inFlight: make(chan struct{}, inFlightCalls),
		registerIP:     limiter{burst: 5, perSecond: o.Limits.SourceRegistrationsPerHour / 3600, capacity: mapCapacity},
		registerGlobal: newRegistrations(),
		wakes:          wakes,
		nonces:         nonceSet{capacity: nonces},
	}, nil
}

func (s *Service) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", s.health)
	m.HandleFunc("GET /metrics", s.metrics.serve)
	m.HandleFunc("POST "+protocol.RegisterPath, s.register)
	m.HandleFunc("POST "+protocol.WakePath, s.wake)
	return m
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) health(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{"status": "ok", "ios_voip": s.o.APNS != nil, "ios_alert": s.o.APNS != nil, "android": s.o.FCM != nil})
}

func (s *Service) key(id string) string {
	mac := hmac.New(sha256.New, s.o.MasterKey)
	mac.Write([]byte("neopbx relay v1\n" + id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// sourceAddress is the address the trusted proxy walk gives: an IPv4 address
// or the IPv6 /64 it is in.
func (s *Service) sourceAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	from := addr.Unmap()
	if len(s.o.TrustedProxies) > 0 {
		forwarded := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(forwarded) - 1; i >= 0; i-- {
			if !slices.ContainsFunc(s.o.TrustedProxies, func(prefix netip.Prefix) bool { return prefix.Contains(from) }) {
				break
			}
			hop, err := netip.ParseAddr(strings.TrimSpace(forwarded[i]))
			if err != nil || hop.Zone() != "" {
				break
			}
			from = hop.Unmap()
		}
	}
	if from.Is6() {
		return netip.PrefixFrom(from, 64).Masked().String()
	}
	return from.String()
}

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	now := s.o.Now()
	if r.ContentLength != 0 || r.URL.RawQuery != "" {
		s.reject(w, "register", http.StatusBadRequest, protocol.Invalid)
		return
	}
	ip := s.sourceAddress(r)
	if !s.registerIP.allow(ip, now) {
		s.reject(w, "register", http.StatusTooManyRequests, protocol.Limited)
		return
	}
	if s.o.RegistrationKey != "" {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		want := sha256.Sum256([]byte("Bearer " + s.o.RegistrationKey))
		if !hmac.Equal(got[:], want[:]) {
			s.reject(w, "register", http.StatusUnauthorized, protocol.Unauthorized)
			return
		}
	}
	if !s.registerGlobal.admit(ip, now) {
		s.reject(w, "register", http.StatusTooManyRequests, protocol.Limited)
		return
	}
	id := protocol.Handle()
	s.metrics.count("register", "registered")
	reply(w, http.StatusCreated, protocol.Credential{ServerID: id, Key: s.key(id)})
}

func (s *Service) reject(w http.ResponseWriter, route string, status int, result protocol.Result) {
	s.metrics.count(route, string(result))
	reply(w, status, protocol.Answer{Result: result})
}

func (s *Service) wake(w http.ResponseWriter, r *http.Request) {
	now := s.o.Now()
	if r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
		s.reject(w, "wake", http.StatusBadRequest, protocol.Invalid)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxBodyBytes))
	if err != nil {
		s.reject(w, "wake", http.StatusBadRequest, protocol.Invalid)
		return
	}
	server, stamp, nonce, epoch := r.Header.Get("X-Neopbx-Server"), r.Header.Get("X-Neopbx-Timestamp"), r.Header.Get("X-Neopbx-Nonce"), r.Header.Get("X-Neopbx-Epoch")
	at, err := time.Parse(protocol.TimestampFormat, stamp)
	if err != nil || at.Format(protocol.TimestampFormat) != stamp || at.Before(now.Add(-pastWindow)) || at.After(now.Add(futureWindow)) ||
		!protocol.ValidHandle(server) || !protocol.ValidHandle(nonce) || (epoch != "" && !protocol.ValidHandle(epoch)) ||
		!hmac.Equal([]byte(r.Header.Get("X-Neopbx-Signature")), []byte(protocol.Signature(s.key(server), server, stamp, nonce, epoch, body))) {
		s.reject(w, "wake", http.StatusUnauthorized, protocol.Unauthorized)
		return
	}
	var wake protocol.Wake
	if protocol.Decode(bytes.NewReader(body), &wake) != nil || !wake.Valid() {
		s.reject(w, "wake", http.StatusBadRequest, protocol.Invalid)
		return
	}
	source := s.sourceAddress(r)
	if !s.wakes.admit(source, server, isCall(wake.Kind), now) {
		s.reject(w, "wake", http.StatusTooManyRequests, protocol.Limited)
		return
	}
	if epoch != s.epoch {
		s.metrics.count("wake", string(protocol.StaleEpoch))
		reply(w, http.StatusConflict, protocol.Answer{Result: protocol.StaleEpoch, Epoch: s.epoch})
		return
	}
	if !s.nonces.add(nonceKey{server, nonce}, at.Add(pastWindow), now) {
		s.reject(w, "wake", http.StatusConflict, protocol.Unauthorized)
		return
	}
	result := s.deliver(w, r, wake, server)
	if result == protocol.Gone || result == protocol.Refused {
		s.wakes.charge(source, server, failedWakeCost, now)
	}
}

// Calls may fill every delivery slot. Other wakes leave a quarter for calls.
const (
	inFlightCalls  = 128
	inFlightOthers = 96
)

func (s *Service) deliver(w http.ResponseWriter, r *http.Request, wake protocol.Wake, server string) protocol.Result {
	start := time.Now()
	provider := s.o.APNS
	if wake.Platform == protocol.Android {
		provider = s.o.FCM
	}
	result := protocol.Limited
	if provider == nil {
		result = protocol.Off
	} else if isCall(wake.Kind) || len(s.inFlight) < inFlightOthers {
		select {
		case s.inFlight <- struct{}{}:
			defer func() { <-s.inFlight }()
			result = provider.Send(r.Context(), wake, server)
		default:
		}
	}
	status := http.StatusOK
	switch result {
	case protocol.Sent, protocol.Gone:
	case protocol.Off, protocol.Unavailable:
		status = http.StatusServiceUnavailable
	case protocol.Refused:
		status = http.StatusBadGateway
	case protocol.Limited:
		status = http.StatusTooManyRequests
	default:
		result, status = protocol.Unavailable, http.StatusServiceUnavailable
	}
	hash := sha256.Sum256([]byte(wake.Token))
	if result != protocol.Sent {
		s.o.Log.Warn("wake delivery", "platform", wake.Platform, "kind", wake.Kind, "result", result, "token_hash", fmt.Sprintf("%x", hash[:6]))
	}
	s.metrics.observe(wake.Platform, wake.Kind, result, time.Since(start))
	reply(w, status, protocol.Answer{Result: result})
	return result
}

type bucket struct {
	tokens float64
	at     time.Time
}

type limiter struct {
	mu        sync.Mutex
	clients   map[string]bucket
	cleaned   time.Time
	burst     float64
	perSecond float64
	capacity  int
}

func (l *limiter) sweep(now time.Time) {
	for k, b := range l.clients {
		if b.tokens+max(0, now.Sub(b.at).Seconds())*l.perSecond >= l.burst {
			delete(l.clients, k)
		}
	}
	l.cleaned = now
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients == nil {
		l.clients = make(map[string]bucket)
	}
	if now.Sub(l.cleaned) >= time.Minute {
		l.sweep(now)
	}
	b, exists := l.clients[key]
	if !exists {
		if len(l.clients) >= l.capacity {
			l.sweep(now)
		}
		if len(l.clients) >= l.capacity {
			// Drop the fullest entry of a sample so new senders are not locked out.
			var victim string
			best, seen := math.Inf(-1), 0
			for k, c := range l.clients {
				if t := c.refill(now, l.burst, l.perSecond).tokens; t > best {
					victim, best = k, t
				}
				if seen++; seen == evictSample {
					break
				}
			}
			delete(l.clients, victim)
		}
		b = bucket{tokens: l.burst, at: now}
	}
	if now.After(b.at) {
		b.tokens = min(l.burst, b.tokens+now.Sub(b.at).Seconds()*l.perSecond)
		b.at = now
	}
	allowed := b.tokens >= 1
	if allowed {
		b.tokens--
	}
	l.clients[key] = b
	return allowed
}

type nonceKey struct{ server, nonce string }

type nonceSet struct {
	mu       sync.Mutex
	values   map[nonceKey]time.Time
	cleaned  time.Time
	capacity int
}

func (s *nonceSet) sweep(now time.Time) {
	for k, deadline := range s.values {
		if now.After(deadline) {
			delete(s.values, k)
		}
	}
	s.cleaned = now
}

func (s *nonceSet) add(key nonceKey, expires, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = make(map[nonceKey]time.Time)
	}
	if now.Sub(s.cleaned) >= time.Second {
		s.sweep(now)
	}
	if _, ok := s.values[key]; ok {
		return false
	}
	if len(s.values) >= s.capacity {
		s.sweep(now)
		if len(s.values) >= s.capacity {
			return false
		}
	}
	s.values[key] = expires
	return true
}

type label struct {
	platform protocol.Platform
	kind     protocol.Kind
	result   protocol.Result
}
type sample struct {
	count   uint64
	seconds float64
}

type metrics struct {
	mu         sync.Mutex
	calls      map[[2]string]uint64
	deliveries map[label]sample
}

func (m *metrics) count(route, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls == nil {
		m.calls = make(map[[2]string]uint64)
	}
	m.calls[[2]string{route, result}]++
}

func (m *metrics) observe(p protocol.Platform, k protocol.Kind, r protocol.Result, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deliveries == nil {
		m.deliveries = make(map[label]sample)
	}
	l := label{p, k, r}
	s := m.deliveries[l]
	s.count++
	s.seconds += d.Seconds()
	m.deliveries[l] = s
}

func (m *metrics) serve(w http.ResponseWriter, _ *http.Request) {
	var b strings.Builder
	m.mu.Lock()
	b.WriteString("# TYPE neopbx_relay_admission_total counter\n")
	for k, n := range m.calls {
		fmt.Fprintf(&b, "neopbx_relay_admission_total{route=%q,result=%q} %d\n", k[0], k[1], n)
	}
	b.WriteString("# TYPE neopbx_relay_delivery_seconds summary\n")
	for k, s := range m.deliveries {
		labels := fmt.Sprintf("{platform=%q,kind=%q,result=%q}", k.platform, k.kind, k.result)
		fmt.Fprintf(&b, "neopbx_relay_delivery_seconds_count%s %d\nneopbx_relay_delivery_seconds_sum%s %g\n", labels, s.count, labels, s.seconds)
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = io.WriteString(w, b.String())
}
