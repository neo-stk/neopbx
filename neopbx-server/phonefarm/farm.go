package phonefarm

import (
	"context"
	"crypto/tls"
	"sync"
	"testing"
	"time"
)

// Farm creates the phones of one test and cleans them up when the test
// ends. When the test fails, it writes each phone's log (SIP trace and
// events) to the test output.
type Farm struct {
	t               testing.TB
	base            Config
	wait            time.Duration
	omitFailureLogs bool

	mu     sync.Mutex
	phones []*Phone
}

// Option sets defaults for every phone of a farm.
type Option func(*Farm)

func WithFailureLogs(enabled bool) Option {
	return func(farm *Farm) { farm.omitFailureLogs = !enabled }
}

// WithRegistrar sets the registrar (host:port) every phone registers with
// and sends its calls through.
func WithRegistrar(addr string) Option { return func(f *Farm) { f.base.Registrar = addr } }

// WithDomain sets the domain of the phones' addresses of record.
func WithDomain(domain string) Option { return func(f *Farm) { f.base.Domain = domain } }

// WithIP sets the address the phones bind to and announce.
func WithIP(ip string) Option { return func(f *Farm) { f.base.IP = ip } }

// WithTransport sets the SIP transport of every phone.
func WithTransport(t Transport) Option { return func(f *Farm) { f.base.Transport = t } }

// WithTLSConfig sets the TLS configuration of every phone.
func WithTLSConfig(c *tls.Config) Option { return func(f *Farm) { f.base.TLSConfig = c } }

// WithStableWindow sets how long audio conditions must hold.
func WithStableWindow(d time.Duration) Option { return func(f *Farm) { f.base.StableWindow = d } }

// WithTimeout sets how long the contexts from Context last. The default is
// 10 seconds.
func WithTimeout(d time.Duration) Option { return func(f *Farm) { f.wait = d } }

// New returns a farm for the test t.
func New(t testing.TB, opts ...Option) *Farm {
	t.Helper()
	f := &Farm{t: t, wait: 10 * time.Second}
	for _, o := range opts {
		o(f)
	}
	t.Cleanup(f.cleanup)
	return f
}

// PhoneOption changes the configuration of one phone.
type PhoneOption func(*Config)

// Password sets the phone's digest password.
func Password(pw string) PhoneOption { return func(c *Config) { c.Password = pw } }

// AuthUser sets the phone's digest user name.
func AuthUser(u string) PhoneOption { return func(c *Config) { c.AuthUser = u } }

// DisplayName sets the phone's display name.
func DisplayName(n string) PhoneOption { return func(c *Config) { c.DisplayName = n } }

// Codecs sets the codecs the phone offers, best first.
func Codecs(cs ...Codec) PhoneOption { return func(c *Config) { c.Codecs = cs } }

// Tone sets the phone's tone instead of the next one from the table.
func Tone(hz float64) PhoneOption { return func(c *Config) { c.Tone = hz } }

// SendsDTMF sets how the phone sends DTMF.
func SendsDTMF(m DTMFMode) PhoneOption { return func(c *Config) { c.DTMF = m } }

// UsesTransport sets the phone's SIP transport.
func UsesTransport(t Transport) PhoneOption { return func(c *Config) { c.Transport = t } }

// UserAgent sets the phone's User-Agent header.
func UserAgent(name string) PhoneOption { return func(c *Config) { c.UserAgent = name } }

// Configure changes any part of the phone's configuration.
func Configure(fn func(*Config)) PhoneOption { return PhoneOption(fn) }

// Phone starts a phone with the user name user and the farm's defaults.
// The n-th phone of a farm plays Tones[n % len(Tones)]. It fails the test
// when the phone cannot start.
func (f *Farm) Phone(user string, opts ...PhoneOption) *Phone {
	f.t.Helper()
	f.mu.Lock()
	n := len(f.phones)
	f.mu.Unlock()
	cfg := f.base
	cfg.User = user
	cfg.Tone = Tones[n%len(Tones)]
	for _, o := range opts {
		o(&cfg)
	}
	p, err := NewPhone(cfg)
	if err != nil {
		if f.omitFailureLogs {
			f.t.Fatalf("phonefarm: could not start phone %d", n+1)
		}
		f.t.Fatalf("phonefarm: start phone %s: %v", user, err)
	}
	f.mu.Lock()
	f.phones = append(f.phones, p)
	f.mu.Unlock()
	return p
}

// Context returns a context that ends after the farm's timeout or when the
// test ends.
func (f *Farm) Context() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), f.wait)
	f.t.Cleanup(cancel)
	return ctx
}

// Phones returns the farm's phones in the order they were made.
func (f *Farm) Phones() []*Phone {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*Phone(nil), f.phones...)
}

// ToneOwner names the phone of the farm that plays freq, for messages.
func (f *Farm) ToneOwner(freq float64) string {
	for _, p := range f.Phones() {
		if p.Tone() == freq {
			return p.User()
		}
	}
	return ""
}

// cleanup closes the farm's phones in two rounds: all of them hang up
// first, and only then do they stop. A phone's BYE, CANCEL or reject then
// reaches a far side that still answers, so its calls end as they would
// with a PBX. A phone that stops while its CANCEL waits for an answer
// ends that transaction, which can crash sipgo (#133).
func (f *Farm) cleanup() {
	phones := f.Phones()
	open := make([]bool, len(phones))
	var wg sync.WaitGroup
	for i, p := range phones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			open[i] = p.hangUpAll()
		}()
	}
	wg.Wait()
	for i, p := range phones {
		if !open[i] {
			continue // the test closed it
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.shutdown()
		}()
	}
	wg.Wait()
	if f.t.Failed() && !f.omitFailureLogs {
		for _, p := range phones {
			f.t.Logf("phonefarm: log of %s\n%s", p.User(), p.Log())
		}
	}
}
