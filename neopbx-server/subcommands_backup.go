package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// The local commands of backups (docs/backup.md). They run on the server
// machine with the server's settings: "backup" while the server runs,
// "restore" while it is stopped, or with --at-next-start while it runs.

func init() {
	subcommands["backup"] = subcommand{
		usage: "backup [--passphrase-file FILE] [--name NAME] [--leave-out GROUPS] [--env-file FILE] [--out DIR] | backup list | backup changes FILE   make a backup, list them, or count what a restore of FILE takes out",
		run:   func(args []string, stdout, stderr io.Writer) int { return runBackup(args, os.Stdin, stdout, stderr) },
	}
	subcommands["restore"] = subcommand{
		usage: "restore FILE [--passphrase-file FILE] [--secret-file FILE] [--yes] [--at-next-start] [--database-as-is] | restore --status   restore a backup, or say how the latest restore ended",
		run:   func(args []string, stdout, stderr io.Writer) int { return runRestore(args, os.Stdin, stdout, stderr) },
	}
}

// readSecretArg reads a passphrase or secret from a file, "-" for standard
// input: one line, without its line end. "" for no file.
func readSecretArg(path string, stdin io.Reader) (string, error) {
	if path == "" {
		return "", nil
	}
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(io.LimitReader(stdin, 64<<10))
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	return strings.TrimRight(line, "\r"), nil
}

func runBackup(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "list" {
		return runBackupList(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "changes" {
		return runBackupChanges(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	passFile := fs.String("passphrase-file", "", "file with the passphrase that encrypts the backup (- for standard input); without one the backup holds no keys")
	name := fs.String("name", "", "a name for the backup")
	leaveOut := fs.String("leave-out", "", "optional groups to leave out, comma separated (recordings)")
	envFile := fs.String("env-file", "", "the settings file to put in (- for standard input); default NEOPBX_ENV_FILE")
	out := fs.String("out", "", "the folder for the file; default the backup folder")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["backup"].usage)
		return exitUsage
	}
	if *passFile == "-" && *envFile == "-" {
		fmt.Fprintln(stderr, "neopbx-server: the passphrase and the settings file cannot both come from standard input")
		return exitUsage
	}
	pass, err := readSecretArg(*passFile, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: read the passphrase: %v\n", err)
		return exitFailed
	}
	opts := backup.CreateOptions{Kind: backup.KindManual, Name: strings.TrimSpace(*name), Passphrase: pass, Dir: *out}
	for _, g := range strings.Split(*leaveOut, ",") {
		if g = strings.TrimSpace(g); g != "" {
			opts.LeaveOut = append(opts.LeaveOut, g)
		}
	}
	switch *envFile {
	case "":
	case "-":
		if opts.EnvFile, err = io.ReadAll(io.LimitReader(stdin, 1<<20)); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: read the settings file: %v\n", err)
			return exitFailed
		}
	default:
		if opts.EnvFile, err = os.ReadFile(*envFile); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: read the settings file: %v\n", err)
			return exitFailed
		}
	}
	asRoot := os.Geteuid() == 0
	if *out != "" {
		if *out, err = filepath.Abs(*out); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		opts.Dir = *out
	}
	if asRoot && opts.EnvFile == nil && pass != "" {
		// Root may be the only one who can read it
		if cfg, err := config.Load(os.Getenv, nil); err == nil {
			if file, _ := backup.SettingsFilePath(cfg); file != "" {
				opts.EnvFile, _ = os.ReadFile(file)
			}
		}
	}
	if *out != "" {
		if code, done := backupForRoot(*out, opts, stdout, stderr); done {
			return code
		}
	}
	if !loadAsDataOwner(stderr) {
		return exitFailed
	}
	if *out != "" && asRoot && os.Geteuid() != 0 {
		err := os.MkdirAll(*out, 0o700)
		if err == nil {
			err = unix.Access(*out, unix.W_OK|unix.X_OK)
		}
		if errors.Is(err, os.ErrPermission) {
			fmt.Fprintf(stderr, "neopbx-server: the backup failed: %v. The server's account may write to a folder above %s, so it makes the file itself and needs the right to write there. Take a folder it cannot change anything on the way to, such as /root/backups\n", err, *out)
			return exitFailed
		}
	}
	// pg_dump is not in this terminal's session: it ends with this command, not by itself
	told, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(told, 6*time.Hour)
	defer cancel()
	return makeBackup(ctx, opts, nil, stdout, stderr)
}

// makeBackup makes a backup and says what it holds. place, when it is given,
// puts the finished file where it goes and answers the path.
func makeBackup(ctx context.Context, opts backup.CreateOptions, place func() (string, error), stdout, stderr io.Writer) int {
	cfg, db, ok := backupStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	opts.Speech = speechProgress(stderr)
	info, err := backup.Create(ctx, backup.Env{Config: cfg, Store: db, Version: version()}, opts)
	if err == nil && place != nil {
		info.Path, err = place()
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the backup failed: %v\n", err)
		return exitFailed
	}
	actor := localActor()
	_ = auditlog.Write(ctx, db, actor, auditlog.Entry{Action: "backup.created", TargetType: "backup", TargetID: info.Manifest.ID,
		Details: map[string]any{"trigger": "local"}})
	m := info.Manifest
	fmt.Fprintf(stdout, "Wrote %s (%d bytes): %s.\n", info.Path, info.SizeBytes, strings.Join(m.Contents, ", "))
	for _, l := range m.LeftOut {
		switch l.Reason {
		case "passphrase":
			fmt.Fprintf(stdout, "Left out %s: only a backup with a passphrase holds it.\n", l.Group)
		case "asked":
			fmt.Fprintf(stdout, "Left out %s, as asked.\n", l.Group)
		}
	}
	if !m.Encrypted {
		fmt.Fprintln(stdout, "The backup has no keys. A restore on another server needs this server's secret file too.")
	}
	return exitOK
}

// speechProgress prints how far the conversion of recording transcripts
// got that a backup waits for: a line at the start, then one at most
// every 10 seconds, and one at the end.
func speechProgress(w io.Writer) func(storage.Converted) {
	var last time.Time
	return func(c storage.Converted) {
		if c.Total == 0 {
			return
		}
		done := c.Done >= c.Total
		if c.Done > 0 && !done && time.Since(last) < 10*time.Second {
			return
		}
		last = time.Now()
		switch {
		case c.Done == 0:
			fmt.Fprintf(w, "Converting the transcripts of %d encrypted recordings before the database is copied.\n", c.Total)
		case done:
			fmt.Fprintf(w, "Converted the transcripts of %d encrypted recordings.\n", c.Total)
		default:
			fmt.Fprintf(w, "Converted %d of %d recordings' transcripts.\n", c.Done, c.Total)
		}
	}
}

// backupStore reads the settings and opens the store, migrated.
func backupStore(ctx context.Context, stderr io.Writer) (*config.Config, *store.DB, bool) {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	if _, err := db.Migrate(ctx); err != nil {
		db.Close()
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return nil, nil, false
	}
	saved, err := db.AllConfig(ctx)
	if err == nil {
		var withSaved *config.Config
		if withSaved, err = config.Load(os.Getenv, saved); err == nil {
			cfg = withSaved
		}
	}
	return cfg, db, true
}

func runBackupList(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["backup"].usage)
		return exitUsage
	}
	if !loadToRead(stderr) {
		return exitFailed
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	list, err := backup.List(cfg.BackupDir)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	for _, in := range list {
		m := in.Manifest
		enc := "no keys"
		if m.Encrypted {
			enc = "encrypted"
		}
		fmt.Fprintf(stdout, "%s  %s  %s  %d bytes  %s  %s\n", m.ID, m.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"), m.ProductVersion, in.SizeBytes, enc, m.Name)
	}
	if len(list) == 0 {
		fmt.Fprintf(stdout, "No backups in %s.\n", cfg.BackupDir)
	}
	return exitOK
}

// restoreAsIs restores file without opening the current database: it may
// not open (a migration that failed, a database from a newer release, a
// damaged file). Instead of a safety backup the database is kept as it
// lies, copied as files or by pg_dump.
func restoreAsIs(ctx context.Context, cfg *config.Config, file string, from backup.StageOptions, stdout, stderr io.Writer) int {
	env := backup.Env{Config: cfg, Version: version()}
	staged, err := backup.Stage(ctx, env, file, from)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", restoreHint(err))
		return exitFailed
	}
	kept, err := backup.CopyDatabaseAsIs(ctx, env)
	if err != nil {
		_ = backup.Cancel(cfg.DataDir)
		fmt.Fprintf(stderr, "neopbx-server: %v; nothing was restored\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "Kept the database as it was in %s.\n", kept)
	if _, err := backup.Prepare(ctx, env, staged, "", backup.Request{RequestedBy: localActor().Name}); err != nil {
		_ = backup.Cancel(cfg.DataDir)
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	res, err := backup.ApplyNow(ctx, env)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "Restored %s from %s. Start the server: it updates the database, ends every session and writes Asterisk's configuration.\n",
		res.Backup.ID, res.Backup.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"))
	if from := res.Backup.MovedFrom; from != "" {
		fmt.Fprintf(stdout, "The database moved over from %s.\n", map[string]string{"sqlite": "SQLite", "postgres": "PostgreSQL"}[from])
	}
	printLeftOut(stdout, res.Backup.SkippedPostgresLines, res.Backup.AdjustedPostgresSequences)
	return exitOK
}

// runBackupChanges prints, a line each as KEY=COUNT, what the database
// holds from after the backup FILE was made: what a restore of it takes
// out. The Docker manager's rollback names it before it asks.
func runBackupChanges(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["backup"].usage)
		return exitUsage
	}
	// As root for a file only root may read, else as the account
	file, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	m, err := backup.ReadManifest(file)
	if !loadAsDataOwner(stderr) {
		return exitFailed
	}
	if errors.Is(err, os.ErrPermission) {
		m, err = backup.ReadManifest(file)
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, db, ok := backupStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	defer db.Close()
	changes, err := backup.ChangesSince(ctx, db, m.CreatedAt)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	for _, c := range changes {
		fmt.Fprintf(stdout, "%s=%d\n", c.Key, c.Count)
	}
	return exitOK
}

func runRestore(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	passFile := fs.String("passphrase-file", "", "file with the backup's passphrase (- for standard input)")
	secretFile := fs.String("secret-file", "", "the old server's secret file, for a backup without keys made by another server")
	yes := fs.Bool("yes", false, "replace a server that has accounts (a safety backup is made first)")
	later := fs.Bool("at-next-start", false, "prepare the restore while the server runs; it swaps it in at its next start")
	asIs := fs.Bool("database-as-is", false, "for a database the server cannot open (an update whose migration failed): keep it as it lies, copied as files or by pg_dump, instead of a safety backup; needs --yes and a stopped server")
	if len(args) == 1 && (args[0] == "--status" || args[0] == "-status") {
		return restoreStatus(stdout, stderr)
	}
	var file string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		file, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || file == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["restore"].usage)
		return exitUsage
	}
	pass, err := readSecretArg(*passFile, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: read the passphrase: %v\n", err)
		return exitFailed
	}
	secret, err := readSecretArg(*secretFile, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: read the secret: %v\n", err)
		return exitFailed
	}
	if file, err = filepath.Abs(file); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	opened, err := openForOwner(file)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if opened != nil {
		defer opened.Close()
	}
	if !repairForOwner(stdout, stderr) || !loadAsDataOwner(stderr) {
		return exitFailed
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	from := backup.StageOptions{Passphrase: pass, Secret: secret, File: opened}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	if err := backup.CheckRestoreTarget(ctx, backup.Env{Config: cfg}); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	lock, err := backup.LockDataDir(cfg.DataDir, true)
	switch {
	case errors.Is(err, backup.ErrLocked) && !*later:
		fmt.Fprintln(stderr, "neopbx-server: the server is running. Stop it first, or add --at-next-start and restart it after this command.")
		return exitFailed
	case errors.Is(err, backup.ErrLocked):
		lock = nil
	case err != nil:
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	defer lock.Release()
	if *asIs {
		switch {
		case lock == nil || *later:
			fmt.Fprintln(stderr, "neopbx-server: --database-as-is restores into a stopped server only, not with --at-next-start.")
			return exitFailed
		case !*yes:
			fmt.Fprintln(stderr, "neopbx-server: --database-as-is replaces the database without opening it to count its accounts; add --yes to do it.")
			return exitUsage
		}
		return restoreAsIs(ctx, cfg, file, from, stdout, stderr)
	}

	cfg, db, ok := backupStore(ctx, stderr)
	if !ok {
		return exitFailed
	}
	env := backup.Env{Config: cfg, Store: db, Version: version()}
	staged, err := backup.Stage(ctx, env, file, from)
	if err != nil {
		db.Close()
		fmt.Fprintf(stderr, "neopbx-server: %v\n", restoreHint(err))
		return exitFailed
	}
	var accounts int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts`).Scan(&accounts); err != nil {
		db.Close()
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	safety := ""
	if accounts > 0 {
		if !*yes {
			db.Close()
			_ = backup.Cancel(cfg.DataDir)
			fmt.Fprintf(stderr, "neopbx-server: this server has %d accounts. The restore replaces them and everything else; run again with --yes to do it (a safety backup is made first).\n", accounts)
			return exitUsage
		}
		info, err := backup.Create(ctx, env, backup.CreateOptions{Kind: backup.KindSafety, Name: staged.Manifest.ID, Passphrase: pass,
			Speech: speechProgress(stderr)})
		if err != nil {
			db.Close()
			_ = backup.Cancel(cfg.DataDir)
			fmt.Fprintf(stderr, "neopbx-server: the safety backup failed, nothing was restored: %v\n", err)
			return exitFailed
		}
		safety = info.Manifest.ID
		fmt.Fprintf(stdout, "Made the safety backup %s.\n", info.Path)
	}
	_, err = backup.Prepare(ctx, env, staged, safety, backup.Request{RequestedBy: localActor().Name})
	db.Close()
	if err != nil {
		_ = backup.Cancel(cfg.DataDir)
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if lock == nil {
		fmt.Fprintf(stdout, "The backup %s is checked and prepared. Restart the server: it swaps the backup in at its start.\n", staged.Manifest.ID)
		return exitOK
	}
	res, err := backup.ApplyNow(ctx, backup.Env{Config: cfg, Version: version()})
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "Restored %s from %s. Start the server: it updates the database, ends every session and writes Asterisk's configuration.\n",
		res.Backup.ID, res.Backup.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"))
	if from := res.Backup.MovedFrom; from != "" {
		fmt.Fprintf(stdout, "The database moved over from %s.\n", map[string]string{"sqlite": "SQLite", "postgres": "PostgreSQL"}[from])
	}
	printLeftOut(stdout, res.Backup.SkippedPostgresLines, res.Backup.AdjustedPostgresSequences)
	if _, err := os.Stat(cfg.DataDir + "/" + backup.RestoredEnvFile); err == nil {
		fmt.Fprintf(stdout, "The backup's settings file is in %s/%s; compare it with this server's.\n", cfg.DataDir, backup.RestoredEnvFile)
	}
	return exitOK
}

// printLeftOut says what a PostgreSQL restore left out of the backup, by
// kind, and which sequences it moved past restored IDs.
func printLeftOut(w io.Writer, skipped map[string]int, adjusted []string) {
	if len(skipped) > 0 {
		kinds := slices.Sorted(maps.Keys(skipped))
		parts := make([]string, 0, len(kinds))
		for _, k := range kinds {
			parts = append(parts, fmt.Sprintf("%s %d", k, skipped[k]))
		}
		fmt.Fprintf(w, "Left out of the backup's database, by kind: %s.\n", strings.Join(parts, ", "))
	}
	if len(adjusted) > 0 {
		fmt.Fprintf(w, "Moved these sequences past the restored IDs: %s.\n", strings.Join(adjusted, ", "))
	}
}

// attemptNext is what to do after a restore that did not go through.
var attemptNext = map[string]string{
	"restore_interrupted":    "it was interrupted and rolled back; the server runs on its data from before. Start the restore again.",
	"restore_failed":         "it failed while the server started and was rolled back; the server runs on its data from before. The server's log says why; fix that and start the restore again.",
	"restore_commit_unknown": "the server could not confirm whether PostgreSQL took the restore. The plan and both sets of files are kept and the server does not start: check the database connection, then start the server again to finish it.",
	"restore_stopped":        "it could not be finished or rolled back. The plan and both sets of files are kept and the server does not start: the server's log says why; fix that and start the server again.",
}

// repairForOwner gives the server's account what an earlier restore by root
// left to root.
func repairForOwner(stdout, stderr io.Writer) bool {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return true // said by the next look
	}
	owner, err := dataOwner(cfg)
	if owner == nil || err != nil {
		return true
	}
	if !mayTakeRights() {
		err = owner.refused(cfg, os.ErrPermission)
	} else {
		var g given
		if g, err = giveToOwner(cfg, owner); g.files > 0 {
			fmt.Fprintf(stdout, "%d files and folders in %s belonged to root. They belong to the account %s now.\n", g.files, cfg.DataDir, owner.name)
		}
		if g.left > 0 {
			fmt.Fprintf(stdout, "%d more belong to root and stay as they are: they are mounted there, or neither files nor folders.\n", g.left)
		}
		if g.unseen > 0 {
			fmt.Fprintf(stdout, "%d folders in %s could not be looked into: files of root's in them stay as they are.\n", g.unseen, cfg.DataDir)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
	}
	return err == nil
}

// restoreStatus prints how the latest restore ended, from the data
// folder alone, so it works while the server does not start.
func restoreStatus(stdout, stderr io.Writer) int {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	a, p, err := backup.Status(cfg.DataDir)
	if errors.Is(err, os.ErrPermission) && loadToRead(stderr) {
		// Root of a container may not look into the folder; the account may
		a, p, err = backup.Status(cfg.DataDir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: how the latest restore ended cannot be read: %v\n", err)
		return exitFailed
	}
	// The attempt is of a restore before: a plan that was tried is not
	// "prepared" any more
	if p != nil && (a == nil || p.State == "prepared") {
		fmt.Fprintf(stdout, "The backup %s is prepared and is swapped in at the server's next start.\n", p.Backup.ID)
		return exitOK
	}
	if a == nil {
		fmt.Fprintln(stdout, "No restore was tried on this server.")
		return exitOK
	}
	when := a.At.UTC().Format("2006-01-02T15:04:05.000Z")
	if a.Outcome == "restored" {
		fmt.Fprintf(stdout, "The backup %s was restored at %s.\n", a.BackupID, when)
		printLeftOut(stdout, a.SkippedPostgresLines, a.AdjustedPostgresSequences)
		return exitOK
	}
	fmt.Fprintf(stdout, "The restore of the backup %s at %s did not go through (%s): %s\n", a.BackupID, when, a.Code, attemptNext[a.Code])
	return exitFailed
}

// restoreHint adds what to do to the errors a person can act on.
func restoreHint(err error) error {
	switch {
	case errors.Is(err, backup.ErrSecret):
		return fmt.Errorf("%w. Give the old server's secret file with --secret-file", err)
	case errors.Is(err, backup.ErrPassphrase):
		return fmt.Errorf("%w. Give it with --passphrase-file", err)
	}
	return err
}

// startWithRestore takes the data folder's lock and swaps in a restore
// that waits for this start. It returns the lock, which the server holds
// shared while it runs.
func startWithRestore(ctx context.Context, cfg *config.Config) (*backup.Lock, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("make the data folder: %w", err)
	}
	lock, err := backup.LockDataDir(cfg.DataDir, true)
	if errors.Is(err, backup.ErrLocked) {
		return nil, fmt.Errorf("%w (%s): a restore runs, or another NeoPBX server uses this data folder. Stop it first; after an update, stop every server of the old release before this one starts", err, cfg.DataDir)
	}
	if err != nil {
		return nil, err
	}
	res, err := backup.Apply(ctx, backup.Env{Config: cfg, Version: version()})
	switch {
	case errors.Is(err, backup.ErrInterrupted):
		log.Printf("WARN: %v", err)
	case err != nil:
		if pending, readErr := backup.Pending(cfg.DataDir); readErr != nil || pending != nil {
			lock.Release()
			return nil, err
		}
		log.Printf("ERROR: the restore failed and was rolled back; the server starts on its data from before: %v", err)
	case res != nil:
		log.Printf("Restored the backup %s from %s", res.Backup.ID, res.Backup.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	if err := lock.Share(); err != nil {
		lock.Release()
		return nil, err
	}
	return lock, nil
}

// endSignIns ends every sign-in of a database that was put back, and every link
// that gives one. It does what it can and answers what failed.
func endSignIns(ctx context.Context, db *store.DB) error {
	// The restore's own kind: every sign-in of the restored database ends
	if err := signinproof.Require(signinproof.Server(signinproof.Restore)); err != nil {
		return err
	}
	var failed error
	now := store.TimeValue(time.Now())
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{sql: `DELETE FROM sessions`},
		{sql: `DELETE FROM app_sessions`},
		{sql: `DELETE FROM app_grants`},
		{sql: `DELETE FROM app_proofs`},
		// A restored invitation may have been used after the backup.
		{sql: `UPDATE app_invitations SET state = 'withdrawn', ended_at = ? WHERE state = 'open'`, args: []any{now}},
		{sql: `UPDATE accounts SET app_auth_version = app_auth_version + 1`},
		{sql: `DELETE FROM sign_in_challenges`},
		// Used, taken back or replaced since, for all the backup knows
		{sql: `DELETE FROM password_links WHERE used_at IS NULL`},
		{sql: `DELETE FROM email_confirmations`},
		{sql: `DELETE FROM click_to_call_pairings`},
	} {
		if _, err := db.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

// afterRestore finishes a restore the start swapped in, once the store is
// migrated: every session and open link ends, what was revoked, disabled or
// deleted on this server since the backup stays so (carryEnded), and the audit
// log says who restored what.
func afterRestore(ctx context.Context, cfg *config.Config, db *store.DB) *backup.Result {
	res, err := backup.TakeResult(cfg.DataDir)
	if err != nil {
		log.Printf("WARN: read the last restore: %v", err)
	}
	if res == nil {
		return nil
	}
	if err := endSignIns(ctx, db); err != nil {
		log.Printf("ERROR: end the sessions after the restore: %v", err)
	}
	actor := auditlog.Actor{ID: res.RequestedByID, Name: res.RequestedBy, Via: auditlog.ViaSystem}
	kept, told, err := takeEnded(ctx, cfg, db, res)
	if err != nil {
		log.Printf("ERROR: keep what was revoked, disabled or deleted here as it was; look through the API tokens and accounts: %v", err)
	}
	details := map[string]any{"safety_backup_id": res.SafetyBackup, "product_version": res.Backup.ProductVersion}
	if told {
		kept.audit(details)
		if len(kept.notCompared) > 0 {
			if err := backup.NoteNotCompared(cfg.DataDir, kept.notCompared); err != nil {
				log.Printf("WARN: note what could not be compared with the database from before: %v", err)
			}
		}
	}
	if res.FromTarget != "" {
		details["target"] = res.FromTarget
	}
	if res.Unsigned {
		details["unsigned"] = true
	}
	if skipped := res.Backup.SkippedPostgresLines; len(skipped) > 0 {
		details["skipped_postgres_lines"] = skipped
	}
	if res.Backup.MovedFrom != "" {
		details["moved_from"] = res.Backup.MovedFrom
	}
	if adjusted := res.Backup.AdjustedPostgresSequences; len(adjusted) > 0 {
		details["adjusted_postgres_sequences"] = adjusted
	}
	if err := auditlog.Write(ctx, db, actor, auditlog.Entry{Action: "backup.restored", TargetType: "backup", TargetID: res.Backup.ID,
		Details: details}); err != nil {
		log.Printf("WARN: audit entry of the restore: %v", err)
	}
	if t := res.TakeOver; t != nil {
		// A standby's takeover: its entries went with the standby's
		// database, so they go into the restored one
		by := auditlog.Actor{Name: t.ActorName, Via: t.Via, IP: t.IP}
		if by.Via == "" {
			by.Via = auditlog.ViaSystem
		}
		if err := auditlog.Write(ctx, db, by, auditlog.Entry{Action: "standby.take_over", TargetType: "server",
			Details: map[string]any{"backup_id": res.Backup.ID, "reason": t.Why, "outcome": "taken_over"}}); err != nil {
			log.Printf("WARN: audit entry of the takeover: %v", err)
		}
		if err := eventlog.Write(ctx, db, eventlog.CodeFailoverTookOver, map[string]string{"reason": t.Why, "backup_id": res.Backup.ID}, time.Now()); err != nil {
			log.Printf("WARN: event of the takeover: %v", err)
		}
	}
	return res
}

// lookForOlderDatabase notes that the database is older than the server's
// files, after a restore of the server's own (res) or one by hand: then
// nothing deletes what it does not know (package found). It runs before
// anything that does.
func lookForOlderDatabase(ctx context.Context, cfg *config.Config, db *store.DB, res *backup.Result) error {
	var from time.Time
	elsewhere := false
	if res != nil {
		from, elsewhere = res.Backup.CreatedAt, res.Backup.Elsewhere
	}
	id, err := bridges.ServerID(ctx, db)
	if err != nil {
		return err
	}
	gap, err := found.Look(ctx, db, cfg.DataDir, id, from, elsewhere, time.Now())
	if gap != nil {
		log.Printf("The database is from %s, older than this server's files: files without an entry are kept until %s and listed in Settings, Backup",
			gap.From.UTC().Format(time.RFC3339), gap.Until.UTC().Format(time.RFC3339))
	}
	return err
}

// reloadAfterRestore writes Asterisk's configuration from the restored
// store and has Asterisk read all of it again, its custom/ folder too,
// which an apply alone does not look at.
func reloadAfterRestore(ctx context.Context, link *pbx.Service) {
	if link == nil {
		return
	}
	go func() {
		if _, err := link.Apply(ctx); err != nil {
			log.Printf("WARN: apply Asterisk's configuration after the restore: %v", err)
		}
		if err := link.ReadAgain(ctx); err != nil && !errors.Is(err, pbx.ErrNotRunning) {
			log.Printf("WARN: reload Asterisk after the restore: %v", err)
		}
	}()
}
