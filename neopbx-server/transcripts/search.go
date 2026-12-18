package transcripts

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// Scope is what a person may search: the conditions of their grants on a
// recording's and a box's department, and their own extension, whose
// recordings and boxes they always see. The routes build it from the
// same rules the recordings and voicemail pages use.
type Scope struct {
	// RecordingCond is a condition on r.department_id (recording.view);
	// "" is none.
	RecordingCond string
	RecordingArgs []any
	// VoicemailCond is a condition on b.department_id (voicemail.view or
	// voicemail.edit); "" is none.
	VoicemailCond string
	VoicemailArgs []any
	// OwnExtension is the person's extension, 0 for none; OwnSince limits
	// its recordings to those since the person got it (nil for no limit).
	OwnExtension int64
	OwnSince     *time.Time
	OwnAccount   int64
}

// SearchQuery is a search.
type SearchQuery struct {
	Text string
	// Source limits the search to voicemail or recording; "" is both.
	Source string
	Limit  int
	Offset int
}

// Hit is one message or recording whose transcript or summary holds the
// text.
type Hit struct {
	Source     string     `json:"source"`
	SourceID   string     `json:"source_id"`
	At         httpx.Time `json:"at"`
	FromNumber string     `json:"from_number"`
	FromName   string     `json:"from_name"`
	// ToNumber and ToName are the called party of a recording, the box's
	// number and name of a message.
	ToNumber   string `json:"to_number"`
	ToName     string `json:"to_name"`
	DurationMS int64  `json:"duration_ms"`
	Snippet    string `json:"snippet"`
	// BoxID is the box of a message, "" for a recording.
	BoxID string `json:"box_id"`
}

// ErrQuery says the search text is too short or too long.
var ErrQuery = errors.New("transcripts: the search needs 2 to 200 characters")

// Search finds the messages and recordings the scope reaches whose
// transcript or summary holds the text, newest first.
func (s *Service) Search(ctx context.Context, sc Scope, sq SearchQuery) ([]Hit, int, error) {
	text := strings.TrimSpace(sq.Text)
	if n := utf8.RuneCountInString(text); n < 2 || n > 200 {
		return nil, 0, ErrQuery
	}
	needle := strings.ToLower(strings.NewReplacer("%", "", "_", "", "\\", "").Replace(text))
	like := "%" + needle + "%"
	var parts []string
	var args []any
	if sq.Source == "" || sq.Source == SourceRecording {
		vis := orNone(sc.RecordingCond)
		a := append([]any{}, sc.RecordingArgs...)
		if sc.OwnExtension != 0 {
			mine := "EXISTS (SELECT 1 FROM recording_parties p WHERE p.recording_id = r.id AND p.extension_id = ?)"
			a = append(a, sc.OwnExtension)
			if sc.OwnSince != nil {
				mine += " AND r.started_at >= ?"
				a = append(a, store.TimeValue(*sc.OwnSince))
			}
			vis = "(" + vis + " OR (" + mine + "))"
		}
		parts = append(parts, `SELECT 'recording' AS source, r.id AS source_id, r.started_at AS at, r.from_number AS from_number,
			r.from_name AS from_name, r.to_number AS to_number, r.to_name AS to_name, r.duration_ms AS duration_ms, r.transcript AS body, '' AS box_id, COALESCE(s.summary, '') AS summary, r.encrypted AS encrypted,
			CASE WHEN r.encrypted = 1 THEN COALESCE(s.segments, '[]') ELSE '[]' END AS segments
			FROM recordings r LEFT JOIN speech_results s ON s.recording_id = r.id
			WHERE `+vis+` AND ((r.encrypted = 1 AND (r.transcript <> '' OR s.summary <> ''))
			OR (r.encrypted = 0 AND (LOWER(r.transcript) LIKE ? OR LOWER(COALESCE(s.summary, '')) LIKE ?)))`)
		args = append(args, a...)
		args = append(args, like, like)
	}
	if sq.Source == "" || sq.Source == SourceVoicemail {
		vis := `((b.extension_id IS NOT NULL OR b.account_id IS NOT NULL OR b.kind = 'shared') AND (` + orNone(sc.VoicemailCond) + `))`
		a := append([]any{}, sc.VoicemailArgs...)
		if sc.OwnAccount != 0 {
			vis += ` OR b.account_id = ?`
			a = append(a, sc.OwnAccount)
		}
		if sc.OwnExtension != 0 {
			vis += ` OR (b.account_id IS NULL AND b.extension_id = ?) OR EXISTS (SELECT 1 FROM voicemail_box_members mm WHERE mm.box_id = b.id AND mm.extension_id = ?
				AND ` + access.ExtensionInCompanySQL("mm.extension_id", "b.department_id") + `)`
			a = append(a, sc.OwnExtension, sc.OwnExtension)
		}
		parts = append(parts, `SELECT 'voicemail' AS source, CAST(m.id AS TEXT) AS source_id, m.received_at AS at, m.caller_number AS from_number,
			m.caller_name AS from_name, COALESCE(e.number, n.number, '') AS to_number,
			CASE WHEN b.kind = 'extension' THEN COALESCE(e.name, '') ELSE b.name END AS to_name, m.duration_ms AS duration_ms, COALESCE(m.transcript, '') AS body, CAST(b.id AS TEXT) AS box_id, COALESCE(s.summary, '') AS summary, 0 AS encrypted, '[]' AS segments
			FROM voicemail_messages m JOIN voicemail_boxes b ON b.id = m.box_id
			LEFT JOIN extensions e ON e.id = b.extension_id
			LEFT JOIN numbers n ON n.kind = 'voicemail' AND n.owner_id = b.id
			LEFT JOIN speech_results s ON s.voicemail_message_id = m.id
			WHERE (`+vis+`)
			AND (LOWER(COALESCE(m.transcript, '')) LIKE ? OR LOWER(COALESCE(s.summary, '')) LIKE ?)`)
		args = append(args, a...)
		args = append(args, like, like)
	}
	if len(parts) == 0 {
		return []Hit{}, 0, nil
	}
	union := strings.Join(parts, " UNION ALL ")
	var hits []Hit
	var count int
	err := s.o.Store.InSnapshot(ctx, func(tx *store.Tx) error {
		var err error
		hits, count, err = s.search(ctx, tx, sq, text, needle, union, args)
		return err
	})
	return hits, count, err
}

func (s *Service) search(ctx context.Context, db store.Querier, sq SearchQuery, text, needle, union string, args []any) ([]Hit, int, error) {
	var total, needsKey int
	if err := db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(encrypted), 0) FROM (`+union+`) x`, args...).Scan(&total, &needsKey); err != nil {
		return nil, 0, err
	}
	limit := sq.Limit
	if limit <= 0 {
		limit = 50
	}
	var progress storage.Progress
	query := `SELECT source, source_id, at, from_number, from_name, to_number, to_name, duration_ms, body, box_id, summary, encrypted, segments
		FROM (` + union + `) x ORDER BY at DESC, source_id DESC`
	if needsKey == 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, sq.Offset)
	} else {
		var err error
		progress, err = storage.ReadProgress(ctx, db)
		if err != nil {
			return nil, 0, err
		}
		total = 0
	}
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Hit{}
	skipped := 0
	for rows.Next() {
		var h Hit
		var body, summary, segments string
		var encrypted int
		if err := rows.Scan(&h.Source, &h.SourceID, &h.At, &h.FromNumber, &h.FromName, &h.ToNumber, &h.ToName, &h.DurationMS,
			&body, &h.BoxID, &summary, &encrypted, &segments); err != nil {
			return nil, 0, err
		}
		if encrypted != 0 {
			if s.recordingKey == nil {
				err = storage.ErrDecrypt
			} else {
				body, err = s.recordingKey.ReadSpeech(progress, h.SourceID, "transcript", body)
			}
			if err == nil {
				summary, err = s.recordingKey.ReadSpeech(progress, h.SourceID, "summary", summary)
			}
			if err == nil {
				_, err = s.recordingKey.ReadSpeech(progress, h.SourceID, "segments", segments)
			}
			if err != nil {
				skipped++
				continue
			}
		}
		inBody := strings.Contains(strings.ToLower(body), needle)
		if encrypted != 0 && !inBody && !strings.Contains(strings.ToLower(summary), needle) {
			continue
		}
		if needsKey != 0 {
			total++
			if total <= sq.Offset || len(out) >= limit {
				continue
			}
		}
		if inBody {
			h.Snippet = snippet(body, text)
		} else {
			h.Snippet = snippet(summary, text)
		}
		out = append(out, h)
	}
	if skipped != 0 && s.log != nil {
		s.log.Warn("skipped unreadable recording transcripts during search", "count", skipped)
	}
	return out, total, rows.Err()
}

func orNone(cond string) string {
	if cond == "" {
		return "(1=0)"
	}
	return "(" + cond + ")"
}
