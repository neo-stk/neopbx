// Command updateproof plays GitHub and a phone system's phone socket for the proof of #3228. Not for main.
//
//	updateproof keys DIR                       a CA, a certificate, a test release key
//	updateproof sign DIR PACKAGES VERSION      manifest.json and its signature
//	updateproof serve DIR PACKAGES VERSION     https on 443
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func write(path, kind string, der []byte) {
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
		log.Fatal(err)
	}
}

func keys(dir string) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(dir, "release-key.pub"), "PUBLIC KEY", must(x509.MarshalPKIXPublicKey(pub)))
	write(filepath.Join(dir, "release-key.pem"), "PRIVATE KEY", must(x509.MarshalPKCS8PrivateKey(priv)))
	caKey := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "NeoPBX update proof"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(72 * time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER := must(x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey))
	write(filepath.Join(dir, "ca.crt"), "CERTIFICATE", caDER)
	key := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "pbx.fernhill.test"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"api.github.com", "objects.githubusercontent.com", "pbx.fernhill.test"}}
	write(filepath.Join(dir, "tls.crt"), "CERTIFICATE", must(x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)))
	write(filepath.Join(dir, "tls.key"), "EC PRIVATE KEY", must(x509.MarshalECPrivateKey(key)))
}

func sign(dir, packages, version string) {
	type file struct {
		Name string `json:"name"`
		OS   string `json:"os"`
		Arch string `json:"arch"`
		Size int    `json:"size_bytes"`
		Sum  string `json:"sha256"`
	}
	var files []file
	for _, p := range must(filepath.Glob(filepath.Join(packages, "neopbx-desktop-"+version+"-*"))) {
		m := regexp.MustCompile(`-(windows|linux)-([a-z0-9_]+)\.`).FindStringSubmatch(p)
		if m == nil {
			continue
		}
		data := must(os.ReadFile(p))
		sum := sha256.Sum256(data)
		files = append(files, file{filepath.Base(p), m[1], m[2], len(data), hex.EncodeToString(sum[:])})
	}
	manifest := must(json.Marshal(map[string]any{"schema_version": 1, "product": "neopbx-desktop", "version": version,
		"commit": strings.Repeat("a", 40), "created_at": time.Now().UTC().Format(time.RFC3339), "prerelease": false, "files": files}))
	block, _ := pem.Decode(must(os.ReadFile(filepath.Join(dir, "release-key.pem"))))
	key := must(x509.ParsePKCS8PrivateKey(block.Bytes)).(ed25519.PrivateKey)
	for name, data := range map[string][]byte{"manifest.json": manifest, "manifest.json.sig": ed25519.Sign(key, manifest)} {
		if err := os.WriteFile(filepath.Join(packages, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func say(format string, a ...any) {
	fmt.Printf("%s %s\n", time.Now().UTC().Format("15:04:05.000"), fmt.Sprintf(format, a...))
}

// phone answers a phone's REGISTER and says when; nothing else.
func phone(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}, InsecureSkipVerify: true})
	if err != nil {
		say("PHONE refused %v", err)
		return
	}
	say("PHONE socket open")
	defer say("PHONE socket closed")
	header := func(msg, name string) string {
		m := regexp.MustCompile(`(?mi)^` + name + `:[ \t]*(.*?)\r?$`).FindStringSubmatch(msg)
		if m == nil {
			return ""
		}
		return m[1]
	}
	for {
		_, data, err := c.Read(context.Background())
		if err != nil {
			return
		}
		msg := string(data)
		method, _, _ := strings.Cut(msg, " ")
		if strings.HasPrefix(method, "SIP/") || strings.TrimSpace(msg) == "" || method == "ACK" {
			continue
		}
		contact, expires := header(msg, "Contact"), header(msg, "Expires")
		gone := expires == "0" || strings.Contains(contact, "expires=0")
		answer := "SIP/2.0 200 OK\r\nVia: " + header(msg, "Via") + "\r\nFrom: " + header(msg, "From") + "\r\nTo: " + header(msg, "To") +
			";tag=proof\r\nCall-ID: " + header(msg, "Call-ID") + "\r\nCSeq: " + header(msg, "CSeq") + "\r\n"
		if method == "REGISTER" && !gone {
			if expires == "" {
				expires = "600"
			}
			answer += "Contact: " + contact + "\r\nExpires: " + expires + "\r\n"
		}
		if err := c.Write(context.Background(), websocket.MessageText, []byte(answer+"Content-Length: 0\r\n\r\n")); err != nil {
			return
		}
		switch {
		case method == "REGISTER" && gone:
			say("PHONE signed out")
		case method == "REGISTER":
			say("PHONE registered %s", header(msg, "User-Agent"))
		default:
			say("PHONE %s", method)
		}
	}
}

func backendURL() string {
	if u := os.Getenv("BACKEND"); u != "" {
		return u
	}
	return "http://127.0.0.1:3399"
}

func serve(dir, packages, version string) {
	const at = "https://objects.githubusercontent.com/"
	backend := must(url.Parse(backendURL()))
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(backend)
		r.Out.Host = r.In.Host
		r.Out.Header.Set("X-Forwarded-Proto", "https")
	}}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "api.github.com":
			say("GITHUB asked for the list")
			assets := []map[string]string{}
			for _, e := range must(os.ReadDir(packages)) {
				if strings.HasPrefix(e.Name(), "manifest.json") || strings.Contains(e.Name(), "-"+version+"-") {
					assets = append(assets, map[string]string{"name": e.Name(), "browser_download_url": at + e.Name()})
				}
			}
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"tag_name": "desktop-v" + version, "draft": false,
				"prerelease": false, "body": "", "assets": assets}})
		case "objects.githubusercontent.com":
			say("GITHUB sent %s", r.URL.Path)
			http.ServeFile(w, r, filepath.Join(packages, filepath.Base(r.URL.Path)))
		default:
			if r.URL.Path == "/ws/sip" && os.Getenv("REAL_PHONE") == "" {
				phone(w, r)
				return
			}
			if r.URL.Path == "/ws/sip" {
				say("PHONE socket open")
				defer say("PHONE socket closed")
			}
			proxy.ServeHTTP(w, r)
		}
	})
	s := &http.Server{Addr: os.Getenv("LISTEN"), Handler: h, TLSConfig: &tls.Config{NextProtos: []string{"http/1.1"}}}
	say("serving")
	log.Fatal(s.ListenAndServeTLS(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")))
}

func main() {
	a := os.Args[1:]
	switch a[0] {
	case "keys":
		keys(a[1])
	case "sign":
		sign(a[1], a[2], a[3])
	case "serve":
		serve(a[1], a[2], a[3])
	}
}
