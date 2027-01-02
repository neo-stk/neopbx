package target

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestTryAFolder(t *testing.T) {
	root := t.TempDir()
	try := func(dir string) error { return (&folder{dir: dir}).Try(t.Context()) }
	left := func(dir string) (names []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	if err := errors.Join(try(root), try(filepath.Join(root, "a", "b"))); err != nil || len(left(root)) != 0 {
		t.Errorf("%v, and it left %v", err, left(root))
	}
	// A link somebody else put there
	other := filepath.Join(t.TempDir(), "other")
	if err := os.Symlink(other, filepath.Join(root, TestFile)); err != nil {
		t.Fatal(err)
	}
	if err := try(root); err != nil || len(left(root)) != 0 {
		t.Errorf("%v, and it left %v", err, left(root))
	}
	if _, err := os.Lstat(other); !os.IsNotExist(err) {
		t.Errorf("it wrote through the link: %v", err)
	}
	if os.Getuid() == 0 {
		t.Skip("root may write everywhere")
	}
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := try(root); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a folder the server may not write to: %v", err)
	}
}

// strictFS is a folder whose rights refuse a delete.
type strictFS struct {
	files   map[string]bool
	written int
	refuse  error
}

func (f *strictFS) stat(name string) error {
	if name == "/srv" || f.files[name] {
		return nil
	}
	return fs.ErrNotExist
}
func (f *strictFS) mkdir(string) error         { return nil }
func (f *strictFS) write(name, _ string) error { f.files[name] = true; f.written++; return nil }
func (f *strictFS) remove(string) error        { return f.refuse }

// A target that takes files and gives none up keeps one test file, not one more
// with each try.
func TestTryWhereNothingMayBeDeleted(t *testing.T) {
	for _, refuse := range []error{fs.ErrPermission, errors.New("sftp: \"Failure\" (SSH_FX_FAILURE)")} {
		f := &strictFS{files: map[string]bool{}, refuse: refuse}
		first, second := tryWrite(f, "/srv"), tryWrite(f, "/srv")
		if first != ErrStays || second != ErrNotTried || f.written != 1 {
			t.Errorf("%v: %v, then %v, %d files written", refuse, first, second, f.written)
		}
	}
	// Read-only since is no right that is missing
	f := &strictFS{files: map[string]bool{"/srv/" + TestFile: true}, refuse: syscall.EROFS}
	if err := tryWrite(f, "/srv"); !errors.Is(err, syscall.EROFS) {
		t.Errorf("got %v", err)
	}
}

func TestTryS3(t *testing.T) {
	for what, c := range map[string]struct {
		// deny are the methods the key may not use, late the deletes after the first.
		deny string
		late bool
		want error
		left []string
	}{
		"every right":           {},
		"no write":              {deny: "PUT", want: &S3Error{}},
		"no delete":             {deny: "DELETE", want: ErrNotTried},
		"no delete of its file": {deny: "DELETE", late: true, want: ErrStays, left: []string{"pbx/" + TestFile}},
	} {
		t.Run(what, func(t *testing.T) {
			fake := &fakeS3{objects: map[string][]byte{}, bucket: "pbx-backups", secret: "s3cret", region: "eu-central-1"}
			deletes := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
				}
				if r.Method == c.deny && (!c.late || deletes > 1) {
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte("<Error><Code>AccessDenied</Code></Error>"))
					return
				}
				fake.ServeHTTP(w, r)
			}))
			defer srv.Close()
			tg, err := Open(t.Context(), Settings{Kind: KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: "pbx-backups", Prefix: "pbx",
				PathStyle: true, AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret"}, Options{AllowLoopback: true})
			if err != nil {
				t.Fatal(err)
			}
			defer tg.Close()
			err = tg.Try(t.Context())
			var refused *S3Error
			if _, s3 := c.want.(*S3Error); s3 && !errors.As(err, &refused) || !s3 && err != c.want {
				t.Errorf("got %v, want %v", err, c.want)
			}
			var left []string
			for k := range fake.objects {
				left = append(left, k)
			}
			if !slices.Equal(left, c.left) || fake.bad != 0 {
				t.Errorf("it left %v, %d bad requests", left, fake.bad)
			}
		})
	}
}

func TestTheErrorOfAReadOnlyFolderNamesTheSetting(t *testing.T) {
	refused := &os.PathError{Op: "open", Path: "/mnt/backup/x", Err: syscall.EROFS}
	if err := notAllowed(refused); !errors.Is(err, syscall.EROFS) || !strings.Contains(err.Error(), "ReadWritePaths=-") {
		t.Errorf("got %v", err)
	}
	for _, err := range []error{nil, &os.PathError{Op: "open", Path: "/mnt/backup/x", Err: syscall.EACCES}} {
		if got := notAllowed(err); got != err {
			t.Errorf("%v became %v", err, got)
		}
	}
}
