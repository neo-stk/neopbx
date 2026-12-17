package realnet

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The limits of the daily cap. A settings file cannot ask for more than
// MaxDailyCap calls a day, whatever it says.
const (
	DefaultDailyCap = 4
	MaxDailyCap     = 20
)

// The files a run keeps next to its settings file.
const (
	ResultFile  = "realnet-result.json"
	CounterFile = "realnet-calls.json"
)

// Settings are what the setup job writes into the settings file.
type Settings struct {
	// URL is the instance's address for the API, such as
	// http://127.0.0.1:3376 on the server itself.
	URL string `json:"url"`
	// TokenFile is the file with the API token (mode 0600), made with
	// neopbx-server api-token create.
	TokenFile string `json:"token_file"`
	// CACert is a CA certificate to trust for an https URL.
	CACert string `json:"ca_cert,omitempty"`
	// TrunkID is the trunk under test.
	TrunkID string `json:"trunk_id"`
	// OwnNumbers are the trunk's own numbers in E.164; each must be a DID
	// of the trunk.
	OwnNumbers []string `json:"own_numbers"`
	// AllowedNumbers are other numbers the owner allows test calls to.
	AllowedNumbers []string `json:"allowed_numbers"`
	// CallNumber is the own number a run calls; empty is the first.
	CallNumber string `json:"call_number,omitempty"`
	// PresentNumber is the own number the calling extension presents;
	// empty is the last. It should not be the trunk's main number, so a
	// caller ID the provider replaces with its main number shows.
	PresentNumber string `json:"present_number,omitempty"`
	// DailyCap is how many test calls a day the counter allows, 1 to
	// MaxDailyCap; 0 is DefaultDailyCap.
	DailyCap int `json:"daily_call_cap,omitempty"`
	// Country is the country of the numbers; empty is DE.
	Country string `json:"country,omitempty"`
	// SIPAddress is where the test phones reach Asterisk, host:port;
	// empty is 127.0.0.1:5060.
	SIPAddress string `json:"sip_address,omitempty"`
	// PhoneIP is the address the test phones bind to and announce; empty
	// is 127.0.0.1.
	PhoneIP string `json:"phone_ip,omitempty"`
	// AllowHTTP allows a plain http URL to another machine.
	AllowHTTP bool `json:"allow_http,omitempty"`
	// GitHub, when set, makes a run open or update an issue.
	GitHub *GitHubSettings `json:"github,omitempty"`

	// dir is the folder of the settings file, where the result and the
	// counter live.
	dir  string
	plan *numbering.Plan
}

// GitHubSettings name the repository and the file with a token that may
// write its issues.
type GitHubSettings struct {
	Repo      string `json:"repo"`
	TokenFile string `json:"token_file"`
}

// Dir is the folder of the settings file.
func (s *Settings) Dir() string { return s.dir }

// Plan is the number plan of the settings' country.
func (s *Settings) Plan() *numbering.Plan { return s.plan }

// ResultPath is the result file next to the settings file.
func (s *Settings) ResultPath() string { return filepath.Join(s.dir, ResultFile) }

// CounterPath is the call counter next to the settings file.
func (s *Settings) CounterPath() string { return filepath.Join(s.dir, CounterFile) }

var (
	reRepo    = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	reTrunkID = regexp.MustCompile(`^[0-9]{1,18}$`)
)

// LoadSettings reads and checks a settings file. The file must be a
// regular file of the user who runs the test that nobody else may read
// or write.
func LoadSettings(path string) (*Settings, error) {
	raw, err := readPrivate(path)
	if err != nil {
		return nil, err
	}
	var s Settings
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("the settings file %s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	s.dir = filepath.Dir(abs)
	if err := s.check(); err != nil {
		return nil, fmt.Errorf("the settings file %s: %w", path, err)
	}
	return &s, nil
}

// check fills in the defaults and refuses what a run may not use.
func (s *Settings) check() error {
	if s.Country == "" {
		s.Country = "DE"
	}
	plan, err := numbering.Get(s.Country)
	if err != nil {
		return fmt.Errorf("country %q: %w", s.Country, err)
	}
	s.plan = plan
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return fmt.Errorf("url must be the instance's http or https address")
	}
	if u.Scheme == "http" && !s.AllowHTTP && !loopback(u.Hostname()) {
		return fmt.Errorf("url: plain http carries the token in the clear; use https, the server's own loopback address, or allow_http")
	}
	if s.TokenFile == "" {
		return errors.New("token_file is required")
	}
	if !reTrunkID.MatchString(s.TrunkID) {
		return errors.New("trunk_id must be the trunk's id")
	}
	if len(s.OwnNumbers) == 0 {
		return errors.New("own_numbers needs at least one of the trunk's numbers")
	}
	for _, list := range [][]string{s.OwnNumbers, s.AllowedNumbers} {
		for _, n := range list {
			if err := checkListed(plan, n); err != nil {
				return err
			}
		}
	}
	if s.CallNumber == "" {
		s.CallNumber = s.OwnNumbers[0]
	}
	if s.PresentNumber == "" {
		s.PresentNumber = s.OwnNumbers[len(s.OwnNumbers)-1]
	}
	if !slices.Contains(s.OwnNumbers, s.CallNumber) {
		return fmt.Errorf("call_number %s is not one of own_numbers", numbering.Mask(s.CallNumber))
	}
	if !slices.Contains(s.OwnNumbers, s.PresentNumber) {
		return fmt.Errorf("present_number %s is not one of own_numbers", numbering.Mask(s.PresentNumber))
	}
	switch {
	case s.DailyCap == 0:
		s.DailyCap = DefaultDailyCap
	case s.DailyCap < 0 || s.DailyCap > MaxDailyCap:
		return fmt.Errorf("daily_call_cap must be 1 to %d", MaxDailyCap)
	}
	if s.SIPAddress == "" {
		s.SIPAddress = "127.0.0.1:5060"
	}
	if _, _, err := net.SplitHostPort(s.SIPAddress); err != nil {
		return fmt.Errorf("sip_address must be host:port")
	}
	if s.PhoneIP == "" {
		s.PhoneIP = "127.0.0.1"
	}
	if net.ParseIP(s.PhoneIP) == nil {
		return fmt.Errorf("phone_ip must be an IP address")
	}
	if g := s.GitHub; g != nil {
		if !reRepo.MatchString(g.Repo) || g.TokenFile == "" {
			return errors.New("github needs repo (owner/name) and token_file")
		}
	}
	return nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// readPrivate reads a file that only its owner, the user running this,
// may read and write: a settings or a token file.
func readPrivate(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s may be read or written by others (mode %04o); run chmod 600 on it", path, st.Mode().Perm())
	}
	if err := ownedByMe(st); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return os.ReadFile(path)
}

// ReadToken reads the API token from its file.
func ReadToken(path string) (string, error) {
	raw, err := readPrivate(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", fmt.Errorf("%s does not hold one token", path)
	}
	return token, nil
}

var errOtherOwner = errors.New("another user owns it")
