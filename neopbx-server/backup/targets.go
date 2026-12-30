package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// TargetRow is a target as the store keeps it, its secrets opened.
type TargetRow struct {
	ID           int64
	Name         string
	Enabled      bool
	Settings     target.Settings
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastUploadAt time.Time
	LastError    string
}

// Errors of the target store.
var (
	ErrTargetNotFound = errors.New("no such backup target")
	ErrTargetName     = errors.New("a target needs a name of at most 100 characters")
	ErrTargetNameUsed = errors.New("another target has this name")
	ErrTargetInUse    = errors.New("the schedule copies to this target")
)

// SamePlaceError refuses a target at the place of another one: they would
// share their files, and what goes for one of them would go for both (#2833).
type SamePlaceError struct {
	// Target is the other one's name.
	Target string
}

func (e *SamePlaceError) Error() string { return "the target " + e.Target + " is at this place" }

const targetColumns = `id, name, kind, enabled, settings, secrets, created_at, updated_at, last_upload_at, last_error`

func (s *Service) scanTarget(sc interface{ Scan(...any) error }) (TargetRow, error) {
	var t TargetRow
	var kind, settings, secrets string
	var enabled int
	var created, updated httpx.Time
	var upload sql.Null[httpx.Time]
	if err := sc.Scan(&t.ID, &t.Name, &kind, &enabled, &settings, &secrets, &created, &updated, &upload, &t.LastError); err != nil {
		return t, err
	}
	t.Enabled = enabled == 1
	t.CreatedAt, t.UpdatedAt = created.Time, updated.Time
	if upload.Valid {
		t.LastUploadAt = upload.V.Time
	}
	if err := json.Unmarshal([]byte(settings), &t.Settings); err != nil {
		return t, fmt.Errorf("target %d: %w", t.ID, err)
	}
	t.Settings.Kind = kind
	if secrets != "" {
		plain, err := s.sealer.Open(secrets)
		if err != nil {
			// A database restored without its server secret: the target
			// stays listed and asks for its secrets again.
			t.LastError = "secrets_unreadable"
			return t, nil
		}
		var sec target.Secrets
		if err := json.Unmarshal([]byte(plain), &sec); err != nil {
			return t, err
		}
		t.Settings = t.Settings.WithSecrets(sec)
	}
	return t, nil
}

// Targets lists the targets by name.
func (s *Service) Targets(ctx context.Context) ([]TargetRow, error) {
	rows, err := s.env.Store.Query(ctx, `SELECT `+targetColumns+` FROM backup_targets ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TargetRow{}
	for rows.Next() {
		t, err := s.scanTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Target is one target.
func (s *Service) Target(ctx context.Context, id int64) (TargetRow, error) {
	t, err := s.scanTarget(s.env.Store.QueryRow(ctx, `SELECT `+targetColumns+` FROM backup_targets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrTargetNotFound
	}
	return t, err
}

// CopyTarget reads the settings of target id for a feature that copies its
// files there (package copies): one that is gone, off or whose secrets do
// not open is an error.
func (s *Service) CopyTarget(ctx context.Context, id int64) (target.Settings, error) {
	t, err := s.Target(ctx, id)
	if err != nil {
		return target.Settings{}, err
	}
	if !t.Enabled {
		return target.Settings{}, errors.New("the archive's backup target is switched off")
	}
	if t.LastError == "secrets_unreadable" {
		return target.Settings{}, errors.New("the secrets of the archive's backup target do not open with this server's secret")
	}
	return t.Settings, nil
}

func checkTargetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 100 {
		return "", ErrTargetName
	}
	return name, nil
}

func (s *Service) encode(st target.Settings) (settings, secrets string, err error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", "", err
	}
	sec := target.SecretsOf(st)
	if sec != (target.Secrets{}) {
		plain, err := json.Marshal(sec)
		if err != nil {
			return "", "", err
		}
		if secrets, err = s.sealer.Seal(string(plain)); err != nil {
			return "", "", err
		}
	}
	return string(raw), secrets, nil
}

func (s *Service) nameTaken(ctx context.Context, name string, except int64) (bool, error) {
	var n int
	err := s.env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM backup_targets WHERE LOWER(name) = LOWER(?) AND id <> ?`, name, except).Scan(&n)
	return n > 0, err
}

// placeTaken is a *SamePlaceError when another target than except is at the
// place of st.
func (s *Service) placeTaken(ctx context.Context, st target.Settings, except int64) error {
	list, err := s.Targets(ctx)
	if err != nil {
		return err
	}
	for _, t := range list {
		if t.ID != except && target.SamePlace(t.Settings, st) {
			return &SamePlaceError{Target: t.Name}
		}
	}
	return nil
}

// SamePlaces names, by the id of a target, the others at its place: from
// before a second one there was refused (#2874).
func SamePlaces(list []TargetRow) map[int64][]string {
	out := map[int64][]string{}
	for _, t := range list {
		for _, o := range list {
			if o.ID != t.ID && target.SamePlace(o.Settings, t.Settings) {
				out[t.ID] = append(out[t.ID], o.Name)
			}
		}
	}
	return out
}

// CreateTarget checks and stores a new target.
func (s *Service) CreateTarget(ctx context.Context, name string, enabled bool, st target.Settings) (TargetRow, error) {
	name, err := checkTargetName(name)
	if err != nil {
		return TargetRow{}, err
	}
	if err := st.Check(s.env.Config.BackupDir); err != nil {
		return TargetRow{}, err
	}
	if taken, err := s.nameTaken(ctx, name, 0); err != nil || taken {
		if err == nil {
			err = ErrTargetNameUsed
		}
		return TargetRow{}, err
	}
	if err := s.placeTaken(ctx, st, 0); err != nil {
		return TargetRow{}, err
	}
	if err := s.ownDiskFree(ctx, name, st); err != nil {
		return TargetRow{}, err
	}
	settings, secrets, err := s.encode(st)
	if err != nil {
		return TargetRow{}, err
	}
	now := store.TimeValue(s.clock.Now())
	id, err := s.env.Store.Insert(ctx, `INSERT INTO backup_targets (name, kind, enabled, settings, secrets, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, name, st.Kind, boolInt(enabled), settings, secrets, now, now)
	if err != nil {
		return TargetRow{}, err
	}
	return s.saved(ctx, id)
}

// saved is a target after it was saved: on which disk its folder is shows at
// once.
func (s *Service) saved(ctx context.Context, id int64) (TargetRow, error) {
	t, err := s.Target(ctx, id)
	if err == nil {
		_, err = s.lookAtDisk(ctx, t)
	}
	if err == nil {
		s.watchAway(ctx) // one that was off is looked at again
	}
	return t, err
}

// UpdateTarget changes a target: its name, whether it is on, and its
// settings. A secret left empty in st keeps the stored one while it would
// still go to the same place: the same kind, and for SFTP, SMB and FTP the
// same host, port and user, a password only while the host keys or certificates
// that are trusted stay, for FTP also encrypted the same way, for S3 the same endpoint and access key. Otherwise the
// secret has to be given again, so nobody can send a stored password to
// a server of their own.
//
// The target a standby with automatic take-over restores from is a sign-in
// setting (decisions P151a, P151d): its change needs proof.
func (s *Service) UpdateTarget(ctx context.Context, proof signinproof.Proof, id int64, name string, enabled bool, st target.Settings) (TargetRow, error) {
	if err := s.provedForStandby(ctx, proof, id); err != nil {
		return TargetRow{}, err
	}
	have, err := s.Target(ctx, id)
	if err != nil {
		return TargetRow{}, err
	}
	if name, err = checkTargetName(name); err != nil {
		return TargetRow{}, err
	}
	if samePlace(have.Settings, st) {
		old := target.SecretsOf(have.Settings)
		if st.Password == "" && old.Password != "" {
			// As for another server: whoever trusts something new shows that
			// they know the password it will get. Only a target that never
			// answered and trusted nothing has its first trust without
			answered, err := Answered(ctx, s.env.Store, []TargetRow{have})
			if err != nil {
				return TargetRow{}, err
			}
			if (have.Settings.HostKey != "" || answered[have.ID]) && !sameTrust(have.Settings, st) {
				return TargetRow{}, &target.SettingsError{Field: "password", Reason: "another host key or certificate is trusted, so the password is needed again"}
			}
			st.Password = old.Password
		}
		if st.PrivateKey == "" {
			st.PrivateKey = old.PrivateKey
		}
		if st.SecretAccessKey == "" {
			st.SecretAccessKey = old.SecretAccessKey
		}
	}
	if err := st.Check(s.env.Config.BackupDir); err != nil {
		return TargetRow{}, err
	}
	if taken, err := s.nameTaken(ctx, name, id); err != nil || taken {
		if err == nil {
			err = ErrTargetNameUsed
		}
		return TargetRow{}, err
	}
	// Two that were at one place before can still be changed
	if !target.SamePlace(have.Settings, st) {
		if err := s.placeTaken(ctx, st, id); err != nil {
			return TargetRow{}, err
		}
		if err := s.ownDiskFree(ctx, name, st); err != nil {
			return TargetRow{}, err
		}
	}
	settings, secrets, err := s.encode(st)
	if err != nil {
		return TargetRow{}, err
	}
	if _, err := s.env.Store.Exec(ctx, `UPDATE backup_targets SET name = ?, kind = ?, enabled = ?, settings = ?, secrets = ?,
		updated_at = ?, last_error = '' WHERE id = ?`, name, st.Kind, boolInt(enabled), settings, secrets, store.TimeValue(s.clock.Now()), id); err != nil {
		return TargetRow{}, err
	}
	return s.saved(ctx, id)
}

// sameTrust reports whether two settings trust the same host keys or
// certificates, however they are written.
func sameTrust(a, b target.Settings) bool {
	x, y := a.HostKeyFingerprints(), b.HostKeyFingerprints()
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// samePlace reports whether the stored secrets of have would go to the
// same server under next.
func samePlace(have, next target.Settings) bool {
	if have.Kind != next.Kind {
		return false
	}
	switch next.Kind {
	case target.KindSFTP:
		port := next.Port
		if port == 0 {
			port = 22
		}
		return strings.EqualFold(have.Host, next.Host) && have.Port == port && have.User == next.User
	case target.KindSMB, target.KindFTP:
		have, next := have, next
		for _, s := range []*target.Settings{&have, &next} {
			// With the usual port and encryption filled in
			s.Password = "x"
			if s.Check("") != nil {
				return false
			}
		}
		return strings.EqualFold(have.Host, next.Host) && have.Port == next.Port && have.User == next.User &&
			strings.EqualFold(have.Domain, next.Domain) && have.TLS == next.TLS
	case target.KindS3:
		return strings.TrimSuffix(have.Endpoint, "/") == strings.TrimSuffix(next.Endpoint, "/") && have.AccessKeyID == next.AccessKeyID
	}
	return true
}

// A TargetUser is something besides the schedule that writes to or reads
// from a backup target: the chat archive, the recordings archive, the
// standby server. Its package registers it with RegisterTargetUser when it
// is loaded, so the backup service needs to know none of their settings;
// DeleteTarget refuses a target while one of them uses it (#2296).
type TargetUser struct {
	// Code is the API error code of the refusal, its sentence
	// api_errors.<Code>.
	Code string
	// Uses reports whether the user needs the target with this id.
	Uses func(ctx context.Context, q store.Querier, id int64) (bool, error)
}

var targetUsers []TargetUser

// RegisterTargetUser adds a user of targets; call it from an init
// function. Users are asked in the order of their codes.
func RegisterTargetUser(u TargetUser) {
	if u.Code == "" || u.Uses == nil {
		panic("backup: a target user needs a code and a check")
	}
	i := len(targetUsers)
	for i > 0 && targetUsers[i-1].Code > u.Code {
		i--
	}
	targetUsers = append(targetUsers[:i], append([]TargetUser{u}, targetUsers[i:]...)...)
}

// SettingNamesTarget is the Uses of a user whose server_config row key
// holds the id of the target it uses, "" for none.
func SettingNamesTarget(key string) func(ctx context.Context, q store.Querier, id int64) (bool, error) {
	return func(ctx context.Context, q store.Querier, id int64) (bool, error) {
		var n int
		err := q.QueryRow(ctx, `SELECT COUNT(*) FROM server_config WHERE key = ? AND value = ?`, key, strconv.FormatInt(id, 10)).Scan(&n)
		return n > 0, err
	}
}

// TargetUsedError refuses deleting a target that a TargetUser needs.
type TargetUsedError struct {
	// Code is the user's API error code.
	Code string
}

func (e *TargetUsedError) Error() string { return "backup: the target is in use (" + e.Code + ")" }

// TargetFree returns ErrTargetInUse while the schedule copies to the
// target and a *TargetUsedError while another user needs it, nil when it
// may be deleted.
func (s *Service) TargetFree(ctx context.Context, id int64) error {
	sch, err := s.Schedule(ctx)
	if err != nil {
		return err
	}
	for _, t := range sch.TargetIDs {
		if t == id {
			return ErrTargetInUse
		}
	}
	for _, u := range targetUsers {
		used, err := u.Uses(ctx, s.env.Store, id)
		if err != nil {
			return fmt.Errorf("backup: %s: %w", u.Code, err)
		}
		if used {
			return &TargetUsedError{Code: u.Code}
		}
	}
	return nil
}

// DeleteTarget removes a target; the files on it stay. A target the
// schedule or another user needs is refused (TargetFree). The standby's
// target needs proof, as in UpdateTarget.
func (s *Service) DeleteTarget(ctx context.Context, proof signinproof.Proof, id int64) error {
	if _, err := s.Target(ctx, id); err != nil {
		return err
	}
	if err := s.TargetFree(ctx, id); err != nil {
		return err
	}
	if err := s.provedForStandby(ctx, proof, id); err != nil {
		return err
	}
	if _, err := s.env.Store.Exec(ctx, `DELETE FROM server_config WHERE key IN (?, ?)`, openLineKey(id), answeredKey(id)); err != nil {
		return err
	}
	_, err := s.env.Store.Exec(ctx, `DELETE FROM backup_targets WHERE id = ?`, id)
	return err
}

// TestTarget opens a target as a copy does, lists its backups, and writes a
// small file there that it deletes again. limits says what the target's rights
// left open (target.ErrNotTried, target.ErrStays), or that the folder is on the
// server's own disk (ErrOwnDisk), nil for nothing.
func (s *Service) TestTarget(ctx context.Context, id int64) (list []target.Object, limits, err error) {
	t, err := s.Target(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	// Two at once would find each other's file
	s.testing.Lock()
	defer s.testing.Unlock()
	tg, err := s.openForCopy(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	defer tg.Close()
	if list, err = tg.List(ctx); err != nil {
		return nil, nil, err
	}
	err = tg.Try(ctx)
	if errors.Is(err, target.ErrNotTried) || errors.Is(err, target.ErrStays) {
		return list, err, nil
	}
	if err == nil {
		// One that took backups before anybody asked
		if asks, err := s.lookAtDisk(ctx, t); err != nil || asks {
			return list, ownDiskError(t), err
		}
	}
	if err != nil {
		err = &WriteError{err}
	}
	return list, nil, err
}

// WriteError is a target that answers and takes no file.
type WriteError struct{ Err error }

func (e *WriteError) Error() string { return e.Err.Error() }
func (e *WriteError) Unwrap() error { return e.Err }

func (s *Service) listOn(ctx context.Context, st target.Settings) ([]target.Object, error) {
	tg, err := target.Open(ctx, st, s.targetOptions)
	if err != nil {
		return nil, err
	}
	defer tg.Close()
	return tg.List(ctx)
}

func (s *Service) noteUpload(ctx context.Context, id int64, err error) {
	if err != nil {
		_, _ = s.env.Store.Exec(ctx, `UPDATE backup_targets SET last_error = ? WHERE id = ?`, cleantext.Cut(err.Error(), 500), id)
		return
	}
	_, _ = s.env.Store.Exec(ctx, `UPDATE backup_targets SET last_error = '', last_upload_at = ? WHERE id = ?`, store.TimeValue(s.clock.Now()), id)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// StandbySettingsKey is the server_config row of the standby server's
// settings, failover.SettingsKey; a test of package failover holds the two
// together.
const StandbySettingsKey = "failover.settings"

// StandbyTarget reports whether this server is a standby with automatic
// take-over that restores from the target. A row that cannot be read counts
// as yes: the stricter answer.
func StandbyTarget(ctx context.Context, q store.Querier, id int64) bool {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, StandbySettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		return true
	}
	var set struct {
		Role         string `json:"role"`
		AutoTakeOver bool   `json:"auto_take_over"`
		TargetID     int64  `json:"target_id,string"`
	}
	if json.Unmarshal([]byte(raw), &set) != nil {
		return true
	}
	return set.Role == "standby" && set.AutoTakeOver && set.TargetID == id
}

// provedForStandby refuses a change of the standby's target without proof.
func (s *Service) provedForStandby(ctx context.Context, proof signinproof.Proof, id int64) error {
	if StandbyTarget(ctx, s.env.Store, id) {
		return signinproof.Require(proof)
	}
	return nil
}
