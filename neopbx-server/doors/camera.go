package doors

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // The two formats a picture may have
	_ "image/png"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/httplogin"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The camera's picture. The server fetches it with the login the
// administrator saved and hands the picture on, never the address or the
// login. Only a picture gets through, so the setting is no way to read
// something else in the server's networks.

// Camera is where a door's picture comes from. Certificate is the SHA-256 of
// the only certificate it is asked with, "" for any.
type Camera struct{ URL, User, Password, Certificate string }

// Picture is one picture of a camera.
type Picture struct {
	// Type is image/jpeg or image/png.
	Type string
	Body []byte
}

const (
	// maxPicture is the largest picture taken from a camera.
	maxPicture = 2 << 20
	// maxSide is the longest side of one, in pixels.
	maxSide = 8192
	// pictureKeep is how long a picture answers everybody who asks: a
	// camera is asked at most once in this time, whoever looks.
	pictureKeep = 900 * time.Millisecond
	// failureKeep is the same after a camera did not answer.
	failureKeep = 3 * time.Second
	// cameraTimeout covers everything from the look-up to the last byte.
	cameraTimeout = 5 * time.Second
	// perPerson is how often one person gets a picture of a door in
	// perPersonIn: one a second on each of two devices, with room for a
	// late one.
	perPerson   = 6
	perPersonIn = 2 * time.Second
)

// cameras are the last pictures, and who asked lately.
type cameras struct {
	mu    sync.Mutex
	last  map[string]*shot
	asked map[string][]time.Time
	// allow replaces the check of the address, for a test's camera on the
	// loopback address.
	allow func(ip netip.Addr, plain bool) error
}

// shot is the newest picture of a door; mu is held while one is fetched,
// so the others wait for it instead of asking the camera too.
type shot struct {
	mu     sync.Mutex
	at     time.Time
	camera Camera
	pic    Picture
	err    error
	// told is what the database knows of the camera's certificate: whether
	// another one than the door's was shown. nil before the first picture.
	told *bool
}

// errCertificate: the camera shows another certificate than the door names.
var errCertificate = errors.New("the camera shows another certificate")

// fingerprint reads a certificate's SHA-256 as programs write it, with or
// without colons, "" for none.
func fingerprint(s string) (string, bool) {
	s = strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(s)))
	if s == "" {
		return "", true
	}
	raw, err := hex.DecodeString(s)
	return s, err == nil && len(raw) == sha256.Size
}

func fingerprintOf(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}

func validLogin(s string, user bool) bool {
	if len(s) > 128 || user && strings.Contains(s, ":") {
		return false
	}
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

func cameraHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// CheckCamera checks an address as far as it reads: http or https with a
// host, without a login in it (that has its own fields) and no address
// that is never a camera's. Where a name leads is checked at every fetch.
func CheckCamera(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ErrCameraInvalid
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && neverCamera(ip) {
		return ErrCameraInvalid
	}
	return nil
}

// neverCamera: the server itself, link-local addresses (a cloud's metadata
// service is one) and what is no single machine.
func neverCamera(ip netip.Addr) bool {
	if slices.ContainsFunc(ssrfguard.Embedded(ip), neverCamera) {
		return true
	}
	ip = ip.Unmap()
	return !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip == netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

var errAddress = errors.New("the address is not one a camera may have")

// checkAddress decides about the address a connection really goes to:
// plain http only inside the server's networks.
func (s *Store) checkAddress(ctx context.Context, ip netip.Addr, plain bool) error {
	ip = ip.Unmap()
	if neverCamera(ip) {
		return errAddress
	}
	if own, err := net.InterfaceAddrs(); err == nil {
		for _, a := range own {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap() == ip {
				return errAddress
			}
		}
	}
	if plain && !s.inside(ctx, ip) {
		return errors.New("a camera outside the server's networks needs https")
	}
	return nil
}

// inside reports whether an address is private or in one of the networks
// the settings name as local.
func (s *Store) inside(ctx context.Context, ip netip.Addr) bool {
	if ip.IsPrivate() {
		return true
	}
	s.mu.Lock()
	networks := s.networks
	s.mu.Unlock()
	if networks == nil {
		return false
	}
	for _, n := range networks(ctx) {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

// Picture is the door's picture for a person: the one of the last second,
// or a new one from the camera. The caller has checked that the person is
// on a call with the door.
func (s *Store) Picture(ctx context.Context, door, person string) (Picture, error) {
	d, ok := s.get(door)
	if !ok || d.camera.URL == "" {
		return Picture{}, ErrNotDoor
	}
	if !d.People[person] {
		return Picture{}, ErrNotDoor
	}
	c := &s.cameras
	now := s.now()
	c.mu.Lock()
	if c.last == nil {
		c.last, c.asked = map[string]*shot{}, map[string][]time.Time{}
	}
	for k, at := range c.asked {
		if len(at) == 0 || now.Sub(at[len(at)-1]) > time.Minute {
			delete(c.asked, k)
		}
	}
	key := door + " " + person
	at := c.asked[key]
	for len(at) > 0 && now.Sub(at[0]) >= perPersonIn {
		at = at[1:]
	}
	if len(at) >= perPerson {
		c.asked[key] = at
		c.mu.Unlock()
		return Picture{}, ErrTooManyPictures
	}
	c.asked[key] = append(at, now)
	last := c.last[door]
	if last == nil {
		last = &shot{}
		c.last[door] = last
	}
	c.mu.Unlock()

	last.mu.Lock()
	defer last.mu.Unlock()
	keep := pictureKeep
	if last.err != nil {
		keep = failureKeep
	}
	if last.camera == d.camera && !last.at.IsZero() && s.now().Sub(last.at) < keep {
		return last.pic, last.err
	}
	// Whoever asked first may hang up; the picture is for the others too
	fetch, cancel := context.WithTimeout(context.WithoutCancel(ctx), cameraTimeout)
	defer cancel()
	pic, err := s.fetch(fetch, d.camera)
	if d.camera.Certificate != "" && (err == nil || errors.Is(err, errCertificate)) {
		s.noteCertificate(context.WithoutCancel(ctx), door, d.camera, last, err != nil)
	}
	if err != nil {
		logging.Logf("doors", "WARN: no picture from the camera of door %s: %v", door, err)
		err = ErrCameraFailed
	}
	last.at, last.camera, last.pic, last.err = s.now(), d.camera, pic, err
	return pic, err
}

// noteCertificate writes down that the camera shows another certificate than
// the door's, or the right one again, for the page that sets the door up. last
// is held.
func (s *Store) noteCertificate(ctx context.Context, door string, cam Camera, last *shot, changed bool) {
	if last.told != nil && *last.told == changed && last.camera == cam {
		return
	}
	var at any
	if changed {
		at = store.TimeValue(s.now())
	}
	id, _ := strconv.ParseInt(door, 10, 64)
	// Only for the certificate that was looked for: it may have been replaced
	if _, err := s.db.Exec(ctx, `UPDATE doors SET camera_changed_at = ? WHERE extension_id = ? AND camera_certificate = ? AND (camera_changed_at IS NULL) = ?`,
		at, id, cam.Certificate, changed); err != nil {
		logging.Logf("doors", "WARN: the certificate of the camera of door %s: %v", door, err)
		return
	}
	last.told = &changed
}

// CameraCertificate is the SHA-256 of the certificate a camera shows now. It
// asks the camera nothing: neither the address's path nor a login goes there.
func (s *Store) CameraCertificate(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || CheckCamera(raw) != nil && s.cameras.allow == nil {
		return "", ErrCameraInvalid
	}
	if u.Scheme != "https" {
		return "", ErrCameraCertificate
	}
	ctx, cancel := context.WithTimeout(ctx, cameraTimeout)
	defer cancel()
	// Any certificate: whoever sets the door up compares it
	config := &tls.Config{ServerName: u.Hostname(), InsecureSkipVerify: true} //nolint:gosec // see above
	conn, err := (&tls.Dialer{NetDialer: s.dialer(ctx, false), Config: config}).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), cmp.Or(u.Port(), "443")))
	if err != nil {
		logging.Logf("doors", "WARN: no certificate from the camera at %s: %v", u.Host, err)
		return "", ErrNoCertificate
	}
	defer conn.Close()
	return fingerprintOf(conn.(*tls.Conn).ConnectionState().PeerCertificates[0]), nil
}

// dialer connects only to addresses a camera may have.
func (s *Store) dialer(ctx context.Context, plain bool) *net.Dialer {
	allow := s.cameras.allow
	if allow == nil {
		allow = func(ip netip.Addr, plain bool) error { return s.checkAddress(ctx, ip, plain) }
	}
	return &net.Dialer{Timeout: 3 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		// The address the connection goes to, after any look-up, so a name
		// that leads elsewhere a moment later gains nothing
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return errAddress
		}
		return allow(ap.Addr(), plain)
	}}
}

func (s *Store) fetch(ctx context.Context, cam Camera) (Picture, error) {
	u, err := url.Parse(cam.URL)
	if err != nil || CheckCamera(cam.URL) != nil && s.cameras.allow == nil {
		return Picture{}, errAddress
	}
	transport := &http.Transport{DialContext: s.dialer(ctx, u.Scheme == "http").DialContext, TLSHandshakeTimeout: 3 * time.Second, DisableKeepAlives: true,
		MaxResponseHeaderBytes: 32 << 10}
	if cam.Certificate != "" {
		if u.Scheme != "https" {
			return Picture{}, errCertificate
		}
		// The handshake ends here with another one: the request, with the
		// login, has not gone out then
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, //nolint:gosec // the certificate itself is compared
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 || fingerprintOf(cs.PeerCertificates[0]) != cam.Certificate {
					return errCertificate
				}
				return nil
			}}
	} else if ip, err := netip.ParseAddr(u.Hostname()); err == nil && s.inside(ctx, ip.Unmap()) {
		// No authority signs for a private address, and plain http is
		// allowed there too
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // see above
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("the camera sends the request on to another address")
	}}
	res, err := ask(ctx, client, cam, "")
	if err != nil {
		return Picture{}, err
	}
	if res.StatusCode == http.StatusUnauthorized && cam.User != "" {
		login, err := httplogin.Answer(res.Header.Values("WWW-Authenticate"), http.MethodGet, u.RequestURI(), cam.User, cam.Password)
		res.Body.Close()
		if err != nil {
			return Picture{}, err
		}
		if res, err = ask(ctx, client, cam, login); err != nil {
			return Picture{}, err
		}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Picture{}, fmt.Errorf("the camera answers %d", res.StatusCode)
	}
	return readPicture(res)
}

func ask(ctx context.Context, client *http.Client, cam Camera, login string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cam.URL, nil)
	if err != nil {
		return nil, errAddress
	}
	req.Header.Set("Accept", "image/jpeg, image/png, multipart/x-mixed-replace")
	if login != "" {
		req.Header.Set("Authorization", login)
	}
	res, err := client.Do(req)
	var ue *url.Error
	if errors.As(err, &ue) {
		// Its text names the address, whose query may hold a token
		err = ue.Err
	}
	return res, err
}

// readPicture reads the picture, or the first one of an MJPEG stream.
func readPicture(res *http.Response) (Picture, error) {
	body := io.Reader(res.Body)
	if kind, params, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err == nil && strings.HasPrefix(kind, "multipart/") {
		// Some cameras write the dashes into the parameter too
		part, err := multipart.NewReader(io.LimitReader(body, 2*maxPicture), strings.TrimPrefix(params["boundary"], "--")).NextPart()
		if err != nil {
			return Picture{}, errors.New("the camera's stream holds no picture")
		}
		body = part
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxPicture+1))
	if err != nil {
		return Picture{}, errors.New("the camera broke off")
	}
	if len(raw) > maxPicture {
		return Picture{}, errors.New("the picture is larger than 2 MB")
	}
	size, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || size.Width < 1 || size.Height < 1 || size.Width > maxSide || size.Height > maxSide {
		return Picture{}, errors.New("the camera's answer is no JPEG or PNG picture")
	}
	return Picture{Type: "image/" + format, Body: raw}, nil
}

// AllowCamerasAnywhereForTest lets a test's camera stand on the loopback
// address.
func (s *Store) AllowCamerasAnywhereForTest() {
	s.cameras.allow = func(netip.Addr, bool) error { return nil }
}
