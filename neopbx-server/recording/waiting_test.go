package recording

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
)

// awayDrive is a harness whose folder of recordings is a drive: down moves it
// away and leaves the empty mount point, up mounts it again.
type awayDrive struct {
	*harness
	caller *fake.Phone
	data   string
}

func newAwayDrive(t *testing.T, change ...func(*Settings)) *awayDrive {
	t.Helper()
	d := &awayDrive{harness: newHarness(t, []Rule{serverRule(ModeAlways)}, change...), data: t.TempDir()}
	d.svc.o.DataDir = d.data
	d.caller = d.phone(d.ext("1", "201", "10"), "a1", fake.Behaviour{})
	d.phone(d.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	addReady(t, d.harness, "0000000000000400", start.AddDate(0, 0, -1), nil)
	if _, err := d.svc.RunRetention(t.Context(), nil); err != nil { // marks the folder
		t.Fatal(err)
	}
	return d
}

func (d *awayDrive) down() {
	d.t.Helper()
	if err := os.Rename(d.svc.Dir(), d.svc.Dir()+"-off"); err != nil {
		d.t.Fatal(err)
	}
	if err := os.Mkdir(d.svc.Dir(), 0o750); err != nil {
		d.t.Fatal(err)
	}
}

func (d *awayDrive) up() {
	d.t.Helper()
	if err := os.RemoveAll(d.svc.Dir()); err != nil {
		d.t.Fatal(err)
	}
	if err := os.Rename(d.svc.Dir()+"-off", d.svc.Dir()); err != nil {
		d.t.Fatal(err)
	}
}

// call makes a call of five seconds and answers its recording.
func (d *awayDrive) call() Row {
	d.t.Helper()
	d.caller.Dial("202")
	d.advance(6 * time.Second)
	d.caller.HangUp()
	d.advance(5 * time.Second)
	r := d.recordings()[0]
	if r.State != StateReady {
		d.t.Fatalf("not ready: %+v", r)
	}
	return r
}

func (d *awayDrive) waiting(want int, why string) {
	d.t.Helper()
	n, got, err := ReadWaiting(d.t.Context(), d.db)
	if n != want || (got != "") != (why != "") || !strings.Contains(got, why) || err != nil {
		d.t.Errorf("%d wait (%q), %v, want %d (%q)", n, got, err, want, why)
	}
}

func (d *awayDrive) plays(id, when string) {
	d.t.Helper()
	r, err := Get(d.t.Context(), d.db, id)
	if err != nil {
		d.t.Fatal(err)
	}
	f, size, err := d.svc.Open(d.t.Context(), r)
	if err != nil {
		d.t.Fatalf("%s: %v", when, err)
	}
	defer f.Close()
	if b, err := io.ReadAll(f); err != nil || int64(len(b)) != size || size < 1000 {
		d.t.Errorf("%s: read %d of %d bytes, %v", when, len(b), size, err)
	}
}

// A call recorded while the drive with the recordings is away plays meanwhile
// and is on the drive once that is back (#2873).
func TestARecordingMadeWhileItsDriveIsAwayMovesThereOnceItIsBack(t *testing.T) {
	for _, encrypt := range []bool{false, true} {
		d := newAwayDrive(t, func(s *Settings) { s.Encrypt = encrypt })
		ctx := t.Context()
		d.down()
		r := d.call()
		if left, _ := os.ReadDir(d.svc.Dir()); len(left) != 0 {
			t.Errorf("written below the mount point: %v", left)
		}
		d.plays(r.ID, "while the drive is away")
		d.waiting(1, "")
		if n, err := d.svc.bringBack(ctx); n != 0 || err != nil {
			t.Errorf("moved %d while the drive is away, %v", n, err)
		}
		if away, err := d.svc.FilesAway(ctx); !away || err != nil {
			t.Errorf("a recording that waits counts as one of the drive: %v, %v", away, err)
		}

		d.up()
		d.plays(r.ID, "before it is moved")
		if n, err := d.svc.bringBack(ctx); n != 1 || err != nil {
			t.Fatalf("moved %d, %v", n, err)
		}
		d.waiting(0, "")
		d.plays(r.ID, "after it was moved")
		moved, err := Get(ctx, d.db, r.ID)
		if err != nil || !strings.HasPrefix(moved.File, Dir+"/2026/12/"+r.ID) {
			t.Errorf("the file is %q, %v", moved.File, err)
		}
		if _, err := os.Stat(filepath.Join(d.media, moved.File)); err != nil {
			t.Error(err)
		}
		// The disk of the server has nothing of it any more
		if _, err := d.svc.bringBack(ctx); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(d.data, r.File)); !os.IsNotExist(err) {
			t.Errorf("the file stays on the server's disk: %v", err)
		}
	}
}

// Only a whole copy lets the local file go, one that cannot be moved holds back
// none of the others, and one deleted by hand goes also while it waits.
func TestADamagedRecordingStaysOnTheServersDisk(t *testing.T) {
	d := newAwayDrive(t)
	ctx := t.Context()
	d.down()
	bad, good, deleted := d.call(), d.call(), d.call()
	if err := d.svc.Remove(ctx, deleted); err != nil {
		t.Errorf("deleted by hand: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d.data, deleted.File)); !os.IsNotExist(err) {
		t.Errorf("the file of the deleted one stays: %v", err)
	}
	path := filepath.Join(d.data, bad.File)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)-1] ^= 0xff
	if err := os.WriteFile(path, b, 0o640); err != nil {
		t.Fatal(err)
	}
	d.up()
	if n, err := d.svc.bringBack(ctx); n != 1 || err != nil {
		t.Errorf("moved %d, %v, want the good one", n, err)
	}
	d.waiting(1, "is not the recording")
	d.plays(good.ID, "the good one")
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file is gone although no whole copy is on the drive: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(d.svc.Dir(), "2026", "12", bad.ID+"*")); len(left) != 0 {
		t.Errorf("a part of the damaged one is on the drive: %v", left)
	}
}

// A move that a stop of the server cut short may have left the file in both
// places: a recording that is deleted then is gone from both.
func TestADeletedRecordingIsGoneFromBothPlaces(t *testing.T) {
	d := newAwayDrive(t)
	d.down()
	waits, moved := d.call(), d.call()
	d.up()
	other := func(r Row) string { return d.svc.path(Dir + strings.TrimPrefix(r.File, WaitingDir)) }
	for _, r := range []Row{waits, moved} {
		if err := os.MkdirAll(filepath.Dir(other(r)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := copies.CopyWhole(t.Context(), d.svc.path(r.File), other(r), r.SizeBytes, r.SHA256); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.db.Exec(t.Context(), `UPDATE recordings SET file = ? WHERE id = ?`, Dir+strings.TrimPrefix(moved.File, WaitingDir), moved.ID); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Row{waits, moved} {
		if err := d.svc.Remove(t.Context(), r); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{d.svc.path(r.File), other(r)} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s stays: %v", path, err)
			}
		}
	}
}

// Recordings that wait do not fill the server's disk: the free space it must
// keep counts for the disk they are on.
func TestRecordingsThatWaitKeepTheServersDiskFree(t *testing.T) {
	d := newAwayDrive(t, func(s *Settings) { s.MinFreeBytes = 1000 })
	was := freeBytes
	defer func() { freeBytes = was }()
	freeBytes = func(dir string) int64 {
		if dir == d.data {
			return 500
		}
		return 1 << 40
	}
	if st := d.svc.CheckStorage(t.Context()); st.Full {
		t.Errorf("full while the drive is there: %+v", st)
	}
	d.down()
	if st := d.svc.CheckStorage(t.Context()); !st.Full || st.Reason != "disk" || d.svc.MayRecord() {
		t.Errorf("the server's disk is full, and recording goes on: %+v", st)
	}
	d.up()
	if st := d.svc.CheckStorage(t.Context()); st.Full {
		t.Errorf("full once the drive is back: %+v", st)
	}
}
