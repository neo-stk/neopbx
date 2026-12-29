// Package failover is the standby server (docs/failover.md): a second
// NeoPBX install that keeps itself current from the active server's
// scheduled backups, checks each one, watches whether the active server
// answers, and takes over by an explicit command or, when an admin turns
// it on, by itself after the active server failed a number of checks in a
// row.
//
// A standby server runs without Asterisk (it holds no trunk registrations
// and writes no Asterisk configuration) until it takes over. Taking over
// restores the newest checked backup the way a restore in the console does
// and restarts; the server then starts as the active server with the
// active server's data. A hook script the admin names runs first, to move
// a floating address or a DNS name.
//
// The rule has no quorum: the standby decides alone from its own checks.
// When the active server is cut off from the standby but still serves
// phones, both run (split brain); the hook script is where an admin
// fences the old server. docs/failover.md says more.
package failover

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// The roles of a server.
const (
	RoleActive  = "active"
	RoleStandby = "standby"
)

// The keys of server_config.
const (
	SettingsKey   = "failover.settings"
	StateKey      = "failover.state"
	PassphraseKey = "failover.passphrase"
)

// Settings are the standby's settings. A server that saved none is active.
type Settings struct {
	Role string `json:"role"`
	// ActiveURL is the active server's console address; the standby asks
	// its /api/health.
	ActiveURL string `json:"active_url"`
	// TargetID is the backup target on this server that the active server
	// copies its scheduled backups to.
	TargetID int64 `json:"target_id,string"`
	// SyncMinutes is how often the target is looked at.
	SyncMinutes int `json:"sync_minutes"`
	// ProbeSeconds is how often the active server is asked;
	// FailuresToTakeOver how many failed checks in a row count as down.
	ProbeSeconds       int `json:"probe_seconds"`
	FailuresToTakeOver int `json:"failures_to_take_over"`
	// AutoTakeOver takes over by itself once the active server is down.
	AutoTakeOver bool `json:"auto_take_over"`
	// Hook is a script run before taking over, "" for none.
	Hook string `json:"hook"`
}

// Defaults are the settings of a server that saved none: active.
func Defaults() Settings {
	return Settings{Role: RoleActive, SyncMinutes: 15, ProbeSeconds: 30, FailuresToTakeOver: 6}
}

// ErrSettings names the field that does not check.
type ErrSettings struct{ Field string }

func (e *ErrSettings) Error() string { return "failover: " + e.Field + " does not check" }

// Check reports the first field out of range. An active server needs
// nothing else.
func (s Settings) Check() error {
	switch s.Role {
	case RoleActive:
		return nil
	case RoleStandby:
	default:
		return &ErrSettings{"role"}
	}
	u, err := url.Parse(s.ActiveURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return &ErrSettings{"active_url"}
	}
	switch {
	case s.TargetID <= 0:
		return &ErrSettings{"target_id"}
	case s.SyncMinutes < 5 || s.SyncMinutes > 1440:
		return &ErrSettings{"sync_minutes"}
	case s.ProbeSeconds < 10 || s.ProbeSeconds > 600:
		return &ErrSettings{"probe_seconds"}
	case s.FailuresToTakeOver < 2 || s.FailuresToTakeOver > 100:
		return &ErrSettings{"failures_to_take_over"}
	}
	if s.Hook != "" && (!filepath.IsAbs(s.Hook) || filepath.Clean(s.Hook) != s.Hook) {
		return &ErrSettings{"hook"}
	}
	return nil
}

// Read reads the saved settings.
func Read(ctx context.Context, db *store.DB) (Settings, error) {
	raw, ok, err := db.GetConfig(ctx, SettingsKey)
	if err != nil || !ok {
		return Defaults(), err
	}
	return parse(raw), nil
}

func parse(raw string) Settings {
	s := Defaults()
	if err := json.Unmarshal([]byte(raw), &s); err != nil || s.Check() != nil {
		return Defaults()
	}
	return s
}

// IsStandby reports whether the saved settings make this server a
// standby; serve reads it before the link to Asterisk starts.
func IsStandby(saved map[string]string) bool {
	raw, ok := saved[SettingsKey]
	return ok && parse(raw).Role == RoleStandby
}

// Save writes the settings on q.
func Save(ctx context.Context, q store.Querier, s Settings, now time.Time) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return setConfig(ctx, q, SettingsKey, string(raw), now)
}

func setConfig(ctx context.Context, q store.Querier, key, value string, now time.Time) error {
	err := store.PutConfig(ctx, q, key, value, now)
	return err
}

// The states of the active server as the standby sees it.
const (
	ActiveUnknown = "unknown"
	ActiveUp      = "up"
	ActiveDown    = "down"
)

// State is what the standby knows now.
type State struct {
	// Source is the active server and the target that everything below comes
	// from (Service.source). The settings may name another one by now: with
	// drops the state then.
	Source string `json:"source,omitempty"`
	// Replaced is the backup taken from the source before. The next one
	// that is taken replaces it.
	Replaced string `json:"replaced,omitempty"`

	// Backup is the newest backup taken and checked; empty before the
	// first one.
	BackupID        string    `json:"backup_id"`
	BackupCreatedAt time.Time `json:"backup_created_at"`
	BackupVersion   string    `json:"backup_version"`
	SyncedAt        time.Time `json:"synced_at"`
	// SyncError is the last sync's failure, "" when it worked.
	SyncError string    `json:"sync_error"`
	SyncTried time.Time `json:"sync_tried"`

	Active      string    `json:"active"`
	Failures    int       `json:"failures"`
	ProbedAt    time.Time `json:"probed_at"`
	TookOverAt  time.Time `json:"took_over_at"`
	TookOverWhy string    `json:"took_over_why"`
}

// LastSync is the state a standby's last sync left; empty on a server that is
// none.
func LastSync(ctx context.Context, db *store.DB) (State, error) {
	set, err := Read(ctx, db)
	if err != nil || set.Role != RoleStandby {
		return State{}, err
	}
	raw, ok, err := db.GetConfig(ctx, StateKey)
	if err != nil || !ok {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return State{}, fmt.Errorf("the standby's state: %w", err)
	}
	return st, nil
}

// Options are what a Service needs.
type Options struct {
	Config  *config.Config
	DB      *store.DB
	Version string
	// Target reads a backup target of this server with its secrets.
	Target        func(ctx context.Context, id int64) (target.Settings, error)
	TargetOptions target.Options
	// Passphrase reads the backups' passphrase, "" for none.
	Passphrase func(ctx context.Context) (string, error)
	// Restart asks the process to restart (exit status 3).
	Restart func()
	Client  *http.Client
	Now     func() time.Time
}

// Service is the standby's work.
type Service struct {
	o Options

	// settings is held while the server takes over, and while its settings
	// are saved: a takeover ends with the source it began with.
	settings sync.Mutex

	mu    sync.Mutex
	state State
	// drops counts how often with dropped a state. It tells a source that was
	// changed and changed back from one that stayed.
	drops int
	busy  bool
	// takeOverError is what stopped the last automatic takeover, "" for none.
	takeOverError string
}

// New makes the service and reads the state a run before kept.
func New(ctx context.Context, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 5 * time.Second}
	}
	s := &Service{o: o, state: State{Active: ActiveUnknown}}
	if raw, ok, err := o.DB.GetConfig(ctx, StateKey); err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &s.state)
		s.state.Active, s.state.Failures = ActiveUnknown, 0
	}
	return s
}

// State is a copy of the state.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// source names the active server and the target that set says, "" for a
// server that is no standby. A target whose settings were changed to another
// place is another source under the same id.
func (s *Service) source(ctx context.Context, set Settings) (string, error) {
	if set.Role != RoleStandby {
		return "", nil
	}
	ts, err := s.o.Target(ctx, set.TargetID)
	if err != nil {
		return "", fmt.Errorf("the backup target: %w", err)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{strings.TrimSuffix(set.ActiveURL, "/"), fmt.Sprint(set.TargetID), ts.Kind, ts.Place()}, "\x00")))
	return hex.EncodeToString(sum[:16]), nil
}

// with reads the settings and runs f with them and the state of their source.
// A checked backup and failed health checks of another source are dropped
// first: nothing of it may count for this one.
func (s *Service) with(ctx context.Context, f func(Settings, *State) error) error {
	s.mu.Lock()
	set, err := Read(ctx, s.o.DB)
	src := ""
	if err == nil {
		src, err = s.source(ctx, set)
		if err != nil && s.unchangedSince(ctx, set, s.state) {
			// The target's row does not read. Nothing was saved since the
			// backup was taken, and a takeover needs only its local file
			src, err = s.state.Source, nil
		}
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	moved := s.state.Source != src
	switch {
	case moved && s.state.Source == "" && s.unchangedSince(ctx, set, s.state):
		s.state.Source = src
	case moved:
		next := State{Source: src, Replaced: s.state.BackupID, Active: ActiveUnknown}
		if next.Replaced == "" {
			next.Replaced = s.state.Replaced
		}
		s.state = next
		s.drops++
	}
	err = f(set, &s.state)
	s.mu.Unlock()
	if moved {
		s.keep(ctx)
	}
	return err
}

// unchangedSince reports whether the backup in st is of the source set names
// where the source itself does not tell: neither the settings nor the target
// were saved after it was taken. A state of 1.3.0 or older has no source.
func (s *Service) unchangedSince(ctx context.Context, set Settings, st State) bool {
	if st.BackupID == "" {
		return false
	}
	var saved, target httpx.Time
	err := s.o.DB.QueryRow(ctx, `SELECT c.updated_at, t.updated_at FROM server_config c, backup_targets t WHERE c.key = ? AND t.id = ?`,
		SettingsKey, set.TargetID).Scan(&saved, &target)
	return err == nil && saved.Before(st.SyncedAt) && target.Before(st.SyncedAt)
}

// Current is the state, of the source the settings name now.
func (s *Service) Current(ctx context.Context) (st State, err error) {
	err = s.with(ctx, func(_ Settings, now *State) error {
		st = *now
		return nil
	})
	return st, err
}

// Change saves the settings and what extra writes with them. While the server
// takes over it answers ErrBusy.
func (s *Service) Change(ctx context.Context, set Settings, extra func(*store.Tx) error) error {
	if !s.settings.TryLock() {
		return ErrBusy
	}
	defer s.settings.Unlock()
	if err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := Save(ctx, tx, set, s.o.Now()); err != nil {
			return err
		}
		return extra(tx)
	}); err != nil {
		return err
	}
	// Dropped here already: by the next look the settings may name the source
	// from before again
	_, _ = s.Current(ctx)
	return nil
}

func (s *Service) keep(ctx context.Context) {
	s.mu.Lock()
	raw, _ := json.Marshal(s.state)
	s.mu.Unlock()
	_ = setConfig(ctx, s.o.DB, StateKey, string(raw), s.o.Now())
}

func (s *Service) event(ctx context.Context, code string, details map[string]string) {
	_ = eventlog.Write(ctx, s.o.DB, code, details, s.o.Now())
}

// The errors of a sync and a takeover the routes answer with codes.
var (
	ErrNotStandby = errors.New("failover: this server is not a standby server")
	ErrNoBackup   = errors.New("failover: no checked backup of the active server yet")
	ErrBusy       = errors.New("failover: a sync or a takeover is running")
	ErrNoneFound  = errors.New("failover: the target has no backup of the active server")
)

func (s *Service) secretFingerprint() string {
	secret, err := s.o.Config.LoadSecret()
	if err != nil {
		return ""
	}
	return backup.Fingerprint(secret)
}

// Sync takes the newest backup of the active server from the target when
// it is newer than the one the standby has, and checks it the way a
// restore would (manifest, version, checksums, passphrase, database). A
// backup this server made itself is never taken.
func (s *Service) Sync(ctx context.Context) error {
	for {
		if err := s.syncOnce(ctx); !errors.Is(err, errOtherSource) {
			return err
		}
	}
}

// errOtherSource ends a sync whose source was changed while it ran.
var errOtherSource = errors.New("failover: the standby's source was changed")

func (s *Service) syncOnce(ctx context.Context) error {
	var set Settings
	var cur State
	drops := 0
	err := s.with(ctx, func(now Settings, st *State) error {
		switch {
		case now.Role != RoleStandby:
			return ErrNotStandby
		case s.busy:
			return ErrBusy
		}
		set, cur, drops, s.busy = now, *st, s.drops, true
		return nil
	})
	if errors.Is(err, ErrNotStandby) || errors.Is(err, ErrBusy) {
		return err
	}
	prev := ""
	settle := func(st *State, err error) {
		prev, st.SyncError, st.SyncTried = st.SyncError, "", s.o.Now().UTC()
		if err != nil {
			st.SyncError = err.Error()
		}
	}
	if err != nil {
		s.mu.Lock()
		settle(&s.state, err)
		s.mu.Unlock()
	} else {
		defer func() {
			s.mu.Lock()
			s.busy = false
			s.mu.Unlock()
		}()
		var info *backup.Info
		info, err = s.fetch(ctx, set, cur)
		// Fetching and checking can take long. What came from a source that
		// is no longer the standby's, or was not in between, is not taken
		if wErr := s.with(ctx, func(_ Settings, st *State) error {
			if s.drops != drops {
				if info != nil && info.Manifest.ID != st.Replaced {
					s.prune(info.Manifest.ID)
				}
				return errOtherSource
			}
			if info != nil {
				st.BackupID, st.BackupCreatedAt, st.BackupVersion = info.Manifest.ID, info.Manifest.CreatedAt, info.Manifest.ProductVersion
				st.SyncedAt, st.Replaced = s.o.Now().UTC(), ""
			}
			settle(st, err)
			return nil
		}); wErr != nil {
			return wErr
		}
		if info != nil {
			for _, old := range []string{cur.BackupID, cur.Replaced} {
				if old != info.Manifest.ID {
					s.prune(old)
				}
			}
		}
	}
	if err != nil && prev == "" {
		s.event(ctx, eventlog.CodeFailoverSyncFailed, map[string]string{"error": err.Error()})
	}
	s.keep(ctx)
	return err
}

// fetch is the newest backup of the active server, checked and kept in the
// backup folder, nil when cur has it already.
func (s *Service) fetch(ctx context.Context, set Settings, cur State) (*backup.Info, error) {
	ts, err := s.o.Target(ctx, set.TargetID)
	if err != nil {
		return nil, fmt.Errorf("the backup target: %w", err)
	}
	tg, err := target.Open(ctx, ts, s.o.TargetOptions)
	if err != nil {
		return nil, fmt.Errorf("open the backup target: %w", err)
	}
	defer tg.Close()
	objects, err := tg.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the backup target: %w", err)
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Name > objects[j].Name })
	own := s.secretFingerprint()
	tmpDir := filepath.Join(s.o.Config.DataDir, "failover")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, err
	}
	for _, obj := range objects {
		if !target.IsBackupName(obj.Name) {
			continue
		}
		id := strings.TrimSuffix(obj.Name, ".tar")
		if id <= cur.BackupID {
			// Names sort by time; nothing newer is left
			return nil, nil
		}
		path := filepath.Join(tmpDir, obj.Name+".part")
		limit := s.o.Config.BackupUploadMaxBytes
		if obj.SizeBytes > limit {
			// Not fetched at every sync only to end at the limit
			return nil, fmt.Errorf("fetch %s: %w", obj.Name, overLimit(limit))
		}
		if err := download(ctx, tg, obj.Name, path, limit); err != nil {
			return nil, fmt.Errorf("fetch %s: %w", obj.Name, err)
		}
		m, err := backup.ReadManifest(path)
		if err != nil {
			_ = os.Remove(path)
			return nil, fmt.Errorf("%s: %w", obj.Name, err)
		}
		if m.ID != id {
			// The name decides which backup is the newest
			_ = os.Remove(path)
			return nil, fmt.Errorf("%s: %w: it is not the backup its name says", obj.Name, backup.ErrCorrupt)
		}
		if own != "" && m.SecretFingerprint == own {
			// A backup of this standby itself
			_ = os.Remove(path)
			continue
		}
		info, err := s.importChecked(ctx, path)
		_ = os.Remove(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", obj.Name, err)
		}
		return info, nil
	}
	if cur.BackupID == "" {
		return nil, ErrNoneFound
	}
	return nil, nil
}

// download copies a file of the target to path and ends at limit bytes: a
// target is not trusted, and one that never ends would fill the disk.
func download(ctx context.Context, tg target.Target, name, path string, limit int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := tg.Get(ctx, name, &upTo{w: f, left: limit, limit: limit}); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

func overLimit(limit int64) error {
	return fmt.Errorf("the file is larger than the %d bytes NEOPBX_BACKUP_UPLOAD_MAX_BYTES allows", limit)
}

// upTo writes to w and fails for what goes over the limit.
type upTo struct {
	w           io.Writer
	left, limit int64
}

func (u *upTo) Write(p []byte) (int, error) {
	if int64(len(p)) > u.left {
		return 0, overLimit(u.limit)
	}
	n, err := u.w.Write(p)
	u.left -= int64(n)
	return n, err
}

// importChecked stages the file to check it, takes the stage back, and
// keeps the file in the backup folder.
func (s *Service) importChecked(ctx context.Context, path string) (*backup.Info, error) {
	pass, err := s.passphrase(ctx)
	if err != nil {
		return nil, err
	}
	env := backup.Env{Config: s.o.Config, Store: s.o.DB, Version: s.o.Version, Now: s.o.Now}
	if _, err := backup.Stage(ctx, env, path, backup.StageOptions{Passphrase: pass}); err != nil {
		return nil, err
	}
	if err := backup.Cancel(s.o.Config.DataDir); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return backup.Import(s.o.Config.BackupDir, f, 1<<42)
}

func (s *Service) passphrase(ctx context.Context) (string, error) {
	if s.o.Passphrase == nil {
		return "", nil
	}
	return s.o.Passphrase(ctx)
}

// prune removes the backup synced before, so the folder keeps the newest.
func (s *Service) prune(previous string) {
	if previous == "" {
		return
	}
	_ = backup.Delete(s.o.Config.BackupDir, previous)
}

// Probe asks the active server's health check once and follows the rule:
// a change of the active server's state goes to the event log; with the
// automatic rule on, the standby takes over once the active server failed
// FailuresToTakeOver checks in a row and a checked backup is there.
func (s *Service) Probe(ctx context.Context) {
	var set Settings
	drops := 0
	if err := s.with(ctx, func(now Settings, _ *State) error {
		set, drops = now, s.drops
		return nil
	}); err != nil || set.Role != RoleStandby {
		return
	}
	up := s.healthy(ctx, set.ActiveURL)
	var prev, now string
	var failures int
	if err := s.with(ctx, func(_ Settings, st *State) error {
		if s.drops != drops {
			return errOtherSource
		}
		prev, st.ProbedAt = st.Active, s.o.Now().UTC()
		if up {
			st.Active, st.Failures = ActiveUp, 0
		} else if st.Failures++; st.Failures >= set.FailuresToTakeOver {
			st.Active = ActiveDown
		}
		now, failures = st.Active, st.Failures
		return nil
	}); err != nil {
		return
	}
	if prev != now {
		switch {
		case now == ActiveDown:
			s.event(ctx, eventlog.CodeFailoverActiveDown, map[string]string{"url": set.ActiveURL, "failures": fmt.Sprint(failures)})
		case now == ActiveUp && prev == ActiveDown:
			s.event(ctx, eventlog.CodeFailoverActiveBack, map[string]string{"url": set.ActiveURL})
		}
		s.keep(ctx)
	}
	if now == ActiveDown && set.AutoTakeOver {
		s.tookOver(ctx, s.TakeOver(ctx, "automatic", auditlog.Actor{Via: auditlog.ViaSystem}))
	} else if now == ActiveUp {
		s.tookOver(ctx, nil)
	}
}

// hookError is a hook script that failed, with what it printed.
type hookError struct{ failed, output string }

func (e *hookError) Error() string { return e.failed + ": " + e.output }

// tookOver tells the admin that the automatic takeover did not work. Each
// check tries it again, so the same error is told once. What a hook prints
// does not count: it can hold a time or the id of a request.
func (s *Service) tookOver(ctx context.Context, err error) {
	if errors.Is(err, ErrBusy) || ctx.Err() != nil {
		return
	}
	reason := ""
	var hook *hookError
	if errors.As(err, &hook) {
		reason = hook.failed
	} else if err != nil {
		reason = err.Error()
	}
	s.mu.Lock()
	told := s.takeOverError == reason
	s.takeOverError = reason
	s.mu.Unlock()
	if reason != "" && !told {
		s.event(ctx, eventlog.CodeFailoverTakeoverFailed, map[string]string{"error": cleantext.Cut(err.Error(), 500)})
	}
}

func (s *Service) healthy(ctx context.Context, base string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/api/health", nil)
	if err != nil {
		return false
	}
	res, err := s.o.Client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	return res.StatusCode == http.StatusOK
}

// TakeOver restores the newest checked backup and asks for a restart. why
// is "manual" or "automatic". The hook script runs first with the
// arguments "take-over" and the backup's id; a failing hook stops the
// takeover, so a floating address that did not move does not leave two
// servers answering for it.
func (s *Service) TakeOver(ctx context.Context, why string, by auditlog.Actor) error {
	if !s.settings.TryLock() {
		return ErrBusy
	}
	defer s.settings.Unlock()
	var set Settings
	id := ""
	if err := s.with(ctx, func(now Settings, st *State) error {
		switch {
		case now.Role != RoleStandby:
			return ErrNotStandby
		case s.busy:
			return ErrBusy
		}
		set, id, s.busy = now, st.BackupID, true
		return nil
	}); err != nil {
		return err
	}
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	if id == "" {
		return ErrNoBackup
	}
	info, err := backup.Get(s.o.Config.BackupDir, id)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoBackup, err)
	}
	if set.Hook != "" {
		hctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		out, err := exec.CommandContext(hctx, set.Hook, "take-over", id).CombinedOutput()
		cancel()
		if err != nil {
			return &hookError{failed: fmt.Sprintf("the hook %s: %v", set.Hook, err), output: strings.TrimSpace(string(out))}
		}
	}
	pass, err := s.passphrase(ctx)
	if err != nil {
		return err
	}
	env := backup.Env{Config: s.o.Config, Store: s.o.DB, Version: s.o.Version, Now: s.o.Now}
	staged, err := backup.Stage(ctx, env, info.Path, backup.StageOptions{Passphrase: pass})
	if err != nil {
		return err
	}
	if _, err := backup.Prepare(ctx, env, staged, "", backup.Request{RequestedBy: "failover (" + why + ")",
		TakeOver: &backup.TakeOverNote{Why: why, ActorName: by.Name, Via: by.Via, IP: by.IP}}); err != nil {
		_ = backup.Cancel(s.o.Config.DataDir)
		return err
	}
	s.mu.Lock()
	s.state.TookOverAt, s.state.TookOverWhy = s.o.Now().UTC(), why
	s.mu.Unlock()
	s.keep(ctx)
	s.event(ctx, eventlog.CodeFailoverTookOver, map[string]string{"reason": why, "backup_id": id})
	if s.o.Restart != nil {
		s.o.Restart()
	}
	return nil
}

// Run syncs and probes on the settings' intervals while the server is a
// standby; it looks at the settings every few seconds, so a change applies
// without a restart, and it syncs and probes at once when the state was
// dropped, also when the settings name the source from before again.
func (s *Service) Run(ctx context.Context) {
	var lastSync, lastProbe time.Time
	last := 0
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		var set Settings
		drops := 0
		err := s.with(ctx, func(now Settings, _ *State) error {
			set, drops = now, s.drops
			return nil
		})
		if err == nil && set.Role == RoleStandby {
			now := s.o.Now()
			if drops != last {
				last, lastSync, lastProbe = drops, time.Time{}, time.Time{}
			}
			if now.Sub(lastSync) >= time.Duration(set.SyncMinutes)*time.Minute {
				lastSync = now
				_ = s.Sync(ctx)
			}
			if now.Sub(lastProbe) >= time.Duration(set.ProbeSeconds)*time.Second {
				lastProbe = now
				s.Probe(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
