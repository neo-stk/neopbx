package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/testports"
)

// writePair writes a self-signed certificate for host and its key into
// dir and returns the paths and the bundle.
func writePair(t *testing.T, dir, host string) (string, string, *certs.Bundle) {
	t.Helper()
	b, err := certs.SelfSigned(host, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, k := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(c, b.CertPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k, b.KeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return c, k, b
}

func servedFingerprint(t *testing.T, addr string) string {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true, ServerName: "pbx.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	sum := sha256.Sum256(conn.ConnectionState().PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:])
}

// With NEOPBX_HTTPS on, the server answers HTTPS with its certificate
// (TLS 1.2 and up), the HTTP port sends people to HTTPS, the plain port
// stays plain for a proxy, and a certificate imported on the shell is
// served after SIGHUP without a restart.
func TestServeHTTPS(t *testing.T) {
	dir := isolate(t)
	base := testports.Block(t, []int{0, 1}, nil)
	httpsAddr := fmt.Sprintf("127.0.0.1:%d", base)
	t.Setenv("NEOPBX_HTTPS", "on")
	t.Setenv("NEOPBX_HTTPS_PORT", fmt.Sprint(base))
	t.Setenv("NEOPBX_HTTP_PORT", fmt.Sprint(base+1))
	t.Setenv("NEOPBX_PUBLIC_HOST", "pbx.example.com")
	addr, _, stop, exit := startServer(t, "-metrics=off")

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "pbx.example.com"}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get("https://" + httpsAddr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.TLS == nil || res.TLS.PeerCertificates[0].VerifyHostname("pbx.example.com") != nil {
		t.Fatalf("HTTPS health: %d %v", res.StatusCode, res.TLS)
	}
	if res.Header.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS without NEOPBX_HSTS")
	}
	if _, err := tls.Dial("tcp", httpsAddr, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS11, MinVersion: tls.VersionTLS10}); err == nil {
		t.Error("TLS 1.1 was taken")
	}

	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/users?x=1", base+1), nil)
	req.Host = "pbx.example.com"
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if want := fmt.Sprintf("https://pbx.example.com:%d/users?x=1", base); res.StatusCode != 301 || res.Header.Get("Location") != want {
		t.Errorf("redirect: %d %q, want %q", res.StatusCode, res.Header.Get("Location"), want)
	}
	if res, err := http.Get("http://" + addr + "/api/health"); err != nil || res.StatusCode != 200 {
		t.Errorf("the plain port: %v %v", res, err)
	} else {
		res.Body.Close()
	}

	// The shell imports a certificate; SIGHUP makes the server use it.
	before := servedFingerprint(t, httpsAddr)
	certFile, keyFile, b := writePair(t, t.TempDir(), "pbx.example.com")
	var out, errOut bytes.Buffer
	if code := run([]string{"cert", "import", "--cert", certFile, "--key", keyFile}, &out, &errOut); code != 0 {
		t.Fatalf("cert import: %d %s", code, errOut.String())
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for servedFingerprint(t, httpsAddr) != b.Info.Fingerprint {
		if time.Now().After(deadline) {
			t.Fatalf("still serving %s after the import and SIGHUP", before)
		}
		time.Sleep(50 * time.Millisecond)
	}
	close(stop)
	if code := waitExit(t, exit); code != exitOK {
		t.Errorf("exit %d", code)
	}
	if fi, err := os.Stat(filepath.Join(dir, certs.Dir, "uploaded", certs.KeyFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the imported key: %v %v", fi, err)
	}
}

// "cert check" refuses what does not fit and changes nothing; "cert
// status" lists the sources.
func TestCertCommand(t *testing.T) {
	isolate(t)
	startFromMigrated(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"migrate"}, &out, &errOut); code != 0 {
		t.Fatal(errOut.String())
	}
	dir := t.TempDir()
	certFile, _, _ := writePair(t, dir, "pbx.example.com")
	_, otherKey, _ := writePair(t, t.TempDir(), "pbx.example.com")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"cert", "check", "--cert", certFile, "--key", otherKey}, &out, &errOut); code != exitFailed || !strings.Contains(errOut.String(), "key_mismatch") {
		t.Errorf("a key of another certificate: %d %q", code, errOut.String())
	}
	out.Reset()
	if code := run([]string{"cert", "check", "--cert", certFile, "--key", filepath.Join(dir, "key.pem"), "--host", "pbx.example.net"}, &out, &errOut); code != exitFailed {
		t.Errorf("another host: %d", code)
	}
	out.Reset()
	if code := run([]string{"cert", "check", "--cert", certFile, "--key", filepath.Join(dir, "key.pem")}, &out, &errOut); code != exitOK || !strings.Contains(out.String(), "pbx.example.com") {
		t.Errorf("check: %d %q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"cert", "status"}, &out, &errOut); code != exitOK || !strings.Contains(out.String(), "uploaded: none") {
		t.Errorf("status: %d %q", code, out.String())
	}
	if code := run([]string{"cert"}, io.Discard, io.Discard); code != exitUsage {
		t.Errorf("no action: %d", code)
	}
}
