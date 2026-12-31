// Package eventlog keeps the server's event log: what the server itself
// did and saw, as opposed to what people changed (the audit log). Each
// event has a time, a level (error, warning, info), a source, a stable
// code and the values its sentence names. The sentences are in the
// language files (server.eventlog.<code>), so the console shows each
// event in the reader's language.
//
// The Watcher writes the events of the server's own parts: its starts and
// stops, the link to Asterisk, trunk registrations, certificates and
// failed backups. Other parts call Write (an address the attack
// protection blocks, for example).
package eventlog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// The levels of an event.
const (
	LevelError   = "error"
	LevelWarning = "warning"
	LevelInfo    = "info"
)

// MessageLostCodes are the events of messages from call flows that are lost.
var MessageLostCodes = []string{CodeMessageLost, CodeMessageNoRoom, CodeMessageNoNotice}

// Levels lists the levels from the most severe.
var Levels = []string{LevelError, LevelWarning, LevelInfo}

// The sources of an event.
const (
	SourceServer      = "server"
	SourceAsterisk    = "asterisk"
	SourceTrunk       = "trunk"
	SourceCertificate = "certificate"
	SourceBackup      = "backup"
	SourceSecurity    = "security"
	SourceReports     = "reports"
	SourceUpdates     = "updates"
	SourceStorage     = "storage"
	SourceFailover    = "failover"
	SourceAccounts    = "accounts"
)

// Sources lists every source.
var Sources = []string{SourceServer, SourceAsterisk, SourceTrunk, SourceCertificate, SourceBackup, SourceSecurity, SourceReports,
	SourceUpdates, SourceStorage, SourceFailover, SourceAccounts}

// The codes of the events this package and the server's parts write.
// Each has the sentence server.eventlog.<code with "_" for ".">.
const (
	CodeServerStarted     = "server.started"
	CodeServerStopped     = "server.stopped"
	CodeAsteriskConnected = "asterisk.connected"
	CodeAsteriskLost      = "asterisk.lost"
	// CodeAsteriskOutdated: the Asterisk the server talks to is an older
	// build than it expects (details: build), once per start (P159).
	CodeAsteriskOutdated   = "asterisk.outdated"
	CodeTrunkUp            = "trunk.up"
	CodeTrunkDown          = "trunk.down"
	CodeCertificateRenewed = "certificate.renewed"
	CodeCertificateFailed  = "certificate.order_failed"
	CodeCertificateWarning = "certificate.warning"
	// CodeCertificateExpiring: the certificate in use ends soon or has
	// ended; CodeAuthorityExpiring the same for the directory connection's
	// own authority (details: host, date).
	CodeCertificateExpiring = "certificate.expiring"
	CodeAuthorityExpiring   = "certificate.authority_expiring"
	CodeBackupFailed        = "backup.failed"
	CodeAddressBlocked      = "security.address_blocked"
	// CodeRequestsLimited: an address or a phone sends more SIP requests
	// than allowed (details: address, user).
	CodeRequestsLimited = "security.requests_limited"
	// CodeOutsideLimited: a call limit refused an outside call without a
	// department (details: limit), once a day at most.
	CodeOutsideLimited       = "security.outside_limited"
	CodeScheduledReportFails = "reports.schedule_failed"
	// CodeReportRecipientsFail: a scheduled report went out, but not to
	// everybody.
	CodeReportRecipientsFail = "reports.recipients_failed"
	// The call record output (cdr): its target has taken no records for a while
	// (details: error, waiting), calls are given up as too many wait (waiting),
	// and records go out again.
	CodeCallRecordsFailing = "call_records.failing"
	CodeCallRecordsDropped = "call_records.dropped"
	CodeCallRecordsOK      = "call_records.ok"
	// The system parts (console/routes/sysadmin): updates, the disk and
	// the standby server.
	CodeUpdateAvailable  = "update.available"
	CodeUpdateInstalled  = "update.installed"
	CodeUpdateRolledBack = "update.rolled_back"
	CodeUpdateFailed     = "update.failed"
	CodeStorageLow       = "storage.low"
	CodeStorageFull      = "storage.full"
	CodeStorageOK        = "storage.ok"
	// The clock check (timesync): the clock is further off than
	// NEOPBX_NTP_MAX_SKEW_MS, and right again.
	CodeClockWrong = "clock.wrong"
	CodeClockOK    = "clock.ok"
	// The recording storage is full, so new calls are not recorded, and has
	// room again.
	CodeRecordingFull = "recording.storage_full"
	CodeRecordingRoom = "recording.storage_ok"
	// A message a caller left in a call flow, or was about to, is not there
	// (details: flow, call_id): its recording or file did not work, the
	// storage was full, the notice before it did not play to its end.
	CodeMessageLost        = "recording.message_lost"
	CodeMessageNoRoom      = "recording.message_no_room"
	CodeMessageNoNotice    = "recording.message_no_notice"
	CodeFailoverSyncFailed = "failover.sync_failed"
	CodeFailoverActiveDown = "failover.active_down"
	CodeFailoverActiveBack = "failover.active_back"
	CodeFailoverTookOver   = "failover.took_over"
	// The standby's own takeover did not work, such as when its hook failed.
	CodeFailoverTakeoverFailed = "failover.takeover_failed"
	// The directory check disabled accounts whose entry is gone, enabled
	// them again when it came back, or held back because the directory
	// answered for too many entries at once that they are gone
	// (console/identity, CheckEntries).
	CodeDirectoryDisabled  = "accounts.directory_disabled"
	CodeDirectoryEnabled   = "accounts.directory_enabled"
	CodeDirectoryCheckHeld = "accounts.directory_check_held"
	// The directory check could not check the entries of accounts for
	// longer than the directory's unchecked_alert_hours.
	CodeDirectoryUnchecked = "accounts.directory_unchecked"
	// The directory sync changed nothing: the directory's answer looks
	// incomplete, or it would change the roles of too many accounts at once
	// (console/identity, SyncDirectory).
	CodeDirectorySyncHeld = "accounts.directory_sync_held"
	// A provider's person took over an account whose extension has
	// phones that sign in with their own password and kept working
	// (console/identity, rule 2).
	CodeLinkedPhonesKept = "accounts.linked_phones_kept"
	// A remote site called an emergency number over a line of its own while
	// the server was away, or tried to (details: site, number, address, user:
	// what the phone called itself, which nobody checked).
	CodeSiteEmergencyCall       = "site.emergency_call"
	CodeSiteEmergencyCallFailed = "site.emergency_call_failed"
)

// Codes lists every code with its level and source.
var Codes = map[string][2]string{
	CodeServerStarted:          {LevelInfo, SourceServer},
	CodeServerStopped:          {LevelInfo, SourceServer},
	CodeAsteriskConnected:      {LevelInfo, SourceAsterisk},
	CodeAsteriskLost:           {LevelError, SourceAsterisk},
	CodeAsteriskOutdated:       {LevelWarning, SourceAsterisk},
	CodeTrunkUp:                {LevelInfo, SourceTrunk},
	CodeTrunkDown:              {LevelWarning, SourceTrunk},
	CodeCertificateRenewed:     {LevelInfo, SourceCertificate},
	CodeCertificateFailed:      {LevelError, SourceCertificate},
	CodeCertificateWarning:     {LevelWarning, SourceCertificate},
	CodeBackupFailed:           {LevelError, SourceBackup},
	CodeAddressBlocked:         {LevelWarning, SourceSecurity},
	CodeRequestsLimited:        {LevelWarning, SourceSecurity},
	CodeOutsideLimited:         {LevelWarning, SourceSecurity},
	CodeScheduledReportFails:   {LevelWarning, SourceReports},
	CodeReportRecipientsFail:   {LevelWarning, SourceReports},
	CodeUpdateAvailable:        {LevelInfo, SourceUpdates},
	CodeUpdateInstalled:        {LevelInfo, SourceUpdates},
	CodeUpdateRolledBack:       {LevelError, SourceUpdates},
	CodeUpdateFailed:           {LevelError, SourceUpdates},
	CodeCallRecordsFailing:     {LevelWarning, SourceReports},
	CodeCallRecordsDropped:     {LevelError, SourceReports},
	CodeCallRecordsOK:          {LevelInfo, SourceReports},
	CodeStorageLow:             {LevelWarning, SourceStorage},
	CodeStorageFull:            {LevelError, SourceStorage},
	CodeStorageOK:              {LevelInfo, SourceStorage},
	CodeClockWrong:             {LevelWarning, SourceServer},
	CodeClockOK:                {LevelInfo, SourceServer},
	CodeRecordingFull:          {LevelError, SourceStorage},
	CodeRecordingRoom:          {LevelInfo, SourceStorage},
	CodeMessageLost:            {LevelError, SourceStorage},
	CodeMessageNoRoom:          {LevelError, SourceStorage},
	CodeMessageNoNotice:        {LevelError, SourceStorage},
	CodeCertificateExpiring:    {LevelWarning, SourceCertificate},
	CodeAuthorityExpiring:      {LevelWarning, SourceCertificate},
	CodeFailoverSyncFailed:     {LevelError, SourceFailover},
	CodeFailoverActiveDown:     {LevelWarning, SourceFailover},
	CodeFailoverActiveBack:     {LevelInfo, SourceFailover},
	CodeFailoverTookOver:       {LevelWarning, SourceFailover},
	CodeFailoverTakeoverFailed: {LevelError, SourceFailover},
	CodeDirectoryDisabled:      {LevelWarning, SourceAccounts},
	CodeDirectoryEnabled:       {LevelInfo, SourceAccounts},
	CodeDirectoryCheckHeld:     {LevelWarning, SourceAccounts},
	CodeDirectoryUnchecked:     {LevelWarning, SourceAccounts},
	CodeDirectorySyncHeld:      {LevelWarning, SourceAccounts},
	CodeLinkedPhonesKept:       {LevelWarning, SourceAccounts},

	CodeSiteEmergencyCall:       {LevelWarning, SourceServer},
	CodeSiteEmergencyCallFailed: {LevelError, SourceServer},
}

// Event is one entry of the event log.
type Event struct {
	ID      int64             `json:"id,string"`
	At      httpx.Time        `json:"at"`
	Level   string            `json:"level"`
	Source  string            `json:"source"`
	Code    string            `json:"code"`
	Details map[string]string `json:"details"`
	// Message is the event's sentence in the reader's language; the route
	// fills it.
	Message string `json:"message"`
}

// MessageKey is the language file key of a code's sentence.
func MessageKey(code string) string { return "server.eventlog." + strings.ReplaceAll(code, ".", "_") }

// Write adds an event of a known code at at, with its level and source
// from Codes.
func Write(ctx context.Context, q store.Querier, code string, details map[string]string, at time.Time) error {
	ls, ok := Codes[code]
	if !ok {
		return errors.New("eventlog: unknown code " + code)
	}
	if details == nil {
		details = map[string]string{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO event_log (at, level, source, code, details) VALUES (?, ?, ?, ?, ?)`,
		store.TimeValue(at), ls[0], ls[1], code, string(raw))
	return err
}

// Filter narrows the event log.
type Filter struct {
	Level  string
	Source string
	// From and To bound the time: from inclusive, to exclusive; zero is
	// open.
	From, To time.Time
	// Search matches part of a code or of a detail's value.
	Search string
	// Codes, when set, keeps only events of these codes.
	Codes []string
	// DetailKey and DetailValue, when set, keep only events whose detail
	// of that key has exactly that value (a trunk's events by trunk_id).
	DetailKey, DetailValue string
}

func (f Filter) where() (string, []any) {
	w := []string{"1=1"}
	var args []any
	if f.Level != "" {
		w = append(w, "level = ?")
		args = append(args, f.Level)
	}
	if f.Source != "" {
		w = append(w, "source = ?")
		args = append(args, f.Source)
	}
	if !f.From.IsZero() {
		w = append(w, "at >= ?")
		args = append(args, store.TimeValue(f.From))
	}
	if !f.To.IsZero() {
		w = append(w, "at < ?")
		args = append(args, store.TimeValue(f.To))
	}
	if len(f.Codes) > 0 {
		w = append(w, "code IN (?"+strings.Repeat(", ?", len(f.Codes)-1)+")")
		for _, c := range f.Codes {
			args = append(args, c)
		}
	}
	if f.DetailKey != "" {
		// details is the JSON Write made: compact, keys sorted.
		k, _ := json.Marshal(f.DetailKey)
		v, _ := json.Marshal(f.DetailValue)
		like := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(string(k) + ":" + string(v))
		w = append(w, `details LIKE ? ESCAPE '\'`)
		args = append(args, "%"+like+"%")
	}
	if s := strings.ToLower(strings.TrimSpace(f.Search)); s != "" {
		w = append(w, `(LOWER(code) LIKE ? ESCAPE '\' OR `+store.LowerFor("details", s)+` LIKE ? ESCAPE '\')`)
		like := "%" + store.EscapeLike(s) + "%"
		args = append(args, like, like)
	}
	return strings.Join(w, " AND "), args
}

// List reads the events, newest first.
func List(ctx context.Context, q store.Querier, f Filter, limit, offset int) ([]Event, int, error) {
	where, args := f.where()
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM event_log WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT id, at, level, source, code, details FROM event_log WHERE `+where+
		` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var raw string
		if err := rows.Scan(&e.ID, &e.At, &e.Level, &e.Source, &e.Code, &raw); err != nil {
			return nil, 0, err
		}
		e.Details = map[string]string{}
		_ = json.Unmarshal([]byte(raw), &e.Details)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// lastTrunkChanges is how many of the newest trunk.up and trunk.down
// events LastTrunkStates reads.
const lastTrunkChanges = 10000

// LastTrunkStates reads the last change of each trunk's state the event
// log holds, by trunk id: up for trunk.up, down for trunk.down, and when.
// The live hub and the watcher start from it, so a server restart neither
// moves a line's since nor writes its state again.
func LastTrunkStates(ctx context.Context, q store.Querier) (map[string]live.TrunkMark, error) {
	events, _, err := List(ctx, q, Filter{Codes: []string{CodeTrunkUp, CodeTrunkDown}}, lastTrunkChanges, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]live.TrunkMark{}
	for _, e := range events {
		id := e.Details["trunk_id"]
		if _, seen := out[id]; seen || id == "" {
			continue
		}
		m := live.TrunkMark{State: live.TrunkUp, At: e.At.Time}
		if e.Code == CodeTrunkDown {
			m.State = live.TrunkDown
		}
		out[id] = m
	}
	return out, nil
}

// StoppedAt is when the last server that ran stopped, by the event log:
// until then the server saw what its lines did. false when the log does
// not say, as after a crash or before the first start.
func StoppedAt(ctx context.Context, q store.Querier) (time.Time, bool, error) {
	last, _, err := List(ctx, q, Filter{Codes: []string{CodeServerStarted, CodeServerStopped}}, 1, 0)
	if err != nil || len(last) == 0 || last[0].Code != CodeServerStopped {
		return time.Time{}, false, err
	}
	return last[0].At.Time, true, nil
}

// Purge deletes every event and answers how many there were.
func Purge(ctx context.Context, q store.Querier) (int64, error) {
	res, err := q.Exec(ctx, `DELETE FROM event_log`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// The settings of the logs, rows of server_config.
const (
	KeyRetentionDays      = "logs.event_retention_days"
	KeyAgentStateDays     = "logs.agent_state_retention_days"
	KeyReportRunDays      = "logs.report_run_retention_days"
	DefaultRetentionDays  = 90
	DefaultAgentStateDays = 365
	DefaultReportRunDays  = 400
	// MinRetentionDays and MaxRetentionDays bound every retention.
	MinRetentionDays = 1
	MaxRetentionDays = 3650
)

// Settings are the retention of the logs this part keeps, in days.
type Settings struct {
	EventDays      int `json:"event_retention_days"`
	AgentStateDays int `json:"agent_state_retention_days"`
	ReportRunDays  int `json:"report_run_retention_days"`
}

// ReadSettings reads the saved settings, the defaults for those not saved.
func ReadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := Settings{EventDays: DefaultRetentionDays, AgentStateDays: DefaultAgentStateDays, ReportRunDays: DefaultReportRunDays}
	for key, to := range map[string]*int{KeyRetentionDays: &s.EventDays, KeyAgentStateDays: &s.AgentStateDays, KeyReportRunDays: &s.ReportRunDays} {
		var v string
		err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return s, err
		}
		if n, err := strconv.Atoi(v); err == nil && n >= MinRetentionDays && n <= MaxRetentionDays {
			*to = n
		}
	}
	return s, nil
}

// Valid reports whether every retention is within the bounds.
func (s Settings) Valid() (field string, ok bool) {
	for name, v := range map[string]int{"event_retention_days": s.EventDays, "agent_state_retention_days": s.AgentStateDays,
		"report_run_retention_days": s.ReportRunDays} {
		if v < MinRetentionDays || v > MaxRetentionDays {
			return name, false
		}
	}
	return "", true
}

// Rules are the housekeeping rules of the event log, the agent states and
// the report runs, each reading its setting at every run.
func Rules(db *store.DB) []housekeeping.Rule {
	days := func(pick func(Settings) int) func(ctx context.Context) time.Duration {
		return func(ctx context.Context) time.Duration {
			s, err := ReadSettings(ctx, db)
			if err != nil {
				return 0
			}
			return time.Duration(pick(s)) * 24 * time.Hour
		}
	}
	return []housekeeping.Rule{
		{Name: "event log", Table: "event_log", Column: "at", Keep: days(func(s Settings) int { return s.EventDays })},
		{Name: "queue agent states", Table: "queue_agent_states", Column: "started_at", Keep: days(func(s Settings) int { return s.AgentStateDays })},
		{Name: "report runs", Table: "report_runs", Column: "started_at", Keep: days(func(s Settings) int { return s.ReportRunDays })},
	}
}
