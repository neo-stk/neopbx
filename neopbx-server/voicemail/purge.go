package voicemail

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Purged is what Purge deleted.
type Purged struct {
	Messages int `json:"messages"`
	Boxes    int `json:"boxes"`
}

// Purge deletes every message of the boxes in scope, with their copies in
// the archive, all or nothing. audit writes the entry of one box and its
// count. Greetings and settings stay.
func (s *Service) Purge(ctx context.Context, scope access.Scope, audit func(tx *store.Tx, b Box, count int) error) (Purged, error) {
	var out Purged
	var files []string
	var boxes []int64
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		out, files, boxes = Purged{}, nil, nil
		cond, args := scope.SQL("b.department_id")
		rows, err := tx.Query(ctx, `SELECT m.id, m.box_id, m.file FROM voicemail_messages m JOIN voicemail_boxes b ON b.id = m.box_id
			WHERE `+cond+` ORDER BY m.box_id, m.id`, args...)
		if err != nil {
			return err
		}
		counts := map[int64]int{}
		var ids []int64
		for rows.Next() {
			var id, box int64
			var file string
			if err := rows.Scan(&id, &box, &file); err != nil {
				rows.Close()
				return err
			}
			if counts[box] == 0 {
				boxes = append(boxes, box)
			}
			counts[box]++
			ids, files = append(ids, id), append(files, file)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// The ones read above and no others: a message that comes in
		// meanwhile stays
		for _, id := range ids {
			if _, err := deleteMessage(ctx, tx, id); err != nil {
				return err
			}
		}
		for _, id := range boxes {
			b, err := GetBox(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := audit(tx, b, counts[id]); err != nil {
				return err
			}
		}
		out = Purged{Messages: len(ids), Boxes: len(boxes)}
		return nil
	})
	if err != nil {
		return Purged{}, err
	}
	s.RemoveFiles(files...)
	s.Changed()
	for _, id := range boxes {
		s.PublishBoxUpdated(ctx, id)
	}
	return out, nil
}
