package widget

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// filesWorld is a widget of Fernhill IT with one visitor session, on a
// service whose inbox is in memory.
type filesWorld struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	s     *Service
	inbox *MemoryInbox
	w     Widget
	x     Session
	now   time.Time
}

func newFilesWorld(t *testing.T, db *store.DB) *filesWorld {
	t.Helper()
	f := &filesWorld{t: t, ctx: context.Background(), db: db, inbox: &MemoryInbox{}, now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	f.s = NewService(Options{DB: db, Inbox: f.inbox, Now: func() time.Time { return f.now }})
	dept, err := access.DefaultDepartment(f.ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	f.w = New()
	f.w.Name, f.w.DepartmentID, f.w.AllowedOrigins = "Fernhill IT", idText(dept), []string{"https://www.fernhill.example"}
	if err := db.InTx(f.ctx, func(tx *store.Tx) error {
		_, err := Create(f.ctx, tx, f.now, &f.w)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sid, err := db.Insert(f.ctx, `INSERT INTO chat_widget_sessions (widget_id, token_hash, address, created_at, last_seen_at) VALUES (?, 'h', '198.51.100.70', ?, ?)`,
		f.w.ID, store.TimeValue(f.now), store.TimeValue(f.now))
	if err != nil {
		t.Fatal(err)
	}
	f.x = Session{ID: idText(sid), WidgetID: f.w.ID}
	return f
}

// upload sends a file of n bytes and reports whether it was read.
func (f *filesWorld) upload(address string, n int) (bool, error) {
	read := false
	_, err := f.s.Upload(f.ctx, f.w, f.x, Visitor{Address: address}, func() (string, []byte, error) {
		read = true
		return "notes.txt", bytes.Repeat([]byte("a"), n), nil
	})
	return read, err
}

// stored is a visitor file of the session as the chat keeps it.
func (f *filesWorld) stored(size int64, at time.Time) {
	f.t.Helper()
	if _, err := f.db.Exec(f.ctx, `INSERT INTO chat_files (token, widget_session_id, name, media_type, size_bytes, created_at)
		VALUES (?, ?, 'notes.txt', 'text/plain', ?, ?)`, "t"+at.Format("150405.000000")+idText(size), f.x.ID, size, store.TimeValue(at)); err != nil {
		f.t.Fatal(err)
	}
}

// logLines captures the server log for the test.
func logLines(t *testing.T) func() string {
	var mu sync.Mutex
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}))
	t.Cleanup(func() { log.SetOutput(old) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

// A widget's visitors upload at most its VisitorFilesMBPerDay in 24
// hours together, a widget set to 0 takes none, and a full disk refuses
// every visitor file before it is read; each limit says so in the log
// once, not per request.
func TestVisitorFilesKeepTheWidgetsDayAndTheDisk(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFilesWorld(t, db)
		logs := logLines(t)
		if f.w.VisitorFilesMBPerDay != DefaultVisitorFilesMBPerDay {
			t.Errorf("a new widget takes %d MB a day", f.w.VisitorFilesMBPerDay)
		}
		f.w.VisitorFilesMBPerDay = 1
		f.stored(1<<20-100, f.now.Add(-time.Hour))
		f.stored(5<<20, f.now.Add(-25*time.Hour)) // older than a day: not counted
		if read, err := f.upload("198.51.100.70", 50); err != nil || !read {
			t.Fatalf("a file within the day: %v %v", read, err)
		}
		if read, err := f.upload("198.51.100.70", 150); !errors.Is(err, ErrFilesDayFull) || !read {
			t.Errorf("a file over the day after it was read: %v %v", read, err)
		}
		f.stored(100, f.now)
		if read, err := f.upload("198.51.100.71", 1); !errors.Is(err, ErrFilesDayFull) || read {
			t.Errorf("a file of a full day: read %v, %v", read, err)
		}
		f.now = f.now.Add(23*time.Hour + time.Minute)
		if _, err := f.upload("198.51.100.72", 1); err != nil {
			t.Errorf("a day after the files: %v", err)
		}
		if n := strings.Count(logs(), "files_per_day"); n != 2 {
			t.Errorf("the day's limit is in the log %d times, want once per address:\n%s", n, logs())
		}
		// 0 takes no files.
		f.w.VisitorFilesMBPerDay = 0
		if read, err := f.upload("198.51.100.73", 1); !errors.Is(err, ErrFilesOff) || read {
			t.Errorf("a widget without files: read %v, %v", read, err)
		}
		// A full disk.
		f.w.VisitorFilesMBPerDay = 200
		f.inbox.Full = true
		for i := 0; i < 3; i++ {
			if read, err := f.upload("198.51.100.74", 1); !errors.Is(err, ErrFilesDiskFull) || read {
				t.Errorf("a full disk: read %v, %v", read, err)
			}
		}
		if n := strings.Count(logs(), "the limit disk"); n != 1 {
			t.Errorf("the full disk is in the log %d times:\n%s", n, logs())
		}
		f.inbox.Full = false
		if _, err := f.upload("198.51.100.74", 1); err != nil {
			t.Errorf("after the disk has room: %v", err)
		}
	})
}
