package security

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Where an entry came from.
const (
	// SourceManual: a person made it in the console, the API or the
	// command line.
	SourceManual = "manual"
	// SourceLocal: a command on the server (neopbx-server security ...).
	SourceLocal = "local"
	// The automatic protection: wrong SIP passwords, SIP users that do
	// not exist, malformed or refused SIP requests, failed sign-ins.
	SourceSIPPassword    = "sip_password"
	SourceSIPUnknownUser = "sip_unknown_user"
	SourceSIPBadRequest  = "sip_bad_request"
	SourceWebSignIn      = "web_sign_in"
)

// Sources lists every source in the order the console shows them.
var Sources = []string{SourceManual, SourceLocal, SourceSIPPassword, SourceSIPUnknownUser, SourceSIPBadRequest, SourceWebSignIn}

// Automatic reports whether a source is the automatic protection.
func Automatic(source string) bool {
	switch source {
	case SourceSIPPassword, SourceSIPUnknownUser, SourceSIPBadRequest, SourceWebSignIn:
		return true
	}
	return false
}

// MaxReason is the longest reason, in characters.
const MaxReason = 500

// The errors of the entry functions.
var (
	ErrNotFound = errors.New("security: no such entry")
	ErrExists   = errors.New("security: the address is already on the list")
	ErrAction   = errors.New("security: the action is allow or block")
	ErrReason   = errors.New("security: the reason is too long or holds control characters")
	ErrExpiry   = errors.New("security: the expiry is in the past")
)

// Entry is one entry of the address list as the API answers it.
type Entry struct {
	ID            string      `json:"id"`
	Action        string      `json:"action"`
	Address       string      `json:"address"`
	Reason        string      `json:"reason"`
	Source        string      `json:"source"`
	CreatedByID   *string     `json:"created_by_id"`
	CreatedByName string      `json:"created_by_name"`
	CreatedAt     httpx.Time  `json:"created_at"`
	ExpiresAt     *httpx.Time `json:"expires_at"`
}

// NewEntry is what Create stores.
type NewEntry struct {
	Action  string
	Address string
	Reason  string
	Source  string
	// CreatedByID and CreatedByName name the person; 0 and "" for the
	// automatic protection.
	CreatedByID   int64
	CreatedByName string
	// ExpiresAt is when the entry ends; zero for never.
	ExpiresAt time.Time
}

// Filter narrows List. Empty fields do not filter.
type Filter struct {
	Action string
	Source string
	// Query matches the address or the reason.
	Query string
	// Contains lists only entries whose networks hold this address.
	Contains string
}

const entryColumns = `id, action, address, reason, source, created_by_id, created_by_name, created_at, expires_at`

func scanEntry(row interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var id int64
	var by sql.NullInt64
	var expires httpx.Time
	if err := row.Scan(&id, &e.Action, &e.Address, &e.Reason, &e.Source, &by, &e.CreatedByName, &e.CreatedAt, &expires); err != nil {
		return Entry{}, err
	}
	e.ID = strconv.FormatInt(id, 10)
	if by.Valid {
		s := strconv.FormatInt(by.Int64, 10)
		e.CreatedByID = &s
	}
	if !expires.IsZero() {
		x := expires
		e.ExpiresAt = &x
	}
	return e, nil
}

// checkText refuses a reason that is too long or holds control
// characters.
func checkText(s string) error {
	if utf8.RuneCountInString(s) > MaxReason {
		return ErrReason
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return ErrReason
		}
	}
	return nil
}

// ListEntries lists the entries that have not expired, newest first.
func ListEntries(ctx context.Context, q store.Querier, now time.Time, f Filter, limit, offset int) ([]Entry, int, error) {
	conds := []string{"(expires_at IS NULL OR expires_at > ?)"}
	args := []any{store.TimeValue(now)}
	if f.Action != "" {
		conds = append(conds, "action = ?")
		args = append(args, f.Action)
	}
	if f.Source != "" {
		conds = append(conds, "source = ?")
		args = append(args, f.Source)
	}
	if f.Query != "" {
		conds = append(conds, `(lower(address) LIKE ? ESCAPE '\' OR `+store.LowerFor("reason", f.Query)+` LIKE ? ESCAPE '\')`)
		like := "%" + store.EscapeLike(strings.ToLower(f.Query)) + "%"
		args = append(args, like, like)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	if f.Contains != "" {
		// Ranges and networks cannot be matched in SQL on both dialects;
		// the list is small enough to filter here.
		a, ok := ParseIP(f.Contains)
		if !ok {
			return []Entry{}, 0, nil
		}
		rows, err := q.Query(ctx, `SELECT `+entryColumns+` FROM security_addresses`+where+` ORDER BY created_at DESC, id DESC`, args...)
		if err != nil {
			return nil, 0, err
		}
		defer rows.Close()
		var all []Entry
		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return nil, 0, err
			}
			if n, err := ParseAddress(e.Address); err == nil {
				for _, p := range n.Prefixes {
					if p.Contains(a) {
						all = append(all, e)
						break
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, 0, err
		}
		total := len(all)
		if offset > total {
			offset = total
		}
		end := min(offset+limit, total)
		out := all[offset:end]
		if out == nil {
			out = []Entry{}
		}
		return out, total, nil
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM security_addresses`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+entryColumns+` FROM security_addresses`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// GetEntry reads one entry, expired or not.
func GetEntry(ctx context.Context, q store.Querier, id int64) (Entry, error) {
	e, err := scanEntry(q.QueryRow(ctx, `SELECT `+entryColumns+` FROM security_addresses WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	return e, err
}

// findEntry reads the entry of an action and address, expired or not.
func findEntry(ctx context.Context, q store.Querier, action, address string) (Entry, bool, error) {
	e, err := scanEntry(q.QueryRow(ctx, `SELECT `+entryColumns+` FROM security_addresses WHERE action = ? AND address = ?`, action, address))
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, false, nil
	}
	return e, err == nil, err
}

// CreateEntry checks and stores an entry and returns its id. The address
// is stored in its canonical form. An entry of the same action and
// address that has expired is replaced; one that has not is ErrExists.
func CreateEntry(ctx context.Context, tx *store.Tx, now time.Time, n NewEntry) (int64, error) {
	if n.Action != ActionAllow && n.Action != ActionBlock {
		return 0, ErrAction
	}
	net, err := ParseAddress(n.Address)
	if err != nil {
		return 0, err
	}
	n.Reason = strings.TrimSpace(n.Reason)
	if err := checkText(n.Reason); err != nil {
		return 0, err
	}
	if err := checkText(n.CreatedByName); err != nil {
		return 0, err
	}
	if !n.ExpiresAt.IsZero() && !n.ExpiresAt.After(now) {
		return 0, ErrExpiry
	}
	old, found, err := findEntry(ctx, tx, n.Action, net.Text)
	if err != nil {
		return 0, err
	}
	if found {
		if old.ExpiresAt == nil || old.ExpiresAt.After(now) {
			return 0, ErrExists
		}
		if _, err := tx.Exec(ctx, `DELETE FROM security_addresses WHERE id = ?`, idNumber(old.ID)); err != nil {
			return 0, err
		}
	}
	var by any
	if n.CreatedByID != 0 {
		by = n.CreatedByID
	}
	var expires any
	if !n.ExpiresAt.IsZero() {
		expires = store.TimeValue(n.ExpiresAt)
	}
	return tx.Insert(ctx, `INSERT INTO security_addresses (action, address, reason, source, created_by_id, created_by_name, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, n.Action, net.Text, n.Reason, n.Source, by, n.CreatedByName, store.TimeValue(now), expires)
}

// widenEntry gives a block after failed SIP requests, which shuts off SIP
// alone, a source that shuts off more, until the later of the two ends. An
// entry that shuts off more already is ErrExists.
func widenEntry(ctx context.Context, tx *store.Tx, address, source string, expires time.Time) (int64, error) {
	e, found, err := findEntry(ctx, tx, ActionBlock, address)
	if err != nil {
		return 0, err
	}
	if !found || reachOf(e.Source) != ReachSIP || reachOf(source) == ReachSIP {
		return 0, ErrExists
	}
	var end any
	if e.ExpiresAt != nil && !expires.IsZero() {
		if e.ExpiresAt.After(expires) {
			expires = e.ExpiresAt.Time
		}
		end = store.TimeValue(expires)
	}
	id := idNumber(e.ID)
	_, err = tx.Exec(ctx, `UPDATE security_addresses SET source = ?, expires_at = ? WHERE id = ?`, source, end, id)
	return id, err
}

// UpdateEntry changes the reason and the expiry of an entry. A nil
// pointer keeps the value; a zero expiry means never.
func UpdateEntry(ctx context.Context, tx *store.Tx, now time.Time, id int64, reason *string, expires *time.Time) error {
	if reason != nil {
		r := strings.TrimSpace(*reason)
		if err := checkText(r); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE security_addresses SET reason = ? WHERE id = ?`, r, id); err != nil {
			return err
		}
	}
	if expires != nil {
		var v any
		if !expires.IsZero() {
			if !expires.After(now) {
				return ErrExpiry
			}
			v = store.TimeValue(*expires)
		}
		if _, err := tx.Exec(ctx, `UPDATE security_addresses SET expires_at = ? WHERE id = ?`, v, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteEntry removes an entry.
func DeleteEntry(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM security_addresses WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MaxRemove is how many entries one bulk remove names by id.
const MaxRemove = 500

// Selection is what a bulk remove takes: the entries of the ids that still
// exist, or every entry of a source.
type Selection struct {
	IDs    []int64
	Source string
}

// SelectEntries reads the entries of a selection, expired or not.
func SelectEntries(ctx context.Context, q store.Querier, s Selection) ([]Entry, error) {
	where, args := "source = ?", []any{s.Source}
	if s.Source == "" {
		if len(s.IDs) == 0 {
			return []Entry{}, nil
		}
		where, args = "id IN (?"+strings.Repeat(", ?", len(s.IDs)-1)+")", nil
		for _, id := range s.IDs {
			args = append(args, id)
		}
	}
	rows, err := q.Query(ctx, `SELECT `+entryColumns+` FROM security_addresses WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// activeRules reads every entry that has not expired and every address
// of the enabled feeds as rules.
func activeRules(ctx context.Context, q store.Querier, now time.Time) ([]Rule, error) {
	rows, err := q.Query(ctx, `SELECT id, action, address, source FROM security_addresses WHERE expires_at IS NULL OR expires_at > ?`, store.TimeValue(now))
	if err != nil {
		return nil, err
	}
	var out []Rule
	for rows.Next() {
		var id int64
		var action, address, source string
		if err := rows.Scan(&id, &action, &address, &source); err != nil {
			rows.Close()
			return nil, err
		}
		n, err := ParseAddress(address)
		if err != nil {
			continue
		}
		for _, p := range n.Prefixes {
			out = append(out, Rule{Action: action, Prefix: p, Reach: reachOf(source), EntryID: strconv.FormatInt(id, 10)})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	frows, err := q.Query(ctx, `SELECT a.feed_id, a.address FROM security_feed_addresses a
		JOIN security_feeds f ON f.id = a.feed_id WHERE f.enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer frows.Close()
	for frows.Next() {
		var id int64
		var address string
		if err := frows.Scan(&id, &address); err != nil {
			return nil, err
		}
		n, err := ParseAddress(address)
		if err != nil {
			continue
		}
		for _, p := range n.Prefixes {
			out = append(out, Rule{Action: ActionBlock, Prefix: p, FeedID: strconv.FormatInt(id, 10)})
		}
	}
	return out, frows.Err()
}

// rulesOf turns entries into rules, for checks of a change before it is
// made.
func rulesOf(entries []Entry) []Rule {
	var out []Rule
	for _, e := range entries {
		n, err := ParseAddress(e.Address)
		if err != nil {
			continue
		}
		for _, p := range n.Prefixes {
			out = append(out, Rule{Action: e.Action, Prefix: p, EntryID: e.ID})
		}
	}
	return out
}

// expireEntries deletes the entries whose time ran out and returns them.
func expireEntries(ctx context.Context, tx *store.Tx, now time.Time) ([]Entry, error) {
	rows, err := tx.Query(ctx, `SELECT `+entryColumns+` FROM security_addresses WHERE expires_at IS NOT NULL AND expires_at <= ?`, store.TimeValue(now))
	if err != nil {
		return nil, err
	}
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, e := range out {
		if _, err := tx.Exec(ctx, `DELETE FROM security_addresses WHERE id = ?`, idNumber(e.ID)); err != nil {
			return nil, fmt.Errorf("security: expire %s: %w", e.ID, err)
		}
	}
	return out, nil
}

// idNumber is an id of the API as the number the store keeps.
func idNumber(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}
