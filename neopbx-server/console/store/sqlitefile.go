package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"modernc.org/sqlite"

	"github.com/neodeskapp/neopbx/neopbx-server/internal/sqliteuri"
)

// sqliteFile is the SQLite file a DB's connections open. A new connection
// holds mu for reading while it opens, and MoveSQLite for writing while the
// file changes its name, so none opens in between.
type sqliteFile struct {
	mu   sync.RWMutex
	path string
}

// sqliteConnector opens connections on the file, wherever it is by then.
type sqliteConnector struct {
	file    *sqliteFile
	options string
}

// Driver implements driver.Connector.
func (c sqliteConnector) Driver() driver.Driver { return &sqlite.Driver{} }

// Connect implements driver.Connector.
func (c sqliteConnector) Connect(context.Context) (driver.Conn, error) {
	c.file.mu.RLock()
	defer c.file.mu.RUnlock()
	base := sqliteuri.File(c.file.path, fmt.Sprintf("_pragma=journal_mode(WAL)&_pragma=busy_timeout(%d)&_pragma=foreign_keys(ON)", BusyTimeoutMS))
	return c.Driver().Open(base + c.options)
}

func (f *sqliteFile) open(options string, conns int) (*sql.DB, error) {
	handle := sql.OpenDB(sqliteConnector{file: f, options: options})
	handle.SetMaxOpenConns(conns)
	handle.SetMaxIdleConns(conns)
	if err := handle.Ping(); err != nil {
		_ = handle.Close()
		return nil, err
	}
	return handle, nil
}

// moveTry is how long one try of MoveSQLite waits for the connections that
// are in use; a query that waits for another connection meanwhile would
// wait for the move, so a try gives all of them back.
const moveTry = 2 * time.Second

// MoveSQLite gives the SQLite file another name while the server runs on
// it. It takes every connection, so nothing reads or writes, writes the log
// into the file, closes them, and calls place, which renames the file to
// the path it answers. Queries wait meanwhile and go on on new connections.
// When place fails, the DB goes on with the file under its old name.
func (d *DB) MoveSQLite(ctx context.Context, place func(from string) (to string, err error)) error {
	if d.dialect != SQLite || d.file == nil {
		return errors.New("move the database: not SQLite")
	}
	var conns []*sql.Conn
	for {
		var err error
		if conns, err = d.takeAll(ctx); err == nil {
			break
		}
		if ctx.Err() != nil {
			return fmt.Errorf("move the database: its connections stay in use: %w", err)
		}
	}
	defer d.file.mu.Unlock()
	var busy, logged, moved int
	err := conns[0].QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logged, &moved)
	if err == nil && busy != 0 {
		err = errors.New("another process reads it")
	}
	for _, c := range conns {
		// A bad connection is closed and not kept
		_ = c.Raw(func(any) error { return driver.ErrBadConn })
		_ = c.Close()
	}
	if err != nil {
		return fmt.Errorf("move the database: write its log into the file: %w", err)
	}
	// The last connection that closes removes the log. One that is left
	// belongs to another process.
	if _, err := os.Stat(d.file.path + "-wal"); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("move the database: another process has it open")
	}
	to, err := place(d.file.path)
	if err != nil {
		return err
	}
	d.file.path = to
	return nil
}

// takeAll takes every connection of both handles, the writer first. It
// gives back what it has when they are not all free within moveTry. With
// them it holds the file's name, which the caller unlocks.
func (d *DB) takeAll(ctx context.Context) ([]*sql.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, moveTry)
	defer cancel()
	var conns []*sql.Conn
	for i := range 1 + SQLiteReaders {
		h := d.write
		if i > 0 {
			h = d.read
		}
		c, err := h.Conn(ctx)
		if err != nil {
			for _, c := range conns {
				_ = c.Close()
			}
			return nil, err
		}
		conns = append(conns, c)
	}
	// A copy that CopySQLiteTo makes holds the name for as long as it takes
	if !d.file.mu.TryLock() {
		for _, c := range conns {
			_ = c.Close()
		}
		time.Sleep(50 * time.Millisecond)
		return nil, errors.New("a copy of the database is being made")
	}
	return conns, nil
}
