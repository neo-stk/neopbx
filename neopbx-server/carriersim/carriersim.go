// Package carriersim starts and drives the carrier simulator: a second
// Asterisk that plays the phone network in NeoPBX's call tests.
//
// The simulator offers NeoPBX a registration trunk and an address-based
// trunk, answers outside numbers with a tone, lets them ring, be busy or
// fail with a chosen SIP code, has an emergency sink, and calls NeoPBX's
// numbers with caller IDs in the formats providers use. Tests can also
// register phones directly at it, as phones of the outside world. What it
// does is hand-written configuration in etc/ (the dialplan is fine here: it
// is a test tool); this package fills in a few values, starts it in the
// sandbox, places calls through its ARI and reads what it saw.
//
// The simulator runs on the sandbox's internal network like every other
// container of the call tests, and its dialplan sends calls only to
// NeoPBX's trunks and to its own phones. It is the only "outside" the call
// tests have: no test reaches a real provider or a real emergency service.
package carriersim

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"text/template"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

//go:embed etc/*.conf
var etc embed.FS

// RegistrationUser is the user NeoPBX's registration trunk registers as
// and sends in From.
const RegistrationUser = "neopbx-reg"

// EmergencyTone is the tone the emergency sink plays, in Hz: the last tone
// of the phone farm's table, which a test with fewer than eight phones
// gives to none of them.
var EmergencyTone = phonefarm.Tones[len(phonefarm.Tones)-1]

// The number plan of the simulated network. Every number is in the block
// reserved for made-up numbers, +49 30 23125 000 to 999 (decision P24,
// package examplenumbers), and lives only in the simulator. NeoPBX's own
// numbers in the call tests take the rest of 000 to 399.

// plan is the number n of the part of the block that starts at first and
// holds size numbers. It panics outside of it, so that one kind of number
// can never turn into another.
func plan(first, size, n int) string {
	if n < 0 || n >= size {
		panic(fmt.Sprintf("carriersim: no number %d in the %d from %03d", n, size, first))
	}
	return fmt.Sprintf("+493023125%03d", first+n)
}

// FailingNumber answers every call with the SIP code (400 to 699), which is
// also the number's last three digits.
func FailingNumber(code int) string { return plan(400, 300, code-400) }

// PhoneNumber is the number of the n-th phone registered at the simulator
// (n from 1 to 99).
func PhoneNumber(n int) string { return plan(700, 100, n) }

// AddressDID is one of NeoPBX's numbers that the simulator sends through
// the address-based trunk (n from 0 to 49).
func AddressDID(n int) string { return plan(800, 50, n) }

// RegistrationDID is one of NeoPBX's numbers that the simulator sends
// through the registration trunk (n from 0 to 49).
func RegistrationDID(n int) string { return plan(850, 50, n) }

// IsRegistrationDID reports whether number is one of the RegistrationDID
// numbers.
func IsRegistrationDID(number string) bool {
	return len(number) == len(RegistrationDID(0)) && number >= RegistrationDID(0) && number <= RegistrationDID(49)
}

// RingingNumber rings until the caller gives up (n from 0 to 9).
func RingingNumber(n int) string { return plan(910, 10, n) }

// BusyNumber answers every call with 486 Busy Here (n from 0 to 9).
func BusyNumber(n int) string { return plan(920, 10, n) }

// ToneNumber answers and plays a tone of hz, one of phonefarm.Tones.
func ToneNumber(hz float64) string {
	return plan(930, len(phonefarm.Tones), slices.Index(phonefarm.Tones, hz))
}

// FaxNumber answers and receives a fax, over T.38 when the caller offers
// it, else as audio (n from 0 to 9). The pages and the result are in the
// call's record (Record.Fax).
func FaxNumber(n int) string { return plan(940, 10, n) }

// AudioFaxNumber answers and receives a fax as audio (G.711) only.
func AudioFaxNumber(n int) string { return plan(950, 10, n) }

// BusyFaxNumber receives a fax as audio like AudioFaxNumber, and is busy
// (486) while SetFaxBusy made it busy: a fax machine on another call.
func BusyFaxNumber(n int) string { return plan(960, 10, n) }

// SetFaxBusy makes BusyFaxNumber(n) busy or free again.
func (s *Sim) SetFaxBusy(ctx context.Context, n int, busy bool) error {
	value := "no"
	if busy {
		value = "yes"
	}
	q := url.Values{"variable": {fmt.Sprintf("SIM_FAX_BUSY_%d", n)}, "value": {value}}
	return s.ari(ctx, http.MethodPost, "/asterisk/variable?"+q.Encode(), nil)
}

// National writes an E.164 number of Germany the national way: +4930...
// becomes 030....
func National(e164 string) string {
	if rest, ok := strings.CutPrefix(e164, "+49"); ok {
		return "0" + rest
	}
	return e164
}

// WithoutPlus writes an E.164 number without its plus, as some providers
// send it.
func WithoutPlus(e164 string) string { return strings.TrimPrefix(e164, "+") }

// Trunk is one of the two trunks the simulator offers NeoPBX.
type Trunk string

// The trunks.
const (
	// Address is the address-based trunk: NeoPBX is known by its address.
	Address Trunk = "address"
	// Registration is the trunk NeoPBX registers at.
	Registration Trunk = "registration"
)

func (t Trunk) endpoint() string {
	if t == Registration {
		return RegistrationUser
	}
	return "neopbx-addr"
}

// Phone is a phone of the outside world, registered at the simulator.
type Phone struct {
	// User is its SIP user name and endpoint, lowercase letters, digits
	// and dashes.
	User string
	// Password is its digest password; empty makes one.
	Password string
	// Number is its number in E.164; empty gives PhoneNumber(n) for the
	// n-th phone, counted from 1.
	Number string
}

// Options say what a simulator offers besides its fixed number plan.
type Options struct {
	ExtraRegistrationDID string
	// Sandbox puts the simulator on another network of the run
	// (sandbox.NATHost.Public); nil is the run's own.
	Sandbox *sandbox.Sandbox
	// IPv6Network puts the simulator on this IPv6 network of the run too
	// (sandbox.IPv6Network): it then speaks SIP and audio over both
	// versions, and IPv6 says where.
	IPv6Network string
	// Certificate makes the simulator speak SIP over TCP and TLS too, with
	// the certificate and key it returns for the simulator's address, in PEM.
	Certificate func(ip string) (cert, key []byte, err error)
	// PBXTransport is how the address-based trunk calls NeoPBX: "tcp", or
	// "" for UDP. It needs Certificate.
	PBXTransport string
	// UseSDPForRTP sends media to the address in the offer, even when
	// incoming RTP comes from a different address.
	UseSDPForRTP bool
	// Phones are the phones tests may register at the simulator.
	Phones []Phone
	// EmergencyOperator is the user of one of Phones. When it is set, the
	// emergency sink rings that phone after it answered, instead of
	// playing EmergencyTone, so a test can check the audio both ways.
	EmergencyOperator string
	// RefuseEmergency makes the sink refuse emergency calls that come in
	// through this trunk with the SIP code RefuseEmergencyCode (503 when
	// zero), so a test can check that NeoPBX tries the next trunk.
	RefuseEmergency     Trunk
	RefuseEmergencyCode int
	// KeepsFailsafeMark makes the simulator pass the mark of NeoPBX's
	// failsafe (astconf.FailsafeMarkHeader) on with a call it sends back
	// to NeoPBX, as a provider that keeps unknown headers does (#111).
	KeepsFailsafeMark bool
	// FailsafeMark, when set, is the mark every call to NeoPBX carries
	// instead, as when it comes from another server's failsafe (#2778).
	FailsafeMark string
	// KeepsHeader names a header of a caller's INVITE that the simulator passes
	// on with the call to NeoPBX through the address and registration trunks, as
	// a provider that keeps unknown headers does.
	KeepsHeader string
	// RingEmergency makes the sink ring without ever answering emergency
	// calls that come in through this trunk (180, then nothing until the
	// caller gives up), so a test can check that NeoPBX leaves a line
	// that only rings (#2264).
	RingEmergency Trunk
	// AnswerEmergencyAfter makes the sink answer the emergency calls it
	// rings on RingEmergency after this long, in whole seconds, instead of
	// never: a control room that answers late (#2264).
	AnswerEmergencyAfter time.Duration
	// EmergencyPlays makes it play the first tone until then (183 with sound) instead of
	// ringing, as the announcement of a control room whose lines are all busy.
	EmergencyPlays bool
	// EmergencyNumbers are the numbers the sink takes: Germany's 110 and
	// 112 when empty.
	EmergencyNumbers []string
	// Provider adds a third trunk shaped like a provider without a
	// template: its registrar is a SIP domain reached only through an
	// outbound proxy, it takes one caller ID form, and it may put the
	// dialled number in a header. With it, the address-based trunk no
	// longer takes calls from every address of the network, so a request
	// of NeoPBX's that names no known user is challenged and found by its
	// login.
	Provider *ProviderTrunk
}

// ProviderTrunk describes the simulator's provider trunk.
type ProviderTrunk struct {
	// Domain is the registrar's SIP domain, which NeoPBX names in the
	// Request-URI, To and From. It resolves nowhere: NeoPBX reaches the
	// simulator only with its address as the outbound proxy. Empty means
	// ProviderDomain.
	Domain string
	// User is the login, Password its password; empty makes one.
	User     string
	Password string
	// Numbers are the trunk's own numbers in E.164; the first is its
	// main number, which replaces a caller ID the provider does not take.
	Numbers []string
	// CallerIDHeader is where the provider reads the caller's number:
	// "pai" (P-Asserted-Identity), "ppi" (P-Preferred-Identity) or "from".
	// CallerIDFormat is the one form it takes there: e164,
	// e164_no_plus, national or international_00.
	CallerIDHeader string
	CallerIDFormat numbering.Format
	// CalledHeader, when set, is the header that carries the dialled
	// number on calls to NeoPBX; the Request-URI and To then name the
	// contact NeoPBX registered. Empty puts the number in the
	// Request-URI.
	CalledHeader string
	// RequestUser, with CalledHeader, is the user of the Request-URI (and
	// so of To) instead of the registered contact's: digits such as an
	// account number that are no number of the trunk, so NeoPBX must read
	// the called number from CalledHeader (#1345).
	RequestUser string
}

// ProviderDomain is the provider trunk's SIP domain when the options name
// none. ".invalid" never resolves (RFC 6761).
const ProviderDomain = "sip.provider.invalid"

// Provider is the provider trunk, when Options.Provider is set.
const Provider Trunk = "provider"

// Sim is a running simulator.
type Sim struct {
	ast  *sandbox.Asterisk
	opts Options
	data templateData
	http *http.Client
	seq  atomic.Int64

	mu sync.Mutex
}

type templateData struct {
	ExtraRegistrationDID string
	UseSDPForRTP         bool
	IPv6                 bool
	RegistrationUser     string
	RegistrationPassword string
	ARIPassword          string
	Network              string
	Streams              bool
	PBXTransport         string
	PBXHost              string
	PBXPort              int
	Phones               []Phone
	EmergencyOperator    string
	EmergencyTone        int
	RefuseEmergency      string
	RefuseEmergencyCode  int
	KeepsFailsafeMark    bool
	FailsafeMark         string
	KeepsHeader          string
	RingEmergency        string
	AnswerEmergencyAfter int
	EmergencyPlays       bool
	EmergencyNumbers     []string
	Tones                []int
	Provider             *providerData
}

// providerData is the provider trunk as the templates use it.
type providerData struct {
	Domain, User, Password string
	Numbers                []string
	// HeaderName is the SIP header the caller ID is read from, Format the
	// form it must have.
	HeaderName string
	Format     numbering.Format
	// Main is the main number in E.164.
	Main string
	// Accepted are the own numbers in the form the provider takes.
	Accepted     []acceptedForm
	CalledHeader string
	RequestUser  string
}

type acceptedForm struct {
	Index      int
	Form, E164 string
	// Pattern is Form as a regular expression of the dialplan's REGEX.
	Pattern string
}

var (
	reHeader      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	reRequestUser = regexp.MustCompile(`^[0-9]{1,15}$`)
)

// provider checks the options of the provider trunk and fills in what the
// templates need.
func provider(p ProviderTrunk) (*providerData, error) {
	d := &providerData{Domain: p.Domain, User: p.User, Password: p.Password, Numbers: p.Numbers,
		Format: p.CallerIDFormat, CalledHeader: p.CalledHeader, RequestUser: p.RequestUser}
	if d.Domain == "" {
		d.Domain = ProviderDomain
	}
	if d.Password == "" {
		d.Password = secret()
	}
	if !reUser.MatchString(d.User) {
		return nil, fmt.Errorf("carriersim: the provider's login %q must be lowercase letters, digits and dashes", d.User)
	}
	if !reHost.MatchString(d.Domain) {
		return nil, fmt.Errorf("carriersim: the provider's domain %q is no host name", d.Domain)
	}
	switch p.CallerIDHeader {
	case "pai":
		d.HeaderName = "P-Asserted-Identity"
	case "ppi":
		d.HeaderName = "P-Preferred-Identity"
	case "from":
		d.HeaderName = "From"
	default:
		return nil, fmt.Errorf("carriersim: the provider reads caller IDs from pai, ppi or from, not %q", p.CallerIDHeader)
	}
	if !numbering.ValidFormat(d.Format) {
		return nil, fmt.Errorf("carriersim: no number format %q", d.Format)
	}
	if d.CalledHeader != "" && !reHeader.MatchString(d.CalledHeader) {
		return nil, fmt.Errorf("carriersim: %q is no header name", d.CalledHeader)
	}
	if d.RequestUser != "" && (d.CalledHeader == "" || !reRequestUser.MatchString(d.RequestUser)) {
		return nil, fmt.Errorf("carriersim: a request user is 1 to 15 digits and needs a called header, not %q", d.RequestUser)
	}
	if len(d.Numbers) == 0 {
		return nil, errors.New("carriersim: the provider trunk needs its own numbers")
	}
	plan, err := numbering.Get("DE")
	if err != nil {
		return nil, err
	}
	for i, n := range d.Numbers {
		if !numbering.ValidE164(n) {
			return nil, fmt.Errorf("carriersim: %q is no E.164 number", n)
		}
		form := plan.Format(n, d.Format)
		d.Accepted = append(d.Accepted, acceptedForm{Index: i, Form: form, E164: n, Pattern: strings.ReplaceAll(form, "+", "[+]")})
	}
	d.Main = d.Numbers[0]
	return d, nil
}

var (
	reUser = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	reHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

func secret() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "test-only-" + hex.EncodeToString(b[:])
}

// Start starts a simulator in the sandbox and removes it when the test
// ends. It fails the test when Asterisk warns while loading the
// simulator's configuration.
func Start(t testing.TB, opts Options) *Sim {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sb := opts.Sandbox
	if sb == nil {
		sb = sandbox.Get(t)
	}
	s, err := StartIn(ctx, sb, opts)
	if s != nil && s.ast != nil {
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("%s", s.ast.Report(context.Background()))
			}
			_ = s.ast.Remove(context.Background())
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// StartIn starts a simulator on the network of sb, for a program outside
// the tests (sandbox.Outside) as well as for Start. It fails when Asterisk
// warns while loading the simulator's configuration. When the container
// exists, the simulator is returned with the error too, so the caller can
// read its report and remove it (Close).
func StartIn(ctx context.Context, sb *sandbox.Sandbox, opts Options) (*Sim, error) {
	s := &Sim{opts: opts, http: &http.Client{Timeout: 10 * time.Second}}
	s.data = templateData{
		ExtraRegistrationDID: opts.ExtraRegistrationDID,
		KeepsFailsafeMark:    opts.KeepsFailsafeMark || opts.FailsafeMark != "",
		FailsafeMark:         opts.FailsafeMark,
		KeepsHeader:          opts.KeepsHeader,
		UseSDPForRTP:         opts.UseSDPForRTP,
		IPv6:                 opts.IPv6Network != "",
		Streams:              opts.Certificate != nil,
		PBXTransport:         opts.PBXTransport,
		RegistrationUser:     RegistrationUser,
		EmergencyNumbers:     []string{"110", "112"},
		RegistrationPassword: secret(),
		ARIPassword:          secret(),
		EmergencyTone:        int(EmergencyTone),
	}
	if opts.KeepsHeader != "" && !reHeader.MatchString(opts.KeepsHeader) {
		return nil, fmt.Errorf("carriersim: %q is no header name", opts.KeepsHeader)
	}
	for _, hz := range phonefarm.Tones {
		s.data.Tones = append(s.data.Tones, int(hz))
	}
	subnet, err := sb.Subnet(ctx)
	if err != nil {
		return nil, err
	}
	s.data.Network = subnet
	if len(opts.EmergencyNumbers) > 0 {
		for _, n := range opts.EmergencyNumbers {
			if !reEmergencySim.MatchString(n) {
				return nil, fmt.Errorf("carriersim: %q is no emergency number", n)
			}
		}
		s.data.EmergencyNumbers = append([]string(nil), opts.EmergencyNumbers...)
	}
	for i, p := range opts.Phones {
		if p.Password == "" {
			p.Password = secret()
		}
		if p.Number == "" {
			p.Number = PhoneNumber(i + 1)
		}
		s.data.Phones = append(s.data.Phones, p)
	}
	if opts.RefuseEmergency != "" {
		if opts.RefuseEmergency != Address && opts.RefuseEmergency != Registration {
			return nil, fmt.Errorf("carriersim: no trunk %q to refuse emergency calls on", opts.RefuseEmergency)
		}
		s.data.RefuseEmergency = string(opts.RefuseEmergency)
		s.data.RefuseEmergencyCode = opts.RefuseEmergencyCode
		if s.data.RefuseEmergencyCode == 0 {
			s.data.RefuseEmergencyCode = 503
		}
		if s.data.RefuseEmergencyCode < 400 || s.data.RefuseEmergencyCode > 699 {
			return nil, fmt.Errorf("carriersim: %d is no SIP failure code", s.data.RefuseEmergencyCode)
		}
	}
	if opts.RingEmergency != "" {
		if opts.RingEmergency != Address && opts.RingEmergency != Registration {
			return nil, fmt.Errorf("carriersim: no trunk %q to ring emergency calls on", opts.RingEmergency)
		}
		s.data.RingEmergency = string(opts.RingEmergency)
	}
	if opts.AnswerEmergencyAfter != 0 {
		if opts.RingEmergency == "" || opts.AnswerEmergencyAfter < time.Second {
			return nil, fmt.Errorf("carriersim: answering emergency calls after %s needs RingEmergency and a second or more", opts.AnswerEmergencyAfter)
		}
		s.data.AnswerEmergencyAfter, s.data.EmergencyPlays = int(opts.AnswerEmergencyAfter/time.Second), opts.EmergencyPlays
	}
	if opts.Provider != nil {
		if s.data.Provider, err = provider(*opts.Provider); err != nil {
			return nil, err
		}
	}
	if opts.EmergencyOperator != "" {
		if _, ok := s.phone(opts.EmergencyOperator); !ok {
			return nil, fmt.Errorf("carriersim: the emergency operator %q is not one of the phones", opts.EmergencyOperator)
		}
		s.data.EmergencyOperator = opts.EmergencyOperator
	}
	files, err := s.render()
	if err != nil {
		return nil, err
	}
	tones := map[string][]byte{}
	for _, hz := range s.data.Tones {
		tones[fmt.Sprintf("carriersim/tones/%d/tone.wav", hz)] = sandbox.ToneWAV([]float64{float64(hz)}, 10*time.Second)
	}
	alsoOn := map[string]string{}
	if opts.IPv6Network != "" {
		alsoOn[opts.IPv6Network] = ""
	}
	ip := ""
	if opts.Certificate != nil {
		if ip, err = sb.NewIP(ctx); err != nil {
			return nil, err
		}
		cert, key, err := opts.Certificate(ip)
		if err != nil {
			return nil, err
		}
		tones["carriersim/tls/cert.pem"], tones["carriersim/tls/key.pem"] = cert, key
	}
	ast, err := sb.StartAsterisk(ctx, sandbox.AsteriskSpec{
		Role: "carrier", AlsoOn: alsoOn, IP: ip,
		Uploads: []sandbox.Upload{
			{Dir: sandbox.ConfigDir, Files: files},
			{Dir: "/var/lib", Files: tones},
		},
		LogFiles: []string{"carrier.log"},
	})
	if ast != nil {
		s.ast = ast
	}
	if err != nil {
		if ast == nil {
			return nil, fmt.Errorf("carriersim: start Asterisk: %w", err)
		}
		return s, fmt.Errorf("carriersim: start Asterisk: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	problems, err := s.ast.Problems(pctx)
	if err != nil {
		return s, err
	}
	if len(problems) > 0 {
		return s, fmt.Errorf("carriersim: Asterisk warned while loading the simulator:\n%s", strings.Join(problems, "\n"))
	}
	return s, nil
}

// Close removes the simulator's container; Start does it when the test
// ends.
func (s *Sim) Close(ctx context.Context) error {
	if s.ast == nil {
		return nil
	}
	return s.ast.Remove(ctx)
}

func (s *Sim) phone(user string) (Phone, bool) {
	for _, p := range s.data.Phones {
		if p.User == user {
			return p, true
		}
	}
	return Phone{}, false
}

// render fills in the templates of etc/.
func (s *Sim) render() (map[string][]byte, error) {
	if number := s.data.ExtraRegistrationDID; number != "" && !numbering.ValidE164(number) {
		return nil, errors.New("carriersim: the extra registration number must be in E.164")
	}
	return renderFiles(etc, "etc", s.data, nil)
}

// renderFiles fills in the templates of a folder, without the files skip
// names.
func renderFiles(from embed.FS, dir string, data any, skip func(name string) bool) (map[string][]byte, error) {
	entries, err := from.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if skip != nil && skip(e.Name()) {
			continue
		}
		text, err := from.ReadFile(path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		tpl, err := template.New(e.Name()).Option("missingkey=error").Parse(string(text))
		if err != nil {
			return nil, fmt.Errorf("carriersim: %s: %w", e.Name(), err)
		}
		var b bytes.Buffer
		if err := tpl.Execute(&b, data); err != nil {
			return nil, fmt.Errorf("carriersim: %s: %w", e.Name(), err)
		}
		out[e.Name()] = b.Bytes()
	}
	return out, nil
}

// Asterisk returns the simulator's container.
func (s *Sim) Asterisk() *sandbox.Asterisk { return s.ast }

// IP returns the simulator's address. NeoPBX's trunks point here.
func (s *Sim) IP() string { return s.ast.IP }

// IPv6 returns the simulator's IPv6 address (Options.IPv6Network).
func (s *Sim) IPv6(ctx context.Context) (string, error) {
	return s.ast.IPv6(ctx, s.opts.IPv6Network)
}

// Addr returns the simulator's SIP address, host:port.
func (s *Sim) Addr() string { return s.ast.IP + ":5060" }

// RegistrationPassword is the password of the registration trunk's user.
func (s *Sim) RegistrationPassword() string { return s.data.RegistrationPassword }

// ProviderPassword is the password of the provider trunk's login, "" without
// one.
func (s *Sim) ProviderPassword() string {
	if s.data.Provider == nil {
		return ""
	}
	return s.data.Provider.Password
}

// ProviderDomain is the provider trunk's SIP domain, "" without one.
func (s *Sim) ProviderDomain() string {
	if s.data.Provider == nil {
		return ""
	}
	return s.data.Provider.Domain
}

// Phones returns the phones of the options with their passwords and
// numbers.
func (s *Sim) Phones() []Phone { return append([]Phone(nil), s.data.Phones...) }

// ConnectPBX tells the simulator where NeoPBX is, so the address-based
// trunk knows where to send its calls. It takes calls from every address
// of the sandbox network that is not known by its user from the start.
// host must be an address on the sandbox network.
func (s *Sim) ConnectPBX(ctx context.Context, host string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if port == 0 {
		port = 5060
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	s.data.PBXHost, s.data.PBXPort = host, port
	files, err := s.render()
	if err != nil {
		return err
	}
	if err := s.ast.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: map[string][]byte{"pjsip.conf": files["pjsip.conf"]}}); err != nil {
		return err
	}
	out, err := s.ast.CLI(ctx, "module reload res_pjsip.so")
	if err != nil {
		return err
	}
	if !strings.Contains(out, "reloaded") {
		return fmt.Errorf("carriersim: reload PJSIP: %s", strings.TrimSpace(out))
	}
	aor, err := s.ast.CLI(ctx, "pjsip show aor neopbx-addr")
	if err != nil || !strings.Contains(aor, "sip:"+host) {
		return fmt.Errorf("carriersim: the address-based trunk has no contact to NeoPBX: %v %s", err, aor)
	}
	return nil
}

// RegisterPhone starts a phone of the farm as the simulator's phone user
// and registers it at the simulator.
func (s *Sim) RegisterPhone(ctx context.Context, f *phonefarm.Farm, user string, opts ...phonefarm.PhoneOption) (*phonefarm.Phone, error) {
	p, ok := s.phone(user)
	if !ok {
		return nil, fmt.Errorf("carriersim: no phone %q in the options", user)
	}
	all := append([]phonefarm.PhoneOption{
		phonefarm.Password(p.Password),
		phonefarm.Configure(func(c *phonefarm.Config) {
			c.Registrar = s.Addr()
			c.Domain = ""
		}),
	}, opts...)
	ph := f.Phone(user, all...)
	if err := ph.Register(ctx); err != nil {
		return ph, err
	}
	return ph, nil
}

// Registered reports whether the user (RegistrationUser or a phone) has a
// registered contact at the simulator.
func (s *Sim) Registered(ctx context.Context, user string) (bool, error) {
	out, err := s.ast.CLI(ctx, "pjsip show contacts")
	if err != nil {
		return false, err
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] == "Contact:" && strings.HasPrefix(f[1], user+"/") {
			return true, nil
		}
	}
	return false, nil
}

// WaitRegistered waits until the user has a registered contact.
func (s *Sim) WaitRegistered(ctx context.Context, user string) error {
	for {
		ok, err := s.Registered(ctx, user)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("carriersim: %s did not register: %w", user, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// CallRequest is a call the simulator places to NeoPBX, as a provider
// delivers a call from the outside world.
type CallRequest struct {
	// Trunk is the trunk it comes through.
	Trunk Trunk
	// To is the called number exactly as the simulator sends it, for
	// example AddressDID(0), or National(AddressDID(0)).
	To string
	// From is the caller's number exactly as the simulator sends it.
	From string
	// Name is the caller's name. Empty sends none.
	Name string
	// PAI sends the caller ID in P-Asserted-Identity too.
	PAI bool
	// Anonymous withholds the caller ID: From says anonymous, and with
	// PAI the number goes only into P-Asserted-Identity with
	// "Privacy: id".
	Anonymous bool
	// AnonymousFrom withholds the caller ID as some providers do: From says
	// anonymous, the number goes out in P-Asserted-Identity, and there is no
	// Privacy header. Address trunk only.
	AnonymousFrom bool
	// Privacy is a Privacy header the simulator adds to a call that names
	// the caller in From all the same, such as "id".
	Privacy string
	// Tone is what the caller plays once NeoPBX answered, one of
	// phonefarm.Tones.
	Tone float64
	// RingTime is how long the simulator waits for an answer. Zero means
	// 60 seconds.
	RingTime time.Duration
}

// Call places a call to NeoPBX and returns the key of its record. The call
// goes on until NeoPBX or the test (Hangup) ends it.
func (s *Sim) Call(ctx context.Context, req CallRequest) (string, error) {
	if req.Trunk != Address && req.Trunk != Registration {
		return "", fmt.Errorf("carriersim: unknown trunk %q", req.Trunk)
	}
	if req.Tone == 0 {
		return "", errors.New("carriersim: a call needs the tone the caller plays")
	}
	if strings.ContainsAny(req.To+req.From+req.Name, "|,()\"\\\n") {
		return "", errors.New("carriersim: numbers and names must not hold | , ( ) \" or \\")
	}
	ring := req.RingTime
	if ring == 0 {
		ring = 60 * time.Second
	}
	key := fmt.Sprintf("simcall-%d", s.seq.Add(1))
	pres, pai := "allowed", ""
	if req.Anonymous {
		pres = "prohib"
	}
	if req.PAI {
		pai = "-pai"
	}
	if req.AnonymousFrom {
		if req.Trunk != Address || req.PAI || req.Anonymous {
			return "", errors.New("carriersim: AnonymousFrom is for the address trunk, without PAI and Anonymous")
		}
		pai = "-from"
	}
	if strings.Trim(req.Privacy, "abcdefghijklmnopqrstuvwxyz") != "" {
		return "", errors.New("carriersim: a Privacy value holds letters only")
	}
	vars := map[string]string{
		"__SIM_CALL":     key,
		"__SIM_VIA":      req.Trunk.endpoint(),
		"__SIM_TRUNK":    string(req.Trunk),
		"__SIM_PAI":      pai,
		"__SIM_PRIVACY":  req.Privacy,
		"__SIM_CID_NUM":  req.From,
		"__SIM_CID_NAME": req.Name,
		"__SIM_CID_PRES": pres,
		"__SIM_TONE":     strconv.Itoa(int(req.Tone)),
		"__SIM_TIMEOUT":  strconv.Itoa(int(ring / time.Second)),
	}
	q := url.Values{
		"endpoint":       {"Local/" + req.To + "@carrier-call/n"},
		"context":        {"carrier-caller"},
		"extension":      {"s"},
		"priority":       {"1"},
		"channelId":      {key},
		"otherChannelId": {key + "-2"},
		// Without formats the local channel offers every audio format,
		// and the simulator has translators only for G.711.
		"formats": {"alaw,ulaw"},
		"timeout": {strconv.Itoa(int(ring/time.Second) + 5)},
	}
	body, _ := json.Marshal(map[string]any{"variables": vars})
	if err := s.ari(ctx, http.MethodPost, "/channels?"+q.Encode(), body); err != nil {
		return "", err
	}
	return key, nil
}

// FaxDir is the folder of the simulator's container that SendFax files go
// into.
const FaxDir = "/var/lib/carriersim-fax"

// FaxRequest is a fax the simulator sends to NeoPBX, as a fax machine in
// the outside world does.
type FaxRequest struct {
	Trunk Trunk
	// To and From are the numbers exactly as the simulator sends them.
	To, From string
	// Pages is the TIFF to send (TIFF Class F).
	Pages []byte
	// AudioOnly sends the fax as audio even when NeoPBX offers T.38.
	AudioOnly bool
	// RingTime is how long the simulator waits for an answer. Zero means
	// 60 seconds.
	RingTime time.Duration
}

// SendFax sends a fax to NeoPBX and returns the key of its record, whose
// Fax says how it went once res_fax is done.
func (s *Sim) SendFax(ctx context.Context, req FaxRequest) (string, error) {
	if req.Trunk != Address && req.Trunk != Registration {
		return "", fmt.Errorf("carriersim: unknown trunk %q", req.Trunk)
	}
	if strings.ContainsAny(req.To+req.From, "|,()\"\\\n") || len(req.Pages) == 0 {
		return "", errors.New("carriersim: a fax needs pages and plain numbers")
	}
	key := fmt.Sprintf("simfax-%d", s.seq.Add(1))
	file := key + ".tif"
	if err := s.ast.Put(ctx, sandbox.Upload{Dir: path.Dir(FaxDir), Files: map[string][]byte{path.Base(FaxDir) + "/" + file: req.Pages}}); err != nil {
		return "", err
	}
	ring := req.RingTime
	if ring == 0 {
		ring = 60 * time.Second
	}
	options := "z"
	if req.AudioOnly {
		options = "F"
	}
	vars := map[string]string{
		"SIM_CALL":        key,
		"SIM_TRUNK":       string(req.Trunk),
		"SIM_CID_NUM":     req.From,
		"SIM_FAX_SEND":    path.Join(FaxDir, file),
		"SIM_FAX_OPTIONS": options,
	}
	q := url.Values{
		"endpoint":  {"PJSIP/" + req.To + "@" + req.Trunk.endpoint()},
		"context":   {"carrier-fax-send"},
		"extension": {"s"},
		"priority":  {"1"},
		"channelId": {key},
		"callerId":  {"<" + req.From + ">"},
		"timeout":   {strconv.Itoa(int(ring / time.Second))},
	}
	body, _ := json.Marshal(map[string]any{"variables": vars})
	if err := s.ari(ctx, http.MethodPost, "/channels?"+q.Encode(), body); err != nil {
		return "", err
	}
	return key, nil
}

// ReadFile reads a file of the simulator's container, such as the pages
// of a fax it received (Record.Fax.File).
func (s *Sim) ReadFile(ctx context.Context, name string) ([]byte, error) {
	return sandbox.ReadBinary(ctx, s.ast, name)
}

// Hangup ends a call the simulator placed, from the caller's side.
func (s *Sim) Hangup(ctx context.Context, key string) error {
	return s.ari(ctx, http.MethodDelete, "/channels/"+url.PathEscape(key), nil)
}

func (s *Sim) ari(ctx context.Context, method, p string, body []byte) error {
	return ariRequest(ctx, s.http, s.ast.IP, s.data.ARIPassword, method, p, body)
}

func ariRequest(ctx context.Context, client *http.Client, ip, password, method, p string, body []byte) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+ip+":8088/ari"+p, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth("carrier", password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("carriersim: ARI %s %s: %w", method, p, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("carriersim: ARI %s %s: HTTP %d: %s", method, p, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return nil
}

// Record is one call as the simulator saw it.
type Record struct {
	// Key identifies the call: the channel id for calls into the
	// simulator, the key Call returned for calls it placed.
	Key string
	// Source is where the call came from: "pbx" (from NeoPBX through a
	// trunk), "phone" (from a phone at the simulator) or "test" (placed
	// with Call).
	Source string
	// Trunk is the trunk, for calls from or to NeoPBX.
	Trunk Trunk
	// Endpoint is the simulator's PJSIP endpoint of the call.
	Endpoint string
	// Number is the called number as it was dialled or sent.
	Number string
	// CallerNumber, Presentation and CallerName are the caller ID as
	// Asterisk read it (P-Asserted-Identity wins over From).
	CallerNumber string
	Presentation string
	CallerName   string
	// FromHeader, PAI and Privacy are the raw headers of the INVITE, for
	// calls into the simulator.
	FromHeader string
	PAI        string
	Privacy    string
	// PPI is the raw P-Preferred-Identity header.
	PPI string

	// Fax is the result of a fax the simulator received or sent on the
	// call; nil for a call without one.
	Fax *FaxResult

	// Sink reports whether the call reached the emergency sink.
	Sink bool

	At         time.Time
	AnsweredAt time.Time
	EndedAt    time.Time
	// Cause is the hangup cause, DialStatus the result of the simulator's
	// own Dial when it dialled on (to NeoPBX or a phone).
	Cause      int
	DialStatus string
	// CallerID is what the provider trunk did with the caller's number:
	// "accepted" or "replaced" (with its main number); empty for the
	// other trunks.
	CallerID string
}

// FaxResult is how a fax at the simulator went, as res_fax reported it.
type FaxResult struct {
	Status, Error   string
	Pages           int
	RemoteStationID string
	// Mode is "T38" or "audio".
	Mode string
	// File is the TIFF in the simulator's container: the pages received,
	// or the pages sent.
	File string
}

// Emergency reports whether the call went to the emergency sink.
func (r Record) Emergency() bool { return r.Sink }

// reEmergencySim is the shape of an emergency number the sink takes.
var reEmergencySim = regexp.MustCompile(`^[0-9]{2,6}$`)

// Answered reports whether the call was answered.
func (r Record) Answered() bool { return !r.AnsweredAt.IsZero() }

// Ended reports whether the call is over.
func (r Record) Ended() bool { return !r.EndedAt.IsZero() }

// Records returns every call the simulator saw, oldest first.
func (s *Sim) Records(ctx context.Context) ([]Record, error) {
	text, err := s.ast.ReadFile(ctx, path.Join(sandbox.LogDir, "carrier.log"))
	if err != nil {
		return nil, err
	}
	return ParseRecords(text)
}

// WaitRecord waits for a record that match accepts and returns it.
func (s *Sim) WaitRecord(ctx context.Context, match func(Record) bool) (Record, error) {
	var found Record
	_, err := s.WaitRecords(ctx, func(recs []Record) bool {
		i := slices.IndexFunc(recs, match)
		if i >= 0 {
			found = recs[i]
		}
		return i >= 0
	})
	return found, err
}

// WaitRecords waits until done accepts the records and returns them.
func (s *Sim) WaitRecords(ctx context.Context, done func([]Record) bool) ([]Record, error) {
	var last []Record
	for {
		recs, err := s.Records(ctx)
		if err == nil {
			last = recs
			if done(recs) {
				return recs, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("carriersim: no such call: %w; saw %s", ctx.Err(), describe(last))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func describe(recs []Record) string {
	if len(recs) == 0 {
		return "no calls"
	}
	var parts []string
	for _, r := range recs {
		parts = append(parts, fmt.Sprintf("%+v", r))
	}
	return strings.Join(parts, "; ")
}

// ParseRecords reads the SIMREC lines of the simulator's log.
func ParseRecords(log string) ([]Record, error) {
	byKey := map[string]*Record{}
	var order []string
	sc := bufio.NewScanner(strings.NewReader(log))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, "SIMREC ")
		if i < 0 {
			continue
		}
		at, err := logTime(line)
		if err != nil {
			return nil, err
		}
		f := strings.Split(line[i+len("SIMREC "):], "|")
		get := func(n int) string {
			if n < len(f) {
				return f[n]
			}
			return ""
		}
		key := get(1)
		r := byKey[key]
		switch f[0] {
		case "call":
			if len(f) != 13 {
				return nil, fmt.Errorf("carriersim: a call record needs 13 fields: %q", line)
			}
			if r == nil {
				r = &Record{Key: key}
				byKey[key] = r
				order = append(order, key)
			}
			r.Source, r.Trunk, r.Endpoint, r.Number = f[2], Trunk(f[3]), f[4], f[5]
			r.CallerNumber, r.Presentation, r.CallerName = f[6], f[7], f[8]
			r.FromHeader, r.PAI, r.Privacy, r.PPI = f[9], f[10], f[11], f[12]
			r.At = at
		case "fax":
			if len(f) != 8 {
				return nil, fmt.Errorf("carriersim: a fax record needs 8 fields: %q", line)
			}
			if r == nil {
				r = &Record{Key: key, Source: "test", At: at}
				byKey[key] = r
				order = append(order, key)
			}
			pages, _ := strconv.Atoi(f[3])
			r.Fax = &FaxResult{Status: f[2], Pages: pages, Error: f[4], RemoteStationID: f[5], Mode: f[6], File: f[7]}
		case "sink":
			if r != nil {
				r.Sink = true
			}
		case "answer":
			if r != nil && r.AnsweredAt.IsZero() {
				r.AnsweredAt = at
			}
		case "cli":
			if r != nil {
				r.CallerID = get(2)
			}
		case "end":
			if r != nil {
				r.EndedAt = at
				r.Cause, _ = strconv.Atoi(get(2))
				r.DialStatus = get(3)
			}
		default:
			return nil, fmt.Errorf("carriersim: unknown record %q", line)
		}
	}
	out := make([]Record, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, sc.Err()
}

// logTime reads the timestamp Asterisk puts first on a log line:
// "[2026-12-05T10:00:00.123Z] ...".
func logTime(line string) (time.Time, error) {
	if !strings.HasPrefix(line, "[") {
		return time.Time{}, fmt.Errorf("carriersim: no time on %q", line)
	}
	end := strings.Index(line, "]")
	if end < 0 {
		return time.Time{}, fmt.Errorf("carriersim: no time on %q", line)
	}
	return time.Parse("2006-01-02T15:04:05.000Z", line[1:end])
}
