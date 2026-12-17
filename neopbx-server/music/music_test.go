package music

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// toneWAV is seconds of a sine at hz, as a 16 kHz WAV upload.
func toneWAV(hz float64, seconds int) []byte {
	const rate = 16000
	s := make([]float64, seconds*rate)
	for i := range s {
		s[i] = 0.3 * math.Sin(2*math.Pi*hz*float64(i)/rate)
	}
	return audio.WAV(audio.Signal{Rate: rate, Samples: s})
}

type fixture struct {
	t   *testing.T
	db  *store.DB
	s   *Service
	cs  *calling.Store
	ctx context.Context
	dir string
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	cat, err := prompts.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, consolemedia.MOHDir, "default"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, consolemedia.MOHDir, "default", "chime.sln16"), make([]byte, 32000), 0o640); err != nil {
		t.Fatal(err)
	}
	cs, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, db: db, s: New(db, consolemedia.New(dir, db, prompts.NewLibrary(cat))), cs: cs, ctx: ctx, dir: dir}
}

func (f *fixture) tx(fn func(tx *store.Tx) error) error { return f.db.InTx(f.ctx, fn) }

func (f *fixture) add(class, title string, hz float64) File {
	f.t.Helper()
	file, err := f.s.AddFile(f.ctx, class, title, toneWAV(hz, 2), noAudit)
	if err != nil {
		f.t.Fatal(err)
	}
	return file
}

func (f *fixture) folder(class string) []string {
	f.t.Helper()
	c, _, err := f.s.Class(f.ctx, class)
	if err != nil {
		f.t.Fatal(err)
	}
	entries, _ := os.ReadDir(c.dir)
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sln16") {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestUploadedClassPlaysItsFilesInOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if err := f.tx(func(tx *store.Tx) error { return f.s.CreateClass(f.ctx, tx, "fernhill-jazz", SortAlpha) }); err != nil {
			t.Fatal(err)
		}
		first := f.add("fernhill-jazz", "Morning", 440)
		second := f.add("fernhill-jazz", "Evening", 660)
		c, files, err := f.s.Class(f.ctx, "fernhill-jazz")
		if err != nil || c.Source != SourceUpload || c.Files != 2 || len(files) != 2 || files[0].Title != "Morning" || files[1].Position != 2 ||
			c.DurationMS < 3900 {
			t.Fatalf("class %+v files %+v %v", c, files, err)
		}
		if got := f.folder("fernhill-jazz"); !slices.Equal(got, []string{"001-" + first.token + ".sln16", "002-" + second.token + ".sln16"}) {
			t.Fatalf("folder %v", got)
		}
		// Asterisk gets the class with its folder, its order and a revision
		// of its files.
		m := pbx.Model{Asterisk: astconf.Defaults()}
		m.Asterisk.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: f.s.Media.MusicOnHoldDir()}}
		if err := (Part{S: f.s}).Fill(f.ctx, &m); err != nil {
			t.Fatal(err)
		}
		var jazz astconf.MusicOnHoldClass
		for _, mc := range m.Asterisk.MusicOnHold {
			if mc.Name == "fernhill-jazz" {
				jazz = mc
			}
		}
		if jazz.Sort != SortAlpha || jazz.Directory != c.dir || jazz.Revision == "" {
			t.Fatalf("classes %+v", m.Asterisk.MusicOnHold)
		}
		before := jazz.Revision

		// A new order renames the files, and the revision changes, so
		// Asterisk reads the folder again.
		if err := f.s.Reorder(f.ctx, "fernhill-jazz", []int64{second.ID, first.ID}, func(*store.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := f.folder("fernhill-jazz"); !slices.Equal(got, []string{"001-" + second.token + ".sln16", "002-" + first.token + ".sln16"}) {
			t.Fatalf("folder after the new order %v", got)
		}
		if revision(c.dir) == before {
			t.Fatal("the revision did not change with the order")
		}
		if err := f.s.Reorder(f.ctx, "fernhill-jazz", []int64{second.ID}, func(*store.Tx) error { return nil }); !errors.Is(err, ErrOrder) {
			t.Fatalf("an order without every file: %v", err)
		}
		wav, err := f.s.Listen(f.ctx, "fernhill-jazz", second.ID)
		if err != nil || !audio.IsWAV(wav) || len(wav) < 60000 {
			t.Fatalf("listen: %d bytes, %v", len(wav), err)
		}
		// A deleted file's sounds go after the commit.
		var gone File
		if err := f.tx(func(tx *store.Tx) error {
			var err error
			gone, err = f.s.DeleteFile(f.ctx, tx, "fernhill-jazz", first.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		f.s.RemoveFiles("fernhill-jazz", gone)
		if got := f.folder("fernhill-jazz"); len(got) != 1 {
			t.Fatalf("folder after the delete %v", got)
		}
	})
}

func TestUploadsThatAreNoMusicAreRefused(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	if err := f.tx(func(tx *store.Tx) error { return f.s.CreateClass(f.ctx, tx, "lobby", "") }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AddFile(f.ctx, "lobby", "Text", []byte("this is not audio"), noAudit); !errors.Is(err, consolemedia.ErrUploadFormat) {
		t.Fatalf("text upload: %v", err)
	}
	silent := audio.WAV(audio.Signal{Rate: 8000, Samples: make([]float64, 16000)})
	if _, err := f.s.AddFile(f.ctx, "lobby", "Silence", silent, noAudit); !errors.Is(err, consolemedia.ErrUploadSilent) {
		t.Fatalf("silent upload: %v", err)
	}
	if _, err := f.s.AddFile(f.ctx, "default", "Into the pack", toneWAV(440, 2), noAudit); !errors.Is(err, ErrPack) {
		t.Fatalf("upload into a pack's class: %v", err)
	}
	// Nothing was written for the refused uploads.
	if got := f.folder("lobby"); len(got) != 0 {
		t.Fatalf("folder %v", got)
	}
	for _, bad := range []string{"Lobby", "general", "default", "class-1", "", strings.Repeat("a", 41)} {
		if err := f.tx(func(tx *store.Tx) error { return f.s.CreateClass(f.ctx, tx, bad, "") }); err == nil {
			t.Errorf("class name %q was taken", bad)
		}
	}
}

func TestDepartmentClassReachesItsDevicesAndKeepsTheClass(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dept, err := access.DefaultDepartment(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var devID int64
		if err := f.tx(func(tx *store.Tx) error {
			if err := f.s.CreateClass(f.ctx, tx, "sales", SortRandom); err != nil {
				return err
			}
			x, err := f.cs.CreateExtension(f.ctx, tx, calling.Extension{Number: "201", Name: "Desk", DepartmentID: dept, Enabled: true})
			if err != nil {
				return err
			}
			devID, _, err = f.cs.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: x, Name: "Desk", Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true})
			if err != nil {
				return err
			}
			return f.s.SetDepartmentClass(f.ctx, tx, dept, "sales")
		}); err != nil {
			t.Fatal(err)
		}
		dev := strconv.FormatInt(devID, 10)
		fill := func() astconf.Device {
			m := pbx.Model{Asterisk: astconf.Defaults()}
			m.Asterisk.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: f.s.Media.MusicOnHoldDir()}}
			m.Asterisk.Devices = []astconf.Device{{ID: dev}}
			if err := (Part{S: f.s}).Fill(f.ctx, &m); err != nil {
				t.Fatal(err)
			}
			return m.Asterisk.Devices[0]
		}
		// A class without files is not in Asterisk: the department plays
		// the default.
		if d := fill(); d.MusicOnHold != "" {
			t.Fatalf("device with an empty class %+v", d)
		}
		f.add("sales", "Theme", 523)
		if d := fill(); d.MusicOnHold != "sales" {
			t.Fatalf("device %+v", d)
		}
		// A class a department plays cannot be deleted.
		if err := f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteClass(f.ctx, tx, "sales"); return err }); !errors.Is(err, ErrInUse) {
			t.Fatalf("delete a class in use: %v", err)
		}
		c, _, _ := f.s.Class(f.ctx, "sales")
		if !slices.Equal(c.InUse, []string{"department:" + strconv.FormatInt(dept, 10)}) {
			t.Fatalf("in use %v", c.InUse)
		}
		// Another part's use counts too.
		RegisterUse(func(ctx context.Context, q store.Querier, class string) ([]string, error) {
			if class == "sales" {
				return []string{"queue:7"}, nil
			}
			return nil, nil
		})
		defer func() { uses = uses[:len(uses)-1] }()
		if c, _, _ := f.s.Class(f.ctx, "sales"); !slices.Contains(c.InUse, "queue:7") {
			t.Fatalf("in use %v", c.InUse)
		}
		if err := f.tx(func(tx *store.Tx) error { return f.s.SetDepartmentClass(f.ctx, tx, dept, "nope") }); !errors.Is(err, ErrNotFound) {
			t.Fatalf("an unknown class for a department: %v", err)
		}
		list, err := DepartmentClasses(f.ctx, db)
		if err != nil || len(list) == 0 || list[0].Class != "sales" {
			t.Fatalf("departments %+v %v", list, err)
		}
	})
}

func TestTheDefaultPackClassIsListed(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	list, err := f.s.Classes(f.ctx)
	if err != nil || len(list) == 0 || list[0].Name != "default" || list[0].Source != SourcePack || list[0].Files != 1 ||
		!slices.Contains(list[0].InUse, "default") {
		t.Fatalf("classes %+v %v", list, err)
	}
	if err := f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteClass(f.ctx, tx, "default"); return err }); !errors.Is(err, ErrPack) {
		t.Fatalf("delete the pack's class: %v", err)
	}
}

func noAudit(*store.Tx, File) error { return nil }

// A reorder whose rename fails at any step leaves every file under its
// old name and the old order in the database: none stays under the
// temporary name Asterisk skips (#474).
func TestAFailedReorderPutsEveryFileBack(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	if err := f.tx(func(tx *store.Tx) error { return f.s.CreateClass(f.ctx, tx, "fernhill-jazz", SortAlpha) }); err != nil {
		t.Fatal(err)
	}
	first := f.add("fernhill-jazz", "Morning", 440)
	second := f.add("fernhill-jazz", "Evening", 660)
	c, _, err := f.s.Class(f.ctx, "fernhill-jazz")
	if err != nil {
		t.Fatal(err)
	}
	listing := func() []string {
		entries, _ := os.ReadDir(c.dir)
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	before := listing()
	// Every rename of the reorder in turn is the one that fails.
	for fail := 1; ; fail++ {
		calls := 0
		f.s.rename = func(from, to string) error {
			calls++
			if calls == fail {
				return errors.New("disk said no")
			}
			return os.Rename(from, to)
		}
		err := f.s.Reorder(f.ctx, "fernhill-jazz", []int64{second.ID, first.ID}, func(*store.Tx) error { return nil })
		if err == nil {
			if fail == 1 {
				t.Fatal("no rename failed")
			}
			break
		}
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("rename %d: %v", fail, err)
		}
		if got := listing(); !slices.Equal(got, before) {
			t.Fatalf("rename %d failed, the folder is %v, want %v", fail, got, before)
		}
		if _, files, _ := f.s.Class(f.ctx, "fernhill-jazz"); files[0].ID != first.ID {
			t.Fatalf("rename %d failed, the database has the new order", fail)
		}
	}
	f.s.rename = os.Rename
	if got := f.folder("fernhill-jazz"); !slices.Equal(got, []string{"001-" + second.token + ".sln16", "002-" + first.token + ".sln16"}) {
		t.Fatalf("folder after the reorder that went through %v", got)
	}
}
