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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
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
// server, whichever certificate it has: from a public authority, which most
// have in a list of their own and the others are given (#2987); from the server's own authority; and one that signed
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
			} else {
				trust.Authorities = []*x509.Certificate{public.cert}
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
				// What the phone comes with: the public authorities, or a list
				// without the one of this certificate
				list := x509.NewCertPool()
				alone := checksGivenOnly(env.svc.Catalog.Model(m.model))
				if !alone {
					list.AddCert(public.cert)
				}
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
				if m.checksAtFirst && (!trust.Public || alone) {
					if _, err := get(list, true, m.files[0]); err == nil {
						t.Errorf("%s: a phone fresh from its maker took the server", m.model)
					}
					// Loaded by hand
					first = x509.NewCertPool()
					first.AddCert(trust.Authorities[0])
				}
				body := fetch(first, m.checksAtFirst || trust.Public && !alone)
				var given []string
				if m.authority != nil {
					inline, at := m.authority(t, body)
					if given = inline; at != "" {
						file, err := get(first, m.checksAtFirst || trust.Public && !alone, at[strings.LastIndex(at, "/")+1:])
						if err != nil {
							t.Fatalf("%s: %v", m.model, err)
						}
						given = pemsIn(file)
					}
				}
				if want := !trust.Public && !m.unchecked || alone; (len(given) > 0) != want {
					t.Errorf("%s: the files hand over %d authorities, want some: %v", m.model, len(given), want)
				}
				for _, g := range given {
					der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(g), ""))
					must(t, err)
					c, err := x509.ParseCertificate(der)
					must(t, err)
					list.AddCert(c)
				}
				// From now on the phone checks with what it has. Some makers'
				// checks go on with the file after the authority
				if checksOnceGiven(env.svc.Catalog.Model(m.model)) {
					off := body
					if body = fetch(list, true); body == off {
						t.Errorf("%s: the check does not go on", m.model)
					}
				}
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

// phoneBook tells the certificate manager about the phones, as the console
// does.
type phoneBook struct{ svc *Service }

func (p phoneBook) Lacking(ctx context.Context, next certs.Trust) (int, error) {
	phones, _, err := p.svc.Lacking(ctx, next)
	return len(phones), err
}

func (p phoneBook) Hosts(ctx context.Context) ([]string, error) { return p.svc.Hosts(ctx) }

// The server moves from its own certificate to one of a public authority and
// back, with phones of seven makers registered over TLS. It changes after the
// last of them fetched what checks the next one, and every phone, checking
// with what its files gave it alone, fetches and registers before, between and
// after (#2986).
func TestPhonesStayThroughAChangeOfTheCertificate(t *testing.T) {
	t.Parallel()
	public := newTestCA(t, "Public authority stand-in")
	models := []string{"yealink-t54w", "snom-d385", "snom-c620", "grandstream-grp2614", "mitel-6930", "audiocodes-445hd", "cisco-ata192"}
	alice := calls.Extension{ID: "alice", Number: "201", Name: "Alice Example"}
	for i := range models {
		alice.Devices = append(alice.Devices, calls.Device{ID: fmt.Sprintf("a%d", i+1), SRTP: true, Offline: true})
	}
	var m *certs.Manager
	set := certs.Settings{Source: certs.SourceSelfSigned, ACMEDirectory: certs.LetsEncryptURL, ACMEChallenge: certs.ChallengeAuto, SIPTLS: true}
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{alice, {ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}}},
		Certificate: func(asterisk, _ string) (_, _ []byte, err error) {
			set.PublicHost = asterisk
			if m, err = certs.NewManager(certs.Options{DataDir: t.TempDir(), Roots: public.pool, WaitForPhones: true,
				Load: func(context.Context) (certs.Settings, error) { return set, nil }}); err != nil {
				return nil, nil, err
			}
			if err := m.Load(context.Background()); err != nil {
				return nil, nil, err
			}
			b, _ := m.Active()
			return b.CertPEM, b.KeyPEM, nil
		},
	})
	ctx := pbx.Context()
	env := newTestEnv(t)
	env.svc.Now, env.svc.Guard.Now = time.Now, time.Now
	env.svc.Trust, env.set.OwnHTTPS = m.Trust, true
	m.SetPhones(phoneBook{env.svc})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /provisioning/{id}/{token}/{file}", func(w http.ResponseWriter, r *http.Request) {
		req := RequestOf(r, "192.0.2.10", r.TLS != nil)
		req.Proxied = false
		env.svc.ServePhone(w, r, req)
	})
	srv := httptest.NewUnstartedServer(mux)
	// httptest adds a certificate of its own to this one
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return certs.ServerTLSConfig(m), nil
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	must(t, err)
	env.set.BaseURL, env.set.SIPHost, env.set.Transport = "https://127.0.0.1:"+port, pbx.Asterisk.IP, TransportTLS
	own, err := certs.SelfSigned("phone.example", time.Now())
	must(t, err)

	type desk struct {
		checkingPhone
		id    string
		has   []*x509.Certificate
		phone *phonefarm.Phone
	}
	pool := func(d *desk) *x509.CertPool {
		p := x509.NewCertPool()
		if !checksGivenOnly(env.svc.Catalog.Model(d.model)) {
			p.AddCert(public.cert)
		}
		for _, c := range d.has {
			p.AddCert(c)
		}
		return p
	}
	// fetch gets a phone's files and what they lead to. It then has that and
	// nothing it was given before.
	fetch := func(d *desk, check bool) string {
		t.Helper()
		folder, err := env.svc.FolderURL(env.set, env.reload(d.id))
		must(t, err)
		get := func(file string) string {
			t.Helper()
			client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
				TLSClientConfig: &tls.Config{RootCAs: pool(d), InsecureSkipVerify: !check, MinVersion: tls.VersionTLS12}}}
			req, _ := http.NewRequest(http.MethodGet, folder+file, nil)
			req.Header.Set("User-Agent", d.ua)
			res, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s: %v", d.model, err)
			}
			defer res.Body.Close()
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s: %s: HTTP %d", d.model, file, res.StatusCode)
			}
			return strings.TrimSuffix(string(body), "\n") + "\n"
		}
		var body strings.Builder
		for _, f := range d.files {
			body.WriteString(get(f))
		}
		texts, _ := d.authority(t, body.String())
		var names []string
		for _, n := range authorityAddress.FindAllString(body.String(), -1) {
			if !slices.Contains(names, n) {
				names = append(names, n)
				texts = append(texts, pemsIn(get(n))...)
			}
		}
		d.has = nil
		for _, g := range texts {
			der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(g), ""))
			must(t, err)
			c, err := x509.ParseCertificate(der)
			must(t, err)
			d.has = append(d.has, c)
		}
		return body.String()
	}
	register := func(d *desk, roots *x509.CertPool, body string) error {
		t.Helper()
		if d.phone != nil {
			d.phone.Close()
			d.phone = nil
		}
		user, password, registrar := d.login(t, body)
		p, err := phonefarm.NewPhone(phonefarm.Config{User: user, Password: password, Registrar: registrar, Transport: phonefarm.TLS, Media: phonefarm.SDESSRTP,
			IP: pbx.Sandbox.IP, Tone: phonefarm.Tones[0], DisplayName: "Alice Example",
			TLSConfig: &tls.Config{Certificates: []tls.Certificate{own.TLS}, RootCAs: roots, MinVersion: tls.VersionTLS12}})
		must(t, err)
		try, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := p.Register(try); err != nil {
			p.Close()
			return err
		}
		d.phone = p
		return nil
	}

	var desks []*desk
	for i, model := range models {
		d := &desk{checkingPhone: checkingPhones[slices.IndexFunc(checkingPhones, func(c checkingPhone) bool { return c.model == model })]}
		device := fmt.Sprintf("a%d", i+1)
		env.store.AddDevice(Device{ID: device, DepartmentID: 1, Username: "dev-" + device, Password: pbx.DevicePassword(device), Name: "Alice Example", Extension: "201",
			Enabled: true, Codecs: []string{CodecPCMU, CodecPCMA}, Transport: TransportTLS, SRTP: SRTPRequired})
		d.id = env.phone(d.mac, d.model, device).ID
		if d.checksAtFirst {
			d.has = m.Trust().Authorities // loaded by hand
		}
		if err := register(d, nil, fetch(d, d.checksAtFirst)); err == nil {
			t.Errorf("%s: the phone does not check the server", d.model)
		}
		must(t, register(d, pool(d), fetch(d, true)))
		desks = append(desks, d)
	}
	t.Cleanup(func() {
		for _, d := range desks {
			if d.phone != nil {
				d.phone.Close()
			}
		}
	})

	// change goes to the certificate of a source: phone after phone fetches,
	// and Asterisk gets it once the server uses it
	change := func(to certs.Source, lacks func(d *desk) bool) {
		t.Helper()
		before, from := m.Active()
		set.Source = to
		m.Refresh(ctx)
		old := map[string]*x509.CertPool{}
		for _, d := range desks {
			if _, src := m.Active(); src != from {
				t.Fatalf("the certificate changed before the %s had its authority", d.model)
			}
			old[d.model] = pool(d)
			must(t, register(d, pool(d), fetch(d, true)))
			m.Refresh(ctx)
		}
		b, src := m.Active()
		if src != to || b.Info.Fingerprint == before.Info.Fingerprint {
			t.Fatalf("every phone is ready, and the %s certificate is in use", src)
		}
		must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/etc", Files: map[string][]byte{
			strings.TrimPrefix(calls.TLSCertPath, "/etc/"): b.CertPEM, strings.TrimPrefix(calls.TLSKeyPath, "/etc/"): b.KeyPEM}}))
		// The server writes the certificate's SHA-256 there, which makes the
		// reload read the file again
		_, _, err := pbx.Asterisk.Exec(ctx, "sh", "-c", `echo "; $1" >> `+sandbox.ConfigDir+"/pjsip.conf", "_", b.Info.Fingerprint)
		must(t, err)
		_, err = pbx.Asterisk.CLI(ctx, "module reload res_pjsip.so")
		must(t, err)
		served := func() string {
			conn, err := tls.Dial("tcp", net.JoinHostPort(pbx.Asterisk.IP, "5061"), &tls.Config{InsecureSkipVerify: true})
			if err != nil {
				return ""
			}
			defer conn.Close()
			return certs.Fingerprint(conn.ConnectionState().PeerCertificates[0])
		}
		for end := time.Now().Add(20 * time.Second); served() != b.Info.Fingerprint; time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("Asterisk did not take the new certificate")
			}
		}
		for _, d := range desks {
			body := fetch(d, true)
			if lacks(d) {
				// What it had before would not have been enough
				if err := register(d, old[d.model], body); err == nil {
					t.Errorf("%s: the phone took the next certificate without its authority", d.model)
				}
			}
			if err := register(d, pool(d), body); err != nil {
				t.Errorf("%s: after the change: %v", d.model, err)
			}
		}
	}
	leaf, key := public.server(t, pbx.Asterisk.IP)
	if _, err := m.SaveUploaded(ctx, leaf, key); err != nil {
		t.Fatal(err)
	}
	change(certs.SourceUploaded, func(d *desk) bool { return checksGivenOnly(env.svc.Catalog.Model(d.model)) })
	(&e2e{t: t, pbx: pbx}).callBob(desks[0].phone)
	change(certs.SourceSelfSigned, func(*desk) bool { return true })
	(&e2e{t: t, pbx: pbx}).callBob(desks[1].phone)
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
