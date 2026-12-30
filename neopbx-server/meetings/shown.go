package meetings

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // image.Decode reads GIF
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // image.Decode reads WebP

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What a meeting looks at together: a PDF, a picture (MEET-11) or a whiteboard
// (MEET-10), one at a time, and what people draw on it. Browsers never get the
// document, only pictures of its pages which the server drew: a PDF by poppler
// under limits, a picture encoded anew. It ends with the session, as files do.

const (
	ShownBoard    = "board"
	ShownDocument = "document"

	maxShownPages = 300
	// pageWidth is how wide the server draws a page.
	pageWidth = 1920
	// maxPixels is the largest picture it reads.
	maxPixels    = 50_000_000
	maxPageInch  = 200
	bigPagePNG   = 1 << 20
	drawsAtOnce  = 2
	maxStrokes   = 5000
	maxPoints    = 1500
	strokeColors = 6
	strokeWidths = 3
)

// PageDrawer draws PDF pages (fax/document.Poppler).
type PageDrawer interface {
	Available() bool
	Pages(ctx context.Context, pdf []byte) (int, error)
	PagePNG(ctx context.Context, pdf []byte, page, width int, maxInches float64) ([]byte, error)
}

// SetPageDrawer gives the service what draws PDFs; without one only pictures
// and the whiteboard can be shown.
func (s *Service) SetPageDrawer(d PageDrawer) { s.pages = d }

// ShowsPDF reports whether the server can show PDFs.
func (s *Service) ShowsPDF() bool { return s.pages != nil && s.pages.Available() }

// Shown is what the meeting looks at, as one of its participants sees it.
type Shown struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Pages int    `json:"pages"`
	Page  int    `json:"page"`
	// MayTurn: they turn the page and end it. MayDraw: they draw on it.
	MayTurn bool     `json:"may_turn"`
	MayDraw bool     `json:"may_draw"`
	Strokes []Stroke `json:"strokes"`
}

// Stroke is a line on the page everybody sees.
type Stroke struct {
	ID   string `json:"id"`
	Mine bool   `json:"mine"`
	Shape
}

// Shape is how a line looks: a colour and a width by their number, and its
// points as x and y in turn, in ten-thousandths of the page's width.
type Shape struct {
	Color  int   `json:"color"`
	Width  int   `json:"width"`
	Points []int `json:"points"`
}

func (s Shape) valid() bool {
	return s.Color >= 0 && s.Color < strokeColors && s.Width >= 0 && s.Width < strokeWidths && len(s.Points) >= 2 && len(s.Points)%2 == 0 &&
		len(s.Points) <= 2*maxPoints && !slices.ContainsFunc(s.Points, func(p int) bool { return p < -1000 || p > 60000 })
}

// MayShow reports why a participant may not show something, nil if they may:
// it is the right to share a screen.
func (s *Service) MayShow(m *Meeting, p *Participant) error {
	if err := p.in(); err != nil {
		return err
	}
	if !m.Rights.ScreenShare && !p.Organises() {
		return ErrShowOff
	}
	return nil
}

type shownRow struct {
	Shown
	id    int64
	by    int64
	token string
	// me are the participants the one who looks is (selves).
	me []int64
}

func (r *shownRow) mayTurn(p *Participant) bool {
	return p.Organises() || slices.Contains(r.me, r.by)
}

// mayDraw: in a meeting everybody draws, in a webinar who shows it and who runs it.
func (r *shownRow) mayDraw(m *Meeting, p *Participant) bool {
	return r.mayTurn(p) || m.Profile != ProfileWebinar
}

func readShown(ctx context.Context, q store.Querier, m *Meeting, p *Participant) (*shownRow, error) {
	var r shownRow
	var by sql.NullInt64
	err := q.QueryRow(ctx, `SELECT id, participant_id, kind, name, token, pages, page FROM meeting_shown WHERE meeting_id = ? AND session = ?`,
		m.id, m.session).Scan(&r.id, &by, &r.Kind, &r.Name, &r.token, &r.Pages, &r.Page)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNothingShown
	}
	if err != nil {
		return nil, fmt.Errorf("read what is shown: %w", err)
	}
	r.ID, r.by = idText(r.id), by.Int64
	r.me, err = selves(ctx, q, p)
	return &r, err
}

// Showing is what the meeting looks at now, nil for nothing.
func (s *Service) Showing(ctx context.Context, m *Meeting, p *Participant) (*Shown, error) {
	if err := p.in(); err != nil {
		return nil, err
	}
	r, err := readShown(ctx, s.db, m, p)
	if errors.Is(err, ErrNothingShown) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.MayTurn, r.MayDraw, r.Strokes = r.mayTurn(p), r.mayDraw(m, p), []Stroke{}
	rows, err := s.db.Query(ctx, `SELECT id, participant_id, shape FROM meeting_strokes WHERE shown_id = ? AND page = ? ORDER BY id`, r.id, r.Page)
	if err != nil {
		return nil, fmt.Errorf("read what was drawn: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var by sql.NullInt64
		var raw string
		var st Stroke
		if err := rows.Scan(&id, &by, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &st.Shape); err != nil {
			return nil, fmt.Errorf("read a line: %w", err)
		}
		st.ID, st.Mine = idText(id), by.Valid && slices.Contains(r.me, by.Int64)
		r.Strokes = append(r.Strokes, st)
	}
	return &r.Shown, rows.Err()
}

// ShowBoard puts up a whiteboard.
func (s *Service) ShowBoard(ctx context.Context, m *Meeting, p *Participant, ip string) error {
	if err := s.MayShow(m, p); err != nil {
		return err
	}
	return s.show(ctx, m, p, ip, shownRow{Shown: Shown{Kind: ShownBoard, Pages: 1}})
}

// ShowFile puts up a PDF or a picture.
func (s *Service) ShowFile(ctx context.Context, m *Meeting, p *Participant, ip, name string, data []byte) error {
	if err := s.MayShow(m, p); err != nil {
		return err
	}
	if len(data) == 0 {
		return ErrFileMissing
	}
	if len(data) > MaxFile {
		return ErrFileTooLarge
	}
	if s.checkFile == nil || s.dataDir == "" {
		return ErrFileUnchecked
	}
	name, mediaType, err := s.checkFile(ctx, name, data)
	if err != nil {
		return err
	}
	if s.diskFull != nil && s.diskFull(ctx, int64(len(data))) {
		return ErrFilesFull
	}
	row := shownRow{Shown: Shown{Kind: ShownDocument, Name: name, Pages: 1}}
	var first []byte
	switch {
	case mediaType == "application/pdf":
		if !s.ShowsPDF() {
			return ErrNoPDF
		}
		if row.Pages, err = s.pages.Pages(ctx, data); err != nil || row.Pages < 1 {
			return ErrShowUnreadable
		}
		if row.Pages > maxShownPages {
			return ErrShowPages
		}
	case strings.HasPrefix(mediaType, "image/"):
		if first, err = redraw(data); err != nil {
			return ErrShowUnreadable
		}
	default:
		return ErrShowKind
	}
	s.fileMu.RLock()
	defer s.fileMu.RUnlock()
	_, row.token = newKey()
	path := s.filePath(row.token)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	// Of a picture only the one drawn anew is kept
	if first != nil {
		path, data = s.pagePath(row.token, 1), first
	}
	if err := os.WriteFile(path, data, 0o640); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("keep what is shown: %w", err)
	}
	if err := s.show(ctx, m, p, ip, row); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func (s *Service) pagePath(token string, page int) string {
	return s.filePath(token + "-" + strconv.Itoa(page))
}

// show takes the place of what was shown before. What somebody else shows only
// who runs the meeting replaces.
func (s *Service) show(ctx context.Context, m *Meeting, p *Participant, ip string, row shownRow) error {
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockMeeting(ctx, tx, m); err != nil {
			return err
		}
		was, err := readShown(ctx, tx, m, p)
		if err != nil && !errors.Is(err, ErrNothingShown) {
			return err
		}
		if was != nil && !was.mayTurn(p) {
			return ErrShowBusy
		}
		if _, err := tx.Exec(ctx, `DELETE FROM meeting_shown WHERE meeting_id = ?`, m.id); err != nil {
			return err
		}
		if _, err := tx.Insert(ctx, `INSERT INTO meeting_shown (meeting_id, session, participant_id, kind, name, token, pages, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			m.id, m.session, p.id, row.Kind, row.Name, row.token, row.Pages, store.TimeValue(s.now())); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.shown", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"kind": row.Kind, "name": row.Name}})
	})
	if err != nil {
		return err
	}
	s.notify(ctx, m, Update{Kind: UpdateShown})
	// What it took the place of; ShowFile still holds the files
	go s.sweepFiles(ctx)
	return nil
}

// change does something to what is shown, held until fn is done, if it is
// still the one of id.
func (s *Service) change(ctx context.Context, m *Meeting, p *Participant, id int64, fn func(tx *store.Tx, r *shownRow) error) error {
	if err := p.in(); err != nil {
		return err
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockMeeting(ctx, tx, m); err != nil {
			return err
		}
		r, err := readShown(ctx, tx, m, p)
		if err != nil {
			return err
		}
		if r.id != id {
			return ErrNothingShown
		}
		return fn(tx, r)
	})
}

// TurnPage shows another page to everybody.
func (s *Service) TurnPage(ctx context.Context, m *Meeting, p *Participant, id int64, page int) error {
	err := s.change(ctx, m, p, id, func(tx *store.Tx, r *shownRow) error {
		if !r.mayTurn(p) {
			return ErrShowOff
		}
		if page < 1 || page > r.Pages {
			return ErrPageNotFound
		}
		_, err := tx.Exec(ctx, `UPDATE meeting_shown SET page = ? WHERE id = ?`, page, r.id)
		return err
	})
	if err == nil {
		s.notify(ctx, m, Update{Kind: UpdateShown})
	}
	return err
}

// EndShown takes it down, with what was drawn.
func (s *Service) EndShown(ctx context.Context, m *Meeting, p *Participant, id int64) error {
	err := s.change(ctx, m, p, id, func(tx *store.Tx, r *shownRow) error {
		if !r.mayTurn(p) {
			return ErrShowOff
		}
		_, err := tx.Exec(ctx, `DELETE FROM meeting_shown WHERE id = ?`, r.id)
		return err
	})
	if err == nil {
		s.sweepFiles(ctx)
		s.notify(ctx, m, Update{Kind: UpdateShown})
	}
	return err
}

// Draw adds a line to the page everybody sees and sends it into the room.
func (s *Service) Draw(ctx context.Context, m *Meeting, p *Participant, id int64, page int, shape Shape) (Stroke, error) {
	st := Stroke{Mine: true, Shape: shape}
	if !shape.valid() {
		return st, ErrStrokeInvalid
	}
	raw, _ := json.Marshal(shape)
	err := s.change(ctx, m, p, id, func(tx *store.Tx, r *shownRow) error {
		if !r.mayDraw(m, p) {
			return ErrShowOff
		}
		if page != r.Page {
			return ErrPageNotFound
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_strokes WHERE shown_id = ?`, r.id).Scan(&n); err != nil {
			return err
		}
		if n >= maxStrokes {
			return ErrStrokesFull
		}
		sid, err := tx.Insert(ctx, `INSERT INTO meeting_strokes (shown_id, page, participant_id, shape) VALUES (?, ?, ?, ?)`, r.id, page, p.id, string(raw))
		st.ID = idText(sid)
		return err
	})
	if err != nil {
		return st, err
	}
	s.notify(ctx, m, Update{Kind: UpdateStroke, Shown: idText(id), Page: page, Stroke: &Stroke{ID: st.ID, Shape: shape}})
	return st, nil
}

// Erase takes one line off the page, their own or, for who shows it and who
// runs the meeting, any; with stroke 0 those take all off.
func (s *Service) Erase(ctx context.Context, m *Meeting, p *Participant, id, stroke int64) error {
	gone := true
	err := s.change(ctx, m, p, id, func(tx *store.Tx, r *shownRow) error {
		if stroke == 0 {
			if !r.mayTurn(p) {
				return ErrShowOff
			}
			_, err := tx.Exec(ctx, `DELETE FROM meeting_strokes WHERE shown_id = ? AND page = ?`, r.id, r.Page)
			return err
		}
		q, args := `DELETE FROM meeting_strokes WHERE id = ? AND shown_id = ?`, []any{stroke, r.id}
		if !r.mayTurn(p) {
			q += ` AND participant_id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(r.me)), ",") + `)`
			for _, id := range r.me {
				args = append(args, id)
			}
		}
		res, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		gone = n > 0
		return err
	})
	if err != nil || !gone {
		return err // a line that is not theirs, or that somebody took off before
	}
	if stroke == 0 {
		s.notify(ctx, m, Update{Kind: UpdateShown})
	} else {
		s.notify(ctx, m, Update{Kind: UpdateErased, Shown: idText(id), Erased: idText(stroke)})
	}
	return nil
}

// PagePicture is the picture of a page of what is shown, PNG or JPEG. The
// server draws a PDF's page when somebody first asks for it and keeps it.
func (s *Service) PagePicture(ctx context.Context, m *Meeting, p *Participant, id int64, page int) ([]byte, error) {
	if err := p.in(); err != nil {
		return nil, err
	}
	r, err := readShown(ctx, s.db, m, p)
	if err != nil {
		return nil, err
	}
	if r.id != id || r.token == "" || page < 1 || page > r.Pages {
		return nil, ErrPageNotFound
	}
	path := s.pagePath(r.token, page)
	if data, err := os.ReadFile(path); err == nil {
		return data, nil
	}
	select {
	case s.draws <- struct{}{}:
		defer func() { <-s.draws }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Somebody who asked at the same time may have had it drawn meanwhile
	if data, err := os.ReadFile(path); err == nil {
		return data, nil
	}
	s.fileMu.RLock()
	defer s.fileMu.RUnlock()
	pdf, err := os.ReadFile(s.filePath(r.token))
	if errors.Is(err, os.ErrNotExist) || !s.ShowsPDF() {
		return nil, ErrPageNotFound
	}
	if err != nil {
		return nil, err
	}
	data, err := s.pages.PagePNG(ctx, pdf, page, pageWidth, maxPageInch)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log.Warn("a page was not drawn", "meeting", m.ID, "page", page, "err", err)
		return nil, ErrShowUnreadable
	}
	if len(data) > bigPagePNG {
		// A scanned page or a photo: JPEG is a tenth of it
		if img, err := png.Decode(bytes.NewReader(data)); err == nil {
			data = asJPEG(img)
		}
	}
	if err := keepPage(path, data); err != nil {
		s.log.Warn("a drawn page was not kept; it is drawn again next time", "meeting", m.ID, "page", page, "err", err)
	}
	return data, nil
}

// keepPage writes a page aside first: a reader never sees half of one, also
// when two draw the same page at once.
func keepPage(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Chmod(0o640), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// redraw reads a picture and encodes it anew, at most pageWidth wide: what a
// browser gets holds nothing of the file but its pixels.
func redraw(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPixels/cfg.Height || cfg.Height > 6*cfg.Width {
		return nil, errors.New("a picture of this size is not shown")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > pageWidth {
		w, h = pageWidth, max(1, h*pageWidth/w)
	}
	// On white: a picture with holes would show the page's colour through
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	if buf.Len() > bigPagePNG {
		return asJPEG(out), nil
	}
	return buf.Bytes(), nil
}

func asJPEG(img image.Image) []byte {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88})
	return buf.Bytes()
}
