package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// The saved settings of the schedule.
const (
	keySchedule           = "backup.schedule"
	keySchedulePassphrase = "backup.schedule_passphrase"
	keyLastOperation      = "backup.last_operation"
)

// ErrBusy is the error when a backup or restore runs already.
var ErrBusy = errors.New("a backup or restore is running")

// Operation is a backup or restore the service runs in the background.
type Operation struct {
	ID string `json:"id"`
	// Kind is "backup" or "restore"; Trigger "manual" or "schedule".
	Kind    string `json:"kind"`
	Trigger string `json:"trigger"`
	// State is "running", "succeeded", "failed" or, for a restore that
	// is prepared and waits for the server's restart, "restarting".
	State string `json:"state"`
	// Step names what runs: "database", "upload", "retention", "download",
	// "check",
	// "safety_backup", "prepare", and "speech" while the backup waits for
	// the conversion of recording transcripts (see Speech).
	Step       string         `json:"step"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	BackupID   string         `json:"backup_id"`
	ErrorCode  string         `json:"error_code"`
	Error      string         `json:"error"`
	Uploads    []UploadResult `json:"uploads"`
	// SafetyBackupID is the backup a restore made of the install first.
	SafetyBackupID string `json:"safety_backup_id"`
	// TargetID and TargetName are the target a restore fetches its backup
	// from, zero for a backup that is on the server.
	TargetID   int64  `json:"target_id,omitempty"`
	TargetName string `json:"target_name,omitempty"`
	// Unsigned says nothing vouched for the backup of a restore from a
	// target and the person confirmed it.
	Unsigned bool `json:"unsigned,omitempty"`
	// Speech is how far the conversion of recording transcripts got that
	// the backup waits for before it copies the database (step "speech"),
	// nil when it did not wait.
	Speech *SpeechProgress `json:"speech"`
	actor  auditlog.Actor
}

// SpeechProgress is how many recordings with transcripts the conversion
// did of those it had to do.
type SpeechProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// speech returns the progress report of a backup in op: it shows the
// step "speech" while recordings are left, then the step it was in.
func (s *Service) speech(op *Operation) func(storage.Converted) {
	before := ""
	return func(c storage.Converted) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if c.Total == 0 {
			return
		}
		if op.Step != "speech" {
			before = op.Step
			op.Step = "speech"
		}
		op.Speech = &SpeechProgress{Done: c.Done, Total: c.Total}
		if c.Done >= c.Total {
			op.Step = before
		}
	}
}

// UploadResult is the copy of a backup to one target.
type UploadResult struct {
	TargetID   int64  `json:"target_id"`
	TargetName string `json:"target_name"`
	OK         bool   `json:"ok"`
	Error      string `json:"error"`
}

// Options set up the service.
type Options struct {
	Env    Env
	Sealer *auth.Sealer
	// Clock drives the schedule; nil is the real clock.
	Clock clock.Clock
	// Restart asks the process to restart (exit 3); nil leaves a prepared
	// restore waiting for a restart by hand.
	Restart func()
	// Notify hears of every failed operation, after its audit entry.
	Notify func(op Operation)
	// Targets are the dial options of the targets.
	Targets target.Options
	// Full reports whether the disk of the backup folder would count as
	// full with more bytes on it; nil never says so.
	Full func(ctx context.Context, more int64) bool
	// Paused reports whether the schedule makes no backups for now; nil never
	// says so.
	Paused func() bool
}

// Service runs backups and restores one at a time, the schedule, and
// keeps the targets.
type Service struct {
	env           Env
	sealer        *auth.Sealer
	clock         clock.Clock
	restart       func()
	notify        func(op Operation)
	targetOptions target.Options
	full          func(ctx context.Context, more int64) bool
	paused        func() bool

	mu      sync.Mutex
	running *Operation
	last    *Operation
	timer   clock.Timer
	// lookTimer looks again for targets that are away (watchAway).
	lookTimer clock.Timer
	nextRun   time.Time
	ctx       context.Context
	stop      context.CancelFunc
	wg        sync.WaitGroup

	// passphraseMu makes one passphrase check of a remote backup run at a
	// time.
	passphraseMu sync.Mutex
}

// NewService makes the service; Start arms the schedule.
func NewService(o Options) *Service {
	c := o.Clock
	if c == nil {
		c = clock.Real()
	}
	env := o.Env
	if env.Now == nil {
		env.Now = c.Now
	}
	s := &Service{env: env, sealer: o.Sealer, clock: c, restart: o.Restart, notify: o.Notify, targetOptions: o.Targets, full: o.Full, paused: o.Paused}
	s.ctx, s.stop = context.WithCancel(context.Background())
	return s
}

// Env is the install the service works on.
func (s *Service) Env() Env { return s.env }

// Start reads the last operation, reports a restore this start rolled
// back, and arms the schedule.
func (s *Service) Start(ctx context.Context) {
	if raw, ok, err := s.env.Store.GetConfig(ctx, keyLastOperation); err == nil && ok {
		var op Operation
		if json.Unmarshal([]byte(raw), &op) == nil {
			s.mu.Lock()
			s.last = &op
			s.mu.Unlock()
		}
	}
	if a, err := TakeFailedAttempt(s.env.Config.DataDir); err != nil {
		log.Printf("WARN: backup: read the restore the start rolled back: %v", err)
	} else if a != nil {
		s.restoreRolledBack(ctx, a)
	}
	s.Rearm(ctx)
	s.watchAway(ctx)
}

// StartError is a restore the server's start rolled back; Code is the
// attempt's (restore_failed, restore_interrupted).
type StartError struct{ Code string }

func (e *StartError) Error() string {
	return "the restore was rolled back at the server's start (" + e.Code + ")"
}

// restoreRolledBack ends the restore that waited for the restart as
// failed: the last operation says so, the audit log has
// backup.restore_failed with the name of who asked for it, and the
// owners hear of it as of any failed operation.
func (s *Service) restoreRolledBack(ctx context.Context, a *Attempt) {
	s.mu.Lock()
	op := &Operation{ID: newOpID(), Kind: "restore", Trigger: "manual", StartedAt: a.At, BackupID: a.BackupID, Uploads: []UploadResult{}}
	if l := s.last; l != nil && l.Kind == "restore" && l.State == "restarting" {
		c := *l
		op = &c
	}
	op.State = "running"
	op.actor = auditlog.Actor{ID: a.RequestedByID, Name: a.RequestedBy, Via: auditlog.ViaSystem}
	s.mu.Unlock()
	s.finish(ctx, op, &StartError{Code: a.Code})
}

// Stop disarms the schedule and waits for a running operation.
func (s *Service) Stop() {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.lookTimer != nil {
		s.lookTimer.Stop()
	}
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
}

// Status is the running operation and the last finished one, nil for
// none, and the schedule's next run (zero when it is off).
func (s *Service) Status() (running, last *Operation, next time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil {
		r := *s.running
		running = &r
	}
	if s.last != nil {
		l := *s.last
		last = &l
	}
	return running, last, s.nextRun
}

func newOpID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// begin marks an operation as running, ErrBusy when one runs.
func (s *Service) begin(kind, trigger string, actor auditlog.Actor) (*Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil {
		return nil, ErrBusy
	}
	if p, err := readPlan(s.env.Config.DataDir); err != nil {
		return nil, err
	} else if p != nil {
		return nil, ErrPending
	}
	op := &Operation{ID: newOpID(), Kind: kind, Trigger: trigger, State: "running", StartedAt: s.clock.Now().UTC(),
		Uploads: []UploadResult{}, actor: actor}
	s.running = op
	return op, nil
}

func (s *Service) step(op *Operation, step string) {
	s.mu.Lock()
	op.Step = step
	s.mu.Unlock()
}

// finish ends an operation: its audit entry, the saved last operation and,
// for a failure, the notification.
func (s *Service) finish(ctx context.Context, op *Operation, err error) {
	s.mu.Lock()
	op.FinishedAt = s.clock.Now().UTC()
	switch {
	case err != nil:
		op.State = "failed"
		op.ErrorCode = ErrorCode(err)
		op.Error = err.Error()
	case op.State == "running":
		op.State = "succeeded"
	}
	done := *op
	s.mu.Unlock()
	// Saved before Status says it is over: whoever stops the server then
	// finds the operation again at the next start
	if raw, mErr := json.Marshal(done); mErr == nil {
		if sErr := s.env.Store.SetConfig(ctx, keyLastOperation, string(raw)); sErr != nil {
			log.Printf("WARN: backup: save the last operation: %v", sErr)
		}
	}
	s.mu.Lock()
	s.running = nil
	s.last = &done
	s.mu.Unlock()
	details := map[string]any{"backup_id": done.BackupID, "trigger": done.Trigger}
	if done.TargetName != "" {
		details["target_id"], details["target"] = fmt.Sprint(done.TargetID), done.TargetName
	}
	if err != nil {
		details["error"] = done.ErrorCode
	}
	entry := func(action string) auditlog.Entry {
		return auditlog.Entry{Action: action, TargetType: "backup", TargetID: done.BackupID, Details: details}
	}
	var aErr error
	switch {
	case done.Kind == "backup" && err == nil:
		aErr = auditlog.Write(ctx, s.env.Store, done.actor, entry("backup.created"))
	case done.Kind == "backup":
		aErr = auditlog.Write(ctx, s.env.Store, done.actor, entry("backup.failed"))
	case done.Kind == "restore" && err != nil:
		aErr = auditlog.Write(ctx, s.env.Store, done.actor, entry("backup.restore_failed"))
	}
	if aErr != nil {
		log.Printf("WARN: backup: audit entry: %v", aErr)
	}
	for _, u := range done.Uploads {
		if !u.OK {
			if aErr := auditlog.Write(ctx, s.env.Store, done.actor, auditlog.Entry{Action: "backup.upload_failed", TargetType: "backup_target",
				TargetID: fmt.Sprint(u.TargetID), Details: map[string]any{"backup_id": done.BackupID}}); aErr != nil {
				log.Printf("WARN: backup: audit entry: %v", aErr)
			}
		}
	}
	failed := err != nil
	for _, u := range done.Uploads {
		failed = failed || !u.OK
	}
	if failed && s.notify != nil {
		s.notify(done)
	}
}

// ErrorCode is the stable word of a backup error for the API.
func ErrorCode(err error) string {
	codes := []struct {
		err  error
		code string
	}{
		{ErrBusy, "backup_busy"}, {ErrPending, "restore_pending"}, {ErrPassphrase, "backup_passphrase_wrong"},
		{ErrPassphraseShort, "backup_passphrase_short"}, {ErrCorrupt, "backup_corrupt"}, {ErrNotBackup, "backup_not_backup"},
		{ErrFormat, "backup_newer"}, {ErrNewer, "backup_newer"}, {ErrDialect, "backup_database_kind"},
		{ErrSecret, "backup_secret_missing"}, {ErrSecretEnv, "backup_secret_env"}, {ErrPostgresTools, "backup_postgres_tools"},
		{ErrNotFound, "backup_not_found"}, {ErrLeaveOut, "backup_leave_out"}, {ErrTargetNotFound, "backup_target_not_found"},
		{ErrTooLarge, "backup_too_large"}, {ErrExists, "backup_exists"}, {ErrSpeechStalled, "backup_speech_stalled"},
		{ErrSpeechFailed, "backup_speech_failed"}, {ErrUnsigned, "backup_unsigned"}, {ErrNoSpace, "backup_no_space"},
		{ErrForeign, "backup_secret_missing"}, {ErrUsedByStandby, "backup_used_by_standby"}, {target.ErrHostKey, "backup_target_host_key"},
	}
	for _, c := range codes {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	if te := (*TargetError)(nil); errors.As(err, &te) {
		return "backup_target_failed"
	}
	if se := (*StartError)(nil); errors.As(err, &se) && se.Code != "" {
		return se.Code
	}
	return "backup_failed"
}

// BackupRequest is a backup an admin asks for.
type BackupRequest struct {
	Name       string
	Passphrase string
	LeaveOut   []string
	TargetIDs  []int64
	// EnvFile is the settings file's content when the server cannot read
	// it (the Docker install's manager hands it in), nil for none.
	EnvFile []byte
}

// StartBackup starts a backup in the background and returns its
// operation. The request is checked before it starts.
func (s *Service) StartBackup(ctx context.Context, req BackupRequest, actor auditlog.Actor) (*Operation, error) {
	if req.Passphrase != "" && len([]rune(req.Passphrase)) < MinPassphraseLength {
		return nil, ErrPassphraseShort
	}
	for _, id := range req.TargetIDs {
		if _, err := s.Target(ctx, id); err != nil {
			return nil, err
		}
	}
	// Where the schedule sends its backups too, a standby goes on waiting for
	// the next one of it. Elsewhere, and without a schedule, nothing is due
	var overdue time.Duration
	sch, err := s.Schedule(ctx)
	if err != nil {
		return nil, err
	}
	if sch.Enabled && !s.env.Config.BackupScheduleOff && !slices.ContainsFunc(req.TargetIDs, func(id int64) bool { return !slices.Contains(sch.TargetIDs, id) }) {
		overdue = sch.OverdueAfter()
	}
	op, err := s.begin("backup", "manual", actor)
	if err != nil {
		return nil, err
	}
	snapshot := *op
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.runBackup(s.ctx, op, CreateOptions{Kind: KindManual, Name: req.Name, Passphrase: req.Passphrase,
			LeaveOut: req.LeaveOut, EnvFile: req.EnvFile, OverdueAfter: overdue}, req.TargetIDs, 0, 0)
		s.finish(context.Background(), op, err)
	}()
	return &snapshot, nil
}

// runBackup makes a backup, copies it to the targets and applies the
// retention rules for scheduled backups.
func (s *Service) runBackup(ctx context.Context, op *Operation, o CreateOptions, targetIDs []int64, keepCount, keepDays int) error {
	if o.Kind == KindScheduled {
		if err := s.roomWhileAway(ctx, targetIDs); err != nil {
			return err
		}
	}
	s.step(op, "database")
	o.Speech = s.speech(op)
	info, err := Create(ctx, s.env, o)
	if err != nil {
		return err
	}
	s.mu.Lock()
	op.BackupID = info.Manifest.ID
	s.mu.Unlock()
	if len(targetIDs) > 0 {
		s.step(op, "upload")
	}
	var away []string
	for _, id := range targetIDs {
		res := UploadResult{TargetID: id}
		t, err := s.Target(ctx, id)
		if err == nil {
			res.TargetName = t.Name
			err = s.upload(ctx, t, info, o.Kind == KindScheduled, keepCount, keepDays)
		}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		// One that never took a backup has no drive that comes back
		if errors.Is(err, copies.ErrAway) && !t.LastUploadAt.IsZero() {
			away = append(away, res.TargetName)
		}
		s.noteUpload(ctx, id, err)
		s.mu.Lock()
		op.Uploads = append(op.Uploads, res)
		s.mu.Unlock()
	}
	s.watchAway(ctx)
	if o.Kind == KindScheduled && len(away) > 0 {
		// What expires here has its only copy on the target that is away, or
		// none (#2823)
		log.Printf("WARN: backup: old backups stay on the server until the drive of %s is back", strings.Join(away, ", "))
	} else if o.Kind == KindScheduled {
		s.step(op, "retention")
		list, err := List(s.env.Config.BackupDir)
		if err != nil {
			return err
		}
		// The active server's backup is none of this schedule's
		kept, err := StandbyBackup(ctx, s.env.Store)
		if err != nil {
			return err
		}
		list = slices.DeleteFunc(list, func(in Info) bool { return in.Manifest.ID == kept })
		for _, old := range Expired(list, KindScheduled, keepCount, time.Duration(keepDays)*24*time.Hour, s.clock.Now()) {
			if old.Manifest.ID == info.Manifest.ID {
				continue
			}
			if err := Delete(s.env.Config.BackupDir, old.Manifest.ID); err != nil {
				return fmt.Errorf("remove an old backup: %w", err)
			}
		}
	}
	return nil
}

func (s *Service) upload(ctx context.Context, t TargetRow, info *Info, prune bool, keepCount, keepDays int) error {
	if !t.Enabled {
		return errors.New("the target is off")
	}
	tg, err := s.openForCopy(ctx, t)
	if err != nil {
		return err
	}
	defer tg.Close()
	// Before the backup is there, so another server with this one's id knows
	// whose it is before it counts it
	if err := s.marks(t).Look(ctx, true); err != nil && !errors.Is(err, copies.ErrOtherServer) && ctx.Err() == nil {
		log.Printf("WARN: backup: look for another server on the target %s: %v", t.Name, err)
	}
	if err := tg.Put(ctx, FileName(info.Manifest.ID), info.Path); err != nil {
		return err
	}
	var gone []string
	defer func() {
		if err := s.noteHeld(ctx, t, FileName(info.Manifest.ID), gone); err != nil {
			log.Printf("WARN: backup: note what the target %s holds: %v", t.Name, err)
		}
	}()
	if !prune {
		return nil
	}
	// Two servers with one id sign alike, so each counts the other's backups
	// among its own. The copy is there; Admin home says why the old ones stay
	if err := s.marks(t).Look(ctx, true); errors.Is(err, copies.ErrOtherServer) {
		return nil
	} else if err != nil {
		return err
	}
	expired, err := s.expiredOn(ctx, tg, keepCount, time.Duration(keepDays)*24*time.Hour)
	if err != nil {
		return err
	}
	for _, n := range expired {
		if n == FileName(info.Manifest.ID) {
			continue
		}
		if err := tg.Delete(ctx, n); err != nil {
			return fmt.Errorf("remove an old backup: %w", err)
		}
		gone = append(gone, n)
	}
	return nil
}

// RestoreRequest is a restore an admin asks for.
type RestoreRequest struct {
	ID         string
	Passphrase string
	// Secret is the old server's secret for a backup without keys made
	// by another server.
	Secret string
	// Confirm restores a backup that has no signature, as in
	// RemoteRestoreRequest.
	Confirm string
}

// StartRestore checks and stages a backup in the background, makes a
// safety backup of an install that has accounts, prepares the swap and
// asks for a restart, at which the server swaps the backup in. A backup
// without a signature that nobody confirmed and a passphrase that does not
// open it are refused before it returns.
func (s *Service) StartRestore(ctx context.Context, req RestoreRequest, actor auditlog.Actor) (*Operation, error) {
	info, err := Get(s.env.Config.BackupDir, req.ID)
	if err != nil {
		return nil, err
	}
	if err := CheckRestoreTarget(ctx, s.env); err != nil {
		return nil, err
	}
	signed := Signed(s.env, info.Manifest)
	if err := info.Manifest.confirmed(signed, req.Confirm); err != nil {
		return nil, err
	}
	if info.Manifest.Encrypted {
		if err := s.checkFilePassphrase(info.Path, req.Passphrase); err != nil {
			return nil, err
		}
	}
	op, err := s.begin("restore", "manual", actor)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	op.BackupID, op.Unsigned = info.Manifest.ID, !signed
	snapshot := *op
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.runRestore(s.ctx, op, info, req)
		s.finish(context.Background(), op, err)
		if err == nil && s.restart != nil {
			s.restart()
		}
	}()
	return &snapshot, nil
}

func (s *Service) runRestore(ctx context.Context, op *Operation, info *Info, req RestoreRequest) error {
	s.step(op, "check")
	staged, err := Stage(ctx, s.env, info.Path, StageOptions{Passphrase: req.Passphrase, Secret: req.Secret})
	if err != nil {
		return err
	}
	empty, err := s.empty(ctx)
	if err != nil {
		return err
	}
	safety := ""
	if !empty {
		s.step(op, "safety_backup")
		// With the restore's passphrase the safety backup holds this
		// install's keys too, which the restore replaces.
		si, err := Create(ctx, s.env, CreateOptions{Kind: KindSafety, Name: info.Manifest.ID, Passphrase: req.Passphrase,
			Speech: s.speech(op)})
		if err != nil {
			_ = discardStaged(s.env.Config.DataDir)
			return fmt.Errorf("the safety backup: %w", err)
		}
		safety = si.Manifest.ID
	}
	s.step(op, "prepare")
	if _, err := Prepare(ctx, s.env, staged, safety, Request{RequestedBy: op.actor.Name, RequestedByID: op.actor.ID,
		FromTarget: op.TargetName, Unsigned: op.Unsigned}); err != nil {
		_ = discardStaged(s.env.Config.DataDir)
		return err
	}
	s.mu.Lock()
	op.SafetyBackupID = safety
	op.State = "restarting"
	s.mu.Unlock()
	if err := auditlog.Write(ctx, s.env.Store, op.actor, auditlog.Entry{Action: "backup.restore_prepared", TargetType: "backup",
		TargetID: info.Manifest.ID, Details: map[string]any{"safety_backup_id": safety}}); err != nil {
		log.Printf("WARN: backup: audit entry: %v", err)
	}
	return nil
}

// empty reports whether the install has no accounts yet.
func (s *Service) empty(ctx context.Context) (bool, error) {
	var n int
	if err := s.env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM accounts`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

func discardStaged(dataDir string) error {
	return Cancel(dataDir)
}

// Schedule is the saved schedule, the default when none is saved.
func (s *Service) Schedule(ctx context.Context) (Schedule, error) {
	sch := DefaultSchedule()
	raw, ok, err := s.env.Store.GetConfig(ctx, keySchedule)
	if err != nil || !ok {
		return sch, err
	}
	if err := json.Unmarshal([]byte(raw), &sch); err != nil {
		return DefaultSchedule(), nil
	}
	if sch.LeaveOut == nil {
		sch.LeaveOut = []string{}
	}
	if sch.TargetIDs == nil {
		sch.TargetIDs = []int64{}
	}
	return sch, nil
}

// SchedulePassphraseSet reports whether the schedule has a passphrase.
func (s *Service) SchedulePassphraseSet(ctx context.Context) (bool, error) {
	v, ok, err := s.env.Store.GetConfig(ctx, keySchedulePassphrase)
	return ok && v != "", err
}

// SchedulePassphrase is the schedule's passphrase, "" when it has none.
// A sealed passphrase that does not open with this server's secret is an
// error, never "": what is encrypted with it must not go out in plain.
func (s *Service) SchedulePassphrase(ctx context.Context) (string, error) {
	sealed, ok, err := s.env.Store.GetConfig(ctx, keySchedulePassphrase)
	if err != nil || !ok || sealed == "" {
		return "", err
	}
	plain, err := s.sealer.Open(sealed)
	if err != nil {
		return "", fmt.Errorf("the backup schedule's passphrase does not open: %w", err)
	}
	return plain, nil
}

// SetSchedule checks and saves the schedule and arms it again. passphrase
// nil keeps the saved one, "" removes it.
func (s *Service) SetSchedule(ctx context.Context, sch Schedule, passphrase *string) (Schedule, error) {
	if err := sch.Check(); err != nil {
		return sch, err
	}
	optional := map[string]bool{}
	for _, it := range Items() {
		if it.Optional {
			optional[it.Group] = true
		}
	}
	for _, g := range sch.LeaveOut {
		if !optional[g] {
			return sch, fmt.Errorf("%w: %s", ErrLeaveOut, g)
		}
	}
	for _, id := range sch.TargetIDs {
		if _, err := s.Target(ctx, id); err != nil {
			return sch, err
		}
	}
	if passphrase != nil {
		if *passphrase == "" {
			if err := s.env.Store.DeleteConfig(ctx, keySchedulePassphrase); err != nil {
				return sch, err
			}
		} else {
			if len([]rune(*passphrase)) < MinPassphraseLength {
				return sch, ErrPassphraseShort
			}
			sealed, err := s.sealer.Seal(*passphrase)
			if err != nil {
				return sch, err
			}
			if err := s.env.Store.SetConfig(ctx, keySchedulePassphrase, sealed); err != nil {
				return sch, err
			}
		}
	}
	raw, err := json.Marshal(sch)
	if err != nil {
		return sch, err
	}
	if err := s.env.Store.SetConfig(ctx, keySchedule, string(raw)); err != nil {
		return sch, err
	}
	s.Rearm(ctx)
	return sch, nil
}

// rearmRetry is the time between two tries to read the schedule.
const rearmRetry = time.Minute

// Rearm sets the timer of the schedule's next run. While the schedule
// cannot be read it tries again every minute.
func (s *Service) Rearm(ctx context.Context) {
	sch, err := s.Schedule(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.nextRun = time.Time{}
	if s.ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("ERROR: backup: read the schedule, the next try is in a minute: %v", err)
		s.timer = s.clock.AfterFunc(rearmRetry, func() { s.Rearm(s.ctx) })
		return
	}
	if !sch.Enabled {
		return
	}
	now := s.clock.Now()
	next := sch.Next(now, serverzone.Location())
	s.nextRun = next.UTC()
	s.timer = clock.AfterFuncAt(s.clock, next, func() {
		if s.env.Config != nil && s.env.Config.BackupScheduleOff {
			log.Printf("backup: the schedule is off (NEOPBX_BACKUP_SCHEDULE=off); no backup at %s", next.UTC().Format(time.RFC3339))
		} else if s.paused != nil && s.paused() {
			log.Printf("backup: another server took over from this one; no backup at %s", next.UTC().Format(time.RFC3339))
		} else {
			s.RunScheduled(s.ctx)
		}
		s.Rearm(s.ctx)
	})
}

// RunScheduled makes the scheduled backup now and waits for it. When an
// operation runs already or the schedule cannot be read, the run is skipped
// and reported as failed.
func (s *Service) RunScheduled(ctx context.Context) {
	sch, err := s.Schedule(ctx)
	var op *Operation
	if err != nil {
		err = fmt.Errorf("read the schedule: %w", err)
		log.Printf("ERROR: backup: %v", err)
	} else {
		op, err = s.begin("backup", "schedule", auditlog.Actor{Via: auditlog.ViaSystem})
	}
	if err != nil {
		s.mu.Lock()
		skipped := Operation{ID: newOpID(), Kind: "backup", Trigger: "schedule", State: "running", StartedAt: s.clock.Now().UTC(), Uploads: []UploadResult{}}
		s.mu.Unlock()
		s.finishSkipped(ctx, &skipped, err)
		return
	}
	passphrase, err := s.SchedulePassphrase(ctx)
	if err != nil {
		s.finish(ctx, op, err)
		return
	}
	err = s.runBackup(ctx, op, CreateOptions{Kind: KindScheduled, Passphrase: passphrase, LeaveOut: sch.LeaveOut, OverdueAfter: sch.OverdueAfter()},
		sch.TargetIDs, sch.KeepCount, sch.KeepDays)
	s.finish(ctx, op, err)
}

// finishSkipped reports a scheduled run that could not start, without
// replacing the running operation.
func (s *Service) finishSkipped(ctx context.Context, op *Operation, err error) {
	op.State, op.ErrorCode, op.Error, op.FinishedAt = "failed", ErrorCode(err), err.Error(), s.clock.Now().UTC()
	if aErr := auditlog.Write(ctx, s.env.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "backup.failed",
		TargetType: "backup", Details: map[string]any{"trigger": "schedule", "error": op.ErrorCode}}); aErr != nil {
		log.Printf("WARN: backup: audit entry: %v", aErr)
	}
	if s.notify != nil {
		s.notify(*op)
	}
}
