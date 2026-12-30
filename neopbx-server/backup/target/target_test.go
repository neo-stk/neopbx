package target

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

const (
	nameA = "neopbx-20261201-020000-scheduled-aaaaaa.tar"
	nameB = "neopbx-20261202-020000-scheduled-bbbbbb.tar"
)

// AWS's published example of a signed GET (Amazon S3 API reference,
// "Signature Calculations for the Authorization Header", GET Object).
func TestSignatureMatchesAWSExample(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	sign(req, "us-east-1", "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", emptyHash, at)
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, " +
		"Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("Authorization\n got %s\nwant %s", got, want)
	}
}

func backupFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "b.tar")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// exercise runs one round through a target: two puts, a list, a get, a
// delete, and a refused name.
func exercise(t *testing.T, tg Target) {
	t.Helper()
	ctx := context.Background()
	if err := tg.Try(ctx); err != nil {
		t.Errorf("try: %v", err)
	}
	if _, there, err := tg.(Files).Has(ctx, TestFile); err != nil || there {
		t.Errorf("try left its file: %v, %v", there, err)
	}
	if err := tg.Put(ctx, nameA, backupFile(t, "first backup")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := tg.Put(ctx, nameB, backupFile(t, "second backup, longer")); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := tg.Put(ctx, "../escape.tar", backupFile(t, "x")); err == nil {
		t.Errorf("a name outside the backups' was taken")
	}
	list, err := tg.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != nameB || list[1].Name != nameA || list[0].SizeBytes != 21 {
		t.Fatalf("list %+v", list)
	}
	var got bytes.Buffer
	if err := tg.Get(ctx, nameA, &got); err != nil || got.String() != "first backup" {
		t.Fatalf("get: %q %v", got.String(), err)
	}
	if err := tg.Delete(ctx, nameA); err != nil {
		t.Fatal(err)
	}
	if err := tg.Get(ctx, nameA, &got); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("get of one that is gone: %v", err)
	}
	list, err = tg.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != nameB {
		t.Fatalf("list after delete: %+v %v", list, err)
	}
}

func TestFolderTarget(t *testing.T) {
	dir := t.TempDir()
	s := Settings{Kind: KindFolder, Path: dir}
	if err := s.Check("/var/lib/neopbx/backups"); err != nil {
		t.Fatal(err)
	}
	tg, err := Open(context.Background(), s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	exercise(t, tg)
	for _, own := range []string{"/var/lib/neopbx/backups/", "/var/lib/neopbx//backups", "/var/lib/neopbx/./backups"} {
		if err := (&Settings{Kind: KindFolder, Path: own}).Check("/var/lib/neopbx/backups"); err == nil {
			t.Errorf("the server's own backup folder was taken as %s", own)
		}
	}
	if err := (&Settings{Kind: KindFolder, Path: dir, AllowedNetworks: []string{"fe80::1%eth0"}}).Check("/x"); err == nil {
		t.Errorf("a network was taken that no connection takes")
	}
	if err := (&Settings{Kind: KindFolder, Path: "backups"}).Check("/x"); err == nil {
		t.Errorf("a relative path was taken")
	}
}

// sftpServer is an SFTP server in the test process: password "secret"
// for user "backup", files under root.
type sftpServer struct {
	addr    string
	hostKey ssh.PublicKey
	root    string
}

func startSFTP(t *testing.T) *sftpServer {
	t.Helper()
	return startSFTPWith(t, newSigner(t, ssh.KeyAlgoED25519))
}

func newSigner(t *testing.T, kind string) ssh.Signer {
	t.Helper()
	var priv crypto.Signer
	var err error
	switch kind {
	case ssh.KeyAlgoRSA:
		priv, err = rsa.GenerateKey(rand.Reader, 2048)
	case ssh.KeyAlgoECDSA256:
		priv, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	default:
		_, priv, err = ed25519.GenerateKey(rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// startSFTPWith starts a server with these host keys.
func startSFTPWith(t *testing.T, keys ...ssh.Signer) *sftpServer {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == "backup" && string(pw) == "secret" {
				return nil, nil
			}
			return nil, errors.New("no")
		},
	}
	for _, k := range keys {
		cfg.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				serveSFTP(conn, cfg, root)
			}()
		}
	}()
	return &sftpServer{addr: ln.Addr().String(), hostKey: keys[0].PublicKey(), root: root}
}

func serveSFTP(conn net.Conn, cfg *ssh.ServerConfig, root string) {
	defer conn.Close()
	_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, in, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for req := range in {
				ok := req.Type == "subsystem" && len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp"
				_ = req.Reply(ok, nil)
			}
		}()
		srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(root))
		if err != nil {
			return
		}
		_ = srv.Serve()
		srv.Close()
	}
}

func TestSFTPTarget(t *testing.T) {
	srv := startSFTP(t)
	host, port, _ := net.SplitHostPort(srv.addr)
	s := Settings{Kind: KindSFTP, Host: host, User: "backup", Password: "secret", Folder: "pbx/backups"}
	s.Port = mustAtoi(t, port)
	if err := s.Check(""); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Without a trusted key the target names the key it was shown
	_, err := Open(ctx, s, Options{AllowLoopback: true})
	var hk *HostKeyError
	if !errors.As(err, &hk) || hk.Fingerprint != ssh.FingerprintSHA256(srv.hostKey) {
		t.Fatalf("open without a host key: %v", err)
	}
	// Loopback is refused unless the networks allow it
	s.HostKey = hk.Presented
	if _, err := Open(ctx, s, Options{}); !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("open on loopback without allowed networks: %v", err)
	}
	// A wrong password
	wrong := s
	wrong.Password = "nope"
	if _, err := Open(ctx, wrong, Options{AllowLoopback: true}); err == nil {
		t.Fatalf("a wrong password was taken")
	}
	tg, err := Open(ctx, s, Options{AllowLoopback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	exercise(t, tg)
	if _, err := os.Stat(filepath.Join(srv.root, "pbx/backups", nameB)); err != nil {
		t.Errorf("the file is not on the server: %v", err)
	}
	// Another key than the trusted one
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := ssh.NewSignerFromKey(other)
	s.HostKey = string(ssh.MarshalAuthorizedKey(otherSigner.PublicKey()))
	if _, err := Open(ctx, s, Options{AllowLoopback: true}); !errors.Is(err, ErrHostKey) {
		t.Errorf("open with another trusted key: %v", err)
	}
}

// TestSFTPTakesEachHostKeyOfAServerThatHasSeveral, whichever kind the
// server shows by itself, and no key that is not trusted.
func TestSFTPTakesEachHostKeyOfAServerThatHasSeveral(t *testing.T) {
	kinds := []string{ssh.KeyAlgoRSA, ssh.KeyAlgoECDSA256, ssh.KeyAlgoED25519}
	var keys []ssh.Signer
	for _, k := range kinds {
		keys = append(keys, newSigner(t, k))
	}
	open := func(srv *sftpServer, hostKey string) error {
		host, port, _ := net.SplitHostPort(srv.addr)
		s := Settings{Kind: KindSFTP, Host: host, Port: mustAtoi(t, port), User: "backup", Password: "secret", HostKey: hostKey}
		if err := s.Check(""); err != nil {
			t.Fatal(err)
		}
		tg, err := Open(t.Context(), s, Options{AllowLoopback: true})
		if err == nil {
			tg.Close()
		}
		return err
	}
	line := func(k ssh.Signer) string { return string(ssh.MarshalAuthorizedKey(k.PublicKey())) }
	all := startSFTPWith(t, keys...)
	for i, kind := range kinds {
		if err := open(all, line(keys[i])); err != nil {
			t.Errorf("the server's own %s key: %v", kind, err)
		}
		// A key of the same kind that is not the server's
		if err := open(all, line(newSigner(t, kind))); !errors.Is(err, ErrHostKey) {
			t.Errorf("another %s key: %v", kind, err)
		}
		// The trusted kind is gone and the server has other keys: refused,
		// with the key it shows now
		one := startSFTPWith(t, keys[(i+1)%3])
		var hk *HostKeyError
		if err := open(one, line(keys[i])); !errors.As(err, &hk) || hk.Fingerprint != ssh.FingerprintSHA256(keys[(i+1)%3].PublicKey()) {
			t.Errorf("a server without the trusted %s key: %v", kind, err)
		}
		if err := open(one, line(keys[i])+line(keys[(i+1)%3])); err != nil {
			t.Errorf("the second trusted key: %v", err)
		}
	}
	if err := open(all, ""); !errors.Is(err, ErrHostKey) {
		t.Errorf("no trusted key: %v", err)
	}
}

// TestTheTrustedHostKeyFieldTakesOnlyKeys: nothing in it stands for "any
// key", and a line that cannot be read is refused instead of left out.
func TestTheTrustedHostKeyFieldTakesOnlyKeys(t *testing.T) {
	key, other := newSigner(t, ssh.KeyAlgoED25519), newSigner(t, ssh.KeyAlgoECDSA256)
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key.PublicKey())))
	second := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(other.PublicKey())))
	check := func(hostKey string) error {
		return (&Settings{Kind: KindSFTP, Host: "nas.fernhill.example", Port: 22, User: "backup", Password: "secret", HostKey: hostKey}).Check("")
	}
	for _, ok := range []string{"", line, line + "\r\n\r\n" + second, "# nas:22 SSH-2.0\nnas " + line} {
		if err := check(ok); err != nil {
			t.Errorf("%q is refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"*", " \n ", "# nothing", "@cert-authority * " + line, line + "\n*", line + "\n" + second[:40], "ssh-ed25519"} {
		if err := check(bad); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
	got := Settings{HostKey: line + "\n" + second}.HostKeyFingerprints()
	if want := []string{ssh.FingerprintSHA256(key.PublicKey()), ssh.FingerprintSHA256(other.PublicKey())}; !slices.Equal(got, want) {
		t.Errorf("the fingerprints are %v, want %v", got, want)
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// fakeS3 is a bucket in memory behind the path-style API: PUT, GET,
// DELETE and ListObjectsV2. It checks each request's signature and that
// the body matches its signed hash.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	bucket  string
	secret  string
	region  string
	bad     int
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	sum := sha256.Sum256(body)
	if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
		f.fail(w, http.StatusBadRequest, "XAmzContentSHA256Mismatch")
		return
	}
	check, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil)
	for k, v := range r.Header {
		if k != "Authorization" && k != "X-Amz-Date" && k != "X-Amz-Content-Sha256" && k != "User-Agent" && k != "Accept-Encoding" && k != "Content-Length" {
			check.Header[k] = v
		}
	}
	at, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	sign(check, f.region, "AKIDTEST", f.secret, r.Header.Get("X-Amz-Content-Sha256"), at)
	if check.Header.Get("Authorization") != r.Header.Get("Authorization") {
		f.fail(w, http.StatusForbidden, "SignatureDoesNotMatch")
		return
	}
	prefix := "/" + f.bucket + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		f.fail(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodPut:
		f.objects[key] = body
	case r.Method == http.MethodGet && key == "" && r.URL.Query().Get("list-type") == "2":
		type content struct {
			Key          string
			Size         int
			LastModified string
		}
		var res struct {
			XMLName     xml.Name `xml:"ListBucketResult"`
			Contents    []content
			IsTruncated bool
		}
		var keys []string
		for k := range f.objects {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			res.Contents = append(res.Contents, content{Key: k, Size: len(f.objects[k]), LastModified: "2026-12-05T10:00:00.000Z"})
		}
		_ = xml.NewEncoder(w).Encode(res)
	case r.Method == http.MethodGet:
		b, ok := f.objects[key]
		if !ok {
			f.fail(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		_, _ = w.Write(b)
	case r.Method == http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeS3) fail(w http.ResponseWriter, status int, code string) {
	f.bad++
	w.WriteHeader(status)
	_, _ = w.Write([]byte("<Error><Code>" + code + "</Code><Message>refused</Message></Error>"))
}

func TestS3Target(t *testing.T) {
	fake := &fakeS3{objects: map[string][]byte{}, bucket: "pbx-backups", secret: "s3cret", region: "eu-central-1"}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	fake.objects["other/neopbx-20261130-020000-manual-cccccc.tar"] = []byte("another server's")

	s := Settings{Kind: KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: "pbx-backups", Prefix: "fernhill/",
		PathStyle: true, AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret", AllowedNetworks: []string{"127.0.0.1"}}
	if err := s.Check(""); err != nil {
		t.Fatal(err)
	}
	tg, err := Open(context.Background(), s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, tg)
	if _, ok := fake.objects["fernhill/"+nameB]; !ok {
		t.Errorf("the object is not under the prefix: %v", keysOf(fake.objects))
	}
	if fake.bad != 1 {
		t.Errorf("the fake refused %d requests, want only the one for the object that is gone", fake.bad)
	}

	wrong := s
	wrong.SecretAccessKey = "nope"
	tg, _ = Open(context.Background(), wrong, Options{})
	var s3err *S3Error
	if _, err := tg.List(context.Background()); !errors.As(err, &s3err) || s3err.Code != "SignatureDoesNotMatch" {
		t.Errorf("a wrong secret key: %v", err)
	}

	// http only with allowed networks, and never to the metadata service
	if err := (&Settings{Kind: KindS3, Endpoint: "http://storage.example.net", Bucket: "pbx-backups", AccessKeyID: "a", SecretAccessKey: "b"}).Check(""); err == nil {
		t.Errorf("http without allowed networks was taken")
	}
	meta := s
	meta.Endpoint = "http://169.254.169.254"
	meta.AllowedNetworks = []string{"169.254.0.0/16"}
	tg, err = Open(context.Background(), meta, Options{Timeout: time.Second})
	if err == nil {
		_, err = tg.List(context.Background())
	}
	if !errors.Is(err, ssrfguard.ErrBlocked) || !strings.Contains(err.Error(), "metadata") {
		t.Errorf("the metadata address: %v", err)
	}
	u, _ := url.Parse(srv.URL)
	public := s
	public.AllowedNetworks = nil
	public.Endpoint = "https://" + u.Host
	tg, _ = Open(context.Background(), public, Options{Timeout: time.Second})
	if _, err := tg.List(context.Background()); !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Errorf("loopback without allowed networks: %v", err)
	}
}

func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Delete takes what a copy that was cut off left along with the file.
func TestDeleteTakesWhatACutOffCopyLeft(t *testing.T) {
	srv := startSFTP(t)
	dir := t.TempDir()
	host, port, _ := net.SplitHostPort(srv.addr)
	names := regexp.MustCompile(`^x\.pdf$`)
	for _, c := range []struct {
		set    Settings
		folder string
	}{
		{Settings{Kind: KindFolder, Path: dir}, filepath.Join(dir, "fax")},
		{Settings{Kind: KindSFTP, Host: host, Port: mustAtoi(t, port), User: "backup", Password: "secret",
			HostKey: string(ssh.MarshalAuthorizedKey(srv.hostKey))}, filepath.Join(srv.root, "fax")},
	} {
		tgt, err := OpenFiles(t.Context(), c.set, Options{AllowLoopback: true}, "fax", names)
		if err != nil {
			t.Fatal(err)
		}
		defer tgt.Close()
		left := filepath.Join(c.folder, ".x.pdf.partial")
		if err := os.MkdirAll(c.folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(left, []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := tgt.Delete(t.Context(), "x.pdf"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v", c.set.Kind, err)
		}
		if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the half copy stays: %v", c.set.Kind, err)
		}
	}
}

// An SFTP server that stops answering holds nobody longer than the context
// (Delete) or the timeout (Open) allows.
func TestAnSFTPServerThatHangsHoldsNobody(t *testing.T) {
	srv := startSFTP(t)
	// Everything goes through a pipe that can stop
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var stopped atomic.Bool
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", srv.addr)
			if err != nil {
				in.Close()
				return
			}
			pass := func(to, from net.Conn) {
				defer to.Close()
				buf := make([]byte, 4096)
				for {
					n, err := from.Read(buf)
					if err != nil {
						return
					}
					if !stopped.Load() {
						_, _ = to.Write(buf[:n])
					}
				}
			}
			go pass(in, out)
			go pass(out, in)
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := Settings{Kind: KindSFTP, Host: host, Port: mustAtoi(t, port), User: "backup", Password: "secret",
		HostKey: string(ssh.MarshalAuthorizedKey(srv.hostKey))}
	soon := func(what string, do func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- do() }()
		select {
		case err := <-done:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s: %v", what, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s hangs", what)
		}
	}
	tgt, err := Open(t.Context(), s, Options{AllowLoopback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tgt.Close()
	stopped.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	soon("Delete", func() error { return tgt.Delete(ctx, nameA) })
	hung := func() Target {
		t.Helper()
		stopped.Store(false)
		tgt, err := Open(t.Context(), s, Options{AllowLoopback: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tgt.Close() })
		stopped.Store(true)
		tgt.(*sftpTarget).grace = 50 * time.Millisecond
		return tgt
	}
	soon("Get", func() error { return hung().Get(ctx, nameA, io.Discard) })
	soon("List", func() error { _, err := hung().List(ctx); return err })
	soon("Put", func() error { return hung().Put(ctx, nameA, os.Args[0]) })
	// Without an end of ctx, as in a run of the archive
	silent := hung()
	silent.(*sftpTarget).silence = 200 * time.Millisecond
	soon("Put to a silent server", func() error {
		if err := silent.Put(t.Context(), nameA, os.Args[0]); err == nil {
			return errors.New("it worked")
		}
		return context.DeadlineExceeded
	})
	soon("Open", func() error {
		_, err := Open(t.Context(), s, Options{AllowLoopback: true, Timeout: 200 * time.Millisecond})
		return err
	})
}

// A storage that stops in the middle of a file holds nobody, also without an
// end of the context: a standby syncs and checks the active server in one loop.
func TestAnS3StorageThatStopsHoldsNobody(t *testing.T) {
	stopped := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write(make([]byte, 100))
			_ = http.NewResponseController(w).Flush()
		}
		<-stopped
	}))
	defer srv.Close()
	defer close(stopped)
	tg, err := Open(t.Context(), Settings{Kind: KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: "pbx-backups",
		PathStyle: true, AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret", AllowedNetworks: []string{"127.0.0.1"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	tg.(*s3Target).silence = 200 * time.Millisecond
	large := filepath.Join(t.TempDir(), "large")
	if err := errors.Join(os.WriteFile(large, nil, 0o600), os.Truncate(large, 64<<20)); err != nil {
		t.Fatal(err)
	}
	for what, do := range map[string]func() error{
		"Get": func() error { return tg.Get(t.Context(), nameA, io.Discard) },
		"Put": func() error { return tg.Put(t.Context(), nameA, large) },
	} {
		done := make(chan error, 1)
		go func() { done <- do() }()
		select {
		case err := <-done:
			if !errors.Is(err, errS3Silent) {
				t.Errorf("%s: %v", what, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s hangs", what)
		}
	}
}

func TestTheSamePlaceIsRecognised(t *testing.T) {
	t.Parallel()
	folder := func(path string) Settings { return Settings{Kind: KindFolder, Path: path} }
	sftp := func(host string, port int, user, folder string) Settings {
		return Settings{Kind: KindSFTP, Host: host, Port: port, User: user, Folder: folder}
	}
	smb := func(host, share, folder string) Settings {
		return Settings{Kind: KindSMB, Host: host, User: "pbx", Share: share, Folder: folder}
	}
	ftp := func(host string, port int, folder string) Settings {
		return Settings{Kind: KindFTP, Host: host, Port: port, User: "pbx", Folder: folder}
	}
	s3 := func(endpoint, bucket, prefix string) Settings {
		return Settings{Kind: KindS3, Endpoint: endpoint, Bucket: bucket, Prefix: prefix}
	}
	for _, c := range []struct {
		a, b Settings
		same bool
	}{
		{folder("/mnt/nas"), folder("/mnt//nas/./"), true},
		{folder("/mnt/nas"), folder("/mnt/nas/pbx"), false},
		{smb("nas.example", "Backups", `pbx\old`), smb("NAS.example.", "backups", "/PBX/old/"), true},
		{smb("nas.example", "Backups", "pbx"), smb("nas.example", "Backups2", "pbx"), false},
		{ftp("nas.example", 0, "pbx"), ftp("NAS.example", 21, "./pbx/"), true},
		{ftp("nas.example", 0, "pbx"), ftp("nas.example", 0, "/pbx"), false},
		{ftp("nas.example", 0, "pbx"), ftp("nas.example", 990, "pbx"), false},
		{sftp("nas.example", 22, "pbx", "backups"), sftp("NAS.example.", 0, "pbx", "./backups/"), true},
		{sftp("nas.example", 22, "pbx", ""), sftp("nas.example", 22, "pbx", "."), true},
		{sftp("nas.example", 22, "pbx", "/srv/a/../b"), sftp("nas.example", 22, "pbx", "/srv/b"), true},
		{sftp("nas.example", 22, "pbx", "srv"), sftp("nas.example", 22, "pbx", "/srv"), false},
		{sftp("nas.example", 22, "pbx", "/srv"), sftp("nas.example", 2222, "pbx", "/srv"), false},
		{sftp("2001:db8::1", 22, "pbx", "/srv"), sftp("[2001:DB8:0:0::1]", 22, "pbx", "/srv"), true},
		{sftp("192.0.2.1", 22, "pbx", "/srv"), sftp("::ffff:192.0.2.1", 22, "pbx", "/srv"), true},
		{s3("https://[2001:db8::1]:9000", "pbx", ""), s3("https://[2001:db8:0::1]:9000", "pbx", ""), true},
		// Each account may see folders of its own
		{sftp("nas.example", 22, "pbx", "/srv"), sftp("nas.example", 22, "other", "/srv"), false},
		{s3("https://s3.example.net", "pbx", "a"), s3("https://S3.example.net:443/", "pbx", "/a/"), true},
		{s3("http://s3.example.net:80", "pbx", ""), s3("http://s3.example.net", "pbx", ""), true},
		{s3("https://s3.example.net", "pbx", "a"), s3("https://s3.example.net", "pbx", "b"), false},
		{s3("https://s3.example.net:9000", "pbx", "a"), s3("https://s3.example.net", "pbx", "a"), false},
		{s3("https://s3.example.net", "pbx", "a"), s3("https://s3.example.net", "pbx2", "a"), false},
	} {
		if got := SamePlace(c.a, c.b); got != c.same {
			t.Errorf("%s and %s: same %v, want %v", c.a.Place(), c.b.Place(), got, c.same)
		}
	}
}

// Without TLS an FTP target reaches only the networks an admin allowed, no
// public address either.
func TestALineWithoutTLSStaysInTheAllowedNetworks(t *testing.T) {
	t.Parallel()
	p, err := policy(Settings{AllowedNetworks: []string{"192.0.2.0/24"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for at, good := range map[string]bool{"192.0.2.7": true, "::ffff:192.0.2.7": true, "198.51.100.7": false, "2001:db8::7": false} {
		if err := openLine(p, &net.TCPAddr{IP: net.ParseIP(at), Port: 21}); (err == nil) != good {
			t.Errorf("%s: %v", at, err)
		}
	}
}
