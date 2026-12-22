// Command devseed fills a test database with the sample company Fernhill
// IT: departments, one account per role, an account with a second factor
// and a few colleagues. The browser tests, the screenshots and the test
// stack (.github/test-stack/up.sh) use it.
//
// It writes only into a database that carries the marker row
// ('devseed_test_stack', '1') in server_config, which no real install has.
// "devseed mark" puts the marker into a database that has no accounts yet,
// so it cannot turn a server in use into a test database.
//
//	devseed mark          mark the database of the server's settings as a test database
//	devseed seed DIR      run every seed step; passwords and second-factor secrets go into DIR
//	devseed steps         list the seed steps
//	devseed fake-idp DIR IDP_ADDR LDAP_ADDR [NEODESK_ADDR [DISCORD_ADDR]]
//	                      run a fake identity provider and LDAP directory for the test stack,
//	                      with NEODESK_ADDR a fake NeoDesk for the lookup providers, and with
//	                      DISCORD_ADDR a fake Discord for the bot
//
// devseed reads the server's settings from the environment, as the server
// does: the database, the data folder and the secret. The passwords and
// secrets it makes are written to files in DIR (mode 0600) and never
// printed. Later parts of NeoPBX add their sample data as further steps in
// steps.go.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// MarkerKey is the server_config row that makes a database a test
// database. Its value is MarkerValue.
const (
	MarkerKey   = "devseed_test_stack"
	MarkerValue = "1"
	// seededKey records that the steps ran, so they run once.
	seededKey = "devseed_seeded"
)

const usage = `usage:
  devseed mark          mark the database of the server's settings as a test database
  devseed seed DIR      run every seed step; passwords and secrets go into DIR
  devseed steps         list the seed steps
  devseed fake-idp DIR IDP_ADDR LDAP_ADDR [NEODESK_ADDR [DISCORD_ADDR]]
                        run a fake OpenID Connect provider and LDAP directory until stopped,
                        with NEODESK_ADDR a fake NeoDesk and with DISCORD_ADDR a fake
                        Discord; their secrets go into DIR
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "steps":
		for _, s := range steps {
			fmt.Fprintf(stdout, "%-14s %s\n", s.name, s.about)
		}
		return 0
	case "fake-idp":
		if len(args) < 4 || len(args) > 6 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		rest := append(args[4:], "", "")
		if err := fakeIdP(args[1], args[2], args[3], rest[0], rest[1]); err != nil {
			fmt.Fprintf(stderr, "devseed: %v\n", err)
			return 1
		}
		return 0
	case "mark", "seed":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
	if (args[0] == "mark" && len(args) != 1) || (args[0] == "seed" && len(args) != 2) {
		fmt.Fprint(stderr, usage)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	db, cfg, err := openStore(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "devseed: %v\n", err)
		return 1
	}
	defer db.Close()
	if args[0] == "mark" {
		if err := mark(ctx, db); err != nil {
			fmt.Fprintf(stderr, "devseed: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "devseed: the database is marked as a test database")
		return 0
	}
	secret, err := cfg.LoadSecret()
	if err != nil {
		fmt.Fprintf(stderr, "devseed: the server's secret: %v\n", err)
		return 1
	}
	mediaDir = cfg.MediaDir
	if err := seed(ctx, db, secret, args[1], stdout); err != nil {
		fmt.Fprintf(stderr, "devseed: %v\n", err)
		return 1
	}
	if err := seedBackupFiles(ctx, db, cfg, args[1], stdout); err != nil {
		fmt.Fprintf(stderr, "devseed: %v\n", err)
		return 1
	}
	if err := seedRecordingFiles(ctx, db, cfg, stdout); err != nil {
		fmt.Fprintf(stderr, "devseed: %v\n", err)
		return 1
	}
	return 0
}

// openStore opens and migrates the database the server's settings name.
func openStore(ctx context.Context) (*store.DB, *config.Config, error) {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("the settings do not read: %w", err)
	}
	if !cfg.Database.Postgres {
		dir := cfg.DataDir
		if cfg.Database.DSN != "" {
			dir = filepath.Dir(cfg.Database.DSN)
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, nil, fmt.Errorf("make the data folder: %w", err)
		}
	}
	db, err := store.Open(ctx, cfg.Database, cfg.DatabasePath)
	if err != nil {
		return nil, nil, fmt.Errorf("open the database: %w", err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, nil, err
	}
	saved, err := db.AllConfig(ctx)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	if cfg, err = config.Load(os.Getenv, saved); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("the saved settings do not read: %w", err)
	}
	return db, cfg, nil
}

// ErrNotMarked refuses a database without the marker row.
var ErrNotMarked = errors.New("this database has no devseed marker; devseed writes only into test databases (devseed mark, on a new database)")

// ErrInUse refuses to mark a database that has accounts.
var ErrInUse = errors.New("this database has accounts already; devseed marks only a new database")

// ErrSeeded refuses to run the steps twice.
var ErrSeeded = errors.New("this database was seeded already; start from a new one")

// mark puts the marker row into a database without accounts.
func mark(ctx context.Context, db *store.DB) error {
	var n int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrInUse
	}
	return db.SetConfig(ctx, MarkerKey, MarkerValue)
}

// marked reports whether the database carries the marker row.
func marked(ctx context.Context, db *store.DB) (bool, error) {
	v, ok, err := db.GetConfig(ctx, MarkerKey)
	return ok && v == MarkerValue, err
}
