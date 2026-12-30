package backup

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// remoteInstall is a server with a service whose targets may be on
// loopback, and how often it asked for a restart.
type remoteInstall struct {
	*install
	s        *Service
	restarts chan struct{}
}

func newRemoteInstall(t *testing.T) *remoteInstall {
	t.Helper()
	in := newInstall(t, "sqlite")
	if _, err := in.env.Store.Exec(context.Background(), `INSERT INTO accounts (username, password_hash, status, created_at, updated_at)
		VALUES ('olivia', 'x', 'active', '2026-12-05T12:00:00.000Z', '2026-12-05T12:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	secret, _ := in.cfg().LoadSecret()
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		t.Fatal(err)
	}
	r := &remoteInstall{install: in, restarts: make(chan struct{}, 4)}
	r.s = NewService(Options{OwnDisk: elsewhere, Env: in.env, Sealer: sealer, Clock: clock.Real(), Notify: (&notes{}).add,
		Restart: func() { r.restarts <- struct{}{} }, Targets: target.Options{AllowLoopback: true, Timeout: 2 * time.Second}})
	t.Cleanup(r.s.Stop)
	return r
}

func (r *remoteInstall) target(set target.Settings) int64 {
	r.t.Helper()
	row, err := r.s.CreateTarget(context.Background(), "Offsite", true, set)
	if err != nil {
		r.t.Fatal(err)
	}
	return row.ID
}

// ended waits for the operation and answers it.
func (r *remoteInstall) ended() *Operation {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if running, last, _ := r.s.Status(); running == nil && last != nil {
			return last
		}
	}
	r.t.Fatal("the restore does not end")
	return nil
}

// made makes a backup of in in a folder of its own.
func (in *install) made(passphrase string) *Info {
	in.t.Helper()
	info, err := Create(context.Background(), in.env, CreateOptions{Passphrase: passphrase, Dir: in.t.TempDir()})
	if err != nil {
		in.t.Fatal(err)
	}
	return info
}

func put(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, filepath.Base(f)), string(b))
	}
}

// Each kind of target lists only what this server can open, and says how;
// both kinds restore from each, with a safety backup first.
func TestABackupIsRestoredFromEachKindOfTarget(t *testing.T) {
	t.Parallel()
	for kind, start := range map[string]func(t *testing.T, dir string) target.Settings{
		target.KindFolder: func(_ *testing.T, dir string) target.Settings {
			return target.Settings{Kind: target.KindFolder, Path: dir}
		},
		target.KindSFTP: serveFolderBySFTP,
		target.KindS3:   serveFolderByS3,
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			here, other := newRemoteInstall(t), newInstall(t, "sqlite")
			other.setConfig("timezone", "Europe/Vienna")
			own, moved, foreign := here.made(""), other.made(testPassphrase), other.made("")
			dir := t.TempDir()
			put(t, dir, own.Path, moved.Path, foreign.Path)
			writeFile(t, filepath.Join(dir, "notes.txt"), "not a backup")
			writeFile(t, filepath.Join(dir, "neopbx-20260101-000000-manual-000000.tar"), "damaged")
			id := here.target(start(t, dir))

			list, err := here.s.RemoteBackups(ctx, id, 20, 0)
			if err != nil {
				t.Fatal(err)
			}
			opens := map[string]string{}
			for _, b := range list.Items {
				opens[b.Manifest.ID] = b.Opens
				if !b.Signed || b.SizeBytes == 0 {
					t.Errorf("listed %+v", b)
				}
			}
			if len(opens) != 2 || opens[own.Manifest.ID] != OpensServerKey || opens[moved.Manifest.ID] != OpensPassphrase || list.LeftOut != 2 || list.Total != 4 {
				t.Fatalf("list %v, %d left out of %d", opens, list.LeftOut, list.Total)
			}
			if _, err := here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: id, ID: foreign.Manifest.ID}, auditlog.Actor{}); !errors.Is(err, ErrForeign) {
				t.Errorf("a backup of another server without its keys: %v", err)
			}
			if _, err := here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: id, ID: moved.Manifest.ID, Passphrase: "another passphrase"}, auditlog.Actor{}); !errors.Is(err, ErrPassphrase) {
				t.Errorf("a wrong passphrase: %v", err)
			}
			if _, err := here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: id, ID: moved.Manifest.ID, Passphrase: testPassphrase}, auditlog.Actor{Name: "olivia"}); err != nil {
				t.Fatal(err)
			}
			op := here.ended()
			if op.State != "restarting" || op.SafetyBackupID == "" || op.TargetName != "Offsite" {
				t.Fatalf("operation %+v", op)
			}
			// It asks for the restart right after the status says so
			select {
			case <-here.restarts:
			case <-time.After(10 * time.Second):
				t.Fatal("the server was not asked to restart")
			}
			if _, err := Get(here.cfg().BackupDir, op.SafetyBackupID); err != nil {
				t.Errorf("the safety backup: %v", err)
			}
			raw, _, _ := here.env.Store.GetConfig(ctx, keyLastOperation)
			if strings.Contains(raw, testPassphrase) {
				t.Error("the passphrase is in the saved operation")
			}
			here.close()
			res, err := Apply(ctx, here.env)
			here.open()
			if err != nil || res.FromTarget != "Offsite" || res.RequestedBy != "olivia" || here.config("timezone") != "Europe/Vienna" {
				t.Errorf("restored %+v %v, time zone %q", res, err, here.config("timezone"))
			}
		})
	}
}

// Whoever writes to the target cannot get a changed backup restored as
// one of this server's, nor fill the disk or hold the server up.
func TestATargetCannotPassOffAnotherBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	here := newRemoteInstall(t)
	own := here.made("")
	name := filepath.Base(own.Path)
	try := func(path, confirm string) error {
		t.Helper()
		dir := t.TempDir()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, name), string(b))
		row, err := here.s.CreateTarget(ctx, "Target "+randomHex(t), true, target.Settings{Kind: target.KindFolder, Path: dir})
		if err != nil {
			t.Fatal(err)
		}
		_, err = here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: row.ID, ID: own.Manifest.ID, Confirm: confirm}, auditlog.Actor{})
		return err
	}
	changed := rewritePayload(t, own.Path, func(string) {})
	id := own.Manifest.ID
	for what, c := range map[string]struct {
		path    string
		confirm string
		want    error
	}{
		"another payload under the old signature":     {changed, id, ErrCorrupt},
		"another payload without a signature":         {rewriteManifest(t, changed, func(m *Manifest) { m.Signature = "" }), "", ErrUnsigned},
		"one without a signature, another name typed": {rewriteManifest(t, own.Path, func(m *Manifest) { m.Signature = "" }), "Offsite", ErrUnsigned},
		"one with a name, its id typed":               {rewriteManifest(t, own.Path, func(m *Manifest) { m.Name, m.Signature = "Before the update", "" }), id, ErrUnsigned},
		"a manifest of any size":                      {rewriteManifest(t, own.Path, func(m *Manifest) { m.Name, m.Signature = strings.Repeat("x", 100<<10), "" }), id, ErrNotBackup},
		"a backup under another backup's name":        {here.made("").Path, id, ErrCorrupt},
		"a newer version":                             {rewriteManifest(t, own.Path, func(m *Manifest) { m.ProductVersion, m.Signature = "9.0.0", "" }), id, ErrNewer},
		"a payload over the largest size":             {rewriteManifest(t, own.Path, func(m *Manifest) { m.FilesBytes, m.Signature = 1<<62, "" }), id, ErrNoSpace},
		"files that take less than nothing at all":    {rewriteManifest(t, own.Path, func(m *Manifest) { m.FilesBytes, m.Signature = -1, "" }), id, ErrNotBackup},
	} {
		if err := try(c.path, c.confirm); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", what, err, c.want)
		}
	}
	for _, id := range []string{"../../etc/passwd", "/etc/passwd", "neopbx-20261205-120000-manual-abcdef/../x", ""} {
		if _, err := here.s.StartRemoteRestore(ctx, RemoteRestoreRequest{TargetID: 1, ID: id}, auditlog.Actor{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("the id %q: %v", id, err)
		}
	}
	// A payload that unpacks to more than its manifest says is stopped
	// while it unpacks, and the fetched file goes again
	if err := try(rewriteManifest(t, own.Path, func(m *Manifest) { m.FilesBytes, m.Signature = 10, "" }), id); err != nil {
		t.Fatal(err)
	}
	if op := here.ended(); op.State != "failed" || op.ErrorCode != "backup_corrupt" {
		t.Errorf("operation %+v", op)
	}
	if left, _ := os.ReadDir(here.cfg().BackupDir); len(left) != 0 {
		t.Errorf("the backup folder holds %v", left)
	}
	if len(here.restarts) != 0 {
		t.Error("the server restarts for a backup it refused")
	}
}

// brokenTarget gives the start of a genuine file, then what then does.
type brokenTarget struct {
	head []byte
	then func(ctx context.Context, w io.Writer) error
}

func (b brokenTarget) Put(context.Context, string, string) error { return nil }
func (b brokenTarget) List(ctx context.Context) ([]target.Object, error) {
	return nil, b.then(ctx, io.Discard)
}
func (b brokenTarget) Delete(context.Context, string) error { return nil }
func (b brokenTarget) Try(context.Context) error            { return nil }
func (b brokenTarget) Close() error                         { return nil }
func (b brokenTarget) Get(ctx context.Context, _ string, w io.Writer) error {
	if _, err := w.Write(b.head); err != nil {
		return err
	}
	return b.then(ctx, w)
}

// A target that never answers, or never stops, ends with the time the
// server gives it.
func TestATargetThatHangsOrNeverEndsIsLeft(t *testing.T) {
	t.Parallel()
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	hang := func(context.Context, io.Writer) error { <-never; return nil }
	endless := func(_ context.Context, w io.Writer) error {
		for {
			if _, err := w.Write(make([]byte, 32<<10)); err != nil {
				return err
			}
		}
	}
	here := newRemoteInstall(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := listRemote(ctx, brokenTarget{then: hang}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a list that hangs: %v", err)
	}
	var te *TargetError
	if _, err := here.s.remoteHead(ctx, brokenTarget{then: hang}, "x", nil); !errors.As(err, &te) {
		t.Errorf("a file that hangs: %v", err)
	}
	if _, err := here.s.remoteHead(context.Background(), brokenTarget{then: endless}, "x", nil); !errors.Is(err, ErrNotBackup) {
		t.Errorf("a file that never ends: %v", err)
	}
	// The fetch itself is bounded by what the manifest says
	body := readRemote(context.Background(), brokenTarget{then: endless}, "x")
	defer body.Close()
	if _, err := Import(t.TempDir(), body, 1<<20); !errors.Is(err, ErrTooLarge) {
		t.Errorf("an endless fetch: %v", err)
	}
}

// serveFolderBySFTP serves dir on loopback for user backup, password
// secret.
func serveFolderBySFTP(t *testing.T, dir string) target.Settings {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if string(pw) != "secret" {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, in, err := nc.Accept()
					if err != nil {
						return
					}
					go func() {
						for req := range in {
							_ = req.Reply(req.Type == "subsystem", nil)
						}
					}()
					if srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(dir), sftp.ReadOnly()); err == nil {
						_ = srv.Serve()
					}
				}
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return target.Settings{Kind: target.KindSFTP, Host: "127.0.0.1", Port: n, User: "backup", Password: "secret",
		HostKey: string(ssh.MarshalAuthorizedKey(signer.PublicKey()))}
}

// serveFolderByS3 serves dir as a bucket; the signature of the requests is
// package target's to test.
func serveFolderByS3(t *testing.T, dir string) target.Settings {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := strings.TrimPrefix(r.URL.Path, "/pbx-backups/"); name != "" {
			http.ServeFile(w, r, filepath.Join(dir, filepath.Base(name)))
			return
		}
		type content struct {
			Key  string
			Size int64
		}
		var res struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []content
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, _ := e.Info()
			res.Contents = append(res.Contents, content{e.Name(), info.Size()})
		}
		_ = xml.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(srv.Close)
	return target.Settings{Kind: target.KindS3, Endpoint: srv.URL, Bucket: "pbx-backups", PathStyle: true, AccessKeyID: "AKIDTEST",
		SecretAccessKey: "secret", AllowedNetworks: []string{"127.0.0.0/8"}}
}
