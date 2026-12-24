package dbupdate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The versions of the walk with the migrations each has. 1.1.1 brings none.
var knows = map[string]int{"1.0.0": 1, "1.1.0": 3, "1.1.1": 3, "1.2.0": 4}

// machine is a native install: the binary, the one beside it and the one a
// failed update puts back there, with real database files.
type machine struct {
	t                *testing.T
	f                Files
	bin, prev, older string
	ran, runs        string
	// data is what the database in place has to hold, kept what the kept one has
	data, kept string
	n          int
	now        time.Time
	// settled is when a server first ran on after the update that kept it
	settled time.Time
}

func (m *machine) db(path string) (word string, migrations int) {
	m.t.Helper()
	migrations, err := Migrations(m.t.Context(), path)
	if err != nil {
		m.t.Fatal(err)
	}
	return read(m.t, path), migrations
}

func migrate(t *testing.T, db *store.DB, to int) {
	t.Helper()
	if _, err := db.Exec(t.Context(), `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for v := 1; v <= to; v++ {
		if _, err := db.Exec(t.Context(), `INSERT OR IGNORE INTO schema_migrations VALUES (?)`, v); err != nil {
			t.Fatal(err)
		}
	}
}

// start is what the server does with its database at a start (serve_update.go
// and serve.go): how is "" for one that comes up, "dies" after the migrations,
// or "cut" by a power cut right after the rename, with the next start after it.
func (m *machine) start(how string) bool {
	m.t.Helper()
	ctx := m.t.Context()
	m.runs = ""
	if err := m.f.Clean(); err != nil {
		m.t.Fatal(err)
	}
	now := Server{m.bin, knows[m.bin]}
	plan, err := m.f.Decide(ctx, now, func() Server {
		if m.prev == "" || m.prev >= m.bin {
			return Server{}
		}
		return Server{m.prev, knows[m.prev]}
	}, m.ran)
	if err != nil {
		m.t.Fatal(err)
	}
	have, err := Migrations(ctx, m.f.DB)
	if err != nil {
		m.t.Fatal(err)
	}
	if have > now.Known {
		return false
	}
	path := m.f.DB
	var tr *Trial
	if plan.First {
		if tr, err = Begin(ctx, m.f, plan, m.bin); err != nil {
			m.t.Fatal(err)
		}
		path = tr.Path()
	}
	db := open(m.t, path)
	migrate(m.t, db, now.Known)
	if how == "dies" {
		db.Close()
		if tr != nil {
			tr.Drop()
		}
		return false
	}
	if tr != nil {
		before := m.data
		if err := tr.Commit(ctx, db, stays); err != nil {
			m.t.Fatal(err)
		}
		if plan.Keep {
			m.kept, m.settled = before, time.Time{}
		}
	}
	if how == "cut" {
		db.Close()
		return m.start("")
	}
	m.n++
	m.data = fmt.Sprintf("%s wrote %d", m.bin, m.n)
	write(m.t, db, m.data)
	db.Close()
	if err := m.f.Settle(m.now); err != nil {
		m.t.Fatal(err)
	}
	if m.settled.IsZero() {
		m.settled = m.now
	}
	m.ran, m.runs = m.bin, m.bin
	return true
}

func (m *machine) update(to, how string) {
	if knows[to] == 0 || to <= m.bin {
		return
	}
	m.older, m.prev, m.bin = m.prev, m.bin, to
	if !m.start(how) {
		m.bin, m.prev = m.prev, m.older
		m.start("")
	}
}

// back is install/neopbx.sh's rollback; its own walk is in native-unit.sh.
// checks is false for a person or a script that does not look first.
func (m *machine) back(checks bool) {
	if m.prev == "" {
		return
	}
	if _, have := m.db(m.f.DB); checks && have > knows[m.prev] {
		return
	}
	m.bin, m.prev, m.ran = m.prev, m.bin, ""
	m.start("")
}

func (m *machine) backWithDatabase() {
	i := m.f.Kept()
	_, have := m.db(m.f.DB)
	if i == nil || i.Deleted != nil {
		return
	}
	switch {
	case i.From == m.bin && have > knows[m.bin]:
	case i.From == m.prev && i.From != m.bin:
		m.bin, m.prev = m.prev, m.bin
	default:
		return
	}
	if err := removeDB(m.f.DB); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(m.f.kept(), i.File), m.f.DB); err != nil {
		m.t.Fatal(err)
	}
	if err := os.RemoveAll(m.f.kept()); err != nil {
		m.t.Fatal(err)
	}
	m.ran, m.data, m.kept = "", m.kept, ""
	if !m.start("") {
		m.t.Errorf("%s does not open the database that was kept for it", m.bin)
	}
}

func next(v string) string {
	return map[string]string{"1.0.0": "1.1.0", "1.1.0": "1.1.1", "1.1.1": "1.2.0"}[v]
}

var steps = []struct {
	name string
	do   func(*machine)
}{
	{"update", func(m *machine) { m.update(next(m.bin), "") }},
	{"update to the newest", func(m *machine) { m.update("1.2.0", "") }},
	{"failed update", func(m *machine) { m.update(next(m.bin), "dies") }},
	{"update, cut", func(m *machine) { m.update(next(m.bin), "cut") }},
	{"rollback", func(m *machine) { m.back(true) }},
	{"unchecked rollback", func(m *machine) { m.back(false) }},
	{"rollback with database", (*machine).backWithDatabase},
	{"eight days", func(m *machine) {
		m.now = m.now.Add(8 * 24 * time.Hour)
		// The running server looks every few hours; one that is down does not
		if m.runs != "" {
			if err := m.f.Settle(m.now); err != nil {
				m.t.Fatal(err)
			}
		}
	}},
}

// Every way of up to four steps through updates and rollbacks: a version runs
// with its data, except right after a rollback that did not look, and the
// kept database is one that the version named with it opens.
func TestEveryWayThroughUpdatesAndRollbacks(t *testing.T) {
	// A state is the same whatever way led there, so it is walked once
	seen := map[string]int{}
	var walk func(m *machine, way []string, left int)
	walk = func(m *machine, way []string, left int) {
		if left == 0 {
			return
		}
		for _, step := range steps {
			n := m.copy()
			way := append(way[:len(way):len(way)], step.name)
			step.do(n)
			n.check(way)
			key := n.key()
			if seen[key] >= left {
				continue
			}
			seen[key] = left
			walk(n, way, left-1)
		}
	}
	m := &machine{t: t, f: Files{}, bin: "1.0.0", data: "1.0.0 wrote 0", now: time.Now()}
	m.f = Files{DB: filepath.Join(t.TempDir(), "neopbx.db")}
	m.f.DataDir = filepath.Dir(m.f.DB)
	db := open(t, m.f.DB)
	migrate(t, db, 1)
	write(t, db, m.data)
	db.Close()
	if !m.start("") {
		t.Fatal("1.0.0 does not start")
	}
	walk(m, nil, 4)
	if len(seen) < 15 {
		t.Errorf("only %d states", len(seen))
	}
}

func (m *machine) copy() *machine {
	m.t.Helper()
	n := *m
	dir := m.t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(m.f.DataDir)); err != nil {
		m.t.Fatal(err)
	}
	n.f = Files{DB: filepath.Join(dir, "neopbx.db"), DataDir: dir}
	return &n
}

func (m *machine) key() string {
	_, have := m.db(m.f.DB)
	k := fmt.Sprint(m.bin, m.prev, m.ran, m.runs, have)
	if i := m.f.Kept(); i != nil {
		k += fmt.Sprint(i.From, i.To, i.Migrations, i.Deleted != nil, m.now.Sub(m.settled)/(24*time.Hour))
	}
	return k
}

func (m *machine) check(way []string) {
	m.t.Helper()
	at := strings.Join(way, ", ")
	word, have := m.db(m.f.DB)
	if word != m.data {
		m.t.Errorf("%s: the database holds %q, not %q", at, word, m.data)
	}
	if last := way[len(way)-1]; m.runs == "" && last != "unchecked rollback" {
		// It may still be down after a step that changed nothing
		if have <= knows[m.bin] || m.bin == m.prev {
			m.t.Errorf("%s: nothing runs", at)
		}
	}
	i := m.f.Kept()
	if i == nil {
		return
	}
	file := filepath.Join(m.f.kept(), i.File)
	over := m.now.Sub(m.settled) >= KeepFor
	_, err := os.Stat(file)
	switch {
	case (err != nil) != (i.Deleted != nil), i.Deleted != nil && !over:
		m.t.Errorf("%s: %s after the update, there %v: %+v", at, m.now.Sub(m.settled), err == nil, i)
		return
	case i.Deleted != nil:
		return
	case over && m.runs != "":
		m.t.Errorf("%s: it is still there after its time: %+v", at, i)
	}
	kept, n := m.db(file)
	if kept != m.kept || i.From != "" && n > knows[i.From] || i.Migrations != n || i.Settled == nil {
		m.t.Errorf("%s: kept for %q: %q with %d migrations, want %q: %+v", at, i.From, kept, n, m.kept, i)
	}
}

// Whose database it is, and what a start does with the kept one. 1.0.0 has one
// migration, 1.1.0 three and 1.2.0 four.
func TestAStartDecidesByTheMigrations(t *testing.T) {
	old, mid, now := Server{"1.0.0", 1}, Server{"1.1.0", 3}, Server{"1.2.0", 4}
	silent := Server{Version: "1.1.0"}
	for name, c := range map[string]struct {
		have    int
		now     Server
		before  Server
		lastRan string
		// kept is the version of the kept database and its migrations, "" for none
		kept    string
		keptHas int
		deleted bool
		want    Plan
	}{
		"an update":                                {have: 1, now: mid, before: old, want: Plan{true, true, "1.0.0"}},
		"an update without migrations":             {have: 3, now: Server{"1.1.1", 3}, before: mid, lastRan: "1.1.0", want: Plan{true, true, "1.1.0"}},
		"it ran already":                           {have: 3, now: mid, before: old, lastRan: "1.1.0"},
		"forward again, nothing is replaced":       {have: 3, now: mid, before: old, kept: "1.0.0", keptHas: 1},
		"a newer database":                         {have: 4, now: mid, before: old},
		"update past the kept one":                 {have: 3, now: now, before: old, kept: "1.0.0", keptHas: 1, want: Plan{First: true}},
		"a kept one its version cannot open":       {have: 3, now: now, before: old, kept: "1.0.0", keptHas: 3, want: Plan{First: true, Keep: true}},
		"a kept one that was deleted":              {have: 3, now: now, before: old, kept: "1.0.0", keptHas: 1, deleted: true, want: Plan{First: true, Keep: true}},
		"nothing kept, of a version not here":      {have: 3, now: now, before: old, want: Plan{First: true, Keep: true}},
		"the version before does not say, a copy":  {have: 3, now: now, before: silent, kept: "1.0.0", keptHas: 1, want: Plan{First: true}},
		"the version before does not say, no copy": {have: 3, now: now, before: silent, want: Plan{First: true, Keep: true}},
		"no version before, a copy":                {have: 1, now: mid, kept: "1.0.0", keptHas: 1, want: Plan{First: true}},
	} {
		t.Run(name, func(t *testing.T) {
			f := Files{DataDir: t.TempDir()}
			f.DB = filepath.Join(f.DataDir, "neopbx.db")
			file := func(path string, migrations int) {
				db := open(t, path)
				migrate(t, db, migrations)
				db.Close()
			}
			file(f.DB, c.have)
			if c.kept != "" {
				if err := os.Mkdir(f.kept(), 0o700); err != nil {
					t.Fatal(err)
				}
				i := Info{From: c.kept, To: "1.1.0", File: "neopbx.db"}
				if c.deleted {
					i.Deleted = &i.At
				} else {
					file(filepath.Join(f.kept(), "neopbx.db"), c.keptHas)
				}
				if err := writeInfo(f.kept(), i); err != nil {
					t.Fatal(err)
				}
			}
			got, err := f.Decide(t.Context(), c.now, func() Server { return c.before }, c.lastRan)
			if err != nil || got != c.want {
				t.Errorf("%+v, want %+v, %v", got, c.want, err)
			}
		})
	}
}

// Asking a kept database leaves it as it is, bit by bit, with nothing beside.
func TestAskingAKeptDatabaseWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "neopbx.db")
	db := open(t, path)
	migrate(t, db, 3)
	db.Close()
	for _, mode := range []string{"wal", "delete"} {
		if mode == "delete" {
			if err := settle(t.Context(), path); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := os.ReadFile(path)
		n, err := MigrationsOf(t.Context(), path)
		after, _ := os.ReadFile(path)
		beside, _ := filepath.Glob(path + "?*")
		if n != 3 || err != nil || string(after) != string(before) || len(beside) != 0 {
			t.Errorf("%s: %d, %v, same %v, beside %v", mode, n, err, string(after) == string(before), beside)
		}
	}
}

// A database that a rollback set aside may be the only one with the newest
// data: no start removes it, only its time does (#3109).
func TestAStartLeavesWhatARollbackSetAside(t *testing.T) {
	f := server(t)
	aside := []string{f.DB + ".before-rollback-20261224T210000Z", f.DB + ".before-rollback-20261224T210000Z-wal", f.DB + ".undo"}
	for _, path := range append(aside, f.DB+".back") {
		if err := os.WriteFile(path, []byte("newest"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	there := func() string {
		n := 0
		for _, path := range aside {
			if _, err := os.Stat(path); err == nil {
				n++
			}
		}
		_, err := os.Stat(f.DB + ".back")
		return fmt.Sprint(n, err == nil)
	}
	now := time.Now()
	for _, step := range []struct {
		after time.Duration
		want  string
	}{{0, "3 true"}, {25 * time.Hour, "3 false"}, {KeepFor - time.Hour, "3 false"}, {KeepFor + time.Hour, "0 false"}} {
		if err := errors.Join(f.Clean(), f.Settle(now.Add(step.after))); err != nil {
			t.Fatal(err)
		}
		if got := there(); got != step.want {
			t.Errorf("after %s: %s, want %s", step.after, got, step.want)
		}
	}
	if read(t, f.DB) != was {
		t.Error("the database changed")
	}
}

// install/neopbx.sh counts the migrations a server binary has on an empty
// SQLite database, for PostgreSQL too: both kinds always have the same ones.
func TestBothDatabasesHaveTheSameMigrations(t *testing.T) {
	lite, err := store.Migrations(store.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := store.Migrations(store.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	if len(lite) != len(pg) {
		t.Errorf("%d for SQLite, %d for PostgreSQL", len(lite), len(pg))
	}
}
