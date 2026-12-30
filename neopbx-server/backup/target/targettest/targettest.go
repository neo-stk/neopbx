// Package targettest runs an SFTP server, an FTP server and an S3-compatible
// storage in the test process, for the tests of what goes to backup targets.
package targettest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// SFTP starts an SFTP server whose accounts start in the folder root, and
// answers the settings of a target on it.
func SFTP(t *testing.T, root string) target.Settings {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == "backup" && string(pw) == "secret" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	cfg.AddHostKey(key)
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
			go serveSFTP(conn, cfg, root)
		}
	}()
	return target.Settings{Kind: target.KindSFTP, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "backup", Password: "secret",
		HostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key.PublicKey()))), AllowedNetworks: []string{"127.0.0.1"}}
}

func serveSFTP(conn net.Conn, cfg *ssh.ServerConfig, root string) {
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
		srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(root))
		if err != nil {
			return
		}
		_ = srv.Serve()
		srv.Close()
	}
}

// S3 is a storage with its objects by bucket/key. It checks no signature:
// the tests of package target do.
type S3 struct {
	Settings target.Settings

	mu      sync.Mutex
	buckets map[string]map[string][]byte
}

// NewS3 starts one with these buckets; Settings names the first.
func NewS3(t *testing.T, buckets ...string) *S3 {
	t.Helper()
	s := &S3{buckets: map[string]map[string][]byte{}}
	for _, b := range buckets {
		s.buckets[b] = map[string][]byte{}
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.Settings = target.Settings{Kind: target.KindS3, Endpoint: srv.URL, Region: "eu-central-1", Bucket: buckets[0], PathStyle: true,
		AccessKeyID: "AKIDTEST", SecretAccessKey: "s3cret", AllowedNetworks: []string{"127.0.0.1"}}
	return s
}

// Keys lists the keys in a bucket.
func (s *S3) Keys(bucket string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys(bucket, "")
}

func (s *S3) keys(bucket, prefix string) []string {
	out := []string{}
	for k := range s.buckets[bucket] {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// Rename gives a bucket another name, so the old one is missing.
func (s *S3) Rename(from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buckets[to] = s.buckets[from]
	delete(s.buckets, from)
}

// Set writes an object; nil removes it.
func (s *S3) Set(bucket, key string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if body == nil {
		delete(s.buckets[bucket], key)
		return
	}
	s.buckets[bucket][key] = body
}

func (s *S3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	name, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	fail := func(code string) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<Error><Code>"+code+"</Code></Error>")
	}
	bucket, ok := s.buckets[name]
	if !ok {
		fail("NoSuchBucket")
		return
	}
	switch {
	case r.Method == http.MethodPut:
		bucket[key] = body
	case r.Method == http.MethodDelete:
		delete(bucket, key)
		w.WriteHeader(http.StatusNoContent)
	case key != "":
		b, ok := bucket[key]
		if !ok {
			fail("NoSuchKey")
			return
		}
		_, _ = w.Write(b)
	default:
		type object struct {
			Key  string
			Size int
		}
		var res struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []object
		}
		for _, k := range s.keys(name, r.URL.Query().Get("prefix")) {
			res.Contents = append(res.Contents, object{k, len(bucket[k])})
		}
		if n, err := strconv.Atoi(r.URL.Query().Get("max-keys")); err == nil && len(res.Contents) > n {
			res.Contents = res.Contents[:n]
		}
		_ = xml.NewEncoder(w).Encode(res)
	}
}
