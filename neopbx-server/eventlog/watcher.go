package eventlog

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
)

// BackupFailed is the bus event of a failed backup (the backups part
// publishes it with trigger, backup_id and error).
const BackupFailed events.Type = "backup_failed"

// The bus events of a recording storage that is full or has room again
// (recording.EventStorageFull and EventStorageFixed).
const (
	RecordingStorageFull  events.Type = "recording.storage_full"
	RecordingStorageFixed events.Type = "recording.storage_ok"
)

// ClockChecked is the bus event of every clock check, with the
// timesync.Status as its payload.
const ClockChecked events.Type = "clock_checked"

// Watcher writes the events of the server's own parts.
type Watcher struct {
	DB  *store.DB
	Bus *events.Bus
	// Certs is the certificate manager, nil without one.
	Certs *certs.Manager
	// Authority is the directory connection's own certificate authority:
	// its host and end, ok false without one. nil watches none.
	Authority func(ctx context.Context) (host string, notAfter time.Time, ok bool)
	// Version is the running build.
	Version string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// CertEvery is how often the certificates are looked at; zero is a
	// minute.
	CertEvery time.Duration

	trunks    map[string]string
	linked    *bool
	cert      certState
	certKnown bool
	// clockWrong says the last check that got an answer found the clock wrong.
	clockWrong bool
	// recordingFull says the recording storage was full at its last event.
	recordingFull bool
}

type certState struct {
	lastSuccess time.Time
	failures    int
	warning     string
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Watcher) write(ctx context.Context, code string, details map[string]string) {
	if err := Write(ctx, w.DB, code, details, w.now()); err != nil && ctx.Err() == nil {
		logging.Logf("eventlog", "WARN: could not write the event %s: %v", code, err)
	}
}

// Run writes the start, follows the bus and the certificates until ctx
// ends, then writes the stop.
func (w *Watcher) Run(ctx context.Context) {
	w.loadTrunks(ctx)
	w.write(ctx, CodeServerStarted, map[string]string{"version": w.Version})
	var sub *events.Subscriber
	if w.Bus != nil {
		sub = w.Bus.SubscribeBuffered("", 512)
		defer w.Bus.Unsubscribe(sub)
	}
	every := w.CertEvery
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	w.checkCerts(ctx)
	var ch <-chan events.Event
	if sub != nil {
		ch = sub.Ch
	}
	for {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			w.write(stop, CodeServerStopped, nil)
			cancel()
			return
		case ev := <-ch:
			w.Observe(ctx, ev)
		case <-tick.C:
			w.checkCerts(ctx)
		}
	}
}

// loadTrunks starts from each line's state as the log last wrote it: a
// line that is still down after a restart did not go down again (#876).
func (w *Watcher) loadTrunks(ctx context.Context) {
	w.trunks = map[string]string{}
	marks, err := LastTrunkStates(ctx, w.DB)
	if err != nil {
		if ctx.Err() == nil {
			logging.Logf("eventlog", "WARN: could not read the lines' last states: %v", err)
		}
		return
	}
	for id, m := range marks {
		w.trunks[id] = m.State
	}
}

// Observe writes what a bus event means for the event log.
func (w *Watcher) Observe(ctx context.Context, ev events.Event) {
	if w.trunks == nil {
		w.trunks = map[string]string{}
	}
	switch ev.Type {
	case live.BusType:
		m, ok := ev.Payload.(*live.Message)
		if !ok {
			return
		}
		switch {
		case m.Link != nil:
			if w.linked != nil && *w.linked == m.Link.Connected {
				return
			}
			v := m.Link.Connected
			w.linked = &v
			if v {
				w.write(ctx, CodeAsteriskConnected, nil)
			} else {
				w.write(ctx, CodeAsteriskLost, nil)
			}
		case m.Trunk != nil:
			t := m.Trunk
			if t.State != live.TrunkUp && t.State != live.TrunkDown {
				return
			}
			prev, known := w.trunks[t.ID]
			// Asterisk says Unregistered until the provider first answers
			// the sign-in: right after a line is made and for every line
			// after a start. That is no outage; a provider that never
			// answers turns it into Rejected.
			if !known && t.State == live.TrunkDown && t.Registration == "Unregistered" {
				return
			}
			w.trunks[t.ID] = t.State
			if prev == t.State {
				return
			}
			details := map[string]string{"trunk_id": t.ID, "name": t.Name, "registration": t.Registration}
			// Whether the provider answered Asterisk's checks, so the
			// line's history tells a refused sign-in from a provider that
			// does not answer, as its state does (#877).
			if t.Reachable != nil {
				details["reachable"] = strconv.FormatBool(*t.Reachable)
			}
			if t.State == live.TrunkDown {
				w.write(ctx, CodeTrunkDown, details)
			} else if known {
				w.write(ctx, CodeTrunkUp, details)
			}
		}
	case security.EventAddressBlocked:
		w.write(ctx, CodeAddressBlocked, map[string]string{"address": ev.Data["address"], "reason": ev.Data["source"]})
	case security.EventRequestsLimited:
		w.write(ctx, CodeRequestsLimited, map[string]string{"address": ev.Data["address"], "user": ev.Data["user"]})
	case security.EventOutsideLimited:
		w.write(ctx, CodeOutsideLimited, map[string]string{"limit": ev.Data["limit"]})
	case ClockChecked:
		if st, ok := ev.Payload.(timesync.Status); ok {
			w.observeClock(ctx, st)
		}
	case RecordingStorageFull:
		// The recordings say it again every day while it lasts
		if !w.recordingFull {
			w.recordingFull = true
			w.write(ctx, CodeRecordingFull, map[string]string{"reason": ev.Data["reason"]})
		}
	case RecordingStorageFixed:
		w.recordingFull = false
		w.write(ctx, CodeRecordingRoom, nil)
	case BackupFailed:
		w.write(ctx, CodeBackupFailed, map[string]string{"trigger": ev.Data["trigger"], "backup_id": ev.Data["backup_id"], "error": ev.Data["error"]})
	}
}

// observeClock writes when the clock goes wrong and when it is right again.
// A check without an answer says nothing about the clock.
func (w *Watcher) observeClock(ctx context.Context, st timesync.Status) {
	state := st.State()
	if state != timesync.StateOK && state != timesync.StateWrong {
		return
	}
	wrong := state == timesync.StateWrong
	if wrong == w.clockWrong {
		return
	}
	w.clockWrong = wrong
	if !wrong {
		w.write(ctx, CodeClockOK, nil)
		return
	}
	w.write(ctx, CodeClockWrong, map[string]string{"seconds": st.OffsetSeconds(), "server": st.NTPServer})
}

// checkCerts writes a renewal, a failed order and a new warning of the
// certificate in use. The first look only notes the state.
func (w *Watcher) checkCerts(ctx context.Context) {
	if w.Certs == nil {
		return
	}
	st := w.Certs.Status()
	w.checkEnds(ctx, st)
	now := certState{lastSuccess: st.ACME.LastSuccessAt, failures: st.ACME.Failures, warning: st.Warning}
	if now.warning == certs.WarningExpiring {
		// checkEnds writes it
		now.warning = ""
	}
	if !w.certKnown {
		w.cert, w.certKnown = now, true
		if now.warning != "" {
			w.write(ctx, CodeCertificateWarning, w.certDetails(st))
		}
		return
	}
	prev := w.cert
	w.cert = now
	if now.lastSuccess.After(prev.lastSuccess) {
		w.write(ctx, CodeCertificateRenewed, w.certDetails(st))
	}
	if now.failures > prev.failures {
		d := w.certDetails(st)
		d["error"] = st.ACME.LastErrorCode
		d["failures"] = strconv.Itoa(now.failures)
		w.write(ctx, CodeCertificateFailed, d)
	}
	if now.warning != "" && now.warning != prev.warning {
		w.write(ctx, CodeCertificateWarning, w.certDetails(st))
	}
}

// keyEndsTold is the server_config row of what checkEnds wrote last, so a
// restart does not write it again.
const keyEndsTold = "certs.expiry_told"

// endReminders are when the end of a certificate is written again after the
// first warning: a week before, a day before, and once it has ended.
var endReminders = []time.Duration{7 * 24 * time.Hour, 24 * time.Hour, 0}

// endTold is the reminder written last for one certificate: its end, which
// a renewal changes, and how long before it.
type endTold struct {
	NotAfter time.Time     `json:"not_after"`
	Left     time.Duration `json:"left_ns"`
}

// endStage is the reminder due with left until the end, false while the
// first warning is not due yet.
func endStage(left, warn time.Duration) (time.Duration, bool) {
	if warn <= 0 || left > warn {
		return 0, false
	}
	stage := warn
	for _, r := range endReminders {
		if r < stage && left <= r {
			stage = r
		}
	}
	return stage, true
}

// checkEnds writes, for every certificate the server uses and for the
// directory's own authority, when its end comes near: at the warning days
// and at each of endReminders. The alerts mail it from there.
func (w *Watcher) checkEnds(ctx context.Context, st certs.Status) {
	type watched struct {
		key, code, host string
		notAfter        time.Time
		warn            time.Duration
	}
	var all []watched
	// A self-signed certificate renews itself, and one that has ended is out
	// of use: the source's own certificate then is the one to name
	if a := st.Active; a != nil && st.ActiveSource != certs.SourceSelfSigned {
		all = append(all, watched{"server", CodeCertificateExpiring, w.certDetails(st)["host"], a.NotAfter, st.WarnWithin})
	} else if st.WarnDays > 0 {
		for _, s := range st.Sources {
			if s.Source == st.Source && s.Source != certs.SourceSelfSigned && s.Certificate != nil && s.ErrorCode == certs.ProblemExpired {
				all = append(all, watched{"server", CodeCertificateExpiring, w.certDetails(st)["host"], s.Certificate.NotAfter, 1})
			}
		}
	}
	if w.Authority != nil {
		if host, end, ok := w.Authority(ctx); ok {
			all = append(all, watched{"directory", CodeAuthorityExpiring, host, end, time.Duration(st.WarnDays) * 24 * time.Hour})
		}
	}
	told := map[string]endTold{}
	raw, _, err := w.DB.GetConfig(ctx, keyEndsTold)
	if err != nil {
		return
	}
	_ = json.Unmarshal([]byte(raw), &told)
	changed := false
	for _, c := range all {
		stage, due := endStage(c.notAfter.Sub(w.now()), c.warn)
		if last, ok := told[c.key]; !due || ok && last.NotAfter.Equal(c.notAfter) && last.Left <= stage {
			continue
		}
		told[c.key] = endTold{NotAfter: c.notAfter, Left: stage}
		changed = true
		w.write(ctx, c.code, map[string]string{"host": c.host, "date": c.notAfter.UTC().Format("2006-01-02")})
	}
	if !changed {
		return
	}
	if raw, err := json.Marshal(told); err == nil {
		if err := w.DB.SetConfig(ctx, keyEndsTold, string(raw)); err != nil && ctx.Err() == nil {
			logging.Logf("eventlog", "WARN: keep which certificate ends were written: %v", err)
		}
	}
}

// certDetails names the certificate by the server's public host, or by
// the first name the certificate holds when no public host is set (the
// self-signed certificate of a new server).
func (w *Watcher) certDetails(st certs.Status) map[string]string {
	d := map[string]string{"host": st.PublicHost, "warning": st.Warning, "not_after": ""}
	if st.Active != nil {
		d["not_after"] = httpx.ISOTime(st.Active.NotAfter.UTC())
		if d["host"] == "" && len(st.Active.Names) > 0 {
			d["host"] = st.Active.Names[0]
		}
		if d["host"] == "" {
			d["host"] = st.Active.Subject
		}
	}
	return d
}
