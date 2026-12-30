package presence

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Favourite is one favourite colleague extension saved on an account.
type Favourite struct {
	Position    int    `json:"position"`
	ExtensionID int64  `json:"extension_id,string"`
	Number      string `json:"number"`
	Name        string `json:"name"`
	Label       string `json:"label"`
}

// Favourites returns the account's saved favourites in position order,
// with each extension's current number and name.
func Favourites(ctx context.Context, q store.Querier, accountID int64) ([]Favourite, error) {
	rows, err := q.Query(ctx, `SELECT f.position, f.extension_id, e.number, e.name, f.label
		FROM account_favourites f
		JOIN extensions e ON e.id = f.extension_id
		WHERE f.account_id = ?
		ORDER BY f.position`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list favourites: %w", err)
	}
	defer rows.Close()
	out := []Favourite{}
	for rows.Next() {
		var f Favourite
		if err := rows.Scan(&f.Position, &f.ExtensionID, &f.Number, &f.Name, &f.Label); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FavouritesFromWebDevice returns the BLF keys of the extension's first
// web device as favourites, deduplicated by extension_id in key order.
// Used as a fallback for accounts that saved favourites through the web
// caller before account_favourites existed.
func FavouritesFromWebDevice(ctx context.Context, q store.Querier, extensionID int64) ([]Favourite, error) {
	rows, err := q.Query(ctx, `
		SELECT k.extension_id, e.number, e.name, k.label
		FROM device_keys k
		JOIN extensions e ON e.id = k.extension_id
		WHERE k.device_id = (
			SELECT id FROM devices WHERE extension_id = ? AND kind = 'web' ORDER BY id LIMIT 1
		)
		  AND k.kind = 'blf' AND k.extension_id IS NOT NULL
		ORDER BY k.position`, extensionID)
	if err != nil {
		return nil, fmt.Errorf("list web device favourites: %w", err)
	}
	defer rows.Close()
	seen := map[int64]bool{}
	out := []Favourite{}
	for rows.Next() {
		var f Favourite
		if err := rows.Scan(&f.ExtensionID, &f.Number, &f.Name, &f.Label); err != nil {
			return nil, err
		}
		if seen[f.ExtensionID] {
			continue
		}
		seen[f.ExtensionID] = true
		f.Position = len(out) + 1
		out = append(out, f)
	}
	return out, rows.Err()
}

// CheckFavourites validates a person's favourites list, deduplicates
// repeated extension ids (keeping the first) and assigns positions 1..N.
// visible reports whether the person may see each target extension.
func CheckFavourites(items []Favourite, visible func(extensionID int64) bool) ([]Favourite, error) {
	if len(items) > MaxKeys {
		return nil, ErrKeysTooMany
	}
	seen := map[int64]bool{}
	out := make([]Favourite, 0, len(items))
	for _, item := range items {
		if item.ExtensionID <= 0 {
			return nil, ErrKeyTargetMissing
		}
		if !visible(item.ExtensionID) {
			return nil, ErrKeyTargetHidden
		}
		item.Label = strings.TrimSpace(item.Label)
		if utf8.RuneCountInString(item.Label) > maxLabel || strings.IndexFunc(item.Label, unicode.IsControl) >= 0 {
			return nil, ErrKeyLabelInvalid
		}
		if seen[item.ExtensionID] {
			continue
		}
		seen[item.ExtensionID] = true
		item.Position = len(out) + 1
		item.Number, item.Name = "", ""
		out = append(out, item)
	}
	return out, nil
}

// SetFavourites replaces the account's favourites in the transaction.
func SetFavourites(ctx context.Context, tx *store.Tx, accountID int64, items []Favourite) error {
	if _, err := tx.Exec(ctx, `DELETE FROM account_favourites WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("clear favourites: %w", err)
	}
	for i, f := range items {
		pos := i + 1
		if _, err := tx.Exec(ctx, `INSERT INTO account_favourites (account_id, position, extension_id, label)
			VALUES (?, ?, ?, ?)`, accountID, pos, f.ExtensionID, f.Label); err != nil {
			return fmt.Errorf("save favourite %d: %w", pos, err)
		}
	}
	return nil
}

// SyncFavouritesFromKeys updates an account's favourites to match the BLF
// keys of a web device (deduplicated by extension_id in key order).
func SyncFavouritesFromKeys(ctx context.Context, tx *store.Tx, accountID int64, keys []Key) error {
	seen := map[int64]bool{}
	favs := make([]Favourite, 0, len(keys))
	for _, k := range keys {
		if k.Kind != KeyBLF || k.ExtensionID == nil || *k.ExtensionID <= 0 || seen[*k.ExtensionID] {
			continue
		}
		seen[*k.ExtensionID] = true
		favs = append(favs, Favourite{
			Position:    len(favs) + 1,
			ExtensionID: *k.ExtensionID,
			Label:       k.Label,
		})
	}
	return SetFavourites(ctx, tx, accountID, favs)
}

// SyncFavouritesToWebDevices replaces the BLF keys on every web device of
// extensionID with items while preserving non-BLF keys in order. It comes
// before SetFavourites in a transaction (HoldTargets). It returns
// true when at least one web device was updated.
func SyncFavouritesToWebDevices(ctx context.Context, tx *store.Tx, extensionID int64, items []Favourite) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = 'web' ORDER BY id`+tx.Pick("", " FOR NO KEY UPDATE"), extensionID)
	if err != nil {
		return false, fmt.Errorf("list web devices: %w", err)
	}
	var devIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return false, err
		}
		devIDs = append(devIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(devIDs) == 0 {
		return false, nil
	}
	for _, devID := range devIDs {
		if err := HoldKeys(ctx, tx, devID); err != nil {
			return false, err
		}
		existing, err := Keys(ctx, tx, devID)
		if err != nil {
			return false, err
		}
		kept := make([]Key, 0, len(existing)+len(items))
		for _, k := range existing {
			if k.Kind == KeyBLF {
				continue
			}
			kept = append(kept, k)
		}
		if len(kept)+len(items) > MaxKeys {
			return false, ErrKeysTooMany
		}
		for _, f := range items {
			extID := f.ExtensionID
			kept = append(kept, Key{
				Kind:        KeyBLF,
				Label:       f.Label,
				ExtensionID: &extID,
				Line:        1,
			})
		}
		for i := range kept {
			kept[i].Position = i + 1
		}
		if err := SetKeys(ctx, tx, devID, kept); err != nil {
			return false, err
		}
	}
	return true, nil
}
