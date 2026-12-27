package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
)

// The second process is this test binary. As a test wants it, it starts
// PostgreSQL's program before the backup, or writes into the archive after
// root gave it its name.
func init() {
	maybeBackupForRoot(func(stdin io.Reader, payload, archive, done *os.File, stdout, stderr io.Writer) int {
		if os.Getenv(testTools) != "" {
			dumpWithStandIn()
		}
		late := os.NewFile(uintptr(must(unix.FcntlInt(archive.Fd(), unix.F_DUPFD_CLOEXEC, 10))), "late")
		code := runBackupForRoot(stdin, payload, archive, done, stdout, stderr)
		if os.Getenv(testLateWrite) != "" {
			start := make([]byte, 4096)
			_ = must(late.ReadAt(start, 0))
			_, version, found := bytes.Cut(start, []byte(`"product_version": "`))
			if !found {
				panic("no version in the manifest")
			}
			_ = must(late.WriteAt([]byte("9"), int64(len(start)-len(version))))
		}
		return code
	})
}

// Root's part and the account's part of "backup --out", here both as the same
// account: the finished file gets its name only once it is whole, and a
// backup that fails, or a file that cannot be placed, leaves nothing.
func TestBackupForRootPlacesOnlyAWholeFile(t *testing.T) {
	data := isolate(t)
	errPlace := errors.New("no such luck")
	for _, tc := range []struct {
		name     string
		options  backup.CreateOptions
		place    error
		code     int
		says     string
		archives int
	}{
		{"whole", backup.CreateOptions{Name: "nightly", Passphrase: "fernhill passphrase", EnvFile: []byte("A=1\n")}, nil, exitOK, "", 1},
		{"refused by the backup", backup.CreateOptions{LeaveOut: []string{"database"}}, nil, exitFailed, backup.ErrLeaveOut.Error(), 0},
		{"not placed", backup.CreateOptions{}, errPlace, exitFailed, errPlace.Error(), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			open := func(path string) *os.File {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = f.Close() })
				return f
			}
			work, to := open(t.TempDir()), open(dir)
			files, err := backup.NewFiles(work)
			if err != nil {
				t.Fatal(err)
			}
			placed := 0
			defer files.Payload.Close()
			defer files.Archive.Close()
			var out, errOut bytes.Buffer
			code, err := superviseBackup(tc.options, files, nil, nil, func() (string, error) {
				placed++
				if tc.place != nil {
					return "", tc.place
				}
				info, err := files.Place(work, to)
				if err != nil {
					return "", err
				}
				return info.Path, nil
			}, &out, &errOut)
			if err != nil || code != tc.code || !strings.Contains(errOut.String(), tc.says) {
				t.Fatalf("exit %d, %v\n%s%s", code, err, out.String(), errOut.String())
			}
			// Root is asked for the name only once the account says that the archive is whole
			if want := 1; tc.options.LeaveOut != nil && placed != 0 || tc.options.LeaveOut == nil && placed != want {
				t.Errorf("placed %d times", placed)
			}
			list, err := backup.List(dir)
			if err != nil || len(list) != tc.archives {
				t.Fatalf("backups in the folder: %v, %v", list, err)
			}
			if tc.archives == 1 {
				m := list[0].Manifest
				if m.Name != "nightly" || !m.Encrypted || !m.Has(backup.ContentSettings) || !strings.Contains(out.String(), list[0].Path) {
					t.Errorf("made %+v, said %s", m, out.String())
				}
			}
			if left, _ := os.ReadDir(filepath.Join(data, "backups")); len(left) != 0 {
				t.Errorf("left in the backup folder: %v", left)
			}
		})
	}
}

// Of root's environment the second process gets the server's settings and
// what the programs need, and nothing else of root's.
func TestAccountEnviron(t *testing.T) {
	got := accountEnviron([]string{"NEOPBX_LOG_LEVEL=info", "NEOPBX_DATA_DIR=/wrong", "PGPASSFILE=/x", "PATH=/bin", "HOME=/root", "TZ=UTC",
		"LANG=C", "SSH_AUTH_SOCK=/run/agent", "RESTIC_PASSWORD=x", "MAILTO=root", "PATHS=x", "XNEOPBX_=x"},
		map[string]string{"NEOPBX_DATA_DIR": "/data", "HOME": "/home/neopbx"})
	slices.Sort(got)
	want := []string{"HOME=/home/neopbx", "LANG=C", "NEOPBX_DATA_DIR=/data", "NEOPBX_LOG_LEVEL=info", "PATH=/bin", "PGPASSFILE=/x", "TZ=UTC"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
