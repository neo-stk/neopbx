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
// Before it takes over by itself, it asks the witness (witness.go): the backup
// target, where the active server leaves signs of life. docs/failover.md says
// what that guards against and what not.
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
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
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
	// Witness has an automatic takeover look for the active server's signs of
	// life on the backup target first; nil while nobody decided (UsesWitness).
	Witness *bool `json:"witness,omitempty"`
	// Hook is a script run before taking over, "" for none.
	Hook string `json:"hook"`
}

// UsesWitness reports whether the witness is on. It is unless somebody turned
// it off, but for an automatic takeover from before there was one: where the
// target stands beside the active server, a power cut takes both, and the
// standby would not take over any more.
func (s Settings) UsesWitness() bool {
	if s.Witness == nil {
		return !s.AutoTakeOver
	}
	return *s.Witness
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
	// DueBy is when the active server's next scheduled backup has to be here,
	// from the newest one with a schedule; zero without any.
	DueBy    time.Time `json:"due_by,omitzero"`
	SyncedAt time.Time `json:"synced_at"`
	// SyncError is the last sync's failure, "" when it worked.
	SyncError string    `json:"sync_error"`
	SyncTried time.Time `json:"sync_tried"`
	// Dropped says why the backup there was no longer counts
	// (dropUnvouched), "" once one is taken; DroppedTold is when the event
	// log last said so.
	Dropped     string    `json:"dropped,omitempty"`
	DroppedTold time.Time `json:"dropped_told"`

	Active   string `json:"active"`
	Failures int    `json:"failures"`
	// FailingSince is when the first of the failures was, zero without any.
	FailingSince time.Time `json:"failing_since,omitzero"`
	ProbedAt     time.Time `json:"probed_at"`
	TookOverAt   time.Time `json:"took_over_at"`
	TookOverWhy  string    `json:"took_over_why"`

	// Witness is what the active server's signs of life say.
	Witness Witness `json:"witness,omitzero"`

	// Attempts is how far automatic takeovers got that did not go through.
	Attempts Attempts `json:"attempts,omitzero"`
}

// Attempts keeps automatic takeovers apart from each other, also over a
// restart: each unpacks the backup, and the hook runs only until it worked
// once. Then the address is here, and the ones after it go on without the hook.
type Attempts struct {
	// Hook is the hook script that worked, "" for none, and Moved is when. Until
	// the takeover is through or the rule is turned off, however long that
	// takes, Admin home and the event say that the address is here.
	Hook  string    `json:"hook,omitempty"`
	Moved time.Time `json:"moved,omitzero"`
	// Error is why the last one did not go through.
	Error string `json:"error,omitempty"`
	// Tries counts them, and Next is when the next one may begin.
	Tries int       `json:"tries,omitempty"`
	Next  time.Time `json:"next,omitzero"`
}

// tryAgain is how long an automatic takeover waits after so many that did not
// go through: a minute, then twice as long each time, up to ten minutes.
func tryAgain(tries int) time.Duration {
	return min(time.Minute<<min(max(tries-1, 0), 4), 10*time.Minute)
}

// LastSync is the state a standby's last sync left; empty on a server that is
// none, and for a state that does not read, as for the standby itself (New).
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
		logging.Logf("failover", "WARN: the standby's state does not read and counts as none until the next sync: %v", err)
		return State{}, nil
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
	// Seal and Open keep the key of the active server's signs of life.
	Seal, Open func(string) (string, error)
	// CopiesTo are the targets the backup schedule sends to, none while it is
	// off: where an active server's standby may be waiting.
	CopiesTo func(ctx context.Context) ([]target.Settings, error)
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

	// places are the targets this server leaves signs of life at, by
	// target.Settings.Place. Only Run uses them.
	places map[string]*signs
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
		if w := &s.state.Witness; w.Count > 0 {
			// The wait for the next sign begins anew: this server was off
			w.SeenAt = o.Now()
		}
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
	if set.Witness == nil && set.AutoTakeOver {
		// Turned on now, and not from before there was a witness
		if was, err := Read(ctx, s.o.DB); err != nil {
			return err
		} else if !was.AutoTakeOver || was.Role != RoleStandby {
			on := true
			set.Witness = &on
		}
	}
	if err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := Save(ctx, tx, set, s.o.Now()); err != nil {
			return err
		}
		return extra(tx)
	}); err != nil {
		return err
	}
	// Dropped here already: by the next look the settings may name the source
	// from before again. What was changed may be why a takeover did not go
	// through, so the next one waits no longer
	_ = s.with(ctx, func(now Settings, st *State) error {
		if !now.AutoTakeOver || st.Attempts.Hook != now.Hook {
			st.Attempts.Hook, st.Attempts.Moved = "", time.Time{}
		}
		st.Attempts.Tries, st.Attempts.Next = 0, time.Time{}
		return nil
	})
	s.keep(ctx)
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

// Sync takes the newest backup of the active server from the target when
// it is newer than the one the standby has, and checks it the way a
// restore would (manifest, signature, version, checksums, passphrase,
// database). A file that does not pass is left out and the next older one
// tried; the sync's error names it. A backup this server made itself is never
// taken.
//
// The error is a *LeftOutError when the standby has a checked backup all the
// same.
func (s *Service) Sync(ctx context.Context) error {
	for {
		if err := s.syncOnce(ctx); !errors.Is(err, errOtherSource) {
			return err
		}
	}
}

// LeftOutError names a file a sync left out while the standby has a checked
// backup, the one it had or an older one it took: the sync did what it can.
type LeftOutError struct{ err error }

func (e *LeftOutError) Error() string { return e.err.Error() }
func (e *LeftOutError) Unwrap() error { return e.err }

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
		if s.dropUnvouched(cur.BackupID) {
			cur.BackupID = ""
		}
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
				st.Dropped, st.DroppedTold = "", time.Time{}
				st.DueBy = dueBy(info.Manifest.OverdueAt, info.SizeBytes)
			}
			if err == nil {
				err = overdue(*st, s.o.Now())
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
	s.mu.Lock()
	now, dropped := s.o.Now().UTC(), s.state.Dropped
	tell := dropped != "" && now.Sub(s.state.DroppedTold) >= droppedAgain
	if tell {
		s.state.DroppedTold = now
	}
	s.mu.Unlock()
	switch {
	case tell:
		// Also while an error is shown already
		s.event(ctx, eventlog.CodeFailoverSyncFailed, map[string]string{"error": dropped})
	case err != nil && prev == "":
		s.event(ctx, eventlog.CodeFailoverSyncFailed, map[string]string{"error": err.Error()})
	}
	s.keep(ctx)
	return err
}

// fetch is the newest backup of the active server that passes, checked and
// kept in the backup folder, nil when cur has it already. Its error names the
// first file refused, also beside an older backup.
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
	pass, err := s.passphrase(ctx)
	if err != nil {
		return nil, err
	}
	// The first file refused stays the sync's error, also when an older one
	// is taken in its place
	var refused error
	var n tries
	for _, obj := range objects {
		if !target.IsBackupName(obj.Name) {
			continue
		}
		// Names sort by time; nothing newer is left
		if strings.TrimSuffix(obj.Name, ".tar") <= cur.BackupID || n.opened == maxOpened || n.fetched == maxFetched {
			break
		}
		if n.read == maxRead {
			if refused == nil && cur.BackupID == "" {
				return nil, s.noneFound(n, fmt.Sprintf(" among its %d newest files", maxRead))
			}
			break
		}
		info, err := s.take(ctx, tg, obj, pass, &n)
		if err != nil {
			err = fmt.Errorf("%s: %w", obj.Name, err)
			if !ofTheFile(err) {
				return nil, err
			}
			if refused == nil {
				refused = err
			}
			continue
		}
		if info == nil {
			continue
		}
		return info, leftOut(refused)
	}
	switch {
	case cur.BackupID != "":
		return nil, leftOut(refused)
	case refused != nil:
		return nil, refused
	}
	return nil, s.noneFound(n, "")
}

// noneFound is ErrNoneFound with what the sync left out as this server's own,
// and why: a copy of the active server, or the other server of a takeover with
// an older NeoPBX, looks like this one.
func (s *Service) noneFound(n tries, where string) error {
	file := filepath.Join(s.o.Config.DataDir, backup.ServerIDFile)
	why := ""
	if n.ownID > 0 {
		why += fmt.Sprintf("; it left out %d with this server's own id. If this server is a copy of the active one, delete %s here and sync again", n.ownID, file)
	}
	if n.ownSecret > 0 {
		why += fmt.Sprintf("; it left out %d that have this server's secret and do not say which server made them. If the active server did, update it: its next backup says so", n.ownSecret)
	}
	if n.unread > 0 {
		why += fmt.Sprintf("; it left out %d with this server's secret, as %s does not read, which tells this server's backups from others", n.unread, file)
	}
	return fmt.Errorf("%w%s%s", ErrNoneFound, where, why)
}

// A backup has onItsWay to get to the target, and more for its size at a slow
// line's bytes a second, before it is missing.
const (
	onItsWay    = time.Hour
	slowestCopy = 1 << 20
)

// dueBy is when the backup after one of size bytes is missing, zero for one
// that names no schedule.
func dueBy(overdue time.Time, size int64) time.Time {
	if overdue.IsZero() {
		return overdue
	}
	return overdue.Add(onItsWay + time.Duration(size/slowestCopy)*time.Second)
}

// overdue is the error of a standby whose active server has sent nothing for
// longer than its schedule says: its backup or the copy to the target fails, or
// the schedule was changed. A takeover would lose all that came since. A backup
// made by hand brings the schedule of then, or none, and so ends it.
func overdue(st State, now time.Time) error {
	if st.BackupID == "" || st.DueBy.IsZero() || !now.After(st.DueBy) {
		return nil
	}
	return leftOut(fmt.Errorf("no new backup of the active server came by %s, and the newest here is from %s. Look at the backups and their target on the active server. "+
		"If their schedule was changed or turned off there, make a backup by hand with a copy to this target: it ends this message",
		st.DueBy.UTC().Format("2006-01-02 15:04 UTC"), st.BackupCreatedAt.UTC().Format("2006-01-02 15:04 UTC")))
}

// leftOut is err for a standby that has a checked backup, nil for nil.
func leftOut(err error) error {
	if err == nil {
		return nil
	}
	return &LeftOutError{err}
}

// tries counts what one sync does with files it may then refuse, and does
// again at the next one: the start of a file is a request to the target,
// trying the passphrase takes a second and 256 MB of memory, and damage shows
// only once a file is fetched whole.
type tries struct {
	read, opened, fetched int
	// This server's own files that were left out: by the id they name, by the
	// secret of those that name none, and by the secret as its id does not read
	ownID, ownSecret, unread int
}

const (
	maxRead    = 100
	maxOpened  = 10
	maxFetched = 3
)

// errUnvouched says what an admin does about a backup without a passphrase
// that nothing shows to be the active server's.
var errUnvouched = errors.New("this backup has no passphrase, and nothing shows that the active server made it. Give the active server's backup schedule a passphrase and enter the same one here")

// errTooLarge is a file over the limit of downloads.
var errTooLarge = errors.New("the file is too large")

// ofTheFile reports whether an error is one of that file, so an older one may
// do. A target, a disk or a setting that fails is not: it would refuse the
// next one too.
func ofTheFile(err error) bool {
	for _, e := range []error{backup.ErrNotBackup, backup.ErrFormat, backup.ErrCorrupt, backup.ErrNewer,
		backup.ErrDialect, backup.ErrPassphrase, errUnvouched, errTooLarge} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func (s *Service) env() backup.Env {
	return backup.Env{Config: s.o.Config, Store: s.o.DB, Version: s.o.Version, Now: s.o.Now}
}

// unvouched turns the errors of a backup nothing vouches for into the one
// that says what to do.
func unvouched(err error) error {
	if errors.Is(err, backup.ErrUnsigned) || errors.Is(err, backup.ErrForeign) {
		return errUnvouched
	}
	return err
}

// take checks a file of the target, fetches it, checks it as a restore would
// and keeps it in the backup folder. It answers nil for a backup of this
// standby itself. A target is not trusted: what says that the active server
// made the backup is the saved passphrase, or a signature with a secret this
// server has (backup.Vouched).
func (s *Service) take(ctx context.Context, tg target.Target, obj target.Object, pass string, n *tries) (*backup.Info, error) {
	limit := s.o.Config.BackupUploadMaxBytes
	if obj.SizeBytes > limit {
		// Not fetched at every sync only to end at the limit
		return nil, fmt.Errorf("fetch: %w", overLimit(limit))
	}
	env := s.env()
	// Its start first, so a file that is refused is not fetched
	n.read++
	m, err := backup.CheckRemote(ctx, env, tg, obj.Name, nil)
	if err != nil {
		return nil, unvouched(err)
	}
	if backup.MadeHere(env, m) {
		switch {
		case m.ServerID == "":
			n.ownSecret++
		case backup.ServerID(s.o.Config.DataDir) == "":
			n.unread++
		default:
			n.ownID++
		}
		return nil, nil
	}
	if err := backup.Vouched(env, m); err != nil {
		return nil, unvouched(err)
	}
	if m.Encrypted {
		n.opened++
		if _, err := backup.CheckRemote(ctx, env, tg, obj.Name, &pass); err != nil {
			return nil, err
		}
	}
	n.fetched++
	path := filepath.Join(s.o.Config.DataDir, "failover", obj.Name+".part")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	defer os.Remove(path)
	if err := download(ctx, tg, obj.Name, path, limit); err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	// What came is what counts
	if m, err = backup.ReadManifest(path); err != nil {
		return nil, err
	}
	if backup.FileName(m.ID) != obj.Name {
		// The name decides which backup is the newest
		return nil, fmt.Errorf("%w: it is not the backup its name says", backup.ErrCorrupt)
	}
	if err := backup.Vouched(env, m); err != nil {
		return nil, unvouched(err)
	}
	return s.importChecked(ctx, path, pass)
}

// droppedAgain is when the event log says again that there is no backup to
// take over with: a little later than the longest interval of the alert mails
// (alerts, a day), which leave out an event within it.
const droppedAgain = 24*time.Hour + 5*time.Minute

// dropUnvouched lets go of a stored backup nothing vouches for, or whose file
// is gone, so the sync takes the newest one that passes, and keeps why in the
// state. A file that is there stays in the backup folder, where an admin may
// restore it by its name. It reports whether it let go of the backup id.
func (s *Service) dropUnvouched(id string) bool {
	if id == "" {
		return false
	}
	info, err := backup.Get(s.o.Config.BackupDir, id)
	if err == nil {
		err = backup.Vouched(s.env(), info.Manifest)
	}
	switch {
	case errors.Is(err, backup.ErrNotFound):
		err = fmt.Errorf("the stored backup %s is no longer in the backup folder, so there is none to take over with", backup.FileName(id))
	case errors.Is(err, backup.ErrUnsigned), errors.Is(err, backup.ErrCorrupt), errors.Is(err, backup.ErrNotBackup):
		err = fmt.Errorf("the stored backup %s does not count, so there is none to take over with: %w", backup.FileName(id), unvouched(err))
	default:
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.BackupID != id {
		// The source was changed meanwhile, which dropped it already
		return false
	}
	logging.Logf("failover", "WARN: %v", err)
	s.state.BackupID, s.state.BackupCreatedAt, s.state.BackupVersion = "", time.Time{}, ""
	s.state.Dropped, s.state.DroppedTold = err.Error(), time.Time{}
	return true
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
	return fmt.Errorf("%w: it is larger than the %d bytes NEOPBX_BACKUP_UPLOAD_MAX_BYTES allows", errTooLarge, limit)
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
func (s *Service) importChecked(ctx context.Context, path, pass string) (*backup.Info, error) {
	staged, err := backup.Stage(ctx, s.env(), path, backup.StageOptions{Passphrase: pass})
	if err != nil {
		return nil, err
	}
	if err := errors.Join(s.learn(ctx, staged), backup.Cancel(s.o.Config.DataDir)); err != nil {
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
	s.lookAtWitness(ctx, set)
	var prev, now string
	var failures int
	var att Attempts
	var kept error
	waited, soon := false, false
	if err := s.with(ctx, func(_ Settings, st *State) error {
		if s.drops != drops {
			return errOtherSource
		}
		prev, st.ProbedAt = st.Active, s.o.Now().UTC()
		if up {
			st.Active, st.Failures, st.FailingSince = ActiveUp, 0, time.Time{}
		} else {
			if st.Failures++; st.Failures == 1 {
				st.FailingSince = s.o.Now()
			}
			if st.Failures >= set.FailuresToTakeOver {
				st.Active = ActiveDown
			}
		}
		now, failures = st.Active, st.Failures
		if set.AutoTakeOver && st.Attempts.Hook != set.Hook {
			st.Attempts.Hook, st.Attempts.Moved = "", time.Time{}
		}
		if now == ActiveUp && st.Attempts.Hook == "" {
			st.Attempts = Attempts{}
		}
		att = st.Attempts
		// Once the hook moved the address, there is no way back
		waits := ""
		if set.AutoTakeOver && now == ActiveDown && att.Hook == "" {
			is := st.Witness.Now(set, s.o.Now())
			if soon = is == WitnessAlive && !st.Witness.aliveNow(st.FailingSince); !soon && keepsBack(is) != nil {
				waits, kept = is, keepsBack(is)
			}
		}
		waited, st.Witness.Waits = waits != st.Witness.Waits, waits
		return nil
	}); err != nil {
		return
	}
	if waited {
		s.keep(ctx)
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
	// Once the hook moved the address, this server may be the one that answers
	// the check
	if soon {
		// The last sign was from before the first failed check: the server just
		// died, or its next sign is due. Either shows soon
		return
	}
	if kept != nil {
		s.tookOver(ctx, kept)
	} else if set.AutoTakeOver && (now == ActiveDown || att.Hook != "") {
		if !s.o.Now().Before(att.Next) {
			s.tookOver(ctx, s.TakeOver(ctx, whyAutomatic, auditlog.Actor{Via: auditlog.ViaSystem}))
		}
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
	next := ""
	if reason != "" && s.state.Attempts.Hook != "" {
		next = addressMoved
	}
	told := s.takeOverError == reason+next
	s.takeOverError = reason + next
	s.mu.Unlock()
	if reason != "" && !told {
		s.event(ctx, eventlog.CodeFailoverTakeoverFailed, map[string]string{"error": cleantext.Cut(err.Error(), 500) + next})
	}
}

// addressMoved follows the error of a takeover whose hook worked.
const addressMoved = ". The hook moved the address to this server, which goes on by itself until it has taken over: the old server must not run beside it. If you moved the address back, turn off automatic takeover"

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

// whyAutomatic is the why of a takeover by the rule.
const whyAutomatic = "automatic"

// TakeOver restores the newest checked backup and asks for a restart. why
// is "manual" or whyAutomatic. The hook script runs with the arguments
// "take-over" and the backup's id once the backup is unpacked and checked and
// this server can take it; a failing hook stops the takeover, so a floating
// address that did not move does not leave two servers answering for it. An
// automatic takeover after one whose hook worked goes on without it.
func (s *Service) TakeOver(ctx context.Context, why string, by auditlog.Actor) (err error) {
	if !s.settings.TryLock() {
		return ErrBusy
	}
	defer s.settings.Unlock()
	var set Settings
	id, moved := "", false
	if err := s.with(ctx, func(now Settings, st *State) error {
		switch {
		case now.Role != RoleStandby:
			return ErrNotStandby
		case s.busy:
			return ErrBusy
		}
		set, id, s.busy = now, st.BackupID, true
		moved = why == whyAutomatic && now.Hook != "" && st.Attempts.Hook == now.Hook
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
	env := s.env()
	if err := backup.Vouched(env, info.Manifest); err != nil {
		return fmt.Errorf("%w: %v", ErrNoBackup, unvouched(err))
	}
	if why == whyAutomatic {
		// Before it begins: a server that stops in between, or whose start
		// takes the restore back, does not begin again at once
		s.attempt(ctx, func(a *Attempts) { a.Tries++ })
		defer func() {
			if err != nil {
				s.attempt(ctx, func(a *Attempts) { a.Error = cleantext.Cut(err.Error(), 500) })
			}
		}()
	}
	// All that can fail comes before the hook, as nothing takes that back
	pass, err := s.passphrase(ctx)
	if err != nil {
		return err
	}
	staged, err := backup.Stage(ctx, env, info.Path, backup.StageOptions{Passphrase: pass})
	if err != nil {
		return err
	}
	prepared := false
	defer func() {
		if !prepared {
			_ = backup.Cancel(s.o.Config.DataDir)
		}
	}()
	if err := backup.CheckPrepare(env, staged); err != nil {
		return err
	}
	if set.Hook != "" && !moved {
		out, err := runHook(ctx, set.Hook, id)
		if err != nil {
			return &hookError{failed: fmt.Sprintf("the hook %s: %v", set.Hook, err), output: strings.TrimSpace(string(out))}
		}
		if why == whyAutomatic {
			s.attempt(ctx, func(a *Attempts) { a.Hook, a.Moved = set.Hook, s.o.Now().UTC() })
		}
	}
	if _, err := backup.Prepare(ctx, env, staged, "", backup.Request{RequestedBy: "failover (" + why + ")",
		TakeOver: &backup.TakeOverNote{Why: why, ActorName: by.Name, Via: by.Via, IP: by.IP}}); err != nil {
		return err
	}
	prepared = true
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

// attempt changes what is kept of the automatic takeovers and counts the wait
// for the next one from now.
func (s *Service) attempt(ctx context.Context, change func(*Attempts)) {
	s.mu.Lock()
	change(&s.state.Attempts)
	s.state.Attempts.Next = s.o.Now().UTC().Add(tryAgain(s.state.Attempts.Tries))
	s.mu.Unlock()
	// Also while the server stops: a hook that worked is not forgotten
	s.keep(context.WithoutCancel(ctx))
}

// Run syncs and probes on the settings' intervals while the server is a
// standby; it looks at the settings every few seconds, so a change applies
// without a restart, and it syncs and probes at once when the state was
// dropped, also when the settings name the source from before again.
func (s *Service) Run(ctx context.Context) {
	var lastSync, lastProbe, lastSign time.Time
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
		if now := s.o.Now(); err == nil && set.Role == RoleActive && now.Sub(lastSign) >= signEvery {
			lastSign = now
			s.giveSigns(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
