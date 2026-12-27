package forwarding

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Whether the phone of an extension without a person may send its calls to an
// outside number by dial code (#3260). Anybody can stand at such a phone, and
// the calls cost money, so it takes an administrator's word: the server's
// (KeyPhonesOutside) or the extension's own. An extension with a person has no
// such setting: its person sets every forward.

// KeyPhonesOutside is "1" while the phones of extensions without a person may
// forward outside.
const KeyPhonesOutside = "forwarding.phones_outside"

// The extension's own choice.
const (
	PhoneAsServer = "server"
	PhoneOn       = "on"
	PhoneOff      = "off"
)

var (
	// ErrPhoneOutsideInvalid: no such choice.
	ErrPhoneOutsideInvalid = &calling.Problem{Status: http.StatusBadRequest, Code: "phone_forwards_outside_invalid"}
	// ErrPhoneOutsidePerson: the extension has a person, who sets the forwards.
	ErrPhoneOutsidePerson = &calling.Problem{Status: http.StatusBadRequest, Code: "phone_forwards_outside_person"}
)

// PhonesOutside reads the server's setting.
func PhonesOutside(ctx context.Context, q store.Querier) (bool, error) {
	return phonesOutside(ctx, q, "")
}

func phonesOutside(ctx context.Context, q store.Querier, lock string) (bool, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`+lock, KeyPhonesOutside).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "1", err
}

// heldPhonesOutside is PhonesOutside, with the setting held until the
// transaction ends: a forward by dial code and the setting's end do not pass
// each other.
func heldPhonesOutside(ctx context.Context, tx *store.Tx) (bool, error) {
	return phonesOutside(ctx, tx, tx.Pick("", " FOR SHARE"))
}

// HoldPhonesOutside reads the server's setting before a change of it, and holds
// it until the transaction ends.
func HoldPhonesOutside(ctx context.Context, tx *store.Tx) (bool, error) {
	return phonesOutside(ctx, tx, tx.Pick("", " FOR UPDATE"))
}

// SetPhonesOutside saves the server's setting.
func SetPhonesOutside(ctx context.Context, tx *store.Tx, s *calling.Store, on bool) error {
	v := ""
	if on {
		v = "1"
	}
	return s.SetConfig(ctx, tx, KeyPhonesOutside, v)
}

// phoneChoice reads the extension's own choice and whether it has a person.
func phoneChoice(ctx context.Context, q store.Querier, extensionID int64, lock string) (choice string, person bool, err error) {
	var account sql.NullInt64
	err = q.QueryRow(ctx, `SELECT phone_forwards_outside, account_id FROM extensions WHERE id = ?`+lock, extensionID).Scan(&choice, &account)
	if errors.Is(err, sql.ErrNoRows) {
		err = calling.ErrExtensionNotFound
	}
	return choice, account.Valid, err
}

func init() {
	// The choice was made for the extension as it was: whoever gets it, or
	// whoever leaves it, ends it.
	calling.RegisterExtensionReassignment(func(ctx context.Context, tx *store.Tx, x calling.Extension, _ time.Time) error {
		return forgetPhoneChoice(ctx, tx, x.ID)
	})
}

// forgetPhoneChoice has the extension follow the server again.
func forgetPhoneChoice(ctx context.Context, tx *store.Tx, extensionID int64) error {
	_, err := tx.Exec(ctx, `UPDATE extensions SET phone_forwards_outside = 'server' WHERE id = ?`, extensionID)
	return err
}

// setPhoneOutside saves the choice of an extension without a person.
func setPhoneOutside(ctx context.Context, tx *store.Tx, extensionID int64, choice string) error {
	if !slices.Contains([]string{PhoneAsServer, PhoneOn, PhoneOff}, choice) {
		return ErrPhoneOutsideInvalid
	}
	_, person, err := phoneChoice(ctx, tx, extensionID, tx.Pick("", " FOR UPDATE"))
	if err != nil {
		return err
	}
	if person {
		return ErrPhoneOutsidePerson
	}
	_, err = tx.Exec(ctx, `UPDATE extensions SET phone_forwards_outside = ? WHERE id = ?`, choice, extensionID)
	return err
}

// mayForwardOutside reports whether a dial code at the extension's phone may
// send its calls outside. It holds the extension and the server's setting until
// the transaction ends.
func mayForwardOutside(ctx context.Context, tx *store.Tx, extensionID int64) (bool, error) {
	choice, person, err := phoneChoice(ctx, tx, extensionID, tx.Pick("", " FOR UPDATE"))
	if err != nil || person || choice != PhoneAsServer {
		return person || choice == PhoneOn, err
	}
	return heldPhonesOutside(ctx, tx)
}

// EndedForward is a call forward EndPhoneForwards switched off.
type EndedForward struct {
	ExtensionID, DepartmentID int64
	Case                      string
	Forward                   ForwardInfo
}

// EndPhoneForwards switches off the forwards to outside numbers that a dial code
// set at extensions without a person whose phone may not do so any more: of
// extensionID, or of all of them with 0. A forward somebody set in the console or
// through the API stays. The caller writes the audit entries (Audit), and tells
// PhoneForwardsEnded after the commit.
func (s *Store) EndPhoneForwards(ctx context.Context, tx *store.Tx, extensionID int64) ([]EndedForward, error) {
	return endPhoneForwards(ctx, tx, extensionID, s.now())
}

func endPhoneForwards(ctx context.Context, tx *store.Tx, extensionID int64, at time.Time) ([]EndedForward, error) {
	allowed, err := heldPhonesOutside(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT f.extension_id, x.department_id, f.forward_case, f.target_id FROM call_forwards f JOIN extensions x ON x.id = f.extension_id
		WHERE f.enabled = 1 AND f.by_phone = 1 AND f.target_kind = ? AND x.account_id IS NULL AND (? = 0 OR x.id = ?)
		AND (x.phone_forwards_outside = 'off' OR (x.phone_forwards_outside = 'server' AND ? = 0)) ORDER BY f.extension_id, f.forward_case`,
		KindExternal, extensionID, extensionID, boolInt(allowed))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EndedForward
	for rows.Next() {
		e := EndedForward{Forward: ForwardInfo{Kind: KindExternal}}
		if err := rows.Scan(&e.ExtensionID, &e.DepartmentID, &e.Case, &e.Forward.Number); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	now := store.TimeValue(at)
	for _, e := range out {
		if _, err := tx.Exec(ctx, `UPDATE call_forwards SET enabled = 0, updated_at = ? WHERE extension_id = ? AND forward_case = ?`,
			now, e.ExtensionID, e.Case); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Audit is the entry of the forward's end.
func (e EndedForward) Audit() auditlog.Entry {
	return ForwardAudit(e.ExtensionID, e.DepartmentID, e.Case, e.Forward, map[string]any{"by": "phone_forwards_outside"})
}

// PhoneForwardsEnded has the next call follow the change, after the commit.
func (s *Store) PhoneForwardsEnded(ended []EndedForward) {
	if len(ended) == 0 {
		return
	}
	s.Changed()
	for _, e := range ended {
		s.PublishForward(e.ExtensionID, e.DepartmentID, "phone_forwards_outside")
	}
}
