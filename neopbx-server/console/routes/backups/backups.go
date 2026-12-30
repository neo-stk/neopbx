// Package backups holds the routes of Settings › Backups: the server's
// backups (list, make, download, upload, restore, delete), the schedule
// and the targets backups are copied to (docs/backup.md).
//
// Reading asks for backup.view, every change for backup.run, both system
// permissions. A backup with keys (a passphrase) holds the server secret,
// and a target is where backups leave the server: both, and a schedule's
// passphrase, need backup.restore, the owner's by default; with
// backup.run alone a backup holds no keys and goes only to the targets
// someone with backup.restore set up. A browser session needs a step-up
// for download, upload and restore, for a backup with keys, for a new or
// changed target, and for a passphrase or other targets of the schedule; an
// API token does not (decision P26). Every change writes an audit entry.
package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
)

// TypeBackupFailed is the event of a failed backup or of a copy to a
// target that failed; Data has "trigger", "backup_id" and "error".
const TypeBackupFailed events.Type = "backup_failed"

// The media types an upload may have.
var uploadTypes = []string{"application/x-tar", "application/octet-stream"}

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	svc *backup.Service
}

// Register adds the group's routes and starts the schedule with the
// server's jobs.
func Register(d *kit.Deps, a *authn.Service) *backup.Service {
	svc := backup.NewService(backup.Options{
		Env:     backup.Env{Config: d.Config, Store: d.Store, Version: d.Version},
		Sealer:  a.Sealer(),
		Restart: d.Restart,
		Notify:  func(op backup.Operation) { notify(d, op) },
		Full: func(ctx context.Context, more int64) bool {
			return storage.FullWith(d.Config.BackupDir, more, storage.ReadThresholds(ctx, d.Store))
		},
	})
	RegisterService(d, a, svc)
	if d.Jobs != nil {
		d.Job("backup schedule", func(ctx context.Context) {
			svc.Start(ctx)
			<-ctx.Done()
			svc.Stop()
		})
		d.Job("other servers on backup targets", svc.WatchMarks)
	}
	return svc
}

// RegisterService adds the routes over a service a test made.
func RegisterService(d *kit.Deps, a *authn.Service, svc *backup.Service) {
	h := &handlers{d: d, a: a, svc: svc}
	view := d.RequirePermission("backup.view")
	run := d.RequirePermission("backup.run")
	// Restoring replaces every account and a backup with keys holds the
	// server secret: both are the owner's by default (backup.restore)
	restore := d.RequirePermission("backup.restore")
	d.Router.Get("/api/backups", h.list, view)
	d.Router.Post("/api/backups", h.create, run)
	d.Router.Get("/api/backups/status", h.status, view)
	d.Router.Post("/api/backups/upload", h.upload, restore, a.StepUpForSessions, kit.TakesUpload(uploadTypes...))
	d.Router.Get("/api/backups/schedule", h.schedule, view)
	d.Router.Put("/api/backups/schedule", h.setSchedule, run)
	d.Router.Get("/api/backup-targets", h.targets, view)
	d.Router.Post("/api/backup-targets", h.createTarget, restore, a.StepUpForSessions)
	d.Router.Get("/api/backup-targets/{id}", h.target, view)
	// The backup target of a standby with automatic take-over is a
	// sign-in setting (signinsettings, decision P151a)
	d.Router.Patch("/api/backup-targets/{id}", h.updateTarget, restore, a.StepUpForSessions, signinsettings.ChangesPart(d, a, signinsettings.AreaStandbyTarget))
	d.Router.Delete("/api/backup-targets/{id}", h.deleteTarget, restore, signinsettings.ChangesPart(d, a, signinsettings.AreaStandbyTarget))
	d.Router.Post("/api/backup-targets/{id}/test", h.testTarget, restore, signinsettings.Tests(signinsettings.AreaStandbyTarget))
	// Reading a target takes its stored credentials to it, as the test does
	d.Router.Get("/api/backup-targets/{id}/backups", h.remoteBackups, restore)
	d.Router.Post("/api/backup-targets/{id}/backups/{backup}/restore", h.remoteRestore, restore,
		routeutil.RestoreNeedsConsole(a, "api_errors.restore_needs_console", "restore_needs_console"))
	// It decides which of two servers may remove copies, so a person says it
	d.Router.Post("/api/backup-targets/{id}/take-over", h.takeOverTarget, restore,
		routeutil.RestoreNeedsConsole(a, "api_errors.backup_target_needs_console", "backup_target_needs_console"))
	h.registerFound(d, view, restore)
	d.Router.Get("/api/backups/{id}", h.get, view)
	d.Router.Delete("/api/backups/{id}", h.delete, run)
	d.Router.Get("/api/backups/{id}/download", h.download, run, a.StepUpForSessions)
	d.Router.Post("/api/backups/{id}/restore", h.restore, restore, routeutil.RestoreNeedsConsole(a, "api_errors.restore_needs_console", "restore_needs_console"))
}

// notify tells of a failed operation: the log, an event on the bus, and a
// mail to the owners and system admins when the server sends mail.
func notify(d *kit.Deps, op backup.Operation) {
	code := op.ErrorCode
	if code == "" {
		code = "backup_upload_failed"
	}
	logging.Logf("backup", "ERROR: the %s backup %s failed: %s %s", op.Trigger, op.BackupID, code, op.Error)
	if d.Bus != nil {
		d.Bus.Publish(events.Event{Type: TypeBackupFailed, Data: map[string]string{"trigger": op.Trigger, "backup_id": op.BackupID, "error": code}})
	}
	mailFailureLogged(d, op)
}

func (h *handlers) audit(r *http.Request, action, targetType, targetID string, details map[string]any) {
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: action, TargetType: targetType, TargetID: targetID, Details: details}); err != nil {
		log.Printf("WARN: backups: audit entry %s: %v", action, err)
	}
}

// fail answers a backup error with its code and sentence.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var extension *backup.ExtensionError
	if errors.As(err, &extension) {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.backup_postgres_extension", kit.Vars{"extension": extension.Extension}), "backup_postgres_extension")
		return
	}
	if errors.Is(err, signinproof.ErrNoProof) {
		routeutil.Refused(w, r)
		return
	}
	var used *backup.TargetUsedError
	if errors.As(err, &used) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors."+used.Code, used.Code)
		return
	}
	var same *backup.SamePlaceError
	if errors.As(err, &same) {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.backup_target_same_place", kit.Vars{"target": same.Target}), "backup_target_same_place")
		return
	}
	var own *backup.OwnDiskError
	if errors.As(err, &own) {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.backup_target_own_disk", kit.Vars{"path": own.Path}), "backup_target_own_disk")
		return
	}
	var se *target.SettingsError
	if errors.As(err, &se) {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.backup_target_invalid", kit.Vars{"field": se.Field}), "backup_target_invalid")
		return
	}
	code := backup.ErrorCode(err)
	var te *backup.TargetError
	if errors.As(err, &te) {
		// What the target or the network said, as the target's test shows it
		logging.Logf("backup", "WARN: %q", err.Error())
		text := kit.T(r, "api_errors."+code, nil)
		if code == "backup_target_failed" {
			text += " " + targetSaid(te.Err)
		}
		kit.FailCode(w, r, http.StatusBadGateway, text, code)
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, backup.ErrTargetName):
		code, status = "backup_target_name", http.StatusBadRequest
	case errors.Is(err, backup.ErrTargetNameUsed):
		code, status = "backup_target_name_taken", http.StatusConflict
	case errors.Is(err, backup.ErrTargetInUse):
		code, status = "backup_target_in_use", http.StatusConflict
	case errors.Is(err, backup.ErrSchedule):
		code, status = "backup_schedule_invalid", http.StatusBadRequest
	case code == "backup_failed":
		routeutil.Internal(w, r, "backup", err)
		return
	}
	switch code {
	case "backup_not_found", "backup_target_not_found":
		status = http.StatusNotFound
	case "backup_busy", "restore_pending", "backup_exists", "backup_used_by_standby":
		status = http.StatusConflict
	case "backup_too_large":
		status = http.StatusRequestEntityTooLarge
	case "backup_passphrase_wrong", "backup_passphrase_short", "backup_corrupt", "backup_not_backup", "backup_newer",
		"backup_database_kind", "backup_secret_missing", "backup_secret_env", "backup_leave_out", "backup_unsigned", "backup_no_space":
		status = http.StatusUnprocessableEntity
	case "backup_postgres_tools":
		status = http.StatusServiceUnavailable
	}
	routeutil.Fail(w, r, status, "api_errors."+code, code)
}

// errorText is the sentence of a backup error code for people.
func errorText(r *http.Request, code string) string {
	if code == "" {
		return ""
	}
	return kit.T(r, "api_errors."+code, nil)
}

// Backup is a backup as the API answers it.
type Backup struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Kind           string         `json:"kind"`
	CreatedAt      httpx.Time     `json:"created_at"`
	ProductVersion string         `json:"product_version"`
	SchemaVersion  int            `json:"schema_version"`
	Database       string         `json:"database"`
	Encrypted      bool           `json:"encrypted"`
	Contents       []string       `json:"contents"`
	LeftOut        []leftOutGroup `json:"left_out"`
	SizeBytes      int64          `json:"size_bytes"`
	FilesCount     int            `json:"files_count"`
	FilesBytes     int64          `json:"files_bytes"`
	// SecretMatches says this server's secret is the one the backup's
	// database needs, so a backup without keys restores here.
	SecretMatches bool `json:"secret_matches"`
	// Signed: a signature this server can check or the passphrase vouches
	// for the backup.
	Signed bool `json:"signed"`
}

type leftOutGroup struct {
	Group  string `json:"group"`
	Reason string `json:"reason"`
}

func (h *handlers) backupOf(in backup.Info) Backup {
	m := in.Manifest
	b := Backup{
		ID: m.ID, Name: m.Name, Kind: m.Kind, CreatedAt: httpx.TimeOf(m.CreatedAt), ProductVersion: m.ProductVersion,
		SchemaVersion: m.SchemaVersion, Database: m.Database.Dialect, Encrypted: m.Encrypted,
		Contents: append([]string{}, m.Contents...), LeftOut: []leftOutGroup{}, SizeBytes: in.SizeBytes,
		FilesCount: m.FilesCount, FilesBytes: m.FilesBytes, Signed: backup.Signed(backup.Env{Config: h.d.Config}, m),
	}
	for _, l := range m.LeftOut {
		b.LeftOut = append(b.LeftOut, leftOutGroup{Group: l.Group, Reason: l.Reason})
	}
	if secret, err := h.d.Config.LoadSecret(); err == nil {
		b.SecretMatches = backup.Fingerprint(secret) == m.SecretFingerprint
	}
	return b
}

// list answers GET /api/backups: the backups in the server's folder,
// newest first.
func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	all, err := backup.List(h.d.Config.BackupDir)
	if err != nil {
		routeutil.Internal(w, r, "list backups", err)
		return
	}
	items := []Backup{}
	for i := offset; i < len(all) && i < offset+limit; i++ {
		items = append(items, h.backupOf(all[i]))
	}
	kit.OK(w, r, kit.Page[Backup]{Items: items, Total: len(all), Limit: limit, Offset: offset})
}

// get answers GET /api/backups/{id}.
func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	in, err := backup.Get(h.d.Config.BackupDir, r.PathValue("id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	kit.OK(w, r, h.backupOf(*in))
}

// Operation is a running or finished backup or restore.
type Operation struct {
	ID             string        `json:"id"`
	Kind           string        `json:"kind"`
	Trigger        string        `json:"trigger"`
	State          string        `json:"state"`
	Step           string        `json:"step"`
	StartedAt      httpx.Time    `json:"started_at"`
	FinishedAt     *httpx.Time   `json:"finished_at"`
	BackupID       *string       `json:"backup_id"`
	SafetyBackupID *string       `json:"safety_backup_id"`
	ErrorCode      *string       `json:"error_code"`
	Error          *string       `json:"error"`
	Uploads        []uploadState `json:"uploads"`
	// Speech is how far the conversion of recording transcripts got that
	// the backup waits for before it copies the database, null when it did
	// not wait.
	Speech *backup.SpeechProgress `json:"speech"`
}

type uploadState struct {
	TargetID   string  `json:"target_id"`
	TargetName string  `json:"target_name"`
	OK         bool    `json:"ok"`
	Error      *string `json:"error"`
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func operationOf(r *http.Request, op *backup.Operation) *Operation {
	if op == nil {
		return nil
	}
	out := &Operation{ID: op.ID, Kind: op.Kind, Trigger: op.Trigger, State: op.State, Step: op.Step,
		StartedAt: httpx.TimeOf(op.StartedAt), FinishedAt: routeutil.TimeOrNil(op.FinishedAt),
		BackupID: optional(op.BackupID), SafetyBackupID: optional(op.SafetyBackupID),
		ErrorCode: optional(op.ErrorCode), Error: optional(errorText(r, op.ErrorCode)), Uploads: []uploadState{}, Speech: op.Speech}
	for _, u := range op.Uploads {
		var e *string
		if !u.OK {
			e = optional(kit.T(r, "api_errors.backup_upload_failed", nil) + " " + u.Error)
		}
		out.Uploads = append(out.Uploads, uploadState{TargetID: routeutil.IDText(u.TargetID), TargetName: u.TargetName, OK: u.OK, Error: e})
	}
	return out
}

type groupSize struct {
	Group     string `json:"group"`
	SizeBytes *int64 `json:"size_bytes"`
	Optional  bool   `json:"optional"`
	Key       bool   `json:"key"`
}

type lastRestore struct {
	BackupID             string      `json:"backup_id"`
	BackupCreatedAt      httpx.Time  `json:"backup_created_at"`
	RestoredAt           *httpx.Time `json:"restored_at"`
	SafetyBackupID       *string     `json:"safety_backup_id"`
	RestartPending       bool        `json:"restart_pending"`
	RestoredEnvFile      *string     `json:"restored_env_file"`
	RequestedBy          string      `json:"requested_by"`
	BackupProductVersion string      `json:"backup_product_version"`
	// Outcome is "pending" while the restore waits for the restart,
	// "restored", or for a restore the start could not swap in
	// "rolled_back" (the server runs on its data from before) or
	// "stopped" (the server waits for the cause to be fixed).
	Outcome string `json:"outcome"`
	// ErrorCode and Error say why it did not go through and what to do
	// next, null when it went through.
	ErrorCode *string `json:"error_code"`
	Error     *string `json:"error"`
	// SkippedPostgresLines counts the lines of a PostgreSQL backup the
	// restore left out, by kind; AdjustedPostgresSequences are the
	// sequences it moved past restored IDs.
	SkippedPostgresLines      map[string]int `json:"skipped_postgres_lines"`
	AdjustedPostgresSequences []string       `json:"adjusted_postgres_sequences"`
}

// lastRestoreOf is the latest restore: the one that waits for the
// restart, else the latest attempt when it did not go through, else the
// last one that did.
func lastRestoreOf(r *http.Request, dataDir string) *lastRestore {
	if p, _ := backup.Pending(dataDir); p != nil {
		return &lastRestore{BackupID: p.Backup.ID, BackupCreatedAt: httpx.TimeOf(p.Backup.CreatedAt),
			SafetyBackupID: optional(p.SafetyBackup), RestartPending: true, RequestedBy: p.RequestedBy, BackupProductVersion: p.Backup.ProductVersion,
			Outcome: "pending", SkippedPostgresLines: map[string]int{}, AdjustedPostgresSequences: []string{}}
	}
	res := backup.LastResult(dataDir)
	if a := backup.LastAttempt(dataDir); a != nil && a.Outcome != "restored" && (res == nil || !a.At.Before(res.RestoredAt)) {
		return &lastRestore{BackupID: a.BackupID, BackupCreatedAt: httpx.TimeOf(a.BackupCreatedAt), RequestedBy: a.RequestedBy,
			Outcome: a.Outcome, ErrorCode: optional(a.Code), Error: optional(kit.T(r, "api_errors."+a.Code, nil)),
			SkippedPostgresLines: map[string]int{}, AdjustedPostgresSequences: []string{}}
	}
	if res == nil {
		return nil
	}
	out := &lastRestore{BackupID: res.Backup.ID, BackupCreatedAt: httpx.TimeOf(res.Backup.CreatedAt),
		RestoredAt: routeutil.TimeOrNil(res.RestoredAt), SafetyBackupID: optional(res.SafetyBackup), RequestedBy: res.RequestedBy,
		BackupProductVersion: res.Backup.ProductVersion, Outcome: "restored",
		SkippedPostgresLines: map[string]int{}, AdjustedPostgresSequences: []string{}}
	maps.Copy(out.SkippedPostgresLines, res.Backup.SkippedPostgresLines)
	out.AdjustedPostgresSequences = append(out.AdjustedPostgresSequences, res.Backup.AdjustedPostgresSequences...)
	if _, err := os.Stat(filepath.Join(dataDir, backup.RestoredEnvFile)); err == nil {
		out.RestoredEnvFile = optional(filepath.Join(dataDir, backup.RestoredEnvFile))
	}
	return out
}

type statusAnswer struct {
	Running             *Operation   `json:"running"`
	Last                *Operation   `json:"last"`
	NextRunAt           *httpx.Time  `json:"next_run_at"`
	LastRestore         *lastRestore `json:"last_restore"`
	Folder              string       `json:"folder"`
	FreeBytes           *int64       `json:"free_bytes"`
	Contents            []groupSize  `json:"contents"`
	PassphraseMinLength int          `json:"passphrase_min_length"`
	UploadMaxBytes      int64        `json:"upload_max_bytes"`
}

// status answers GET /api/backups/status: what runs, what ran last, the
// next scheduled run, the last restore, and what a backup would hold.
func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	running, last, next := h.svc.Status()
	out := statusAnswer{
		Running: operationOf(r, running), Last: operationOf(r, last), NextRunAt: routeutil.TimeOrNil(next),
		Folder: h.d.Config.BackupDir, Contents: []groupSize{}, PassphraseMinLength: backup.MinPassphraseLength,
		UploadMaxBytes: h.d.Config.BackupUploadMaxBytes,
	}
	if free, ok := freeBytes(h.d.Config.BackupDir, h.d.Config.DataDir); ok {
		out.FreeBytes = &free
	}
	for _, g := range backup.Sizes(h.d.Config) {
		gs := groupSize{Group: g.Group, Optional: g.Optional, Key: g.Key}
		if g.SizeBytes >= 0 {
			size := g.SizeBytes
			gs.SizeBytes = &size
		}
		out.Contents = append(out.Contents, gs)
	}
	out.LastRestore = lastRestoreOf(r, h.d.Config.DataDir)
	kit.OK(w, r, out)
}

// freeBytes is the free space of the backup folder's file system, or of
// the data folder while the backup folder does not exist yet.
func freeBytes(dirs ...string) (int64, bool) {
	for _, d := range dirs {
		var st syscall.Statfs_t
		if err := syscall.Statfs(d, &st); err == nil {
			return int64(st.Bavail) * int64(st.Bsize), true
		}
	}
	return 0, false
}

type operationAnswer struct {
	Success bool       `json:"success"`
	Data    *Operation `json:"data"`
}

func accepted(w http.ResponseWriter, r *http.Request, op *Operation) {
	kit.JSON(w, r, http.StatusAccepted, operationAnswer{Success: true, Data: op})
}

type createBody struct {
	Name       string   `json:"name"`
	Passphrase string   `json:"passphrase"`
	LeaveOut   []string `json:"leave_out"`
	TargetIDs  []string `json:"target_ids"`
}

func parseIDs(list []string) ([]int64, bool) {
	out := make([]int64, 0, len(list))
	for _, s := range list {
		id, ok := routeutil.ParseID(s)
		if !ok {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

// create answers POST /api/backups: a backup starts in the background.
func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in createBody
	if !kit.Bind(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > 100 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.backup_name_long", "backup_name_long")
		return
	}
	if in.Passphrase != "" && (!needsRestore(w, r) || !h.steppedUp(w, r)) {
		return
	}
	ids, ok := parseIDs(in.TargetIDs)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.backup_target_not_found", "backup_target_not_found")
		return
	}
	op, err := h.svc.StartBackup(r.Context(), backup.BackupRequest{Name: in.Name, Passphrase: in.Passphrase, LeaveOut: in.LeaveOut, TargetIDs: ids}, authn.Actor(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	h.audit(r, "backup.started", "backup", "", map[string]any{"encrypted": in.Passphrase != "", "targets": len(ids)})
	accepted(w, r, operationOf(r, op))
}

// needsRestore refuses a request without backup.restore and reports
// whether it may go on: a backup with keys holds the server secret.
func needsRestore(w http.ResponseWriter, r *http.Request) bool {
	if authn.Grants(r).Has("backup.restore") {
		return true
	}
	kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.permission_denied", kit.Vars{"permission": "backup.restore"}), "permission_denied")
	return false
}

// steppedUp asks a browser session for a step-up as StepUpForSessions does
// and reports whether the request may go on.
func (h *handlers) steppedUp(w http.ResponseWriter, r *http.Request) bool {
	ok := false
	h.a.StepUpForSessions(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ok = true })).ServeHTTP(w, r)
	return ok
}

// stepUpProbe is the range of the console's check whether a download
// needs a step-up.
const stepUpProbe = "bytes=0-0"

// download answers GET /api/backups/{id}/download with the file.
func (h *handlers) download(w http.ResponseWriter, r *http.Request) {
	in, err := backup.Get(h.d.Config.BackupDir, r.PathValue("id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	// A backup with keys holds the server secret, which opens every
	// sealed value: downloading it needs backup.restore, not backup.run
	if (in.Manifest.Encrypted || in.Manifest.Has(backup.ContentKeys)) && !authn.Grants(r).Has("backup.restore") {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.permission_denied", kit.Vars{"permission": "backup.restore"}), "permission_denied")
		return
	}
	f, err := os.Open(in.Path)
	if err != nil {
		routeutil.Internal(w, r, "open the backup", err)
		return
	}
	defer f.Close()
	// The console's check for a step-up asks for the first byte and writes
	// no entry; every other read of the file does, a range too, since a
	// range can ask for the whole file
	if r.Method != http.MethodHead && r.Header.Get("Range") != stepUpProbe {
		h.audit(r, "backup.downloaded", "backup", in.Manifest.ID, nil)
	}
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="`+backup.FileName(in.Manifest.ID)+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(in.SizeBytes, 10))
	w.Header().Set("Cache-Control", "no-store")
	// A large file takes a while, but a client that stops reading holds nothing
	out := kit.NewDownload(w)
	defer out.Done()
	http.ServeContent(out, r, "", in.Manifest.CreatedAt, f)
}

// upload answers POST /api/backups/upload: the body is a backup file.
func (h *handlers) upload(w http.ResponseWriter, r *http.Request) {
	limit := h.d.Config.BackupUploadMaxBytes
	if r.ContentLength > limit {
		fail(w, r, backup.ErrTooLarge)
		return
	}
	// A large file takes longer than the pipeline's body deadline
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	in, err := backup.Import(h.d.Config.BackupDir, r.Body, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.audit(r, "backup.uploaded", "backup", in.Manifest.ID, map[string]any{"size_bytes": in.SizeBytes})
	kit.Created(w, r, h.backupOf(*in))
}

// delete answers DELETE /api/backups/{id}.
func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if running, _, _ := h.svc.Status(); running != nil && running.BackupID == id {
		fail(w, r, backup.ErrBusy)
		return
	}
	if err := h.svc.DeleteBackup(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	h.audit(r, "backup.deleted", "backup", id, nil)
	kit.OK(w, r, nil)
}

type restoreBody struct {
	Passphrase string `json:"passphrase"`
	Secret     string `json:"secret"`
	// Confirm is the backup's name, or its id when it has none, typed to
	// restore a backup without a signature.
	Confirm string `json:"confirm"`
}

// restore answers POST /api/backups/{id}/restore: the backup is checked
// and prepared in the background, then the server restarts and swaps it
// in.
func (h *handlers) restore(w http.ResponseWriter, r *http.Request) {
	var in restoreBody
	if len(middleware.Body(r)) > 0 && !kit.Bind(w, r, &in) {
		return
	}
	h.startRestore(w, r, r.PathValue("id"), in.Passphrase, map[string]any{}, func() (*backup.Operation, error) {
		return h.svc.StartRestore(r.Context(), backup.RestoreRequest{ID: r.PathValue("id"), Passphrase: in.Passphrase, Secret: in.Secret,
			Confirm: in.Confirm}, authn.Actor(r))
	})
}

// startRestore starts a restore, on the server or from a target, within the
// limit on wrong passphrases, and writes both down with details.
func (h *handlers) startRestore(w http.ResponseWriter, r *http.Request, backupID, passphrase string, details map[string]any, start func() (*backup.Operation, error)) {
	// Every try counts before it runs, so many at once are no way round the
	// limit; one whose passphrase was not wrong is taken back
	if passphrase != "" && !h.d.Limits.BackupPassphrase.Allow(w, r) {
		return
	}
	op, err := start()
	if passphrase != "" {
		if errors.Is(err, backup.ErrPassphrase) {
			h.audit(r, "backup.passphrase_wrong", "backup", backupID, details)
		} else {
			h.d.Limits.BackupPassphrase.Forgive(r)
		}
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if op.Unsigned {
		details["unsigned"] = true
	}
	h.audit(r, "backup.restore_started", "backup", backupID, details)
	accepted(w, r, operationOf(r, op))
}

// targetSaid is an error of a target for people: one line, not too long.
// Part of it may be the target's own words.
func targetSaid(err error) string {
	text := []rune(strings.Join(strings.Fields(err.Error()), " "))
	return string(text[:min(len(text), 300)])
}

// RemoteBackup is a backup on a target.
type RemoteBackup struct {
	Backup Backup `json:"backup"`
	// OpensWith is server_key (this server's, or one it keeps from an
	// earlier restore) or passphrase.
	OpensWith string `json:"opens_with"`
	// Signed: this server's signature or the passphrase vouches for the
	// backup. false for one from before backups were signed, or changed on
	// the target.
	Signed bool `json:"signed"`
}

type remotePage struct {
	Items  []RemoteBackup `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
	// LeftOut counts the files of this page that this server cannot open.
	LeftOut int `json:"left_out"`
	// NewestSignedAt is when the newest signed backup on the target was
	// made, null for none or when every item is signed.
	NewestSignedAt *httpx.Time `json:"newest_signed_at"`
}

// remoteTimeout ends a list of a target, and the checks before a restore
// from it.
const remoteTimeout = time.Minute

// remoteBackups answers GET /api/backup-targets/{id}/backups: the backups
// on the target that this server can open, newest first. limit, offset and
// total count the target's files.
func (h *handlers) remoteBackups(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 20, 100)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), remoteTimeout)
	defer cancel()
	list, err := h.svc.RemoteBackups(ctx, id, limit, offset)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := remotePage{Items: []RemoteBackup{}, Total: list.Total, Limit: limit, Offset: offset, LeftOut: list.LeftOut,
		NewestSignedAt: routeutil.TimeOrNil(list.NewestSigned)}
	for _, b := range list.Items {
		out.Items = append(out.Items, RemoteBackup{Backup: h.backupOf(backup.Info{Manifest: b.Manifest, SizeBytes: b.SizeBytes}),
			OpensWith: b.Opens, Signed: b.Signed})
	}
	kit.OK(w, r, out)
}

// remoteRestore answers POST /api/backup-targets/{id}/backups/{backup}/restore:
// the backup is checked on the target, then fetched and restored in the
// background as one that is on the server.
func (h *handlers) remoteRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	var in struct {
		Passphrase string `json:"passphrase"`
		// Confirm is the backup's name, or its id when it has none, typed
		// to restore a backup without a signature.
		Confirm string `json:"confirm"`
	}
	if len(middleware.Body(r)) > 0 && !kit.Bind(w, r, &in) {
		return
	}
	t, err := h.svc.Target(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	backupID := r.PathValue("backup")
	ctx, cancel := context.WithTimeout(r.Context(), remoteTimeout)
	defer cancel()
	h.startRestore(w, r, backupID, in.Passphrase, map[string]any{"target_id": routeutil.IDText(id), "target": t.Name}, func() (*backup.Operation, error) {
		return h.svc.StartRemoteRestore(ctx, backup.RemoteRestoreRequest{TargetID: id, ID: backupID, Passphrase: in.Passphrase,
			Confirm: in.Confirm}, authn.Actor(r))
	})
}

// Schedule is the schedule as the API answers it.
type Schedule struct {
	// Revision names what is saved. A save on an older copy is refused.
	Revision      string      `json:"revision"`
	Enabled       bool        `json:"enabled"`
	Frequency     string      `json:"frequency"`
	Time          string      `json:"time"`
	Weekday       int         `json:"weekday"`
	KeepCount     int         `json:"keep_count"`
	KeepDays      int         `json:"keep_days"`
	LeaveOut      []string    `json:"leave_out"`
	TargetIDs     []string    `json:"target_ids"`
	PassphraseSet bool        `json:"passphrase_set"`
	TimeZone      string      `json:"time_zone"`
	NextRunAt     *httpx.Time `json:"next_run_at"`
}

// revisionOf is the same for the same settings, also for the default of a
// server that saved none, which has no time of its last change.
func revisionOf(s backup.Schedule) string {
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func (h *handlers) scheduleOf(s backup.Schedule, passphraseSet bool) Schedule {
	out := Schedule{Revision: revisionOf(s), Enabled: s.Enabled, Frequency: s.Frequency, Time: s.Time, Weekday: s.Weekday, KeepCount: s.KeepCount,
		KeepDays: s.KeepDays, LeaveOut: append([]string{}, s.LeaveOut...), TargetIDs: []string{},
		PassphraseSet: passphraseSet, TimeZone: serverzone.Name()}
	for _, id := range s.TargetIDs {
		out.TargetIDs = append(out.TargetIDs, routeutil.IDText(id))
	}
	_, _, next := h.svc.Status()
	out.NextRunAt = routeutil.TimeOrNil(next)
	return out
}

// schedule answers GET /api/backups/schedule.
func (h *handlers) schedule(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.Schedule(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read the schedule", err)
		return
	}
	passphraseSet, err := h.svc.SchedulePassphraseSet(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read the schedule's passphrase", err)
		return
	}
	kit.OK(w, r, h.scheduleOf(s, passphraseSet))
}

type scheduleBody struct {
	Enabled   bool     `json:"enabled"`
	Frequency string   `json:"frequency"`
	Time      string   `json:"time"`
	Weekday   int      `json:"weekday"`
	KeepCount int      `json:"keep_count"`
	KeepDays  int      `json:"keep_days"`
	LeaveOut  []string `json:"leave_out"`
	TargetIDs []string `json:"target_ids"`
	// Passphrase: missing keeps the saved one, "" removes it.
	Passphrase *string `json:"passphrase"`
}

// setSchedule answers PUT /api/backups/schedule.
func (h *handlers) setSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduleBody
	if !kit.Bind(w, r, &in) {
		return
	}
	// Setting a passphrase makes every scheduled backup one with keys
	if in.Passphrase != nil && *in.Passphrase != "" && !needsRestore(w, r) {
		return
	}
	ids, ok := parseIDs(in.TargetIDs)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.backup_target_not_found", "backup_target_not_found")
		return
	}
	// While a saved passphrase stays, the scheduled backups hold the keys:
	// where they go then needs backup.restore too. Removing the passphrase
	// needs no other right.
	keeping := h.a.Keeping()
	defer keeping.Done()
	cur, err := h.svc.Schedule(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read the schedule", err)
		return
	}
	passphraseSet, err := h.svc.SchedulePassphraseSet(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "read the schedule's passphrase", err)
		return
	}
	// The save replaces all of it, so one made on an older copy would undo
	// what somebody else changed since. keeping holds other saves back
	if !routeutil.MatchesVersion(r, revisionOf(cur)) {
		routeutil.Internal(w, r, "save the schedule", routeutil.ErrChangedMeanwhile)
		return
	}
	moved := !sameIDs(cur.TargetIDs, ids)
	if in.Passphrase == nil && passphraseSet && moved && !needsRestore(w, r) {
		return
	}
	next := backup.Schedule{Enabled: in.Enabled, Frequency: in.Frequency, Time: in.Time,
		Weekday: in.Weekday, KeepCount: in.KeepCount, KeepDays: in.KeepDays, LeaveOut: in.LeaveOut, TargetIDs: ids}
	if err := next.Check(); err != nil {
		fail(w, r, err)
		return
	}
	// Other targets take it with and without a passphrase. So does removing
	// a saved passphrase: the backups go out unencrypted from then on
	if (moved || in.Passphrase != nil && (*in.Passphrase != "" || passphraseSet)) && !h.steppedUp(w, r) {
		return
	}
	keep := []authn.Keep{authn.KeepDays("keep_count", cur.KeepCount, next.KeepCount), authn.KeepDays("keep_days", cur.KeepDays, next.KeepDays),
		// Hourly backups push the daily ones out: as many reach less far back
		{Name: "frequency", Before: cur.Frequency, After: next.Frequency, Less: next.Reach() < cur.Reach()}}
	if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
		return
	}
	s, err := h.svc.SetSchedule(r.Context(), next, in.Passphrase)
	if err != nil {
		fail(w, r, err)
		return
	}
	details := map[string]any{"enabled": s.Enabled, "frequency": s.Frequency, "targets": len(s.TargetIDs)}
	authn.KeepAudit(details, keep...)
	switch {
	case in.Passphrase == nil:
		h.audit(r, "backup.schedule_changed", "settings", "backup.schedule", details)
	case *in.Passphrase == "":
		h.audit(r, "backup.schedule_passphrase_removed", "settings", "backup.schedule", details)
	default:
		details["passphrase_changed"] = true
		h.audit(r, "backup.schedule_changed", "settings", "backup.schedule", details)
	}
	if in.Passphrase != nil {
		passphraseSet = *in.Passphrase != ""
	}
	kit.OK(w, r, h.scheduleOf(s, passphraseSet))
}

// sameIDs reports whether a and b name the same targets, in any order.
func sameIDs(a, b []int64) bool {
	set := func(ids []int64) map[int64]bool {
		m := map[int64]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	sa, sb := set(a), set(b)
	if len(sa) != len(sb) {
		return false
	}
	for id := range sb {
		if !sa[id] {
			return false
		}
	}
	return true
}

// Target is a target as the API answers it; its secrets are never in it.
type Target struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	Kind               string      `json:"kind"`
	Enabled            bool        `json:"enabled"`
	Path               string      `json:"path"`
	Host               string      `json:"host"`
	Port               int         `json:"port"`
	User               string      `json:"user"`
	Folder             string      `json:"folder"`
	HostKey            string      `json:"host_key"`
	Share              string      `json:"share"`
	Domain             string      `json:"domain"`
	TLS                string      `json:"tls"`
	Endpoint           string      `json:"endpoint"`
	Region             string      `json:"region"`
	Bucket             string      `json:"bucket"`
	Prefix             string      `json:"prefix"`
	PathStyle          bool        `json:"path_style"`
	AccessKeyID        string      `json:"access_key_id"`
	AllowedNetworks    []string    `json:"allowed_networks"`
	PasswordSet        bool        `json:"password_set"`
	PrivateKeySet      bool        `json:"private_key_set"`
	SecretAccessKeySet bool        `json:"secret_access_key_set"`
	CreatedAt          httpx.Time  `json:"created_at"`
	UpdatedAt          httpx.Time  `json:"updated_at"`
	LastUploadAt       *httpx.Time `json:"last_upload_at"`
	LastError          *string     `json:"last_error"`
	// SamePlaceAs are the names of the other targets at its place.
	SamePlaceAs []string `json:"same_place_as"`
	// OtherServerSince is when another server with the same id was noticed on
	// it, null for none.
	OtherServerSince *httpx.Time `json:"other_server_since"`
	// OnOwnDisk: the folder was on the server's own disk at the last look.
	// OwnDisk: an admin said that this is meant so.
	OnOwnDisk bool `json:"on_own_disk"`
	OwnDisk   bool `json:"own_disk"`
	// OpenLine: the files can be read on the way there.
	OpenLine bool `json:"open_line"`
	// Answered: it took the sign-in before, so another host key or certificate
	// needs the password again.
	Answered bool `json:"answered"`
}

// targetOut is a target as the API answers it.
func (h *handlers) targetOut(w http.ResponseWriter, r *http.Request, t backup.TargetRow) (Target, bool) {
	all, err := h.svc.Targets(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "list targets", err)
		return Target{}, false
	}
	others, err := h.svc.OtherServers(r.Context(), all)
	if err != nil {
		routeutil.Internal(w, r, "other servers on targets", err)
		return Target{}, false
	}
	own, err := backup.OnOwnDisk(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "disks of targets", err)
		return Target{}, false
	}
	open, err := backup.OpenLines(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "open lines of targets", err)
		return Target{}, false
	}
	answered, err := backup.Answered(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "targets that answered", err)
		return Target{}, false
	}
	return targetOf(t, backup.SamePlaces(all)[t.ID], others[t.ID], own[t.ID], open[t.ID], answered[t.ID]), true
}

func targetOf(t backup.TargetRow, same []string, other time.Time, onOwnDisk, openLine, answered bool) Target {
	s := t.Settings
	out := Target{ID: routeutil.IDText(t.ID), Name: t.Name, Kind: s.Kind, Enabled: t.Enabled, Path: s.Path, Host: s.Host,
		Port: s.Port, User: s.User, Folder: s.Folder, HostKey: s.HostKey, Share: s.Share, Domain: s.Domain, TLS: s.TLS,
		Endpoint: s.Endpoint, Region: s.Region,
		Bucket: s.Bucket, Prefix: s.Prefix, PathStyle: s.PathStyle, AccessKeyID: s.AccessKeyID,
		AllowedNetworks: append([]string{}, s.AllowedNetworks...), PasswordSet: s.Password != "",
		PrivateKeySet: s.PrivateKey != "", SecretAccessKeySet: s.SecretAccessKey != "",
		CreatedAt: httpx.TimeOf(t.CreatedAt), UpdatedAt: httpx.TimeOf(t.UpdatedAt), LastUploadAt: routeutil.TimeOrNil(t.LastUploadAt),
		LastError: optional(t.LastError), SamePlaceAs: append([]string{}, same...),
		OtherServerSince: routeutil.TimeOrNil(other), OnOwnDisk: onOwnDisk, OwnDisk: s.OwnDisk, OpenLine: openLine, Answered: answered}
	return out
}

// targets answers GET /api/backup-targets.
func (h *handlers) targets(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	all, err := h.svc.Targets(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "list targets", err)
		return
	}
	others, err := h.svc.OtherServers(r.Context(), all)
	if err != nil {
		routeutil.Internal(w, r, "other servers on targets", err)
		return
	}
	own, err := backup.OnOwnDisk(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "disks of targets", err)
		return
	}
	open, err := backup.OpenLines(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "open lines of targets", err)
		return
	}
	answered, err := backup.Answered(r.Context(), h.d.Store, all)
	if err != nil {
		routeutil.Internal(w, r, "targets that answered", err)
		return
	}
	items, same := []Target{}, backup.SamePlaces(all)
	for i := offset; i < len(all) && i < offset+limit; i++ {
		items = append(items, targetOf(all[i], same[all[i].ID], others[all[i].ID], own[all[i].ID], open[all[i].ID], answered[all[i].ID]))
	}
	kit.OK(w, r, kit.Page[Target]{Items: items, Total: len(all), Limit: limit, Offset: offset})
}

func (h *handlers) targetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.backup_target_not_found", "backup_target_not_found")
}

// target answers GET /api/backup-targets/{id}.
func (h *handlers) target(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	t, err := h.svc.Target(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	if out, ok := h.targetOut(w, r, t); ok {
		kit.OK(w, r, out)
	}
}

// takeOverTarget answers POST /api/backup-targets/{id}/take-over: of two
// servers with one id this one goes on there.
func (h *handlers) takeOverTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	t, err := h.svc.TakeOverTarget(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.audit(r, "backup.target_taken_over", "backup_target", routeutil.IDText(id), map[string]any{"name": t.Name, "place": t.Settings.Place()})
	if out, ok := h.targetOut(w, r, t); ok {
		kit.OK(w, r, out)
	}
}

type targetBody struct {
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	Enabled         *bool    `json:"enabled"`
	Path            string   `json:"path"`
	Host            string   `json:"host"`
	Port            int      `json:"port"`
	User            string   `json:"user"`
	Folder          string   `json:"folder"`
	HostKey         string   `json:"host_key"`
	Share           string   `json:"share"`
	Domain          string   `json:"domain"`
	TLS             string   `json:"tls"`
	Password        string   `json:"password"`
	PrivateKey      string   `json:"private_key"`
	Endpoint        string   `json:"endpoint"`
	Region          string   `json:"region"`
	Bucket          string   `json:"bucket"`
	Prefix          string   `json:"prefix"`
	PathStyle       bool     `json:"path_style"`
	AccessKeyID     string   `json:"access_key_id"`
	SecretAccessKey string   `json:"secret_access_key"`
	AllowedNetworks []string `json:"allowed_networks"`
	// OwnDisk is left out by who does not know it: a change keeps it then.
	OwnDisk *bool `json:"own_disk"`
}

func (b targetBody) settings() target.Settings {
	return target.Settings{Kind: b.Kind, Path: strings.TrimSpace(b.Path), Host: strings.TrimSpace(b.Host), Port: b.Port,
		User: strings.TrimSpace(b.User), Folder: strings.TrimSpace(b.Folder), HostKey: strings.TrimSpace(b.HostKey),
		Share: strings.TrimSpace(b.Share), Domain: strings.TrimSpace(b.Domain), TLS: b.TLS,
		Password: b.Password, PrivateKey: b.PrivateKey, Endpoint: strings.TrimSpace(b.Endpoint), Region: strings.TrimSpace(b.Region),
		Bucket: strings.TrimSpace(b.Bucket), Prefix: strings.TrimSpace(b.Prefix), PathStyle: b.PathStyle,
		AccessKeyID: strings.TrimSpace(b.AccessKeyID), SecretAccessKey: b.SecretAccessKey, AllowedNetworks: b.AllowedNetworks,
		OwnDisk: b.OwnDisk != nil && *b.OwnDisk}
}

// createTarget answers POST /api/backup-targets.
func (h *handlers) createTarget(w http.ResponseWriter, r *http.Request) {
	var in targetBody
	if !kit.Bind(w, r, &in) {
		return
	}
	enabled := in.Enabled == nil || *in.Enabled
	t, err := h.svc.CreateTarget(r.Context(), in.Name, enabled, in.settings())
	if err != nil {
		fail(w, r, err)
		return
	}
	details := map[string]any{"name": t.Name, "kind": t.Settings.Kind}
	if keys := t.Settings.HostKeyFingerprints(); len(keys) > 0 {
		details["trusted_fingerprints"] = keys
	}
	if t.Settings.OwnDisk {
		details["own_disk"] = true
	}
	h.audit(r, "backup.target_created", "backup_target", routeutil.IDText(t.ID), details)
	if out, ok := h.targetOut(w, r, t); ok {
		kit.Created(w, r, out)
	}
}

// updateTarget answers PATCH /api/backup-targets/{id}: the whole target;
// a secret left empty keeps the stored one.
func (h *handlers) updateTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	var in targetBody
	if !kit.Bind(w, r, &in) {
		return
	}
	have, err := h.svc.Target(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	enabled := have.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	// A standby with automatic take-over restores from this target by
	// itself (decision P151a)
	if h.standbyTarget(r.Context(), id) && !signinsettings.Change(w, r) {
		return
	}
	set := in.settings()
	if in.OwnDisk == nil && target.SamePlace(have.Settings, set) {
		set.OwnDisk = have.Settings.OwnDisk
	}
	t, err := h.svc.UpdateTarget(r.Context(), signinsettings.ProofOf(r), id, in.Name, enabled, set)
	if err != nil {
		fail(w, r, err)
		return
	}
	details := map[string]any{"name": t.Name, "kind": t.Settings.Kind}
	// Which server the backups go to is what these keys decide
	if before, after := have.Settings.HostKeyFingerprints(), t.Settings.HostKeyFingerprints(); !slices.Equal(before, after) {
		details["trusted_before"], details["trusted_fingerprints"] = before, after
	}
	if have.Settings.OwnDisk != t.Settings.OwnDisk {
		details["own_disk"] = t.Settings.OwnDisk
	}
	h.audit(r, "backup.target_changed", "backup_target", routeutil.IDText(id), details)
	if out, ok := h.targetOut(w, r, t); ok {
		kit.OK(w, r, out)
	}
}

// standbyTarget reports whether this server is a standby with automatic
// take-over whose settings name the target. A settings row that cannot be
// read counts as yes: the stricter answer.
func (h *handlers) standbyTarget(ctx context.Context, id int64) bool {
	if h.d.Store == nil {
		return false
	}
	return backup.StandbyTarget(ctx, h.d.Store, id)
}

// deleteTarget answers DELETE /api/backup-targets/{id}.
func (h *handlers) deleteTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	// A target in use is refused before the sign-in settings check, which
	// would ask for a step-up first
	t, err := h.svc.Target(r.Context(), id)
	if err == nil {
		err = h.svc.TargetFree(r.Context(), id)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	// Deleting the standby's target takes away what it restores from
	if h.standbyTarget(r.Context(), id) && !signinsettings.Change(w, r) {
		return
	}
	if err := h.svc.DeleteTarget(r.Context(), signinsettings.ProofOf(r), id); err != nil {
		fail(w, r, err)
		return
	}
	h.audit(r, "backup.target_deleted", "backup_target", routeutil.IDText(id), map[string]any{"name": t.Name})
	kit.OK(w, r, nil)
}

type hostKey struct {
	Presented   string `json:"presented"`
	Fingerprint string `json:"fingerprint"`
}

type testAnswer struct {
	OK           bool     `json:"ok"`
	BackupsCount int      `json:"backups_count"`
	ErrorCode    *string  `json:"error_code"`
	Error        *string  `json:"error"`
	HostKey      *hostKey `json:"host_key"`
	WarningCode  *string  `json:"warning_code"`
	Warning      *string  `json:"warning"`
}

// pathOf is the folder of an error about the server's own disk, else "".
func pathOf(err error) string {
	var own *backup.OwnDiskError
	if errors.As(err, &own) {
		return own.Path
	}
	return ""
}

// testTarget answers POST /api/backup-targets/{id}/test: connect, list, and
// write a small file that is deleted again. A refused host key or certificate
// comes back with what the server showed, so the admin can compare and trust it.
func (h *handlers) testTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	if _, err := h.svc.Target(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	objs, limits, err := h.svc.TestTarget(ctx, id)
	out := testAnswer{OK: err == nil, BackupsCount: len(objs)}
	if limits != nil {
		code := "backup_target_no_delete"
		switch {
		case errors.Is(limits, target.ErrNotTried):
			code = "backup_target_not_tried"
		case errors.Is(limits, backup.ErrOwnDisk):
			code = "backup_target_own_disk"
		}
		msg := kit.T(r, "api_errors."+code, kit.Vars{"file": target.TestFile, "path": pathOf(limits)})
		out.WarningCode, out.Warning = &code, &msg
	}
	if err != nil {
		code := "backup_target_failed"
		var hk *target.HostKeyError
		if errors.As(err, &hk) {
			code = "backup_target_host_key"
			out.HostKey = &hostKey{Presented: hk.Presented, Fingerprint: hk.Fingerprint}
		}
		var cert *target.CertificateError
		if errors.As(err, &cert) {
			code = "backup_target_certificate"
			out.HostKey = &hostKey{Presented: cert.Fingerprint, Fingerprint: cert.Fingerprint}
		}
		var refused *backup.WriteError
		if errors.As(err, &refused) {
			code = "backup_target_write_failed"
		}
		if errors.Is(err, backup.ErrOwnDisk) {
			code = "backup_target_own_disk"
		}
		out.ErrorCode = &code
		msg := kit.T(r, "api_errors."+code, kit.Vars{"path": pathOf(err)})
		if code != "backup_target_host_key" && code != "backup_target_certificate" && code != "backup_target_own_disk" {
			msg = fmt.Sprintf("%s %s", msg, err.Error())
		}
		out.Error = &msg
	}
	kit.OK(w, r, out)
}
