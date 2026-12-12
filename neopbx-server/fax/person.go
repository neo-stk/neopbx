package fax

import (
	"context"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// DIDFax says that an entered number listens for fax machines and which
// box they go to. The answers of a number carry it, so a page can say
// that the number takes faxes too without asking again.
type DIDFax struct {
	BoxID   int64  `json:"box_id,string"`
	BoxName string `json:"box_name"`
}

// DetectionByDID reads the fax detection of the numbers ids: a number
// without one is not in the map.
func DetectionByDID(ctx context.Context, q store.Querier, ids []int64) (map[int64]DIDFax, error) {
	out := map[int64]DIDFax{}
	for start := 0; start < len(ids); start += 500 {
		part := ids[start:min(start+500, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := q.Query(ctx, `SELECT x.did_id, x.box_id, `+boxName+` FROM fax_detection x JOIN fax_boxes b ON b.id = x.box_id
			WHERE x.did_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var did int64
			var x DIDFax
			if err := rows.Scan(&did, &x.BoxID, &x.BoxName); err != nil {
				rows.Close()
				return nil, err
			}
			out[did] = x
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Person is what the switch "also receive faxes on this number" of a
// person works on (#1300): their extension, their own box and the
// entered numbers that lead straight to the extension.
type Person struct {
	Extension calling.Extension
	Box       Box
	Numbers   []calling.DID
}

// LoadPerson reads a person's extension, own box and direct numbers.
// It fails with ErrNoExtension for a person without an extension. Call
// EnsureBoxes before it.
func LoadPerson(ctx context.Context, q store.Querier, accountID int64) (Person, error) {
	var p Person
	ext, err := senderExtension(ctx, q, accountID)
	if err != nil {
		return p, err
	}
	p.Extension = ext
	b, found, err := extensionBox(ctx, q, ext.ID)
	if err != nil {
		return p, err
	}
	if !found {
		return p, ErrBoxNotFound
	}
	p.Box = b
	ids, err := boxIDs(ctx, q, `SELECT id FROM dids WHERE destination_kind = 'extension' AND destination_id = ? ORDER BY number`, idText(ext.ID))
	if err != nil {
		return p, err
	}
	p.Numbers = []calling.DID{}
	for _, id := range ids {
		d, err := calling.GetDID(ctx, q, id)
		if err != nil {
			return p, err
		}
		p.Numbers = append(p.Numbers, d)
	}
	return p, nil
}

// SetPersonDetection lets every direct number of a person listen for fax
// machines into their own box, following the number from then on (when
// the extension changes hands, into the next person's box). It returns
// the numbers it changed: those that did not listen yet or listened into
// another box.
func SetPersonDetection(ctx context.Context, tx *store.Tx, p Person, now time.Time) ([]calling.DID, error) {
	var changed []calling.DID
	for _, d := range p.Numbers {
		x, found, err := GetDetection(ctx, tx, d.ID)
		if err != nil {
			return nil, err
		}
		if err := PickDetection(ctx, tx, d, p.Box, now); err != nil {
			return nil, err
		}
		if !found || x.BoxID != p.Box.ID {
			changed = append(changed, d)
		}
	}
	return changed, nil
}
