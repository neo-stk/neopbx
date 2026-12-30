package meetings

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// pdfOf draws a PDF of n pages without a PDF: each page is a word.
type pdfOf struct {
	n     int
	drawn int
}

func (*pdfOf) Available() bool                              { return true }
func (p *pdfOf) Pages(context.Context, []byte) (int, error) { return p.n, nil }
func (p *pdfOf) PagePNG(_ context.Context, _ []byte, page, _, _ int, _ float64) ([]byte, error) {
	p.drawn++
	return []byte("page " + idText(int64(page))), nil
}

func (r *room) showing(p *Participant) *Shown {
	r.t.Helper()
	s, err := r.svc.Showing(r.ctx, r.m(), p)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func newShowRoom(t *testing.T, db *store.DB, in Input, pages int) (*room, *pdfOf) {
	r, _ := newRoom(t, db, in)
	pdf := &pdfOf{n: pages}
	r.svc.SetPageDrawer(pdf)
	r.svc.SetFileCheck(func(_ context.Context, name string, data []byte) (string, string, error) {
		return name, map[string]string{".pdf": "application/pdf", ".png": "image/png", ".txt": "text/plain"}[filepath.Ext(name)], nil
	})
	return r, pdf
}

func TestADocumentIsShownPageByPageAndEndsWithItsFiles(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, pdf := newShowRoom(t, db, Input{}, 3)
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		show := func(p *Participant, name string) error {
			return r.svc.ShowFile(r.ctx, r.m(), p, "", name, []byte("%PDF"))
		}
		if err := show(kai, "notes.txt"); !errors.Is(err, ErrShowKind) {
			t.Errorf("a text: %v", err)
		}
		if err := show(kai, "plan.pdf"); err != nil {
			t.Fatal(err)
		}
		if err := show(lea, "other.pdf"); !errors.Is(err, ErrShowBusy) {
			t.Errorf("in place of somebody else's: %v", err)
		}
		seen := r.showing(lea)
		if seen == nil || seen.Name != "plan.pdf" || seen.Pages != 3 || seen.Page != 1 || seen.MayTurn || !seen.MayDraw {
			t.Fatalf("Lea sees %+v", seen)
		}
		id, _ := parseID(seen.ID)
		if err := r.svc.TurnPage(r.ctx, r.m(), lea, id, 2); !errors.Is(err, ErrShowOff) {
			t.Errorf("Lea turns the page: %v", err)
		}
		if err := r.svc.TurnPage(r.ctx, r.m(), kai, id, 4); !errors.Is(err, ErrPageNotFound) {
			t.Errorf("past the end: %v", err)
		}
		if err := r.svc.TurnPage(r.ctx, r.m(), r.anna, id, 2); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			data, err := r.svc.PagePicture(r.ctx, r.m(), lea, id, 2)
			if err != nil || string(data) != "page 2" {
				t.Fatalf("%q, %v", data, err)
			}
		}
		if pdf.drawn != 1 {
			t.Errorf("page 2 was drawn %d times", pdf.drawn)
		}
		if err := r.svc.EndShown(r.ctx, r.m(), kai, id); err != nil {
			t.Fatal(err)
		}
		if s := r.showing(lea); s != nil {
			t.Errorf("still shown: %+v", s)
		}
		if left, _ := os.ReadDir(filepath.Join(r.svc.dataDir, FilesDir)); len(left) != 0 {
			t.Errorf("%d files outlive it", len(left))
		}
	})
}

// Of a picture browsers get the pixels, not the file.
func TestAShownPictureIsEncodedAnew(t *testing.T) {
	r, _ := newShowRoom(t, storetest.Migrated(t), Input{}, 0)
	img := image.NewNRGBA(image.Rect(0, 0, 2400, 1200))
	img.Set(5, 5, color.NRGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	file := append(buf.Bytes(), "GPS 52.5"...)
	if err := r.svc.ShowFile(r.ctx, r.m(), r.anna, "", "photo.png", file); err != nil {
		t.Fatal(err)
	}
	id, _ := parseID(r.showing(r.anna).ID)
	data, err := r.svc.PagePicture(r.ctx, r.m(), r.anna, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != pageWidth || cfg.Height != 960 || bytes.Contains(data, []byte("GPS")) {
		t.Errorf("%+v, %v", cfg, err)
	}
	if err := r.svc.ShowFile(r.ctx, r.m(), r.anna, "", "broken.png", []byte("no picture")); !errors.Is(err, ErrShowUnreadable) {
		t.Errorf("a broken picture: %v", err)
	}
}

func TestWhoDrawsOnTheWhiteboard(t *testing.T) {
	line := Shape{Color: 1, Width: 1, Points: []int{0, 0, 5000, 2500}}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newShowRoom(t, db, Input{}, 0)
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		if err := r.svc.ShowBoard(r.ctx, r.m(), kai, ""); err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(r.showing(kai).ID)
		for name, wrong := range map[string]Shape{"no colour": {Color: 9, Points: []int{0, 0}}, "half a point": {Points: []int{0, 0, 1}},
			"no point": {}, "far off": {Points: []int{0, 900000}}, "too long": {Points: make([]int, 2*maxPoints+2)}} {
			if _, err := r.svc.Draw(r.ctx, r.m(), kai, id, 1, wrong); !errors.Is(err, ErrStrokeInvalid) {
				t.Errorf("%s: %v", name, err)
			}
		}
		before := len(r.sfu.Calls("SendData"))
		mine, err := r.svc.Draw(r.ctx, r.m(), lea, id, 1, line)
		if err != nil {
			t.Fatal(err)
		}
		if s := r.sent(before); !strings.Contains(s, `"points":[0,0,5000,2500]`) || strings.Contains(s, "Lea") || strings.Contains(s, `"mine":true`) {
			t.Errorf("into the room went %s", s)
		}
		if _, err := r.svc.Draw(r.ctx, r.m(), kai, id, 1, line); err != nil {
			t.Fatal(err)
		}
		strokes := r.showing(lea).Strokes
		if len(strokes) != 2 || !strokes[0].Mine || strokes[1].Mine {
			t.Fatalf("Lea sees %+v", strokes)
		}
		// Lea takes off her own line, not Kai's; Kai, who shows it, any
		other, _ := parseID(strokes[1].ID)
		own, _ := parseID(mine.ID)
		before = len(r.sfu.Calls("SendData"))
		for _, st := range []int64{other, own} {
			if err := r.svc.Erase(r.ctx, r.m(), lea, id, st); err != nil {
				t.Fatal(err)
			}
		}
		// Kai's line stays on everybody's page too
		if s := r.sent(before); strings.Contains(s, `"erased":"`+idText(other)) || !strings.Contains(s, `"erased":"`+idText(own)) {
			t.Errorf("into the room went %s", s)
		}
		if left := r.showing(lea).Strokes; len(left) != 1 || left[0].ID != idText(other) {
			t.Errorf("left are %+v", left)
		}
		if err := r.svc.Erase(r.ctx, r.m(), lea, id, 0); !errors.Is(err, ErrShowOff) {
			t.Errorf("Lea takes off everything: %v", err)
		}
		if err := r.svc.Erase(r.ctx, r.m(), kai, id, 0); err != nil || len(r.showing(lea).Strokes) != 0 {
			t.Errorf("Kai takes off everything: %v", err)
		}
	})
	t.Run("joined again", func(t *testing.T) {
		r, _ := newShowRoom(t, storetest.Migrated(t), Input{}, 0)
		in := func() *Participant {
			j, err := r.svc.Join(r.ctx, r.link, JoinRequest{Name: "Kai", IP: "192.0.2.10", GuestKey: strings.Repeat("a1", 24)})
			if err != nil {
				t.Fatal(err)
			}
			return j.Participant
		}
		kai := in()
		if err := r.svc.ShowBoard(r.ctx, r.m(), kai, ""); err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(r.showing(kai).ID)
		if _, err := r.svc.Draw(r.ctx, r.m(), kai, id, 1, line); err != nil {
			t.Fatal(err)
		}
		again := in()
		if s := r.showing(again); !s.MayTurn || !s.Strokes[0].Mine {
			t.Errorf("after loading the page anew it is no longer theirs: %+v", s)
		}
	})
	t.Run("webinar", func(t *testing.T) {
		r, _ := newShowRoom(t, storetest.Migrated(t), Input{Profile: str(ProfileWebinar)}, 0)
		kai := r.guest("Kai", nil).Participant
		if err := r.svc.ShowBoard(r.ctx, r.m(), kai, ""); !errors.Is(err, ErrShowOff) {
			t.Errorf("a guest of a webinar shows something: %v", err)
		}
		if err := r.svc.ShowBoard(r.ctx, r.m(), r.anna, ""); err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(r.showing(kai).ID)
		if _, err := r.svc.Draw(r.ctx, r.m(), kai, id, 1, line); !errors.Is(err, ErrShowOff) || r.showing(kai).MayDraw {
			t.Errorf("a guest of a webinar draws: %v", err)
		}
	})
}

// Only who is in the meeting reads, turns, draws and takes down; whoever waits
// in the lobby or was removed has no way to what is shown.
func TestWhatIsShownStaysInTheMeeting(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newShowRoom(t, db, Input{Lobby: yes()}, 3)
		waits := r.guest("Kai", nil).Participant
		if err := r.svc.ShowFile(r.ctx, r.m(), r.anna, "", "plan.pdf", []byte("%PDF")); err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(r.showing(r.anna).ID)
		line := Shape{Points: []int{0, 0, 100, 100}}
		tries := func(p *Participant) map[string]error {
			_, read := r.svc.Showing(r.ctx, r.m(), p)
			_, page := r.svc.PagePicture(r.ctx, r.m(), p, id, 1)
			_, draw := r.svc.Draw(r.ctx, r.m(), p, id, 1, line)
			return map[string]error{"read": read, "page": page, "draw": draw}
		}
		for what, err := range tries(waits) {
			if !errors.Is(err, ErrNotAdmitted) {
				t.Errorf("%s from the lobby: %v", what, err)
			}
		}
		kai, err := r.svc.ActOnParticipant(r.ctx, r.m(), ParticipantActor(r.anna, ""), r.anna.id, waits.id, ActionAdmit)
		if err != nil {
			t.Fatal(err)
		}
		for what, err := range tries(kai) {
			if err != nil {
				t.Errorf("%s in the meeting: %v", what, err)
			}
		}
		if err := r.svc.EndShown(r.ctx, r.m(), kai, id); !errors.Is(err, ErrShowOff) || r.showing(kai) == nil {
			t.Errorf("a guest takes down what somebody else shows: %v", err)
		}
		if _, err := r.svc.Draw(r.ctx, r.m(), kai, id, 2, line); !errors.Is(err, ErrPageNotFound) {
			t.Errorf("a line on a page nobody sees: %v", err)
		}
	})
}

func TestWhatIsNotShown(t *testing.T) {
	r, pdf := newShowRoom(t, storetest.Migrated(t), Input{}, maxShownPages+1)
	show := func(name string, data []byte) error {
		return r.svc.ShowFile(r.ctx, r.m(), r.anna, "", name, data)
	}
	if err := show("book.pdf", []byte("%PDF")); !errors.Is(err, ErrShowPages) {
		t.Errorf("one page too many: %v", err)
	}
	pdf.n = maxShownPages
	if err := show("book.pdf", []byte("%PDF")); err != nil {
		t.Errorf("as many pages as go: %v", err)
	}
	// A few bytes that say they are a picture of 60000 by 60000
	var small bytes.Buffer
	if err := png.Encode(&small, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	huge := small.Bytes()
	binary.BigEndian.PutUint32(huge[16:], 60000)
	binary.BigEndian.PutUint32(huge[20:], 60000)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	if cfg, err := png.DecodeConfig(bytes.NewReader(huge)); err != nil || cfg.Width != 60000 {
		t.Fatalf("%+v, %v", cfg, err)
	}
	if err := show("photo.png", huge); !errors.Is(err, ErrShowSize) {
		t.Errorf("a huge picture: %v", err)
	}
	r.svc.SetFileCheck(func(context.Context, string, []byte) (string, string, error) {
		return "plan.pdf", "application/pdf", ErrFileInfected
	})
	if err := show("plan.pdf", []byte("%PDF")); !errors.Is(err, ErrFileInfected) {
		t.Errorf("a file the scanner refuses: %v", err)
	}
	r.svc.SetPageDrawer(nil)
	r.svc.SetFileCheck(func(context.Context, string, []byte) (string, string, error) {
		return "plan.pdf", "application/pdf", nil
	})
	if err := show("plan.pdf", []byte("%PDF")); !errors.Is(err, ErrNoPDF) {
		t.Errorf("without poppler: %v", err)
	}
}

func TestTheWhiteboardEndsWithTheMeetingAndIsNotEndless(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newShowRoom(t, db, Input{}, 2)
		if err := r.svc.ShowFile(r.ctx, r.m(), r.anna, "", "plan.pdf", []byte("%PDF")); err != nil {
			t.Fatal(err)
		}
		id, _ := parseID(r.showing(r.anna).ID)
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		draw := func(p *Participant) error {
			_, err := r.svc.Draw(r.ctx, r.m(), p, id, 1, Shape{Points: []int{0, 0}})
			return err
		}
		// drawn leaves n lines of that many bytes each, on another page than the one of now
		drawn := func(p *Participant, n, size int) {
			t.Helper()
			for ; n > 0; n -= 500 {
				if _, err := db.Exec(r.ctx, `INSERT INTO meeting_strokes (shown_id, page, participant_id, shape, bytes)
					WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) SELECT ?, 2, ?, '{}', ? FROM n`,
					min(n, 500), id, p.id, size); err != nil {
					t.Fatal(err)
				}
			}
		}
		clear := func() {
			t.Helper()
			if _, err := db.Exec(r.ctx, `DELETE FROM meeting_strokes`); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []struct{ lines, size int }{{maxStrokes / drawnShare, 20}, {4, maxDrawn / drawnShare / 4}} {
			drawn(kai, c.lines, c.size)
			if err := draw(kai); !errors.Is(err, ErrStrokesShare) {
				t.Errorf("%+v: Kai draws on: %v", c, err)
			}
			if err := draw(lea); err != nil {
				t.Errorf("%+v: no room left for Lea: %v", c, err)
			}
			for _, p := range []*Participant{r.anna, r.anna, r.anna} {
				drawn(p, c.lines, c.size)
			}
			if err := draw(lea); !errors.Is(err, ErrStrokesFull) {
				t.Errorf("%+v: more than there is room for: %v", c, err)
			}
			clear()
		}
		// Nobody's hand is faster than this, and the others are not held up
		r.now = r.now.Add(strokeWindow)
		for range strokesAtOnce {
			if err := draw(kai); err != nil {
				t.Fatal(err)
			}
		}
		if err := draw(kai); !errors.Is(err, ErrStrokesFast) {
			t.Errorf("one line more at once: %v", err)
		}
		if err := draw(lea); err != nil {
			t.Errorf("Lea waits for Kai: %v", err)
		}
		r.now = r.now.Add(strokeWindow)
		if err := draw(kai); err != nil {
			t.Errorf("a moment later: %v", err)
		}
		if _, err := r.svc.ActOnMeeting(r.ctx, r.m(), ParticipantActor(r.anna, ""), "Anna", ActionEnd); err != nil {
			t.Fatal(err)
		}
		var left int
		if err := db.QueryRow(r.ctx, `SELECT (SELECT COUNT(*) FROM meeting_shown) + (SELECT COUNT(*) FROM meeting_strokes)`).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if files, _ := os.ReadDir(filepath.Join(r.svc.dataDir, FilesDir)); left != 0 || len(files) != 0 {
			t.Errorf("%d rows and %d files outlive the meeting", left, len(files))
		}
	})
}

// What somebody shows only they and who runs the meeting replace.
func TestNobodyShowsSomethingOverSomebodyElses(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newShowRoom(t, db, Input{}, 3)
		kai, lea := r.guest("Kai", nil).Participant, r.guest("Lea", nil).Participant
		file := func(p *Participant, name string) error {
			return r.svc.ShowFile(r.ctx, r.m(), p, "", name, []byte("%PDF"))
		}
		board := func(p *Participant) error { return r.svc.ShowBoard(r.ctx, r.m(), p, "") }
		for what, first := range map[string]func() error{"a document": func() error { return file(kai, "kai.pdf") }, "a whiteboard": func() error { return board(kai) }} {
			if err := first(); err != nil {
				t.Fatal(err)
			}
			before := r.showing(lea).ID
			if err := file(lea, "lea.pdf"); !errors.Is(err, ErrShowBusy) {
				t.Errorf("a document over %s: %v", what, err)
			}
			if err := board(lea); !errors.Is(err, ErrShowBusy) {
				t.Errorf("a whiteboard over %s: %v", what, err)
			}
			if now := r.showing(lea); now.ID != before {
				t.Errorf("%s was replaced: %+v", what, now)
			}
		}
		if err := file(r.anna, "anna.pdf"); err != nil || r.showing(lea).Name != "anna.pdf" {
			t.Errorf("who runs the meeting: %v", err)
		}
	})
}

// A document and the pictures of its pages take their space from the
// session's, also when somebody turns through all of them.
func TestWhatIsShownCountsTowardsTheSessionsSpace(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r, _ := newShowRoom(t, db, Input{}, 3)
		show := func() error {
			return r.svc.ShowFile(r.ctx, r.m(), r.anna, "", "plan.pdf", []byte("%PDF"))
		}
		used := func() int64 {
			t.Helper()
			n, err := usedSpace(r.ctx, db, r.m())
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if err := show(); err != nil || used() != 4 {
			t.Fatalf("%v, %d bytes used", err, used())
		}
		id, _ := parseID(r.showing(r.anna).ID)
		page := func(n int) error {
			t.Helper()
			if err := r.svc.TurnPage(r.ctx, r.m(), r.anna, id, n); err != nil {
				t.Fatal(err)
			}
			_, err := r.svc.PagePicture(r.ctx, r.m(), r.anna, id, n)
			return err
		}
		kept := func() (out []int) {
			t.Helper()
			var token string
			if err := db.QueryRow(r.ctx, `SELECT token FROM meeting_shown`).Scan(&token); err != nil {
				t.Fatal(err)
			}
			for n := 1; n <= 3; n++ {
				if _, err := os.Stat(r.svc.pagePath(token, n)); err == nil {
					out = append(out, n)
				}
			}
			return out
		}
		if err := errors.Join(page(1), page(2)); err != nil || used() != 4+2*int64(len("page 1")) {
			t.Fatalf("%v, %d bytes used", err, used())
		}
		if _, err := r.svc.PagePicture(r.ctx, r.m(), r.anna, id, 3); !errors.Is(err, ErrPageNotFound) || !slices.Equal(kept(), []int{1, 2}) {
			t.Errorf("a page nobody sees: %v, kept are %v", err, kept())
		}
		// Room for one page only: the others make place, and the chat has none left
		fill := func(n int64) {
			t.Helper()
			if _, err := db.Exec(r.ctx, `UPDATE meeting_shown SET file_bytes = ?`, n); err != nil {
				t.Fatal(err)
			}
		}
		fill(maxSessionFiles - int64(len("page 3")))
		if err := page(3); err != nil || used() != maxSessionFiles || !slices.Equal(kept(), []int{3}) {
			t.Errorf("the last page: %v, %d bytes used, kept are %v", err, used(), kept())
		}
		if _, err := r.svc.SendFile(r.ctx, r.m(), r.anna, "", "notes.txt", []byte("x")); !errors.Is(err, ErrFilesFull) {
			t.Errorf("a file in the chat: %v", err)
		}
		fill(maxSessionFiles)
		if err := page(1); !errors.Is(err, ErrFilesFull) {
			t.Errorf("a page without room: %v", err)
		}
		// Something else in its place has its space; beside the chat's files it needs its own
		if err := show(); err != nil || used() != 4 {
			t.Errorf("in its place: %v, %d bytes used", err, used())
		}
		if _, err := r.svc.SendFile(r.ctx, r.m(), r.anna, "", "notes.txt", []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(r.ctx, `UPDATE meeting_files SET size_bytes = ?`, maxSessionFiles-3); err != nil {
			t.Fatal(err)
		}
		if err := show(); !errors.Is(err, ErrFilesFull) || r.showing(r.anna) == nil {
			t.Errorf("beside a full chat: %v", err)
		}
	})
}
