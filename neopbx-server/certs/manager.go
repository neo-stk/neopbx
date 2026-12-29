package certs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// AsteriskKeysDir is the folder in Asterisk's configuration folder that
// holds Asterisk's copy of the certificate, and AsteriskFile its name. The
// file holds the private key and the chain, mode 0640: Asterisk reads it
// through its group, as it reads the configuration files.
const (
	AsteriskKeysDir = "keys"
	AsteriskFile    = "neopbx-tls.pem"
)

// Notifier is told when the certificate in use is about to end, at most once
// a day. The server's log hears of it this way; the mails to the admins come
// from the event log (eventlog.Watcher, package alerts).
type Notifier interface {
	CertificateExpiring(ctx context.Context, w Warning)
}

// Warning is what a Notifier is told.
type Warning struct {
	Source   Source
	Info     Info
	DaysLeft int
}

// LogNotifier writes the warning into the log.
type LogNotifier struct{}

// CertificateExpiring logs the warning.
func (LogNotifier) CertificateExpiring(_ context.Context, w Warning) {
	log.Printf("WARN: the certificate for %v (%s) ends on %s, in %d days", w.Info.Names, w.Source,
		w.Info.NotAfter.UTC().Format("2006-01-02T15:04:05.000Z"), w.DaysLeft)
}

// Options are what a Manager is made of.
type Options struct {
	// DataDir is the server's data folder; the store is DataDir/certs.
	DataDir string
	// Load reads the settings as they are now. Required.
	Load func(ctx context.Context) (Settings, error)
	// AsteriskConfigDir is Asterisk's configuration folder, "" when the
	// server runs without Asterisk: then nothing is handed to Asterisk.
	AsteriskConfigDir string
	// Changed tells the link to Asterisk that the model changed
	// (pbx.Service.Changed). Nil does nothing.
	Changed func()
	// Audit writes an audit entry for a change the manager made by itself
	// (a renewal, a new self-signed certificate). Nil writes none.
	Audit func(ctx context.Context, action string, details map[string]any)
	// Notifier hears of a certificate about to end. Nil logs it.
	Notifier Notifier
	Metrics  *metrics.TLSMetrics
	// Clock is the manager's time. Nil means the real clock.
	Clock clock.Clock
	// HTTPClient talks to the ACME directory. Nil means a client with the
	// system's authorities and a 30 second timeout.
	HTTPClient *http.Client
	// Roots are the authorities a certificate is checked against to say
	// whether browsers trust it. Nil means the system's.
	Roots *x509.CertPool
	// HTTPChallenges says the HTTP listener on port 80 answers ACME's
	// HTTP-01 challenges, TLSALPNChallenges that the HTTPS listener on
	// port 443 answers TLS-ALPN-01. ACME needs one of them.
	HTTPChallenges    bool
	TLSALPNChallenges bool
	// UserAgent goes to the ACME directory.
	UserAgent string
	// WaitForPhones: SetPhones follows. Until then a certificate phones may
	// refuse waits.
	WaitForPhones bool
	// CheckInterval is how often the manager looks at the files, the
	// renewal and the expiry. Zero means one minute.
	CheckInterval time.Duration
}

// Manager holds the certificate the server uses: it picks it from the
// chosen source, renews it, hands it to the HTTPS listener (GetCertificate)
// and to Asterisk (it is a pbx.Part), and reports its state.
type Manager struct {
	o     Options
	store *Store
	clock clock.Clock

	active atomic.Pointer[Bundle]

	// checkMu makes one check run at a time.
	checkMu sync.Mutex

	mu           sync.Mutex
	settings     Settings
	activeSource Source
	bundles      map[Source]*Bundle
	loadErr      map[Source]error
	stamps       map[Source]fileStamp
	// own are the server's own authorities (loadOwn).
	own []*x509.Certificate
	// phones knows the desk phones, also the names they still use, use is
	// what the server remembers of the certificate in use and restored that
	// it was read, waits the certificate that waits for phones, and goAhead
	// the fingerprint of one an admin put into use anyway (change.go).
	phones      Phones
	also        []string
	use         useState
	restored    bool
	waits       *waiting
	goAhead     string
	asteriskID  string
	asteriskErr error
	acme        acmeState
	ordering    bool
	// asking says a question for renewal information runs.
	asking bool
	// started is set by Start: only then does a check start an ACME order
	// by itself, so an order neither runs before the listeners that answer
	// its challenges are open nor outlives Stop.
	started     bool
	lastWarnDay string
	settingsErr error

	challengeMu sync.RWMutex
	httpTokens  map[string]string
	alpnCerts   map[string]*tls.Certificate

	wake chan struct{}
	done chan struct{}
	// base ends with Stop; ACME orders run under it.
	base context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup
}

// fileStamp is what a file looked like at its last read.
type fileStamp struct {
	certMod, keyMod   time.Time
	certSize, keySize int64
	certPath, keyPath string
}

// acmeState is what the manager remembers of its ACME orders, also over
// a restart (DATA_DIR/certs/acme/state.json), so a restart does not ask
// the directory again before a backoff ends.
type acmeState struct {
	LastAttemptAt time.Time `json:"last_attempt_at"`
	LastSuccessAt time.Time `json:"last_success_at"`
	// LastErrorCode is a word from the Error* constants, "" after a
	// success. LastError is the directory's or the network's text.
	LastErrorCode string `json:"last_error_code"`
	LastError     string `json:"last_error"`
	Failures      int    `json:"failures"`
	// NotBefore is when the next automatic order may start: the backoff
	// after a failure or the end of a rate limit.
	NotBefore   time.Time `json:"not_before"`
	RateLimited bool      `json:"rate_limited"`
	// Directory is the URL of the directory that issued the ACME
	// certificate on disk. When the setting names another directory (from
	// Let's Encrypt's staging to its production), that certificate is
	// replaced. "" for a certificate from before this field: it stays.
	Directory string `json:"directory,omitempty"`
	// BackoffDirectory is the directory whose failures or rate limit set
	// NotBefore. Once the setting names another one, the backoff is
	// dropped (#357). "" for a backoff from before this field: it holds.
	BackoffDirectory string `json:"backoff_directory,omitempty"`
	// Renewal is what the directory said about when to renew the
	// certificate on disk (ari.go).
	Renewal *renewalInfo `json:"renewal,omitempty"`
}

// NewManager makes a manager. Start loads the certificates and runs it.
func NewManager(o Options) (*Manager, error) {
	if o.Load == nil || o.DataDir == "" {
		return nil, errors.New("certs: Options.Load and Options.DataDir are required")
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Notifier == nil {
		o.Notifier = LogNotifier{}
	}
	if o.CheckInterval <= 0 {
		o.CheckInterval = time.Minute
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	secure := *o.HTTPClient
	secure.CheckRedirect = onlyHTTPS
	o.HTTPClient = &secure
	m := &Manager{
		o:          o,
		store:      NewStore(o.DataDir),
		clock:      o.Clock,
		bundles:    map[Source]*Bundle{},
		loadErr:    map[Source]error{},
		stamps:     map[Source]fileStamp{},
		httpTokens: map[string]string{},
		alpnCerts:  map[string]*tls.Certificate{},
		wake:       make(chan struct{}, 1),
		base:       context.Background(),
	}
	if err := m.store.loadJSON(SourceACME, acmeStateFile, &m.acme); err != nil {
		log.Printf("WARN: certificates: %s does not read, starting with no ACME history: %v", acmeStateFile, err)
	}
	return m, nil
}

// SetChanged sets the function that tells the link to Asterisk of a new
// certificate (Options.Changed), for a link made after the manager.
func (m *Manager) SetChanged(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.o.Changed = f
}

// Store is the manager's store.
func (m *Manager) Store() *Store { return m.store }

// Load reads the settings and the certificates and picks the one to use,
// without starting the background work or an ACME order. The HTTPS
// listener can serve once it returned. Start calls it.
func (m *Manager) Load(ctx context.Context) error {
	if err := mkdirPrivate(m.store.Path()); err != nil {
		return err
	}
	m.check(ctx)
	if m.active.Load() == nil {
		return errors.New("certs: no certificate, not even a self-signed one")
	}
	return nil
}

// Start loads the certificates, starts an ACME order when one is due, and
// runs the checks in the background until Stop or ctx's end. Call it once
// the listeners that answer ACME's challenges are open.
func (m *Manager) Start(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	m.mu.Lock()
	m.base, m.started = ctx, true
	m.mu.Unlock()
	if err := m.Load(ctx); err != nil {
		stop()
		m.wg.Wait()
		return err
	}
	m.stop = stop
	m.done = make(chan struct{})
	go m.run(ctx)
	return nil
}

// Stop ends the background work and a running ACME order, and waits for
// both.
func (m *Manager) Stop() {
	if m == nil || m.stop == nil {
		return
	}
	m.stop()
	<-m.done
	m.wg.Wait()
}

func (m *Manager) run(ctx context.Context) {
	defer close(m.done)
	t := m.clock.NewTicker(m.o.CheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
		case <-m.wake:
		}
		m.check(ctx)
	}
}

// Refresh runs a check now: after a change of the settings, an upload, or
// SIGHUP. It returns once the certificate in use is the one the settings
// ask for (an ACME order goes on in the background).
func (m *Manager) Refresh(ctx context.Context) {
	m.check(ctx)
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// GetCertificate is the HTTPS listener's tls.Config.GetCertificate: the
// certificate in use, or an ACME TLS-ALPN-01 challenge certificate while
// an order waits for it.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if slices.Contains(hello.SupportedProtos, acmeTLSProto) {
		m.challengeMu.RLock()
		c := m.alpnCerts[hello.ServerName]
		m.challengeMu.RUnlock()
		if c == nil {
			return nil, fmt.Errorf("no ACME challenge for %q", hello.ServerName)
		}
		return c, nil
	}
	b := m.active.Load()
	if b == nil {
		return nil, errors.New("no certificate yet")
	}
	if name := hello.ServerName; name != "" && !b.Covers(name) {
		// A certificate that waits for phones serves whoever asks for a name
		// only it has: a browser at the new host name
		m.mu.Lock()
		w := m.waits
		m.mu.Unlock()
		if w != nil && w.b.Covers(name) {
			return &w.b.TLS, nil
		}
	}
	return &b.TLS, nil
}

// Active is the certificate in use and its source.
func (m *Manager) Active() (*Bundle, Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active.Load(), m.activeSource
}

// AsteriskTLS is what Asterisk's TLS transport needs (pbx.TLSPart asks
// for it): the file with the key and the chain, relative to Asterisk's
// configuration folder, and the certificate's id. ok is false while SIP
// over TLS is off, the server runs without Asterisk, or the file is not
// written yet.
func (m *Manager) AsteriskTLS() (file, id string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.asteriskID == "" || !m.settings.SIPTLS || m.o.AsteriskConfigDir == "" {
		return "", "", false
	}
	return filepath.Join(AsteriskKeysDir, AsteriskFile), m.asteriskID, true
}

// check reads what changed, picks the certificate, hands it on, starts a
// renewal when one is due and warns before the end.
func (m *Manager) check(ctx context.Context) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()
	now := m.clock.Now()
	s, err := m.o.Load(ctx)
	m.mu.Lock()
	m.settingsErr = err
	if err == nil {
		m.settings = s
	} else {
		s = m.settings
	}
	m.mu.Unlock()
	if err != nil {
		log.Printf("WARN: certificates: the settings do not read, keeping the last ones: %v", err)
	}
	m.mu.Lock()
	m.dropForeignBackoff(s)
	m.mu.Unlock()

	for _, src := range []Source{SourceACME, SourceUploaded, SourceSelfSigned} {
		m.reloadStored(src)
	}
	m.reloadFiles(s)
	m.restore(now)
	m.lookAtHosts(ctx, s)
	if m.needSelfSigned(s, now) {
		m.makeSelfSigned(ctx, s, now)
	}
	m.loadOwn(now)
	m.choose(ctx, s, now)
	m.maybeAsk(s, now)
	m.maybeOrder(s, now)
	m.warn(ctx, now)
	m.record()
}

// reloadStored reads a source's files in the store again when they
// changed on disk ("neopbx local cert import" writes them while the
// server runs).
func (m *Manager) reloadStored(src Source) {
	dir := m.store.sourceDir(src)
	st, ok := stampOf(filepath.Join(dir, CertFile), filepath.Join(dir, KeyFile))
	m.mu.Lock()
	// One that did not read is tried again: who may read it is not in its
	// times and sizes
	same := m.stamps[src] == st && m.loadErr[src] == nil
	m.mu.Unlock()
	if same {
		return
	}
	var b *Bundle
	var err error
	if ok {
		b, err = m.store.Load(src)
	}
	m.mu.Lock()
	m.stamps[src] = st
	m.setBundle(src, b, err)
	m.mu.Unlock()
}

// reloadFiles reads the files of SourceFiles again when their names, times
// or sizes changed, or they did not read.
func (m *Manager) reloadFiles(s Settings) {
	if s.CertFile == "" || s.KeyFile == "" {
		m.mu.Lock()
		m.stamps[SourceFiles] = fileStamp{}
		m.setBundle(SourceFiles, nil, nil)
		m.mu.Unlock()
		return
	}
	st, _ := stampOf(s.CertFile, s.KeyFile)
	m.mu.Lock()
	same := m.stamps[SourceFiles] == st && m.bundles[SourceFiles] != nil
	m.mu.Unlock()
	if same {
		return
	}
	b, err := ReadFiles(s.CertFile, s.KeyFile)
	m.mu.Lock()
	m.stamps[SourceFiles] = st
	m.setBundle(SourceFiles, b, err)
	m.mu.Unlock()
}

// ReadFiles reads a certificate and its key from two files. The error of one
// that does not open names the file and the reason.
func ReadFiles(certFile, keyFile string) (*Bundle, error) {
	c, err := os.ReadFile(certFile)
	if err != nil {
		return nil, &Problem{Code: ProblemUnreadable, Detail: fmt.Sprintf("%s: %v", certFile, errors.Unwrap(err))}
	}
	k, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, &Problem{Code: ProblemUnreadable, Detail: fmt.Sprintf("%s: %v", keyFile, errors.Unwrap(err))}
	}
	return Parse(c, k)
}

func stampOf(certPath, keyPath string) (fileStamp, bool) {
	st := fileStamp{certPath: certPath, keyPath: keyPath}
	ci, cerr := os.Stat(certPath)
	ki, kerr := os.Stat(keyPath)
	if cerr == nil {
		st.certMod, st.certSize = ci.ModTime(), ci.Size()
	}
	if kerr == nil {
		st.keyMod, st.keySize = ki.ModTime(), ki.Size()
	}
	return st, cerr == nil && kerr == nil
}

// setBundle records a source's certificate. m.mu is held.
func (m *Manager) setBundle(src Source, b *Bundle, err error) {
	if err != nil {
		delete(m.bundles, src)
		m.loadErr[src] = err
		return
	}
	delete(m.loadErr, src)
	if b == nil {
		delete(m.bundles, src)
		return
	}
	m.setTrust(b)
	m.bundles[src] = b
}

// needSelfSigned: the self-signed certificate is the source, or the
// fallback, and is missing, does not name the public host or one phones
// still use, or has less than a third of its time left.
func (m *Manager) needSelfSigned(s Settings, now time.Time) bool {
	m.mu.Lock()
	b, also := m.bundles[SourceSelfSigned], m.also
	m.mu.Unlock()
	if b == nil {
		return true
	}
	if s.PublicHost != "" && !b.Covers(s.PublicHost) {
		// Which other names it needs is known once the phones are
		_, known := m.phonesKnown()
		return known || m.active.Load() == nil
	}
	return dueAt(b.Info, 0).Before(now) || slices.ContainsFunc(also, func(h string) bool { return !b.Covers(h) })
}

func (m *Manager) makeSelfSigned(ctx context.Context, s Settings, now time.Time) {
	m.mu.Lock()
	also := m.also
	m.mu.Unlock()
	b, err := m.store.SelfSigned(s.PublicHost, now, also...)
	if err == nil {
		err = m.store.Save(SourceSelfSigned, b)
	}
	if err != nil {
		log.Printf("ERROR: certificates: make a self-signed certificate: %v", err)
		return
	}
	m.mu.Lock()
	m.stamps[SourceSelfSigned], _ = stampOf(filepath.Join(m.store.sourceDir(SourceSelfSigned), CertFile), filepath.Join(m.store.sourceDir(SourceSelfSigned), KeyFile))
	m.setBundle(SourceSelfSigned, b, nil)
	m.mu.Unlock()
	m.audit(ctx, "certificate.self_signed_made", map[string]any{"names": b.Info.Names, "not_after": httpx.ISOTime(b.Info.NotAfter)})
}

// usable reports whether a certificate may be served: valid now, and
// naming the public host when one is set.
func usable(b *Bundle, s Settings, now time.Time) bool {
	return b != nil && Check(b, now, s.PublicHost) == nil
}

// choose picks the certificate in use: the chosen source's when it is
// usable, else the one in use before when it still is (an ACME order
// running, files gone for a moment), else the self-signed one. One that
// phones would refuse waits, and the one in use stays (change.go).
func (m *Manager) choose(ctx context.Context, s Settings, now time.Time) {
	m.mu.Lock()
	src := s.Source
	b := m.bundles[src]
	if !usable(b, s, now) {
		prev := m.bundles[m.activeSource]
		if m.activeSource != "" && m.activeSource != SourceSelfSigned && usable(prev, s, now) {
			src, b = m.activeSource, prev
		} else {
			src, b = SourceSelfSigned, m.bundles[SourceSelfSigned]
		}
	}
	old := m.active.Load()
	oldSource, goAhead := m.activeSource, m.goAhead
	m.goAhead = ""
	renewed := m.bundles[oldSource]
	m.mu.Unlock()
	differs := b != nil && old != nil && old.Info.Fingerprint != b.Info.Fingerprint
	if differs && mayWait(old, now) && goAhead != b.Info.Fingerprint && m.mustWait(ctx, old, b, src) {
		m.wait(ctx, b, src, now)
		// The one in use gets a new name, and is not renewed otherwise: the wait
		// ends with it
		if b, src = old, oldSource; renewed != nil && validAt(renewed, now) && sameForPhones(old, renewed) && !sameForPhones(renewed, old) {
			b = renewed
		}
	} else {
		m.mu.Lock()
		if m.waits, m.goAhead = nil, ""; m.use.Waits != nil {
			m.use.Waits = nil
			m.saveUse()
		}
		m.mu.Unlock()
	}
	m.mu.Lock()
	changed := b != nil && (old == nil || old.Info.Fingerprint != b.Info.Fingerprint)
	if b != nil {
		// Stand-in is what it was when it came into use, until it is chosen
		standIn := src == SourceSelfSigned && s.Source != SourceSelfSigned && (oldSource != src || m.use.StandIn)
		if changed || oldSource != src || m.use.StandIn != standIn || m.use.Fingerprint != b.Info.Fingerprint {
			m.keepInUse(b, src, standIn)
		}
		m.active.Store(b)
		m.activeSource = src
	}
	// Asterisk gets the key only while SIP over TLS is on; when it is off
	// its copy is removed, also one left from before a restart.
	toAsterisk := m.o.AsteriskConfigDir != "" && s.SIPTLS
	needCopy := toAsterisk && b != nil && m.asteriskID != b.Info.Fingerprint
	needRemove := m.o.AsteriskConfigDir != "" && !s.SIPTLS
	m.mu.Unlock()
	if needCopy {
		m.handToAsterisk(b)
	}
	if needRemove {
		m.takeFromAsterisk()
	}
	if changed {
		if old != nil {
			log.Printf("Certificates: now serving the %s certificate for %v, valid until %s", src, b.Info.Names, b.Info.NotAfter.Format("2006-01-02T15:04:05.000Z"))
		}
		if old != nil || oldSource != "" {
			m.audit(ctx, "certificate.activated", map[string]any{"source": string(src), "names": b.Info.Names,
				"fingerprint_sha256": b.Info.Fingerprint, "not_after": httpx.ISOTime(b.Info.NotAfter)})
		}
	}
}

// handToAsterisk writes Asterisk's copy (key and chain in one file, so a
// reader never sees a key with the wrong certificate) and tells the link
// to Asterisk, which reloads res_pjsip.
func (m *Manager) handToAsterisk(b *Bundle) {
	dir := filepath.Join(m.o.AsteriskConfigDir, AsteriskKeysDir)
	err := os.MkdirAll(dir, 0o750)
	if err == nil {
		data := append(append([]byte{}, b.KeyPEM...), b.CertPEM...)
		err = writeAtomic(filepath.Join(dir, AsteriskFile), data, 0o640)
	}
	m.mu.Lock()
	m.asteriskErr = err
	if err == nil {
		m.asteriskID = b.Info.Fingerprint
	}
	m.mu.Unlock()
	if err != nil {
		log.Printf("ERROR: certificates: hand the certificate to Asterisk: %v", err)
		return
	}
	m.mu.Lock()
	changed := m.o.Changed
	m.mu.Unlock()
	if changed != nil {
		changed()
	}
}

// takeFromAsterisk removes Asterisk's copy of the key while SIP over TLS
// is off. AsteriskTLS already leaves the transport out then, so no
// reload is needed for it.
func (m *Manager) takeFromAsterisk() {
	err := os.Remove(filepath.Join(m.o.AsteriskConfigDir, AsteriskKeysDir, AsteriskFile))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	m.mu.Lock()
	m.asteriskErr = err
	if err == nil {
		m.asteriskID = ""
	}
	m.mu.Unlock()
	if err != nil {
		log.Printf("ERROR: certificates: remove Asterisk's copy of the certificate: %v", err)
	}
}

// warnWithin is how long before its end a certificate raises the warning:
// the warning days, but for an ACME certificate at most a quarter of its
// time. Those renew themselves with a third left (dueAt), so a short-lived
// one would otherwise warn before its renewal is even due.
func warnWithin(src Source, i Info, days int) time.Duration {
	w := time.Duration(days) * 24 * time.Hour
	if src == SourceACME {
		w = min(w, i.NotAfter.Sub(i.NotBefore)/4)
	}
	return max(w, 0)
}

// warn tells the Notifier, once a day, when the certificate in use ends
// within the warning time.
func (m *Manager) warn(ctx context.Context, now time.Time) {
	m.mu.Lock()
	b, src, days := m.active.Load(), m.activeSource, m.settings.WarnDays
	day := now.UTC().Format("2006-01-02")
	if b == nil || src == SourceSelfSigned || days <= 0 || b.Info.NotAfter.Sub(now) > warnWithin(src, b.Info, days) || m.lastWarnDay == day {
		m.mu.Unlock()
		return
	}
	m.lastWarnDay = day
	m.mu.Unlock()
	m.o.Notifier.CertificateExpiring(ctx, Warning{Source: src, Info: b.Info, DaysLeft: daysLeft(b.Info, now)})
}

func daysLeft(i Info, now time.Time) int {
	return int(i.NotAfter.Sub(now).Hours() / 24)
}

func (m *Manager) record() {
	if m.o.Metrics == nil {
		return
	}
	m.mu.Lock()
	b, src := m.active.Load(), m.activeSource
	m.mu.Unlock()
	if b != nil {
		m.o.Metrics.SetCertificate(string(src), b.Info.NotAfter, b.Info.SelfSigned)
	}
}

func (m *Manager) audit(ctx context.Context, action string, details map[string]any) {
	if m.o.Audit != nil {
		m.o.Audit(ctx, action, details)
	}
}

// SaveUploaded checks a certificate and key and keeps them as the
// uploaded source. The certificate must be valid now and name the public
// host when one is set. It does not switch the source.
func (m *Manager) SaveUploaded(ctx context.Context, certPEM, keyPEM []byte) (Info, error) {
	b, err := Parse(certPEM, keyPEM)
	if err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	host := m.settings.PublicHost
	m.mu.Unlock()
	if err := Check(b, m.clock.Now(), host); err != nil {
		return Info{}, err
	}
	if err := m.store.Save(SourceUploaded, b); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	m.stamps[SourceUploaded] = fileStamp{}
	m.mu.Unlock()
	m.check(ctx)
	m.mu.Lock()
	info := Info{}
	if x := m.bundles[SourceUploaded]; x != nil {
		info = x.Info
	}
	m.mu.Unlock()
	return info, nil
}

// MakeSelfSigned makes a new self-signed certificate for the public host
// without keeping it. A route that writes an audit entry for it keeps it
// with KeepSelfSigned once its transaction is committed (#2536), so a
// failed commit leaves the old certificate in use.
func (m *Manager) MakeSelfSigned() (*Bundle, error) {
	m.mu.Lock()
	s, also := m.settings, m.also
	m.mu.Unlock()
	return m.store.SelfSigned(s.PublicHost, m.clock.Now(), also...)
}

// KeepSelfSigned keeps a certificate MakeSelfSigned made as the
// self-signed source. It is used from the next check (Refresh).
func (m *Manager) KeepSelfSigned(b *Bundle) error {
	if err := m.store.Save(SourceSelfSigned, b); err != nil {
		return err
	}
	m.mu.Lock()
	m.stamps[SourceSelfSigned] = fileStamp{}
	m.mu.Unlock()
	return nil
}

// NewSelfSigned replaces the self-signed certificate now.
func (m *Manager) NewSelfSigned(ctx context.Context) (Info, error) {
	b, err := m.MakeSelfSigned()
	if err != nil {
		return Info{}, err
	}
	if err := m.KeepSelfSigned(b); err != nil {
		return Info{}, err
	}
	m.check(ctx)
	return b.Info, nil
}

// CheckSource tells whether switching to src would give a usable
// certificate now, without switching. ACME is always accepted: switching
// to it starts an order.
func (m *Manager) CheckSource(src Source, s Settings) error {
	switch src {
	case SourceACME:
		return m.canOrder(s)
	case SourceSelfSigned:
		return nil
	case SourceFiles:
		if s.CertFile == "" || s.KeyFile == "" {
			return &Problem{Code: ProblemNoCertificate, Detail: "no certificate file and key file are set"}
		}
		b, err := ReadFiles(s.CertFile, s.KeyFile)
		if err != nil {
			return err
		}
		return Check(b, m.clock.Now(), s.PublicHost)
	}
	m.mu.Lock()
	b, err := m.bundles[src], m.loadErr[src]
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if b == nil {
		return &Problem{Code: ProblemNoCertificate, Detail: "nothing was uploaded"}
	}
	return Check(b, m.clock.Now(), s.PublicHost)
}

// errText is an error's text for the status, without the paths' noise.
func errText(err error) string {
	if err == nil {
		return ""
	}
	if p := AsProblem(err); p != nil {
		return p.Detail
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "no such file"
	}
	return err.Error()
}

// dropForeignBackoff forgets a backoff or a rate limit that another
// directory than the one in the settings caused, so the new directory
// gets its order at once. Settings that never read (a failed read right
// after a start) name no directory and keep it. m.mu is held.
func (m *Manager) dropForeignBackoff(s Settings) {
	a := &m.acme
	if a.BackoffDirectory == "" || s.ACMEDirectory == "" || a.BackoffDirectory == s.ACMEDirectory {
		return
	}
	a.Failures, a.NotBefore, a.RateLimited, a.BackoffDirectory = 0, time.Time{}, false, ""
	m.saveACMEState()
}

// saveACMEState keeps the ACME state over a restart. m.mu is held.
func (m *Manager) saveACMEState() {
	if err := m.store.saveJSON(SourceACME, acmeStateFile, m.acme); err != nil {
		log.Printf("WARN: certificates: keep the ACME state: %v", err)
	}
}
