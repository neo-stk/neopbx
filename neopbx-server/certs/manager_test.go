package certs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

type fixture struct {
	m        *Manager
	set      *memSettings
	clock    *clock.Manual
	ca       *testCA
	data     string
	asterisk string
	changed  atomic.Int32
	notes    *recordingNotifier
	audit    *auditLog
}

func newFixture(t *testing.T, edit func(*Settings)) *fixture {
	t.Helper()
	f := &fixture{
		set: &memSettings{s: defaultSettings()}, clock: clock.NewManual(time.Now()), ca: newTestCA(t),
		data: t.TempDir(), asterisk: t.TempDir(), notes: &recordingNotifier{}, audit: &auditLog{},
	}
	if edit != nil {
		f.set.set(edit)
	}
	m, err := NewManager(Options{
		DataDir: f.data, Load: f.set.load, AsteriskConfigDir: f.asterisk,
		Changed: func() { f.changed.Add(1) }, Audit: f.audit.write, Notifier: f.notes,
		Clock: f.clock, Roots: f.ca.pool,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.m = m
	return f
}

func (f *fixture) upload(t *testing.T, names []string, o leafOpts) Info {
	t.Helper()
	leaf, inter, _, key := f.ca.leaf(t, names, o)
	info, err := f.m.SaveUploaded(context.Background(), cat(leaf, inter), key)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func (f *fixture) use(src Source) {
	f.set.set(func(s *Settings) { s.Source = src })
	f.m.Refresh(context.Background())
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// A first start has no certificate: the manager makes a self-signed one
// for the public host, keeps it in the data folder with private modes
// and hands it to Asterisk.
func TestFirstStartMakesASelfSignedCertificate(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	b, src := f.m.Active()
	if src != SourceSelfSigned || b == nil || !b.Covers(host) || !b.Info.SelfSigned {
		t.Fatalf("active %s %+v", src, b)
	}
	dir := filepath.Join(f.data, Dir, string(SourceSelfSigned))
	if got := mode(t, filepath.Join(f.data, Dir)); got != 0o700 {
		t.Errorf("store folder mode %o", got)
	}
	if got := mode(t, dir); got != 0o700 {
		t.Errorf("source folder mode %o", got)
	}
	for _, name := range []string{CertFile, KeyFile} {
		if got := mode(t, filepath.Join(dir, name)); got != 0o600 {
			t.Errorf("%s mode %o", name, got)
		}
	}
	if !f.audit.has("certificate.self_signed_made") {
		t.Errorf("audit %v", f.audit.actions)
	}
	if st := f.m.Status(); st.Warning != WarningSelfSigned {
		t.Errorf("warning %q", st.Warning)
	}
	// A second manager on the same folder keeps the certificate.
	g, err := NewManager(Options{DataDir: f.data, Load: f.set.load, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c, _ := g.Active(); c.Info.Fingerprint != b.Info.Fingerprint {
		t.Error("a restart made a new self-signed certificate")
	}
}

// Asterisk's copy holds the key and the chain in one file that Asterisk
// reads through its group; the TLS part turns the transport on with it,
// and a new certificate changes pjsip.conf so res_pjsip reloads.
func TestTheCertificateReachesAsterisk(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	path := filepath.Join(f.asterisk, AsteriskKeysDir, AsteriskFile)
	if got := mode(t, path); got != 0o640 {
		t.Errorf("Asterisk's copy has mode %o", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := f.m.Active()
	if _, err := Parse(data, data); err != nil || !strings.Contains(string(data), "PRIVATE KEY") {
		t.Fatalf("Asterisk's copy does not read: %v", err)
	}
	if f.changed.Load() != 1 {
		t.Errorf("Changed called %d times", f.changed.Load())
	}
	// What pbx.TLSPart does with it (pbx's own test covers the part).
	model := func() astconf.Config {
		c := astconf.Defaults()
		c.System.ARIPassword = strings.Repeat("a", 64)
		list, err := os.Open(filepath.Join("..", "pbx", "modules.txt"))
		if err != nil {
			t.Fatal(err)
		}
		defer list.Close()
		if c.Modules, err = astconf.ParseModuleList(list); err != nil {
			t.Fatal(err)
		}
		file, id, ok := f.m.AsteriskTLS()
		if ok {
			p := filepath.Join(f.asterisk, file)
			c.System.TLS.Enabled, c.System.TLSCertFile, c.System.TLSKeyFile, c.System.TLSCertID = true, p, p, id
		}
		return c
	}
	c := model()
	if !c.System.TLS.Enabled || c.System.TLSCertFile != path || c.System.TLSKeyFile != path || c.System.TLSCertID != b.Info.Fingerprint {
		t.Fatalf("TLS part: %+v", c.System)
	}
	files, err := astconf.Render(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files[astconf.FilePJSIP]), "sha256 "+b.Info.Fingerprint) ||
		!strings.Contains(string(files[astconf.FilePJSIPTransport]), "cert_file = "+path) {
		t.Errorf("rendered:\n%s\n%s", files[astconf.FilePJSIP], files[astconf.FilePJSIPTransport])
	}

	// A new certificate: a new file, Changed again, a new id.
	f.upload(t, []string{host}, leafOpts{})
	f.use(SourceUploaded)
	nb, src := f.m.Active()
	if src != SourceUploaded || f.changed.Load() != 2 {
		t.Fatalf("after the upload: %s, Changed %d times", src, f.changed.Load())
	}
	if c := model(); c.System.TLSCertID != nb.Info.Fingerprint {
		t.Errorf("id %s, want %s", c.System.TLSCertID, nb.Info.Fingerprint)
	}
	// SIP over TLS off: the part leaves the transport off.
	f.set.set(func(s *Settings) { s.SIPTLS = false })
	f.m.Refresh(context.Background())
	if c := model(); c.System.TLS.Enabled {
		t.Error("TLS stays on with SIP over TLS off")
	}
}

// While SIP over TLS is off, Asterisk's folder holds no key: none is
// written, a copy left from before is removed, and turning it on writes
// the copy again.
func TestNoKeyForAsteriskWhileSIPTLSIsOff(t *testing.T) {
	path := func(f *fixture) string { return filepath.Join(f.asterisk, AsteriskKeysDir, AsteriskFile) }
	f := newFixture(t, func(s *Settings) { s.PublicHost = host; s.SIPTLS = false })
	if _, err := os.Stat(path(f)); !os.IsNotExist(err) {
		t.Fatalf("Asterisk's copy with SIP over TLS off: %v", err)
	}
	f.set.set(func(s *Settings) { s.SIPTLS = true })
	f.m.Refresh(context.Background())
	if _, err := os.Stat(path(f)); err != nil {
		t.Fatalf("no copy with SIP over TLS on: %v", err)
	}
	f.set.set(func(s *Settings) { s.SIPTLS = false })
	f.m.Refresh(context.Background())
	if _, err := os.Stat(path(f)); !os.IsNotExist(err) {
		t.Fatalf("the copy stays after SIP over TLS went off: %v", err)
	}
	if _, _, ok := f.m.AsteriskTLS(); ok {
		t.Error("the TLS part stays with SIP over TLS off")
	}
	// A copy from before a restart goes at the start.
	if err := os.WriteFile(path(f), []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	g, err := NewManager(Options{DataDir: f.data, Load: f.set.load, AsteriskConfigDir: f.asterisk, Clock: f.clock, Roots: f.ca.pool})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path(f)); !os.IsNotExist(err) {
		t.Fatalf("the old copy stays after a start with SIP over TLS off: %v", err)
	}
}

// Without Asterisk nothing is written and the part stays out.
func TestNoAsteriskNoCopy(t *testing.T) {
	data := t.TempDir()
	set := &memSettings{s: defaultSettings()}
	m, err := NewManager(Options{DataDir: data, Load: set.load})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := m.AsteriskTLS(); ok {
		t.Error("a TLS file without Asterisk")
	}
}

// The chosen source's certificate is used while it is valid and names
// the host; otherwise the one in use before, else the self-signed one,
// and the status says so.
func TestTheChosenSourceAndTheFallback(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	up := f.upload(t, []string{host}, leafOpts{notAfter: time.Now().Add(30 * 24 * time.Hour)})
	f.use(SourceUploaded)
	if b, src := f.m.Active(); src != SourceUploaded || b.Info.Fingerprint != up.Fingerprint {
		t.Fatalf("active %s", src)
	}
	st := f.m.Status()
	if st.Warning != "" || st.Active.Fingerprint != up.Fingerprint || !st.Active.Trusted {
		t.Errorf("status %+v", st)
	}
	if !f.audit.has("certificate.activated") {
		t.Errorf("audit %v", f.audit.actions)
	}

	// Files that do not read: the uploaded one stays in use.
	f.set.set(func(s *Settings) { s.CertFile, s.KeyFile = "/nonexistent/cert.pem", "/nonexistent/key.pem" })
	f.use(SourceFiles)
	st = f.m.Status()
	if st.ActiveSource != SourceUploaded || st.Warning != WarningFallback {
		t.Errorf("files missing: active %s, warning %q", st.ActiveSource, st.Warning)
	}
	for _, s := range st.Sources {
		if s.Source == SourceFiles && (s.ErrorCode != ProblemUnreadable || !strings.Contains(s.Error, "no such file")) {
			t.Errorf("files source %+v", s)
		}
	}

	// The uploaded one expires: the self-signed one takes over.
	f.clock.Advance(31 * 24 * time.Hour)
	f.m.Refresh(context.Background())
	if _, src := f.m.Active(); src != SourceSelfSigned {
		t.Errorf("after the end: %s", src)
	}
	// Another public host: the self-signed one is made again for it.
	f.set.set(func(s *Settings) { s.PublicHost = "pbx.example.net" })
	f.m.Refresh(context.Background())
	if b, _ := f.m.Active(); !b.Covers("pbx.example.net") {
		t.Errorf("self-signed names %v", b.Info.Names)
	}
}

// An upload is checked against the public host and the time before it is
// kept.
func TestUploadIsChecked(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	leaf, inter, _, key := f.ca.leaf(t, []string{"pbx.example.net"}, leafOpts{})
	if _, err := f.m.SaveUploaded(context.Background(), cat(leaf, inter), key); problemCode(err) != ProblemName {
		t.Errorf("another name: %v", err)
	}
	leaf, inter, _, key = f.ca.leaf(t, []string{host}, leafOpts{notBefore: time.Now().Add(-48 * time.Hour), notAfter: time.Now().Add(-time.Hour)})
	if _, err := f.m.SaveUploaded(context.Background(), cat(leaf, inter), key); problemCode(err) != ProblemExpired {
		t.Errorf("expired: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.data, Dir, string(SourceUploaded))); !os.IsNotExist(err) {
		t.Error("a refused upload was kept")
	}
	if err := f.m.CheckSource(SourceUploaded, f.m.settings); problemCode(err) != ProblemNoCertificate {
		t.Errorf("switch to nothing: %v", err)
	}
}

// Files another tool renews are read again when they change.
func TestFilesAreReadAgainWhenTheyChange(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	f := newFixture(t, func(s *Settings) { s.PublicHost = host; s.CertFile, s.KeyFile = cert, key; s.Source = SourceFiles })
	write := func() string {
		leaf, inter, _, k := f.ca.leaf(t, []string{host}, leafOpts{})
		if err := os.WriteFile(key, k, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cert, cat(leaf, inter), 0o644); err != nil {
			t.Fatal(err)
		}
		b, _ := Parse(cat(leaf, inter), k)
		return b.Info.Fingerprint
	}
	first := write()
	f.m.Refresh(context.Background())
	if b, src := f.m.Active(); src != SourceFiles || b.Info.Fingerprint != first {
		t.Fatalf("active %s", src)
	}
	// The next renewal: same names, new times.
	next := write()
	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(cert, later, later)
	_ = os.Chtimes(key, later, later)
	f.m.Refresh(context.Background())
	if b, _ := f.m.Active(); b.Info.Fingerprint != next {
		t.Error("the renewed files were not read")
	}
}

// Files that could not be read are read once they can be, though neither
// their times nor their sizes change with their rights.
func TestFilesThatCouldNotBeReadAreTriedAgain(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	f := newFixture(t, func(s *Settings) { s.PublicHost = host; s.CertFile, s.KeyFile = cert, key; s.Source = SourceFiles })
	leaf, inter, _, k := f.ca.leaf(t, []string{host}, leafOpts{})
	if err := errors.Join(os.WriteFile(cert, cat(leaf, inter), 0o644), os.WriteFile(key, k, 0)); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(t.Context())
	if _, src := f.m.Active(); src == SourceFiles {
		t.Fatal("the key was read without the right to")
	}
	if err := os.Chmod(key, 0o600); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(t.Context())
	if _, src := f.m.Active(); src != SourceFiles {
		t.Errorf("after the rights were fixed %s serves", src)
	}
	stored := f.m.store.sourceDir(SourceUploaded)
	b, err := Parse(cat(leaf, inter), k)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(f.m.store.Save(SourceUploaded, b), os.Chmod(filepath.Join(stored, KeyFile), 0)); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(t.Context())
	if err := errors.Join(f.m.CheckSource(SourceUploaded, f.m.settings), os.Chmod(filepath.Join(stored, KeyFile), 0o600)); problemCode(err) == "" {
		t.Fatalf("an import nobody may read: %v", err)
	}
	f.m.Refresh(t.Context())
	if err := f.m.CheckSource(SourceUploaded, f.m.settings); err != nil {
		t.Errorf("the import is not taken after its owner is right: %v", err)
	}
}

// The notifier hears once a day while the certificate in use ends within
// the warning days, and never of a self-signed one.
func TestWarnsOnceADayBeforeTheEnd(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host; s.WarnDays = 10 })
	f.upload(t, []string{host}, leafOpts{notAfter: f.clock.Now().Add(20*24*time.Hour + 12*time.Hour)})
	f.use(SourceUploaded)
	if f.notes.count() != 0 {
		t.Fatal("warned 20 days before the end")
	}
	f.clock.Advance(11 * 24 * time.Hour)
	f.m.Refresh(context.Background())
	f.m.Refresh(context.Background())
	if f.notes.count() != 1 {
		t.Fatalf("%d warnings on the first day", f.notes.count())
	}
	if w := f.notes.seen[0]; w.DaysLeft != 9 || w.Source != SourceUploaded {
		t.Errorf("warning %+v", w)
	}
	if st := f.m.Status(); st.Warning != WarningExpiring {
		t.Errorf("status warning %q", st.Warning)
	}
	f.clock.Advance(24 * time.Hour)
	f.m.Refresh(context.Background())
	if f.notes.count() != 2 {
		t.Errorf("%d warnings on the second day", f.notes.count())
	}
}

// Renewal is due a third before the end, a little earlier by a jitter of
// at most a thirtieth that stays the same for one certificate.
func TestRenewAt(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	i := Info{NotBefore: start, NotAfter: start.Add(90 * 24 * time.Hour), Fingerprint: strings.Repeat("ab", 32)}
	at := RenewAt(i)
	latest, earliest := start.Add(60*24*time.Hour), start.Add(57*24*time.Hour)
	if at.After(latest) || at.Before(earliest) {
		t.Errorf("renew at %s", at)
	}
	if RenewAt(i) != at {
		t.Error("the jitter moves")
	}
	j := i
	j.Fingerprint = strings.Repeat("01", 32)
	if RenewAt(j) == at {
		t.Error("two certificates renew at the same moment")
	}
}

// Nothing the status says holds a key.
func TestStatusHoldsNoKey(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host })
	f.upload(t, []string{host}, leafOpts{})
	f.use(SourceUploaded)
	b, _ := json.Marshal(f.m.Status())
	if strings.Contains(string(b), "PRIVATE") || strings.Contains(string(b), "BEGIN") {
		t.Errorf("status: %s", b)
	}
}

// A file "neopbx local cert import" wrote while the server runs is taken
// at the next check.
func TestAnImportByTheCommandLineIsTaken(t *testing.T) {
	f := newFixture(t, func(s *Settings) { s.PublicHost = host; s.Source = SourceUploaded })
	leaf, inter, _, key := f.ca.leaf(t, []string{host}, leafOpts{})
	b, err := Parse(cat(leaf, inter), key)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewStore(f.data).Save(SourceUploaded, b); err != nil {
		t.Fatal(err)
	}
	f.m.Refresh(context.Background())
	if a, src := f.m.Active(); src != SourceUploaded || a.Info.Fingerprint != b.Info.Fingerprint {
		t.Errorf("active %s", src)
	}
}
