package fax

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/imap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// MailSettingsKey is the row of server_config that holds the settings of
// mail to fax as JSON, the password sealed.
const MailSettingsKey = "fax.mail_to_fax"

// Where the number of a fax by mail is.
const (
	NumberInAddress = "address"
	NumberInSubject = "subject"
)

// MailSettings are the settings of mail to fax: the mailbox the server
// reads and who may send through it (docs/fax.md, Mail to fax).
type MailSettings struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	// Password is plain in memory and sealed in the store. No answer of
	// the API carries it.
	Password string `json:"password"`
	Folder   string `json:"folder"`
	// Address is the mailbox's address. People write to it with the
	// number in the address or the subject (NumberIn).
	Address  string `json:"address"`
	NumberIn string `json:"number_in"`
	// AuthServID is the name the receiving mail server writes into its
	// Authentication-Results header; only that header's checks count.
	// Empty trusts no header, so only secrets prove a sender.
	AuthServID string `json:"authserv_id"`
	// Secrets lets a person's secret in the address prove their mails.
	Secrets bool `json:"secrets"`
	// Cover makes the mail's text the cover page.
	Cover bool `json:"cover"`
	// MaxPerHour is the most faxes a person sends by mail in an hour.
	MaxPerHour int `json:"max_per_hour"`
	// PollSeconds is how often the mailbox is read.
	PollSeconds int `json:"poll_seconds"`
	// Delete deletes handled mails; off only marks them read.
	Delete bool `json:"delete"`
}

// DefaultMailSettings are the settings of a new server: off.
func DefaultMailSettings() MailSettings {
	return MailSettings{Port: 993, Security: imap.SecurityTLS, Folder: "INBOX", NumberIn: NumberInAddress, Secrets: true,
		Cover: true, MaxPerHour: 20, PollSeconds: 60, Delete: true}
}

// SameServer reports whether two settings send the password to the same
// place: a save that changes the host, the port, the security or the user
// name needs the password again.
func (m MailSettings) SameServer(o MailSettings) bool {
	return m.Host == o.Host && m.Port == o.Port && m.Security == o.Security && m.Username == o.Username
}

// mailbox is the local part and the domain of the mailbox's address.
func (m MailSettings) mailbox() (string, string) {
	i := strings.LastIndexByte(m.Address, '@')
	if i < 0 {
		return "", ""
	}
	return strings.ToLower(m.Address[:i]), strings.ToLower(m.Address[i+1:])
}

// CheckMail cleans the settings and refuses what cannot work. Settings
// that are off are kept as they are, apart from the bounds.
func CheckMail(m MailSettings) (MailSettings, error) {
	m.Host = strings.ToLower(strings.TrimSpace(m.Host))
	m.Username = strings.TrimSpace(m.Username)
	m.Folder = strings.TrimSpace(m.Folder)
	m.Address = strings.ToLower(strings.TrimSpace(m.Address))
	m.AuthServID = strings.ToLower(strings.TrimSpace(m.AuthServID))
	if m.Security == "" {
		m.Security = imap.SecurityTLS
	}
	if m.Port == 0 {
		m.Port = 993
		if m.Security == imap.SecurityStartTLS {
			m.Port = 143
		}
	}
	if m.Folder == "" {
		m.Folder = "INBOX"
	}
	if m.NumberIn == "" {
		m.NumberIn = NumberInAddress
	}
	switch {
	case m.Security != imap.SecurityTLS && m.Security != imap.SecurityStartTLS,
		m.Port < 1 || m.Port > 65535,
		m.NumberIn != NumberInAddress && m.NumberIn != NumberInSubject,
		m.MaxPerHour < 1 || m.MaxPerHour > 500,
		m.PollSeconds < 15 || m.PollSeconds > 3600,
		!plainText(m.Username, 200), !plainText(m.Folder, 200), !plainText(m.Password, 500),
		m.AuthServID != "" && (!plainText(m.AuthServID, 200) || strings.ContainsAny(m.AuthServID, " ;")),
		m.Host != "" && !validHost(m.Host),
		m.Address != "" && !plainAddress(m.Address):
		return m, ErrMailSettingsInvalid
	}
	if !m.Enabled {
		return m, nil
	}
	if m.Host == "" || m.Username == "" || m.Password == "" || m.Address == "" {
		return m, ErrMailSettingsInvalid
	}
	if m.AuthServID == "" && !m.Secrets {
		return m, ErrMailProofRequired
	}
	return m, nil
}

func plainText(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsAny(s, "\r\n\x00")
}

func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && strings.EqualFold(a.Address, s) && !strings.ContainsRune(s[:strings.LastIndexByte(s, '@')], '+')
}

func validHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// LoadMailSettings reads the settings with the password opened; a server
// without saved ones has the defaults. Without a sealer the password
// stays empty; with one that cannot open it the settings come without it
// and with ErrMailPasswordRequired.
func LoadMailSettings(ctx context.Context, q store.Querier, sealer *auth.Sealer) (MailSettings, error) {
	m := DefaultMailSettings()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, MailSettingsKey).Scan(&raw)
	if isNoRows(err) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return DefaultMailSettings(), nil
	}
	if m.Password != "" {
		if sealer == nil {
			m.Password = ""
		} else if m.Password, err = sealer.Open(m.Password); err != nil {
			m.Password = ""
			return m, fmt.Errorf("%w: %w", ErrMailPasswordRequired, err)
		}
	}
	return m, nil
}

// SaveMailSettings stores checked settings on q, the password sealed.
func SaveMailSettings(ctx context.Context, q store.Querier, sealer *auth.Sealer, m MailSettings, now time.Time) error {
	m, err := CheckMail(m)
	if err != nil {
		return err
	}
	if m.Password != "" {
		if m.Password, err = sealer.Seal(m.Password); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	err = store.PutConfig(ctx, q, MailSettingsKey, string(raw), now)
	return err
}
