package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// "backup --out DIR" by root, where the server's account cannot write to DIR (a
// nightly cron job): root opens the files in DIR and gives the finished one
// its name, and this program, started once more, takes the rights of the data
// folder's owner before anything else and makes the backup into them. That
// process gets the two open files and nothing else of DIR. Where the account
// can write, it makes the whole backup itself.

// backupForRootArg starts that second process. The account's numbers follow:
// its own, its group's, and its other groups' with commas between.
const backupForRootArg = "backup-for-root"

// exitNoRights is that process when it could not take the account's rights.
const exitNoRights = 77

var errNoRights = errors.New("the rights were refused")

// The second process's files after the standard ones.
const (
	payloadFD = 3 + iota
	archiveFD
	doneFD
)

// backupOrder is what the second process reads from its standard input: the
// options, with what only root may read, and then the place of the file.
type backupOrder struct {
	Name       string   `json:"name"`
	Passphrase string   `json:"passphrase"`
	LeaveOut   []string `json:"leave_out"`
	EnvFile    []byte   `json:"env_file"`
}

type backupPlaced struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// backupForRoot makes the backup for root. done is false when it is not
// needed or not possible, and the caller goes on as the account alone: the
// process is not root's, the account can write to dir, or root cannot, as in a container without that right or on a network folder.
func backupForRoot(dir string, o backup.CreateOptions, stdout, stderr io.Writer) (code int, done bool) {
	fail := func(err error) (int, bool) {
		fmt.Fprintf(stderr, "neopbx-server: the backup failed: %v\n", err)
		return exitFailed, true
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return 0, false // said by the caller's own look
	}
	owner, err := dataOwner(cfg)
	if err != nil {
		return fail(err)
	}
	if owner == nil {
		return 0, false
	}
	// Before anything is made
	if !mayTakeRights() {
		return fail(owner.refused(cfg, fs.ErrPermission))
	}
	folder, err := openRootFolder(dir, owner)
	if errors.Is(err, errAccountsToo) || errors.Is(err, fs.ErrPermission) {
		return 0, false
	}
	if err != nil {
		return fail(fmt.Errorf("make the backup folder: %w", err))
	}
	defer folder.release()
	backup.RemoveStaleWork(folder.openPath(), time.Now())
	work, err := folder.work()
	if errors.Is(err, fs.ErrPermission) {
		folder.undo()
		return 0, false
	}
	if err != nil {
		folder.undo()
		return fail(fmt.Errorf("make the backup folder: %w", err))
	}
	whole := false
	defer func() {
		work.Close()
		_ = os.RemoveAll(filepath.Join(folder.openPath(), filepath.Base(work.Name())))
		if !whole {
			folder.undo()
		}
	}()
	files, err := backup.NewFiles(work)
	if err != nil {
		return fail(err)
	}
	defer files.Payload.Close()
	defer files.Archive.Close()
	var placed *backup.Info
	code, err = superviseBackup(o, files, owner, owner.environ(cfg), func() (string, error) {
		info, err := files.Place(work, folder.File)
		if err != nil {
			return "", err
		}
		whole, placed = true, info
		return info.Path, nil
	}, stdout, stderr)
	if errors.Is(err, errNoRights) || errors.Is(err, fs.ErrPermission) {
		return fail(owner.refused(cfg, err))
	}
	// The other process had the file open up to its end
	if placed != nil {
		if bad := files.Check(placed.Manifest); bad != nil {
			_ = unix.Unlinkat(int(folder.Fd()), filepath.Base(placed.Path), 0)
			return fail(fmt.Errorf("the finished file is not whole: %w", bad))
		}
	}
	if err != nil {
		return fail(err)
	}
	return code, true
}

// superviseBackup runs the second process and calls place once it says that
// the archive is whole.
func superviseBackup(o backup.CreateOptions, files *backup.Files, as *ownerAccount, env map[string]string,
	place func() (string, error), stdout, stderr io.Writer) (int, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	doneR, doneW, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	defer doneR.Close()
	// This program itself, also from a folder only root may enter
	cmd := exec.CommandContext(ctx, "/proc/self/exe", append([]string{backupForRootArg}, as.numbers()...)...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// A session of its own: no process of the account gets root's terminal
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{files.Payload, files.Archive, doneW}
	// Of root's environment only what the backup needs, and none of its folder
	cmd.Dir = "/"
	cmd.Env = accountEnviron(os.Environ(), env)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 20 * time.Second
	orders, err := cmd.StdinPipe()
	if err != nil {
		doneW.Close()
		return 0, err
	}
	err = cmd.Start()
	doneW.Close()
	if err != nil {
		return 0, err
	}
	enc := json.NewEncoder(orders)
	// A process that is gone says so with its exit status below
	_ = enc.Encode(backupOrder{Name: o.Name, Passphrase: o.Passphrase, LeaveOut: o.LeaveOut, EnvFile: o.EnvFile})
	if n, _ := io.ReadFull(doneR, make([]byte, 1)); n == 1 {
		var placed backupPlaced
		if placed.Path, err = place(); err != nil {
			placed.Error = err.Error()
		}
		_ = enc.Encode(placed)
	}
	_ = orders.Close()
	err = cmd.Wait()
	var ended *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return 0, errors.New("it was stopped")
	case errors.As(err, &ended) && ended.ExitCode() == exitNoRights:
		return 0, errNoRights
	case errors.As(err, &ended) && ended.ExitCode() > 0:
		return ended.ExitCode(), nil // it said why
	case err != nil:
		return 0, err
	}
	return exitOK, nil
}

// accountEnviron is what the second process gets of root's environment: the
// server's settings, PostgreSQL's, and where programs and time zones are. own
// goes before those.
func accountEnviron(environ []string, own map[string]string) []string {
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if _, ok := own[name]; ok {
			continue
		}
		if strings.HasPrefix(name, "NEOPBX_") || strings.HasPrefix(name, "PG") || slices.Contains([]string{"PATH", "HOME", "TZ", "LANG"}, name) {
			out = append(out, kv)
		}
	}
	for name, value := range own {
		out = append(out, name+"="+value)
	}
	return out
}

// maybeBackupForRoot is the second process, before anything else of main: the
// settings are in its environment, and it may not be able to read their file.
func maybeBackupForRoot(run func(stdin io.Reader, payload, archive, done *os.File, stdout, stderr io.Writer) int) {
	if len(os.Args) < 2 || os.Args[1] != backupForRootArg {
		return
	}
	// First of all, and still as root: it is about to hold root's passphrase
	keepToItself()
	err := keepFilesToItself()
	if err == nil && len(os.Args) > 2 {
		var a *ownerAccount
		if a, err = accountOf(os.Args[2:]); err == nil {
			err = a.become()
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "neopbx-server: %v\n", err)
		os.Exit(exitNoRights)
	}
	os.Exit(run(os.Stdin, os.NewFile(payloadFD, "payload"), os.NewFile(archiveFD, "archive"), os.NewFile(doneFD, "done"),
		os.Stdout, os.Stderr))
}

func runBackupForRoot(stdin io.Reader, payload, archive, done *os.File, stdout, stderr io.Writer) int {
	orders := json.NewDecoder(stdin)
	var o backupOrder
	if err := orders.Decode(&o); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %s is started by neopbx-server backup --out\n", backupForRootArg)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
	defer cancel()
	// The next order comes once the archive is whole. No order, as root's
	// process is gone, ends the backup.
	placed := make(chan backupPlaced, 1)
	go func() {
		var p backupPlaced
		if orders.Decode(&p) != nil {
			p.Error = "nobody waits for the file"
			cancel()
		}
		placed <- p
	}()
	return makeBackup(ctx, backup.CreateOptions{Kind: backup.KindManual, Name: o.Name, Passphrase: o.Passphrase, LeaveOut: o.LeaveOut,
		EnvFile: o.EnvFile, Into: &backup.Files{Payload: payload, Archive: archive}}, func() (string, error) {
		if _, err := done.Write([]byte{1}); err != nil {
			return "", err
		}
		p := <-placed
		if p.Error != "" {
			return "", errors.New(p.Error)
		}
		return p.Path, nil
	}, stdout, stderr)
}
