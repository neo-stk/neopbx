package recording

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The keys of the recording settings in server_config.
const (
	KeyStereo           = "recording.stereo"
	KeyRetentionDays    = "recording.retention_days"
	KeyMessageDays      = "recording.message_retention_days"
	KeyQuotaBytes       = "recording.quota_bytes"
	KeyMinFreeBytes     = "recording.min_free_bytes"
	KeyEncrypt          = "recording.encrypt"
	KeyArchiveTarget    = "recording.archive_target_id"
	KeyArchiveAfterDays = "recording.archive_after_days"
	KeyArchiveMode      = "recording.archive_mode"
	KeyToggleCode       = "recording.toggle_code"
	KeyPauseCode        = "recording.pause_code"
)

// Archive modes.
const (
	ArchiveCopy = "copy" // the file stays on the server too
	ArchiveMove = "move" // the file leaves the server; playing fetches it
)

// Settings are the server's recording settings.
type Settings struct {
	// Stereo records a call of two parties with each party on its own
	// channel (CALL-21); calls of three and more are mixed.
	Stereo bool `json:"stereo"`
	// RetentionDays is how long a recording is kept when its rule says
	// nothing; 0 keeps it.
	RetentionDays int `json:"retention_days"`
	// MessageRetentionDays is the same for the messages callers leave in a
	// call flow (ReasonFlowMessage), which do not follow RetentionDays.
	MessageRetentionDays int `json:"message_retention_days"`
	// QuotaBytes caps what recordings on the server may take; 0 is no cap.
	QuotaBytes int64 `json:"quota_bytes"`
	// MinFreeBytes is the free space the media folder's disk must keep;
	// below it no new call is recorded.
	MinFreeBytes int64 `json:"min_free_bytes"`
	// Encrypt keeps new recordings encrypted with a key made from the
	// server secret.
	Encrypt bool `json:"encrypt"`
	// ArchiveTargetID is the backup target recordings are archived to, ""
	// for none; ArchiveAfterDays how old they get first (0: no archive).
	ArchiveTargetID  string `json:"archive_target_id"`
	ArchiveAfterDays int    `json:"archive_after_days"`
	ArchiveMode      string `json:"archive_mode"`
	// ToggleCode starts and stops a recording from a phone during a call,
	// PauseCode pauses and resumes it.
	ToggleCode string `json:"toggle_code"`
	PauseCode  string `json:"pause_code"`
}

// DefaultSettings are the settings of a server that saved none.
func DefaultSettings() Settings {
	return Settings{
		Stereo:               true,
		RetentionDays:        90,
		MessageRetentionDays: 30,
		MinFreeBytes:         500 << 20,
		ArchiveMode:          ArchiveCopy,
		ToggleCode:           "*1",
		PauseCode:            "*2",
	}
}

// ErrSettings is a setting that does not check; Field names it.
type ErrSettings struct{ Field string }

func (e *ErrSettings) Error() string { return "recording: the setting " + e.Field + " is not valid" }

var codePattern = regexp.MustCompile(`^[*#][0-9*#]{1,5}$`)

// Check reports the first setting that is not valid.
func (s Settings) Check() error {
	switch {
	case s.RetentionDays < 0 || s.RetentionDays > 36500:
		return &ErrSettings{"retention_days"}
	case s.MessageRetentionDays < 0 || s.MessageRetentionDays > 36500:
		return &ErrSettings{"message_retention_days"}
	case s.QuotaBytes < 0:
		return &ErrSettings{"quota_bytes"}
	case s.MinFreeBytes < 0:
		return &ErrSettings{"min_free_bytes"}
	case s.ArchiveAfterDays < 0 || s.ArchiveAfterDays > 36500:
		return &ErrSettings{"archive_after_days"}
	case s.ArchiveMode != ArchiveCopy && s.ArchiveMode != ArchiveMove:
		return &ErrSettings{"archive_mode"}
	case !codePattern.MatchString(s.ToggleCode):
		return &ErrSettings{"toggle_code"}
	case !codePattern.MatchString(s.PauseCode):
		return &ErrSettings{"pause_code"}
	case s.ToggleCode == s.PauseCode:
		return &ErrSettings{"pause_code"}
	case s.ArchiveTargetID != "":
		if _, err := strconv.ParseInt(s.ArchiveTargetID, 10, 64); err != nil {
			return &ErrSettings{"archive_target_id"}
		}
	}
	return nil
}

// DaysFor is how long a recording made for reason is kept when its rule
// says nothing; 0 keeps it.
func (s Settings) DaysFor(reason string) int {
	if reason == ReasonFlowMessage {
		return s.MessageRetentionDays
	}
	return s.RetentionDays
}

func readConfig(ctx context.Context, q store.Querier, key string) (string, bool, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// LoadSettings reads the settings; what was never saved has its default.
func LoadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := DefaultSettings()
	read := func(key string, set func(v string)) error {
		v, ok, err := readConfig(ctx, q, key)
		if err != nil || !ok {
			return err
		}
		set(v)
		return nil
	}
	setBool := func(dst *bool) func(string) {
		return func(v string) {
			if b, err := strconv.ParseBool(v); err == nil {
				*dst = b
			}
		}
	}
	setInt := func(dst *int) func(string) {
		return func(v string) {
			if n, err := strconv.Atoi(v); err == nil {
				*dst = n
			}
		}
	}
	setInt64 := func(dst *int64) func(string) {
		return func(v string) {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				*dst = n
			}
		}
	}
	setText := func(dst *string) func(string) { return func(v string) { *dst = v } }
	for key, set := range map[string]func(string){
		KeyStereo:           setBool(&s.Stereo),
		KeyRetentionDays:    setInt(&s.RetentionDays),
		KeyMessageDays:      setInt(&s.MessageRetentionDays),
		KeyQuotaBytes:       setInt64(&s.QuotaBytes),
		KeyMinFreeBytes:     setInt64(&s.MinFreeBytes),
		KeyEncrypt:          setBool(&s.Encrypt),
		KeyArchiveTarget:    setText(&s.ArchiveTargetID),
		KeyArchiveAfterDays: setInt(&s.ArchiveAfterDays),
		KeyArchiveMode:      setText(&s.ArchiveMode),
		KeyToggleCode:       setText(&s.ToggleCode),
		KeyPauseCode:        setText(&s.PauseCode),
	} {
		if err := read(key, set); err != nil {
			return s, err
		}
	}
	return s, nil
}

// SaveSettings writes checked settings in the caller's transaction.
func SaveSettings(ctx context.Context, q store.Querier, s Settings, now time.Time) error {
	if err := s.Check(); err != nil {
		return err
	}
	for key, value := range map[string]string{
		KeyStereo:           strconv.FormatBool(s.Stereo),
		KeyRetentionDays:    strconv.Itoa(s.RetentionDays),
		KeyMessageDays:      strconv.Itoa(s.MessageRetentionDays),
		KeyQuotaBytes:       strconv.FormatInt(s.QuotaBytes, 10),
		KeyMinFreeBytes:     strconv.FormatInt(s.MinFreeBytes, 10),
		KeyEncrypt:          strconv.FormatBool(s.Encrypt),
		KeyArchiveTarget:    s.ArchiveTargetID,
		KeyArchiveAfterDays: strconv.Itoa(s.ArchiveAfterDays),
		KeyArchiveMode:      s.ArchiveMode,
		KeyToggleCode:       s.ToggleCode,
		KeyPauseCode:        s.PauseCode,
	} {
		if err := store.PutConfig(ctx, q, key, value, now); err != nil {
			return err
		}
	}
	return nil
}
