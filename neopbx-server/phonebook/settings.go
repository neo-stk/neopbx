package phonebook

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The orders of a list (Settings.Sort).
const (
	SortLastName  = "last_name"
	SortFirstName = "first_name"
	SortCompany   = "company"
)

// Sorts lists the orders.
var Sorts = []string{SortLastName, SortFirstName, SortCompany}

// The last digits a caller's number may be compared by. Fewer than
// MinMatchDigits would name strangers.
const (
	MinMatchDigits = 5
	MaxMatchDigits = 15
)

// The server_config keys of the settings.
const (
	settingMatchDigits = "phonebook.match_digits"
	settingSort        = "phonebook.sort"
)

// Settings are the server's phonebook options (SYS-26).
type Settings struct {
	// MatchDigits is how many last digits of a caller's number name an
	// entry when no entry has the whole number; 0 takes the whole number
	// only.
	MatchDigits int `json:"match_digits"`
	// Sort is the order of the lists: last_name, first_name or company.
	Sort string `json:"sort"`
}

// The refusals of the settings.
var (
	ErrMatchDigits = invalid("phonebook_match_digits_invalid")
	ErrSort        = invalid("phonebook_sort_invalid")
)

// Check refuses values out of range.
func (s Settings) Check() error {
	if s.MatchDigits != 0 && (s.MatchDigits < MinMatchDigits || s.MatchDigits > MaxMatchDigits) {
		return ErrMatchDigits
	}
	if !slices.Contains(Sorts, s.Sort) {
		return ErrSort
	}
	return nil
}

// ReadSettings reads the settings; a value that is not one counts as not
// set.
func ReadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	st := Settings{Sort: SortLastName}
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?)`, settingMatchDigits, settingSort)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		next := st
		if k == settingSort {
			next.Sort = v
		} else if next.MatchDigits, err = strconv.Atoi(v); err != nil {
			continue
		}
		if next.Check() == nil {
			st = next
		}
	}
	return st, rows.Err()
}

// WriteSettings saves checked settings in tx.
func WriteSettings(ctx context.Context, tx *store.Tx, st Settings, now time.Time) error {
	if err := store.PutConfig(ctx, tx, settingMatchDigits, strconv.Itoa(st.MatchDigits), now); err != nil {
		return err
	}
	return store.PutConfig(ctx, tx, settingSort, st.Sort, now)
}

// orderBy is the SQL order of a list. A part an entry lacks falls back to
// the name it shows, so no entry sorts as nothing.
func (s Settings) orderBy() string {
	name := func(first string, rest ...string) string {
		out := `lower(COALESCE(NULLIF(` + first + `, '')`
		for _, r := range rest {
			out += `, NULLIF(` + r + `, '')`
		}
		return out + `, ''))`
	}
	switch s.Sort {
	case SortFirstName:
		return name("p.first_name", "p.last_name", "p.company") + `, lower(p.last_name), p.id`
	case SortCompany:
		return name("p.company", "p.last_name", "p.first_name") + `, lower(p.last_name), lower(p.first_name), p.id`
	}
	return `lower(CASE WHEN p.last_name = '' AND p.first_name = '' THEN p.company ELSE p.last_name END), lower(p.first_name), p.id`
}
