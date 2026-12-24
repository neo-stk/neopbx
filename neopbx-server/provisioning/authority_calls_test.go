//go:build calls

package provisioning

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// checkingPhone is a phone of a maker as its documents describe it: what it
// fetches, and where its files hold the login and the authority.
type checkingPhone struct {
	model, mac, ua string
	files          []string
	// checksAtFirst: it checks the server before it has any file, so a
	// person has to load the authority before its first fetch.
	checksAtFirst bool
	login         func(t *testing.T, body string) (user, password, registrar string)
	// authority finds the authorities in the files, or the address or file
	// name the phone loads them from. unchecked: its files turn the check
	// off instead.
	authority func(t *testing.T, body string) (inline []string, at string)
	unchecked bool
}

// pemsIn finds the certificates in a text, as base64.
func pemsIn(body string) (out []string) {
	for {
		_, rest, ok := strings.Cut(body, "-----BEGIN CERTIFICATE-----")
		if !ok {
			return out
		}
		var text string
		text, body, _ = strings.Cut(rest, "-----END CERTIFICATE-----")
		out = append(out, text)
	}
}

func setting(name string) func(*testing.T, string) ([]string, string) {
	return func(_ *testing.T, body string) ([]string, string) {
		if v := settingValues(body, name); len(v) > 0 {
			return nil, v[0]
		}
		return nil, ""
	}
}

var checkingPhones = []checkingPhone{
	{model: "yealink-t54w", mac: "001565aabb01", ua: "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01", files: []string{"y000000000096.cfg", "001565aabb01.cfg"}, checksAtFirst: true,
		login: func(t *testing.T, body string) (string, string, string) {
			v := func(n string) string { return settingValues(body, "account.1."+n)[0] }
			return v("auth_name"), v("password"), net.JoinHostPort(v("sip_server.1.address"), v("sip_server.1.port"))
		}, authority: setting("static.trusted_certificates.url")},
	{model: "snom-d385", mac: "000413aabb01", ua: snomUAStr, files: []string{"snom-000413AABB01.xml"}, checksAtFirst: true,
		login: func(t *testing.T, body string) (string, string, string) {
			s := parseSnom(t, []byte(body))
			host, _, _ := strings.Cut(s.settings("user_outbound")[0], ";")
			return s.settings("user_name")[0], s.settings("user_pass")[0], host
		}, authority: func(t *testing.T, body string) ([]string, string) {
			return parseSnom(t, []byte(body)).Certificates, ""
		}},
	{model: "snom-c620", mac: "000413aabb06", ua: "snomC620/1.0.5.17 (MAC=000413AABB06)", files: []string{"snom-000413AABB06.xml"},
		login: vtechLogin, authority: setting("file.certificate.1.url")},
	{model: "grandstream-grp2614", mac: "00005e005302", ua: "Grandstream GRP2614 1.0.15.23", files: []string{"cfg00005e005302.xml"},
		login: func(t *testing.T, body string) (string, string, string) {
			_, p := grandstreamParameters(t, []byte(body))
			return one(t, p, "account.1.sip.userid"), one(t, p, "account.1.sip.subscriber.password"), one(t, p, "account.1.sip.server.1.address")
		}, authority: func(_ *testing.T, body string) ([]string, string) { return pemsIn(body), "" }},
	{model: "grandstream-gxp1630", mac: "00005e005303", ua: "Grandstream GXP1630 1.0.9.1", files: []string{"cfg00005e005303.xml"},
		login: numberedLogin, authority: func(_ *testing.T, body string) ([]string, string) { return pemsIn(body), "" }},
	{model: "grandstream-gxp2130", mac: "00005e005304", ua: "Grandstream GXP2130 1.0.11.106", files: []string{"cfg00005e005304.xml"}, unchecked: true,
		login: func(t *testing.T, body string) (string, string, string) {
			_, p := grandstreamParameters(t, []byte(body))
			return one(t, p, "account.1.sip.userid"), one(t, p, "account.1.sip.subscriber.password"), one(t, p, "account.1.sip.server.1.address")
		}},
	{model: "mitel-6930", mac: "00005e0053b0", ua: mitelTestAgent, files: []string{"startup.cfg", "6930.cfg", "00005E0053B0.cfg"}, checksAtFirst: true,
		login: func(t *testing.T, body string) (string, string, string) {
			v := func(n string) string { return settingValues(body, "sip line1 "+n)[0] }
			return v("auth name"), v("password"), net.JoinHostPort(v("registrar ip"), v("registrar port"))
		}, authority: setting("sips trusted certificates")},
	{model: "audiocodes-445hd", mac: "00005e0053c0", ua: audiocodesTestAgent, files: []string{"00005e0053c0.cfg"}, checksAtFirst: true,
		login: func(t *testing.T, body string) (string, string, string) {
			p, _ := audiocodesParameters(t, []byte(body))
			return one(t, p, "voip/line/0/auth_name"), one(t, p, "voip/line/0/auth_password"),
				net.JoinHostPort(one(t, p, "voip/signalling/sip/proxy_address"), one(t, p, "voip/signalling/sip/proxy_port"))
		}, authority: setting("security/ca_certificate/0/uri")},
	{model: "panasonic-hdv230", mac: "00005e0053e5", ua: panasonicTestAgent, files: []string{"Config00005e0053e5.cfg"},
		login: func(t *testing.T, body string) (string, string, string) {
			p, _ := panasonicParameters(t, []byte(body))
			return one(t, p, "SIP_AUTHID_1"), one(t, p, "SIP_PASS_1"), net.JoinHostPort(one(t, p, "SIP_RGSTR_ADDR_1"), one(t, p, "SIP_RGSTR_PORT_1"))
		}, authority: setting("SIP_TLS_ROOT_CERT_PATH")},
	{model: "cisco-ata192", mac: "00005e0053f0", ua: "Cisco/ATA192-MPP-11-1-0MPP-16(FCH2118DGQP)", files: []string{"cisco-00005e0053f0.xml"}, checksAtFirst: true,
		login: func(t *testing.T, body string) (string, string, string) {
			s, _ := ciscoParameters(t, []byte(body))
			return one(t, s, "User_ID_1_"), one(t, s, "Password_1_"), one(t, s, "Proxy_1_")
		}, authority: func(t *testing.T, body string) ([]string, string) {
			s, _ := ciscoParameters(t, []byte(body))
			if v := s["Custom_CA_URL"]; len(v) > 0 {
				return nil, v[0]
			}
			return nil, ""
		}},
	{model: "auerswald-d210", mac: "00005e005304", ua: auerswaldTestAgent, files: []string{"auerswald-00005E005304.xml"},
		login: func(t *testing.T, body string) (string, string, string) {
			return settingValues(body, "username")[0], settingValues(body, "password")[0],
				net.JoinHostPort(settingValues(body, "registrar")[0], settingValues(body, "registrarPort")[0])
		}, authority: func(_ *testing.T, body string) ([]string, string) { return pemsIn(body), "" }},
	{model: "avaya-j179", mac: "00005e0053a2", ua: avayaTestAgent, files: []string{"00005e0053a2.txt"},
		login: func(t *testing.T, body string) (string, string, string) {
			s, _ := avayaScript(t, []byte(body))
			host, _, _ := strings.Cut(one(t, s, "SIP_CONTROLLER_LIST"), ";")
			return one(t, s, "FORCE_SIP_USERNAME"), one(t, s, "FORCE_SIP_PASSWORD"), host
		}, authority: func(t *testing.T, body string) ([]string, string) {
			s, _ := avayaScript(t, []byte(body))
			if v := s["TRUSTCERTS"]; len(v) > 0 {
				return nil, "/" + v[0]
			}
			return nil, ""
		}},
}

func vtechLogin(t *testing.T, body string) (string, string, string) {
	v := vtechValues(t, []byte(body))
	return one(t, v, "sip_account.1.authentication_name"), one(t, v, "sip_account.1.authentication_access_password"),
		net.JoinHostPort(one(t, v, "sip_account.1.primary_registration_server_address"), one(t, v, "sip_account.1.primary_registration_server_port"))
}

func numberedLogin(t *testing.T, body string) (string, string, string) {
	_, p := grandstreamParameters(t, []byte(body))
	return one(t, p, "P36"), one(t, p, "P34"), one(t, p, "P47")
}

// Phones of the makers the farm can play register over TLS and check the
// server, whichever certificate it has: from a public authority, which is in
// the phones' own list; from the server's own authority; and one that signed
// itself. What they check with comes from their own files, and without it
// they refuse the server (#110).
func TestPhonesCheckTheServerWithEachKindOfCertificate(t *testing.T) {
	t.Parallel()
	public := newTestCA(t, "Public authority stand-in")
	for _, kind := range []string{"public", "own authority", "self-signed"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			var bundle *certs.Bundle
			pbx := calls.Start(t, calls.Setup{
				Extensions: []calls.Extension{
					{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", SRTP: true, Offline: true}}},
					{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
				},
				Certificate: func(asterisk, _ string) (_, _ []byte, err error) {
					switch kind {
					case "public":
						bundle, err = certs.Parse(public.server(t, asterisk))
					case "own authority":
						bundle, err = certs.NewStore(t.TempDir()).SelfSigned(asterisk, time.Now())
					default:
						bundle, err = certs.SelfSigned(asterisk, time.Now())
					}
					if err != nil {
						return nil, nil, err
					}
					return bundle.CertPEM, bundle.KeyPEM, nil
				},
			})
			ctx := pbx.Context()
			trust := certs.Trust{Public: kind == "public", Leaf: bundle.TLS.Leaf}
			if !trust.Public {
				top, err := x509.ParseCertificate(bundle.TLS.Certificate[len(bundle.TLS.Certificate)-1])
				must(t, err)
				trust.Authorities = []*x509.Certificate{top}
			}

			env := newTestEnv(t)
			env.svc.Now, env.svc.Guard.Now = time.Now, time.Now
			env.svc.Trust, env.set.OwnHTTPS = func() certs.Trust { return trust }, true
			env.store.AddDevice(Device{ID: "a1", DepartmentID: 1, Username: "dev-a1", Password: pbx.DevicePassword("a1"), Name: "Alice Example", Extension: "201",
				Enabled: true, Codecs: []string{CodecPCMU, CodecPCMA}, Transport: TransportTLS, SRTP: SRTPRequired})
			mux := http.NewServeMux()
			mux.HandleFunc("GET /provisioning/{id}/{token}/{file}", func(w http.ResponseWriter, r *http.Request) {
				req := RequestOf(r, "192.0.2.10", r.TLS != nil)
				req.Proxied = false
				env.svc.ServePhone(w, r, req)
			})
			srv := httptest.NewUnstartedServer(mux)
			srv.TLS = &tls.Config{Certificates: []tls.Certificate{bundle.TLS}, MinVersion: tls.VersionTLS12}
			srv.StartTLS()
			t.Cleanup(srv.Close)
			env.set.BaseURL, env.set.SIPHost, env.set.Transport = srv.URL, pbx.Asterisk.IP, TransportTLS
			_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
			must(t, err)
			env.set.BaseURL = "https://127.0.0.1:" + port
			own, err := certs.SelfSigned("phone.example", time.Now())
			must(t, err)

			for i, m := range checkingPhones {
				ph := env.phone(m.mac, m.model, "a1")
				folder, err := env.svc.FolderURL(env.set, ph)
				must(t, err)
				// What the phone comes with: the public authorities
				list := x509.NewCertPool()
				list.AddCert(public.cert)
				get := func(pool *x509.CertPool, check bool, file string) (string, error) {
					client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
						TLSClientConfig: &tls.Config{RootCAs: pool, InsecureSkipVerify: !check, MinVersion: tls.VersionTLS12}}}
					req, _ := http.NewRequest(http.MethodGet, folder+file, nil)
					req.Header.Set("User-Agent", m.ua)
					res, err := client.Do(req)
					if err != nil {
						return "", err
					}
					defer res.Body.Close()
					body, _ := io.ReadAll(res.Body)
					if res.StatusCode != http.StatusOK {
						return "", fmt.Errorf("%s: HTTP %d (%s)", file, res.StatusCode, env.lastFetch().Reason)
					}
					return string(body), nil
				}
				fetch := func(pool *x509.CertPool, check bool) string {
					t.Helper()
					var all strings.Builder
					for _, f := range m.files {
						body, err := get(pool, check, f)
						if err != nil {
							t.Fatalf("%s: %v", m.model, err)
						}
						all.WriteString(strings.TrimSuffix(body, "\n") + "\n")
					}
					return all.String()
				}
				checks := !m.unchecked || trust.Public
				first := list
				if m.checksAtFirst && !trust.Public {
					if _, err := get(list, true, m.files[0]); err == nil {
						t.Errorf("%s: a phone fresh from its maker took the server", m.model)
					}
					// Loaded by hand
					first = x509.NewCertPool()
					first.AddCert(trust.Authorities[0])
				}
				body := fetch(first, m.checksAtFirst || trust.Public)
				var given []string
				if m.authority != nil {
					inline, at := m.authority(t, body)
					if given = inline; at != "" {
						file, err := get(first, m.checksAtFirst || trust.Public, at[strings.LastIndex(at, "/")+1:])
						if err != nil {
							t.Fatalf("%s: %v", m.model, err)
						}
						given = pemsIn(file)
					}
				}
				if want := !trust.Public && !m.unchecked; (len(given) > 0) != want {
					t.Errorf("%s: the files hand over %d authorities, want some: %v", m.model, len(given), want)
				}
				for _, g := range given {
					der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(g), ""))
					must(t, err)
					c, err := x509.ParseCertificate(der)
					must(t, err)
					list.AddCert(c)
				}
				// From now on the phone checks with what it has
				if again := fetch(list, checks); again != body {
					t.Errorf("%s: another file at the second fetch", m.model)
				}
				user, password, registrar := m.login(t, body)
				register := func(pool *x509.CertPool, check bool) (*phonefarm.Phone, error) {
					p, err := phonefarm.NewPhone(phonefarm.Config{User: user, Password: password, Registrar: registrar, Transport: phonefarm.TLS, Media: phonefarm.SDESSRTP,
						IP: pbx.Sandbox.IP, Tone: phonefarm.Tones[0], DisplayName: "Alice Example",
						TLSConfig: &tls.Config{Certificates: []tls.Certificate{own.TLS}, RootCAs: pool, InsecureSkipVerify: !check, MinVersion: tls.VersionTLS12}})
					must(t, err)
					try, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					if err := p.Register(try); err != nil {
						p.Close()
						return nil, err
					}
					return p, nil
				}
				phone, err := register(list, checks)
				if err != nil {
					t.Fatalf("%s did not register: %v", m.model, err)
				}
				if i == 0 {
					e := &e2e{t: t, pbx: pbx}
					e.callBob(phone)
					// The check is real: without what the files gave, no
					// registration
					none := x509.NewCertPool()
					if p, err := register(none, true); err == nil {
						p.Close()
						t.Error("a phone that trusts nobody registered")
					}
				}
				must(t, phone.Unregister(ctx))
				phone.Close()
				must(t, env.store.DeletePhone(ctx, ph.ID))
			}
		})
	}
}

// server makes a server certificate for an address, signed by the authority.
func (ca *testCA) server(t *testing.T, address string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "server"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IPAddresses: []net.IP{net.ParseIP(address), net.IPv4(127, 0, 0, 1)},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	must(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	must(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}
