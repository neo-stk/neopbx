package dbupdate

import (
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
			m.kept = before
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
	if err := Settle(m.f.DataDir, time.Now()); err != nil {
		m.t.Fatal(err)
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
	m := &machine{t: t, f: Files{}, bin: "1.0.0", data: "1.0.0 wrote 0"}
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
		k += fmt.Sprint(i.From, i.To, i.Migrations, i.Settled != nil)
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
	kept, n := m.db(filepath.Join(m.f.kept(), i.File))
	if kept != m.kept || i.From != "" && n > knows[i.From] || i.Migrations != n || i.Settled == nil {
		m.t.Errorf("%s: kept for %q: %q with %d migrations, want %q: %+v", at, i.From, kept, n, m.kept, i)
	}
}
