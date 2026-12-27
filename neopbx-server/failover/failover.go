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
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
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

	mu    sync.Mutex
	state State
	busy  bool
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
	set, err := Read(ctx, s.o.DB)
	if err != nil {
		return err
	}
	if set.Role != RoleStandby {
		return ErrNotStandby
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return ErrBusy
	}
	s.busy = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	err = s.sync(ctx, set)
	s.mu.Lock()
	s.state.SyncTried = s.o.Now().UTC()
	prev := s.state.SyncError
	if err != nil {
		s.state.SyncError = err.Error()
	} else {
		s.state.SyncError = ""
	}
	s.mu.Unlock()
	if err != nil && prev == "" {
		s.event(ctx, eventlog.CodeFailoverSyncFailed, map[string]string{"error": err.Error()})
	}
	s.keep(ctx)
	return err
}

func (s *Service) sync(ctx context.Context, set Settings) error {
	ts, err := s.o.Target(ctx, set.TargetID)
	if err != nil {
		return fmt.Errorf("the backup target: %w", err)
	}
	tg, err := target.Open(ctx, ts, s.o.TargetOptions)
	if err != nil {
		return fmt.Errorf("open the backup target: %w", err)
	}
	defer tg.Close()
	objects, err := tg.List(ctx)
	if err != nil {
		return fmt.Errorf("list the backup target: %w", err)
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Name > objects[j].Name })
	own := s.secretFingerprint()
	cur := s.State()
	tmpDir := filepath.Join(s.o.Config.DataDir, "failover")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return err
	}
	for _, obj := range objects {
		if !target.IsBackupName(obj.Name) {
			continue
		}
		id := strings.TrimSuffix(obj.Name, ".tar")
		if id <= cur.BackupID {
			// Names sort by time; nothing newer is left
			return nil
		}
		path := filepath.Join(tmpDir, obj.Name+".part")
		limit := s.o.Config.BackupUploadMaxBytes
		if obj.SizeBytes > limit {
			// Not fetched at every sync only to end at the limit
			return fmt.Errorf("fetch %s: %w", obj.Name, overLimit(limit))
		}
		if err := download(ctx, tg, obj.Name, path, limit); err != nil {
			return fmt.Errorf("fetch %s: %w", obj.Name, err)
		}
		m, err := backup.ReadManifest(path)
		if err != nil {
			_ = os.Remove(path)
			return fmt.Errorf("%s: %w", obj.Name, err)
		}
		if m.ID != id {
			// The name decides which backup is the newest
			_ = os.Remove(path)
			return fmt.Errorf("%s: %w: it is not the backup its name says", obj.Name, backup.ErrCorrupt)
		}
		if own != "" && m.SecretFingerprint == own {
			// A backup of this standby itself
			_ = os.Remove(path)
			continue
		}
		info, err := s.importChecked(ctx, path)
		_ = os.Remove(path)
		if err != nil {
			return fmt.Errorf("%s: %w", obj.Name, err)
		}
		s.mu.Lock()
		s.state.BackupID, s.state.BackupCreatedAt, s.state.BackupVersion = info.Manifest.ID, info.Manifest.CreatedAt, info.Manifest.ProductVersion
		s.state.SyncedAt = s.o.Now().UTC()
		s.mu.Unlock()
		s.prune(cur.BackupID)
		return nil
	}
	if cur.BackupID == "" {
		return ErrNoneFound
	}
	return nil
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
	set, err := Read(ctx, s.o.DB)
	if err != nil || set.Role != RoleStandby {
		return
	}
	up := s.healthy(ctx, set.ActiveURL)
	s.mu.Lock()
	prev := s.state.Active
	s.state.ProbedAt = s.o.Now().UTC()
	if up {
		s.state.Failures = 0
		s.state.Active = ActiveUp
	} else {
		s.state.Failures++
		if s.state.Failures >= set.FailuresToTakeOver {
			s.state.Active = ActiveDown
		}
	}
	now, failures := s.state.Active, s.state.Failures
	s.mu.Unlock()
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
		_ = s.TakeOver(ctx, "automatic", auditlog.Actor{Via: auditlog.ViaSystem})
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
	set, err := Read(ctx, s.o.DB)
	if err != nil {
		return err
	}
	if set.Role != RoleStandby {
		return ErrNotStandby
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return ErrBusy
	}
	s.busy = true
	id := s.state.BackupID
	s.mu.Unlock()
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
			return fmt.Errorf("the hook %s: %v: %s", set.Hook, err, strings.TrimSpace(string(out)))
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
	plan, err := backup.Prepare(ctx, env, staged, "")
	if err != nil {
		_ = backup.Cancel(s.o.Config.DataDir)
		return err
	}
	plan.RequestedBy = "failover (" + why + ")"
	plan.TakeOver = &backup.TakeOverNote{Why: why, ActorName: by.Name, Via: by.Via, IP: by.IP}
	if err := backup.SavePlan(s.o.Config.DataDir, plan); err != nil {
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
// without a restart.
func (s *Service) Run(ctx context.Context) {
	var lastSync, lastProbe time.Time
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		set, err := Read(ctx, s.o.DB)
		if err == nil && set.Role == RoleStandby {
			now := s.o.Now()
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
