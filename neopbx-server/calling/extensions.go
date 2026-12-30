package calling

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const extensionColumns = `e.id, e.number, e.department_id, e.account_id, e.name, e.enabled, e.outbound_caller_id,
	e.emergency_caller_id, e.outbound_calls, e.show_number, e.forwarded_caller, e.ring_seconds, e.hide_in_phonebook, e.recording_mail, e.recording_transcripts,
	COALESCE((SELECT b.transcripts FROM voicemail_boxes b WHERE b.extension_id = e.id), 'server'), COALESCE(e.prompt_set_id, 0),
	(SELECT COUNT(*) FROM devices d WHERE d.extension_id = e.id), e.created_at, e.updated_at,
	COALESCE(a.first_name, ''), COALESCE(a.last_name, ''), COALESCE(a.username, ''), e.account_since`

// extensionsFrom is the FROM of every read of extensionColumns: the linked
// account gives the extension its person's name.
const extensionsFrom = ` FROM extensions e LEFT JOIN accounts a ON a.id = e.account_id`

func scanExtension(s interface{ Scan(...any) error }) (Extension, error) {
	var x Extension
	var account *int64
	var enabled, hide, recordingMail int
	var first, last, username string
	var since httpx.Time
	var set int64
	err := s.Scan(&x.ID, &x.Number, &x.DepartmentID, &account, &x.Name, &enabled, &x.OutboundCallerID,
		&x.EmergencyCallerID, &x.OutboundCalls, &x.ShowNumber, &x.ForwardedCaller, &x.RingSeconds, &hide, &recordingMail, &x.RecordingTranscripts, &x.VoicemailTranscripts, &set, &x.Devices, &x.CreatedAt, &x.UpdatedAt,
		&first, &last, &username, &since)
	x.AccountID = account
	if !since.Time.IsZero() {
		t := since.Time
		x.AccountSince = &t
	}
	x.Enabled, x.HideInPhonebook, x.RecordingMail = enabled == 1, hide == 1, recordingMail == 1
	x.PromptSetID = access.PromptSetText(set)
	if account != nil {
		x.AccountName = access.DisplayName(first, last, username)
	}
	return x, err
}

// ExtensionFilter narrows a list of extensions.
type ExtensionFilter struct {
	// Search matches the number or the name.
	Search       string
	DepartmentID int64
	// AccountID keeps the extension of one account.
	AccountID int64
	// Enabled keeps the extensions that are on (true) or off (false).
	Enabled *bool
	// Linked keeps the extensions with (true) or without (false) an
	// account.
	Linked *bool
}

// ListExtensions lists the extensions in scope by number.
func ListExtensions(ctx context.Context, q store.Querier, scope access.Scope, f ExtensionFilter, limit, offset int) ([]Extension, int, error) {
	cond, args := scope.SQL("e.department_id")
	if f.Search != "" {
		cond += ` AND (e.number LIKE ? ESCAPE '\' OR ` + store.LowerFor("e.name", f.Search) + ` LIKE ? ESCAPE '\')`
		like := "%" + store.EscapeLike(strings.ToLower(f.Search)) + "%"
		args = append(args, like, like)
	}
	if f.DepartmentID != 0 {
		cond += ` AND e.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if f.AccountID != 0 {
		cond += ` AND e.account_id = ?`
		args = append(args, f.AccountID)
	}
	if f.Enabled != nil {
		cond += ` AND e.enabled = ?`
		args = append(args, boolInt(*f.Enabled))
	}
	if f.Linked != nil {
		if *f.Linked {
			cond += ` AND e.account_id IS NOT NULL`
		} else {
			cond += ` AND e.account_id IS NULL`
		}
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM extensions e WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count extensions: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+extensionColumns+extensionsFrom+` WHERE `+cond+
		` ORDER BY length(e.number), e.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list extensions: %w", err)
	}
	defer rows.Close()
	out := []Extension{}
	for rows.Next() {
		x, err := scanExtension(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// GetExtension reads one extension.
func GetExtension(ctx context.Context, q store.Querier, id int64) (Extension, error) {
	x, err := scanExtension(q.QueryRow(ctx, `SELECT `+extensionColumns+extensionsFrom+` WHERE e.id = ?`, id))
	if isNoRows(err) {
		return x, ErrExtensionNotFound
	}
	return x, err
}

// ExtensionOfAccount returns the extension of an account; found is false
// when it has none.
func ExtensionOfAccount(ctx context.Context, q store.Querier, accountID int64) (Extension, bool, error) {
	x, err := scanExtension(q.QueryRow(ctx, `SELECT `+extensionColumns+extensionsFrom+` WHERE e.account_id = ?`, accountID))
	if isNoRows(err) {
		return x, false, nil
	}
	return x, err == nil, err
}

// checkExtension checks every field of an extension and the account link.
func checkExtension(ctx context.Context, q store.Querier, x Extension) error {
	if err := checkName(x.Name); err != nil {
		return err
	}
	if err := checkDepartment(ctx, q, x.DepartmentID); err != nil {
		return err
	}
	if err := CheckInternalNumber(ctx, q, x.Number, x.DepartmentID); err != nil {
		return err
	}
	if _, err := access.CheckPromptSet(ctx, q, x.PromptSetID, x.DepartmentID); errors.Is(err, access.ErrPromptSet) {
		return ErrPromptSetInvalid
	} else if err != nil {
		return err
	}
	if err := checkE164(x.OutboundCallerID); err != nil {
		return err
	}
	if err := checkE164(x.EmergencyCallerID); err != nil {
		return err
	}
	switch x.OutboundCalls {
	case OutboundAll, OutboundNational, OutboundInternal:
	default:
		return ErrOutboundCallsInvalid
	}
	switch x.ShowNumber {
	case ShowDepartment, ShowAlways, ShowNever:
	default:
		return ErrShowNumberInvalid
	}
	switch x.ForwardedCaller {
	case ForwardedServer, ForwardedOwn, ForwardedCaller:
	default:
		return ErrForwardedCallerInvalid
	}
	if x.RingSeconds < 0 || x.RingSeconds > 600 {
		return ErrExtensionRingInvalid
	}
	if !slices.Contains(TranscriptChoices, x.RecordingTranscripts) {
		return ErrRecordingTranscriptsInvalid
	}
	if x.AccountID == nil {
		return nil
	}
	// The account must exist and belong to the department, or hold a
	// system role, which reaches every department.
	var systemRole string
	err := q.QueryRow(ctx, `SELECT system_role FROM accounts WHERE id = ?`, *x.AccountID).Scan(&systemRole)
	if isNoRows(err) {
		return ErrAccountNotInDept
	}
	if err != nil {
		return err
	}
	if systemRole == "" {
		n, err := count(ctx, q, `SELECT COUNT(*) FROM memberships WHERE account_id = ? AND department_id = ?`, *x.AccountID, x.DepartmentID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrAccountNotInDept
		}
	}
	n, err := count(ctx, q, `SELECT COUNT(*) FROM extensions WHERE account_id = ? AND id <> ?`, *x.AccountID, x.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrAccountHasExtension
	}
	return nil
}

// SetForwardedCaller saves what the calls an extension forwards show (#3188).
func SetForwardedCaller(ctx context.Context, tx *store.Tx, id int64, shown string) error {
	switch shown {
	case ForwardedServer, ForwardedOwn, ForwardedCaller:
	default:
		return ErrForwardedCallerInvalid
	}
	_, err := tx.Exec(ctx, `UPDATE extensions SET forwarded_caller = ? WHERE id = ?`, shown, id)
	return err
}

// CreateExtension adds an extension and reserves its number.
func (s *Store) CreateExtension(ctx context.Context, tx *store.Tx, x Extension) (int64, error) {
	if x.OutboundCalls == "" {
		x.OutboundCalls = OutboundAll
	}
	if x.ShowNumber == "" {
		x.ShowNumber = ShowDepartment
	}
	if x.ForwardedCaller == "" {
		x.ForwardedCaller = ForwardedServer
	}
	if x.RecordingTranscripts == "" {
		x.RecordingTranscripts = TranscriptsServer
	}
	if err := checkExtension(ctx, tx, x); err != nil {
		return 0, err
	}
	if _, taken, err := Lookup(ctx, tx, x.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, ErrNumberTaken
	}
	now := s.now()
	// A new extension has no calls of anyone before: its person's own
	// calls need no start (account_since stays empty)
	id, err := tx.Insert(ctx, `INSERT INTO extensions (number, department_id, account_id, name, enabled, outbound_caller_id,
		emergency_caller_id, outbound_calls, show_number, forwarded_caller, ring_seconds, hide_in_phonebook, recording_mail, recording_transcripts, prompt_set_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		x.Number, x.DepartmentID, x.AccountID, x.Name, boolInt(x.Enabled), x.OutboundCallerID, x.EmergencyCallerID,
		x.OutboundCalls, x.ShowNumber, x.ForwardedCaller, x.RingSeconds, boolInt(x.HideInPhonebook), boolInt(x.RecordingMail), x.RecordingTranscripts, access.PromptSetValue(x.PromptSetID), store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	if err := holdExtension(ctx, tx, id, x.AccountID, nil, now); err != nil {
		return 0, err
	}
	if err := Reserve(ctx, tx, x.Number, KindExtension, id, x.DepartmentID, s.now); err != nil {
		return 0, err
	}
	return id, nil
}

type ExtensionReassignment func(context.Context, *store.Tx, Extension, time.Time) error

// PersonLeaving runs in the transaction when an extension's person changes
// or goes: what the previous person set up for themselves on the extension
// (their mobile number and forwards to their own numbers, a hot-desk PIN)
// must not reach the next person's calls.
type PersonLeaving func(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error

var personLeaving []PersonLeaving

// RegisterPersonLeaving adds a part's clean-up for a person who leaves an
// extension.
func RegisterPersonLeaving(fn PersonLeaving) {
	personLeaving = append(personLeaving, fn)
}

// HolderChange may refuse, inside the transaction, to give an extension to a
// person. It runs for every change of an extension's person but the one that
// leaves it without one.
type HolderChange func(ctx context.Context, tx *store.Tx, extension, account int64) error

var holderChanges []HolderChange

func RegisterHolderChange(fn HolderChange) { holderChanges = append(holderChanges, fn) }

// DepartmentChange may refuse, inside the transaction, to move an extension
// out of its department.
type DepartmentChange func(ctx context.Context, tx *store.Tx, extension int64) error

var departmentChanges []DepartmentChange

func RegisterDepartmentChange(fn DepartmentChange) {
	departmentChanges = append(departmentChanges, fn)
}

var extensionReassignments []ExtensionReassignment

func RegisterExtensionReassignment(fn ExtensionReassignment) {
	extensionReassignments = append(extensionReassignments, fn)
}

// DevicesLeaving hears, inside the transaction, of calling devices about to
// leave the sign-ins that use them: those of an extension that changes
// hands or is deleted, and a deleted device whose sign-in stays. Mobile
// push moves the phone's alert token to the sign-in's account registration
// then (#1917), so the person's phone keeps its message, voicemail and fax
// wakes while the app is closed.
type DevicesLeaving func(ctx context.Context, tx *store.Tx, devices []int64, now time.Time) error

var devicesLeaving []DevicesLeaving

func RegisterDevicesLeaving(fn DevicesLeaving) {
	devicesLeaving = append(devicesLeaving, fn)
}

// leaving tells the DevicesLeaving hooks of the devices the query selects.
func (s *Store) leaving(ctx context.Context, tx *store.Tx, query string, args ...any) error {
	if len(devicesLeaving) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return err
	}
	for _, fn := range devicesLeaving {
		if err := fn(ctx, tx, ids, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// UpdateExtension saves an extension and moves its number with it. When
// the linked account changes or is cleared, the previous person's own
// devices go with them: those of their app sessions, their browsers' web
// callers and the apps they set up themselves (a client id). Phone apps and
// SIP devices an administrator set up stay with the extension but get a
// new SIP password, since the previous person's phone may hold the old
// one; desk phones and adapters stay as they are. One of them that was on an
// emergency call within the last hour leaves with the person as well, so the
// call back still reaches it, and the extension gets a new device like it. A
// move to
// another department takes its devices off the DECT bases of the
// department it left and the other department's handsets off its own
// bases (#1118); each device it takes off gets a new SIP password, since
// the base still holds the old one until it fetches again, and one that
// never does would go on registering with it (#1246). UpdateExtension
// returns those devices, and the phones to tell to fetch their files
// again once the transaction is committed (#1382).
//
// In multi-company mode an extension moved to another department leaves
// what it held of the old company there (CompanyMove: its voicemail box
// and messages stay behind, and it gets a new box in the new company; it
// leaves the old company's groups, queues, shared boxes and conference
// rooms, and blf and intercom keys between it and the old company empty,
// #512),
// and leaves its person behind when the person does not belong to the new
// department's company (#766): it arrives unassigned, as if its person
// had left the company (CompanyLeaving).
func (s *Store) UpdateExtension(ctx context.Context, tx *store.Tx, x Extension) (MoveEffect, error) {
	var prevAccount *int64
	var prevDept int64
	var left []LeftMembership
	var leftKeys int
	var leftKeyDevices []int64
	// Held from here on: what a dial code sets beside this comes before all of it
	// or after (forwarding.SetForwardByCode)
	if err := tx.QueryRow(ctx, `SELECT account_id, department_id FROM extensions WHERE id = ?`+tx.Pick("", " FOR NO KEY UPDATE"), x.ID).Scan(&prevAccount, &prevDept); err != nil && !isNoRows(err) {
		return MoveEffect{}, err
	}
	if prevDept != 0 && x.DepartmentID != prevDept {
		for _, may := range departmentChanges {
			if err := may(ctx, tx, x.ID); err != nil {
				return MoveEffect{}, err
			}
		}
		// Each department is a company in multi-company mode
		multi, err := access.MultiCompany(ctx, tx)
		if err != nil {
			return MoveEffect{}, err
		}
		if multi {
			// Before the parts take favourites away: whoever saves a device's
			// keys holds the device first, then the favourites
			// (presence.HoldTargets)
			if _, err := tx.Exec(ctx, `SELECT id FROM devices WHERE extension_id = ? OR id IN (SELECT device_id FROM device_keys WHERE extension_id = ?)
				ORDER BY id`+tx.Pick("", " FOR NO KEY UPDATE"), x.ID, x.ID); err != nil {
				return MoveEffect{}, err
			}
			if err := TranscriptsLeaveCompany(ctx, tx, "extensions", x.ID); err != nil {
				return MoveEffect{}, err
			}
			var parts CompanyLeft
			for _, fn := range companyMoving {
				l, err := fn(ctx, tx, x.ID, x.DepartmentID, s.now())
				if err != nil {
					return MoveEffect{}, err
				}
				parts.Left = append(parts.Left, l.Left...)
				parts.Devices = append(parts.Devices, l.Devices...)
			}
			if left, leftKeys, leftKeyDevices, err = leaveCompany(ctx, tx, x.ID, x.DepartmentID); err != nil {
				return MoveEffect{}, err
			}
			left = append(left, parts.Left...)
			leftKeyDevices = append(leftKeyDevices, parts.Devices...)
			slices.Sort(leftKeyDevices)
			leftKeyDevices = slices.Compact(leftKeyDevices)
			// The company's prompt set stays with the company
			if _, err := access.CheckPromptSet(ctx, tx, x.PromptSetID, x.DepartmentID); errors.Is(err, access.ErrPromptSet) {
				x.PromptSetID = ""
			} else if err != nil {
				return MoveEffect{}, err
			}
		}
	}
	if prevAccount != nil && x.AccountID != nil && *x.AccountID == *prevAccount && x.DepartmentID != prevDept {
		in, err := access.AccountInCompany(ctx, tx, *x.AccountID, x.DepartmentID)
		if err != nil {
			return MoveEffect{}, err
		}
		if !in {
			for _, fn := range companyLeaving {
				if err := fn(ctx, tx, x.ID, s.now()); err != nil {
					return MoveEffect{}, err
				}
			}
			x.AccountID = nil
		}
	}
	if err := checkExtension(ctx, tx, x); err != nil {
		return MoveEffect{}, err
	}
	moved, err := move(ctx, tx, KindExtension, x.ID, x.Number, x.DepartmentID)
	if err != nil {
		return MoveEffect{}, err
	}
	var ended []int64
	for _, id := range moved.Devices {
		if _, err := s.RegeneratePassword(ctx, tx, id); err != nil {
			if errors.Is(err, ErrDeviceNotFound) {
				continue
			}
			return MoveEffect{}, err
		}
		ended = append(ended, id)
	}
	var removed []RemovedDevice
	var renewed []int64
	var added []Device
	reassigned := prevAccount == nil && x.AccountID != nil || prevAccount != nil && (x.AccountID == nil || *prevAccount != *x.AccountID)
	if reassigned && x.AccountID != nil {
		for _, may := range holderChanges {
			if err := may(ctx, tx, x.ID, *x.AccountID); err != nil {
				return MoveEffect{}, err
			}
		}
	}
	if prevAccount != nil && reassigned {
		// The previous person's name goes with them: a name that is not a
		// person's (a role, a room) stays.
		if prevName, err := accountName(ctx, tx, *prevAccount); err != nil {
			return MoveEffect{}, err
		} else if x.AccountID != nil && strings.TrimSpace(x.Name) == prevName {
			if x.Name, err = accountName(ctx, tx, *x.AccountID); err != nil {
				return MoveEffect{}, err
			}
		}
		for _, fn := range personLeaving {
			if err := fn(ctx, tx, x.ID, s.now()); err != nil {
				return MoveEffect{}, err
			}
		}
		if err := s.leaving(ctx, tx, `SELECT id FROM devices WHERE extension_id = ?`, x.ID); err != nil {
			return MoveEffect{}, err
		}
		own := `extension_id = ? AND (app_session_id IS NOT NULL OR client_id <> '' OR kind = ?)`
		rows, err := tx.Query(ctx, `SELECT id, name FROM devices WHERE `+own, x.ID, DeviceWeb)
		if err != nil {
			return MoveEffect{}, err
		}
		for rows.Next() {
			var d RemovedDevice
			if err := rows.Scan(&d.ID, &d.Name); err != nil {
				rows.Close()
				return MoveEffect{}, err
			}
			removed = append(removed, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return MoveEffect{}, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE `+own, x.ID, DeviceWeb); err != nil {
			return MoveEffect{}, err
		}
		kept, err := deviceIDs(ctx, tx, `SELECT id FROM devices WHERE extension_id = ? AND kind IN (?, ?)`, x.ID, DeviceApp, DeviceSIP)
		if err != nil {
			return MoveEffect{}, err
		}
		called, err := emergencyDevices(ctx, tx, x.ID, s.now())
		if err != nil {
			return MoveEffect{}, err
		}
		for _, id := range kept {
			if slices.Contains(ended, id) {
				continue
			}
			if slices.Contains(called, id) {
				// The previous person's client stays reachable for the call
				// back (pbx.KeptDevice): the login it has goes with them,
				// and the extension gets a device like it (#2854)
				next, old, err := s.replaceDevice(ctx, tx, id)
				if err != nil {
					return MoveEffect{}, err
				}
				removed, added = append(removed, old), append(added, next)
				continue
			}
			if _, err := s.RegeneratePassword(ctx, tx, id); err != nil {
				return MoveEffect{}, err
			}
			renewed = append(renewed, id)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE extensions SET number = ?, department_id = ?, account_id = ?, name = ?, enabled = ?,
		outbound_caller_id = ?, emergency_caller_id = ?, outbound_calls = ?, show_number = ?, forwarded_caller = ?, ring_seconds = ?, hide_in_phonebook = ?, recording_mail = ?, prompt_set_id = ?, updated_at = ? WHERE id = ?`,
		x.Number, x.DepartmentID, x.AccountID, x.Name, boolInt(x.Enabled), x.OutboundCallerID, x.EmergencyCallerID,
		x.OutboundCalls, x.ShowNumber, x.ForwardedCaller, x.RingSeconds, boolInt(x.HideInPhonebook), boolInt(x.RecordingMail), access.PromptSetValue(x.PromptSetID), store.TimeValue(s.now()), x.ID)
	if err != nil {
		return MoveEffect{}, err
	}
	if reassigned {
		// The new person's own calls start here, the previous person's
		// end (Own)
		now := s.now()
		var since any
		if x.AccountID != nil {
			since = store.TimeValue(now)
		}
		if err := holdExtension(ctx, tx, x.ID, x.AccountID, &now, now); err != nil {
			return MoveEffect{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE extensions SET account_since = ? WHERE id = ?`, since, x.ID); err != nil {
			return MoveEffect{}, err
		}
		for _, reassign := range extensionReassignments {
			if err := reassign(ctx, tx, x, s.now()); err != nil {
				return MoveEffect{}, err
			}
		}
	}
	effect := MoveEffect{Devices: ended, Phones: moved.Phones, Removed: removed, Renewed: renewed, Added: added, Left: left, LeftKeys: leftKeys, LeftKeyDevices: leftKeyDevices, PhoneKeys: moved.PhoneKeys}
	if reassigned {
		effect.PreviousAccount, effect.Reassigned = prevAccount, true
	}
	return effect, s.directoryWritten(ctx, tx)
}

// DeleteExtension removes an extension with its devices and frees its
// number. Everything that points at it lets go (ReleaseDestination); the
// answer says how much.
func (s *Store) DeleteExtension(ctx context.Context, tx *store.Tx, id int64) (Released, error) {
	rel, err := ReleaseDestination(ctx, tx, Destination{Kind: KindExtension, ID: idText(id)})
	if err != nil {
		return rel, err
	}
	if err := s.leaving(ctx, tx, `SELECT id FROM devices WHERE extension_id = ?`, id); err != nil {
		return rel, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE extension_id = ?`, id); err != nil {
		return rel, err
	}
	if err := Release(ctx, tx, KindExtension, id); err != nil {
		return rel, err
	}
	if err := holdExtension(ctx, tx, id, nil, nil, s.now()); err != nil {
		return rel, err
	}
	res, err := tx.Exec(ctx, `DELETE FROM extensions WHERE id = ?`, id)
	if err != nil {
		return rel, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rel, ErrExtensionNotFound
	}
	return rel, s.directoryWritten(ctx, tx)
}

// deviceIDs lists the device ids a query selects.
func deviceIDs(ctx context.Context, tx *store.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// accountName is an account's name as an extension shows it.
func accountName(ctx context.Context, tx *store.Tx, id int64) (string, error) {
	var first, last, username string
	err := tx.QueryRow(ctx, `SELECT first_name, last_name, username FROM accounts WHERE id = ?`, id).Scan(&first, &last, &username)
	if isNoRows(err) {
		return "", nil
	}
	return access.DisplayName(first, last, username), err
}

// HandOverAccount lets the extension of an account that is about to be
// deleted go as an unassign does (UpdateExtension), so the person's devices,
// forwards and hot-desk PIN do not stay with it for the next person. found
// is false for an account without an extension.
func (s *Store) HandOverAccount(ctx context.Context, tx *store.Tx, accountID int64) (x Extension, effect MoveEffect, found bool, err error) {
	x, found, err = ExtensionOfAccount(ctx, tx, accountID)
	if err != nil || !found {
		return x, effect, found, err
	}
	x.AccountID = nil
	effect, err = s.UpdateExtension(ctx, tx, x)
	return x, effect, true, err
}

// OnDevicesRemoved adds what runs when devices are removed with a change of
// an extension's person, after the commit: the web caller's sockets of
// those devices close at once.
func (s *Store) OnDevicesRemoved(fn func(deviceID string)) {
	s.onDevicesRemoved = append(s.onDevicesRemoved, fn)
}

// DevicesRemoved runs the OnDevicesRemoved hooks for removed devices.
func (s *Store) DevicesRemoved(removed []RemovedDevice) {
	for _, d := range removed {
		for _, fn := range s.onDevicesRemoved {
			fn(idText(d.ID))
		}
	}
}
