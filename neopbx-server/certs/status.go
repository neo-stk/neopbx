package certs

import (
	"path/filepath"
	"time"
)

// Status is the state of the certificates, for the API, the command line
// and the console. It names no key material.
type Status struct {
	// Source is the chosen source, ActiveSource the one whose certificate
	// is in use: another one while the chosen source has none that is
	// usable.
	Source       Source
	ActiveSource Source
	Active       *Info
	PublicHost   string
	WarnDays     int
	// WarnWithin is how long before its end the certificate in use raises
	// the warning (warnWithin), 0 for never.
	WarnWithin time.Duration
	// Warning is "" or one of the Warning* constants.
	Warning string
	Sources []SourceStatus
	// Waits is the certificate that comes into use once phones can check
	// it, nil for none.
	Waits *WaitStatus
	// CertFile and KeyFile are the files of SourceFiles.
	CertFile, KeyFile string
	ACME              ACMEStatus
	// Asterisk is true when the server hands the certificate to Asterisk.
	// AsteriskFile is the file, SIPTLS whether the TLS transport uses it,
	// AsteriskError why the file could not be written.
	Asterisk      bool
	AsteriskFile  string
	SIPTLS        bool
	AsteriskError string
	// SettingsError is why the settings did not read; the last ones that
	// did are in use.
	SettingsError string
}

// The warnings of a Status.
const (
	// WarningWaits: a certificate waits until phones can check it (Waits).
	WarningWaits = "waits_for_phones"
	// WarningFallback: the chosen source has no usable certificate, so
	// another one is in use.
	WarningFallback = "fallback"
	// WarningSelfSigned: the certificate in use is self-signed; browsers
	// and phones warn about it.
	WarningSelfSigned = "self_signed"
	// WarningExpiring: the certificate in use ends within WarnWithin.
	WarningExpiring = "expiring"
	// WarningUntrusted: the certificate in use does not lead to an
	// authority the system trusts.
	WarningUntrusted = "untrusted"
)

// WaitStatus is a certificate that waits for phones.
type WaitStatus struct {
	Source      Source
	Certificate Info
	Since       time.Time
	// Latest is when it comes into use at the latest, whatever phones have.
	Latest time.Time
}

// SourceStatus is one source's certificate, or why it has none.
type SourceStatus struct {
	Source      Source
	Certificate *Info
	// ErrorCode and Error say why the source's certificate does not read
	// or cannot be used now ("" when it can).
	ErrorCode string
	Error     string
}

// ACMEStatus is the ACME side.
type ACMEStatus struct {
	Directory string
	Email     string
	Challenge string
	// HTTPChallenges and TLSALPNChallenges say which challenges this
	// server can answer now.
	HTTPChallenges    bool
	TLSALPNChallenges bool
	Ordering          bool
	LastAttemptAt     time.Time
	LastSuccessAt     time.Time
	LastErrorCode     string
	LastError         string
	Failures          int
	RateLimited       bool
	// NextAttemptAt is when the next order may start by itself after a
	// failure; zero when nothing holds it.
	NextAttemptAt time.Time
	// RenewAt is when the ACME certificate is renewed; zero without one.
	RenewAt time.Time
	// RenewByDirectory: the directory chose the time (RFC 9773), not the
	// certificate's age.
	RenewByDirectory bool
}

// Status reports the state now.
func (m *Manager) Status() Status {
	now := m.clock.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.settings
	st := Status{
		Source: s.Source, ActiveSource: m.activeSource, PublicHost: s.PublicHost, WarnDays: s.WarnDays,
		CertFile: s.CertFile, KeyFile: s.KeyFile, SIPTLS: s.SIPTLS,
		Asterisk: m.o.AsteriskConfigDir != "",
		ACME: ACMEStatus{
			Directory: s.ACMEDirectory, Email: s.ACMEEmail, Challenge: s.ACMEChallenge,
			HTTPChallenges: m.o.HTTPChallenges, TLSALPNChallenges: m.o.TLSALPNChallenges,
			Ordering: m.ordering, LastAttemptAt: m.acme.LastAttemptAt, LastSuccessAt: m.acme.LastSuccessAt,
			LastErrorCode: m.acme.LastErrorCode, LastError: m.acme.LastError, Failures: m.acme.Failures,
			RateLimited: m.acme.RateLimited && now.Before(m.acme.NotBefore),
		},
	}
	if now.Before(m.acme.NotBefore) {
		st.ACME.NextAttemptAt = m.acme.NotBefore
	}
	if b := m.bundles[SourceACME]; b != nil {
		st.ACME.RenewAt, st.ACME.RenewByDirectory = m.renewalOf(b)
	}
	if m.settingsErr != nil {
		st.SettingsError = m.settingsErr.Error()
	}
	if st.Asterisk {
		st.AsteriskFile = filepath.Join(m.o.AsteriskConfigDir, AsteriskKeysDir, AsteriskFile)
		if m.asteriskErr != nil {
			st.AsteriskError = m.asteriskErr.Error()
		}
	}
	if b := m.active.Load(); b != nil {
		info := b.Info
		st.Active = &info
		st.WarnWithin = warnWithin(m.activeSource, info, s.WarnDays)
	}
	if w := m.waits; w != nil {
		st.Waits = &WaitStatus{Source: w.src, Certificate: w.b.Info, Since: w.since}
		if b := m.active.Load(); b != nil {
			st.Waits.Latest = waitEnds(b).UTC()
		}
	}
	for _, src := range Sources {
		ss := SourceStatus{Source: src}
		if b := m.bundles[src]; b != nil {
			info := b.Info
			ss.Certificate = &info
			if err := Check(b, now, s.PublicHost); err != nil {
				p := AsProblem(err)
				ss.ErrorCode, ss.Error = p.Code, p.Detail
			}
		} else if err := m.loadErr[src]; err != nil {
			ss.ErrorCode, ss.Error = ProblemUnreadable, errText(err)
			if p := AsProblem(err); p != nil {
				ss.ErrorCode = p.Code
			}
		}
		st.Sources = append(st.Sources, ss)
	}
	switch a := st.Active; {
	case a == nil:
	case st.Waits != nil:
		st.Warning = WarningWaits
	case st.ActiveSource != st.Source:
		st.Warning = WarningFallback
	case a.SelfSigned:
		st.Warning = WarningSelfSigned
	case st.WarnWithin > 0 && a.NotAfter.Sub(now) <= st.WarnWithin:
		st.Warning = WarningExpiring
	case !a.Trusted:
		st.Warning = WarningUntrusted
	}
	return st
}
