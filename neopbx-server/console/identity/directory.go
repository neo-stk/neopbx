package identity

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// SameServer reports whether two settings reach the same directory server
// in the same way: host, port, connection security and the certificate
// check. The stored bind password goes only to the server it was saved
// for (decision P151b).
func SameServer(a, b Directory) bool {
	return strings.EqualFold(a.Host, b.Host) && a.Port == b.Port && a.Security == b.Security &&
		a.SkipVerify == b.SkipVerify && a.CACertificate == b.CACertificate
}

// SameConnection reports whether two settings reach the same directory in the
// same way and find the same entry for a person there. A bind
// password typed again counts as another one.
func SameConnection(a, b Directory) bool {
	return SameServer(a, b) && a.BindDN == b.BindDN && a.SealedBindPassword == b.SealedBindPassword && a.BaseDN == b.BaseDN &&
		a.UserFilter == b.UserFilter && a.DirectBindDN == b.DirectBindDN && a.AttrUsername == b.AttrUsername && a.AttrEntryID == b.AttrEntryID
}

// directoryProof() is the proof of the directory's own writes to the
// accounts it holds (decision P151d).
func directoryProof() signinproof.Proof { return signinproof.Server(signinproof.DirectorySync) }

// DirectoryKey is the server_config row of the directory's settings.
const DirectoryKey = "ldap.directory"

// Directory is the directory's settings as they are stored.
type Directory struct {
	Enabled       bool   `json:"enabled"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Security      string `json:"security"`
	SkipVerify    bool   `json:"skip_verify"`
	CACertificate string `json:"ca_certificate"`
	BindDN        string `json:"bind_dn"`
	// SealedBindPassword is the service account's password sealed with
	// the server's secret.
	SealedBindPassword string `json:"bind_password_sealed"`
	BaseDN             string `json:"base_dn"`
	UserFilter         string `json:"user_filter"`
	DirectBindDN       string `json:"direct_bind_dn"`
	AttrUsername       string `json:"attr_username"`
	AttrEmail          string `json:"attr_email"`
	AttrName           string `json:"attr_name"`
	GroupBaseDN        string `json:"group_base_dn"`
	GroupFilter        string `json:"group_filter"`
	AttrGroupName      string `json:"attr_group_name"`
	// AttrEntryID is the attribute of an entry's unique id; empty finds
	// entryUUID or objectGUID (auth/ldap, entryid.go).
	AttrEntryID string `json:"attr_entry_id"`
	// HoldBackPercent: the job "directory entries" disables nobody when
	// this share of the directory accounts or more looks gone at once.
	HoldBackPercent int `json:"hold_back_percent"`
	// UncheckedAlertHours: the admins hear of accounts whose entry the job
	// could not check for longer than this.
	UncheckedAlertHours int `json:"unchecked_alert_hours"`
	// SyncHours: names, addresses and roles of the directory accounts
	// follow the directory this often without a sign-in (0: never;
	// sync.go). SyncCreate also makes the accounts of people who never
	// signed in.
	SyncHours         int      `json:"sync_hours"`
	SyncCreate        bool     `json:"sync_create"`
	TimeoutSeconds    int      `json:"timeout_seconds"`
	AllowedNetworks   []string `json:"allowed_networks"`
	AutoCreate        bool     `json:"auto_create"`
	DefaultDepartment int64    `json:"default_department_id"`
	DefaultRole       string   `json:"default_role"`
	GroupMap          []struct {
		Group        string `json:"group"`
		Role         string `json:"role"`
		DepartmentID int64  `json:"department_id,omitempty"`
	} `json:"group_map"`
}

// Mapping is the directory's group map.
func (d Directory) Mapping() Mapping {
	m := Mapping{DefaultDepartmentID: d.DefaultDepartment, DefaultRole: d.DefaultRole}
	for _, r := range d.GroupMap {
		m.Rules = append(m.Rules, GroupRule{Group: r.Group, Role: r.Role, DepartmentID: r.DepartmentID})
	}
	return m
}

// SetMapping stores a mapping into the settings.
func (d *Directory) SetMapping(m Mapping) {
	d.DefaultDepartment, d.DefaultRole = m.DefaultDepartmentID, m.DefaultRole
	d.GroupMap = d.GroupMap[:0]
	for _, r := range m.Rules {
		d.GroupMap = append(d.GroupMap, struct {
			Group        string `json:"group"`
			Role         string `json:"role"`
			DepartmentID int64  `json:"department_id,omitempty"`
		}{r.Group, r.Role, r.DepartmentID})
	}
}

// DefaultDirectory is the settings before anything is saved: off,
// StartTLS with certificates verified, Active Directory's attributes.
func DefaultDirectory(ctx context.Context, q store.Querier) (Directory, error) {
	dept, err := access.DefaultDepartment(ctx, q)
	if err != nil {
		return Directory{}, err
	}
	return Directory{
		Port: 389, Security: ldap.SecurityStartTLS, UserFilter: "(sAMAccountName={username})",
		AttrUsername: "sAMAccountName", AttrEmail: "mail", AttrName: "displayName", AttrGroupName: "cn",
		GroupFilter: "(member={dn})", TimeoutSeconds: 10, AllowedNetworks: []string{},
		HoldBackPercent: DefaultHoldBackPercent, UncheckedAlertHours: DefaultUncheckedAlertHours,
		DefaultDepartment: dept, DefaultRole: "user",
	}, nil
}

// The defaults of the job's settings.
const (
	DefaultHoldBackPercent     = 50
	DefaultUncheckedAlertHours = 24
)

// LoadDirectory reads the saved settings, else the defaults.
func LoadDirectory(ctx context.Context, q store.Querier) (Directory, error) {
	d, err := DefaultDirectory(ctx, q)
	if err != nil {
		return d, err
	}
	var raw string
	err = q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, DirectoryKey).Scan(&raw)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return d, nil
		}
		return d, err
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return d, err
	}
	if d.AllowedNetworks == nil {
		d.AllowedNetworks = []string{}
	}
	if d.HoldBackPercent == 0 {
		d.HoldBackPercent = DefaultHoldBackPercent
	}
	if d.UncheckedAlertHours == 0 {
		d.UncheckedAlertHours = DefaultUncheckedAlertHours
	}
	return d, nil
}

// attrName matches an attribute's name or OID.
var attrName = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*|[0-9]+(\.[0-9]+)+)$`)

// checkDirectory brings the settings into their stored form. An enabled
// directory needs a host and a base DN or a direct bind template.
func checkDirectory(ctx context.Context, q store.Querier, d Directory, c Checker) (Directory, error) {
	d.Host = strings.TrimSpace(d.Host)
	if d.Host != "" && (strings.ContainsAny(d.Host, " /:@?#") && !strings.HasPrefix(d.Host, "[") || len(d.Host) > 253) {
		return d, ErrDirectory
	}
	if d.Port < 0 || d.Port > 65535 {
		return d, ErrDirectory
	}
	switch d.Security {
	case ldap.SecurityNone, ldap.SecurityStartTLS, ldap.SecurityLDAPS:
	default:
		return d, ErrDirectory
	}
	if d.Port == 0 {
		d.Port = 389
		if d.Security == ldap.SecurityLDAPS {
			d.Port = 636
		}
	}
	d.CACertificate = strings.TrimSpace(d.CACertificate)
	if d.CACertificate != "" && (len(d.CACertificate) > 64*1024 || !ldap.CheckCACertificate(d.CACertificate)) {
		return d, ErrCACertificate
	}
	for _, f := range []*string{&d.BindDN, &d.BaseDN, &d.UserFilter, &d.DirectBindDN, &d.AttrUsername, &d.AttrEmail,
		&d.AttrName, &d.GroupBaseDN, &d.GroupFilter, &d.AttrGroupName, &d.AttrEntryID} {
		*f = strings.TrimSpace(*f)
		if len(*f) > 1000 || strings.ContainsAny(*f, "\r\n\x00") {
			return d, ErrDirectory
		}
	}
	if d.UserFilter != "" && !strings.Contains(d.UserFilter, "{username}") ||
		d.DirectBindDN != "" && !strings.Contains(d.DirectBindDN, "{username}") {
		return d, ErrDirectory
	}
	if d.Enabled && (d.Host == "" || d.BaseDN == "" && d.DirectBindDN == "") {
		return d, ErrDirectory
	}
	if d.TimeoutSeconds == 0 {
		d.TimeoutSeconds = 10
	}
	if d.TimeoutSeconds < 1 || d.TimeoutSeconds > 60 {
		return d, ErrDirectory
	}
	if d.AttrEntryID != "" && (len(d.AttrEntryID) > 100 || !attrName.MatchString(d.AttrEntryID)) {
		return d, ErrDirectory
	}
	if d.HoldBackPercent == 0 {
		d.HoldBackPercent = DefaultHoldBackPercent
	}
	if d.UncheckedAlertHours == 0 {
		d.UncheckedAlertHours = DefaultUncheckedAlertHours
	}
	if d.HoldBackPercent < 1 || d.HoldBackPercent > 100 || d.UncheckedAlertHours < 1 || d.UncheckedAlertHours > 720 {
		return d, ErrDirectory
	}
	if err := checkSync(d); err != nil {
		return d, err
	}
	nets, err := checkNetworks(d.AllowedNetworks)
	if err != nil {
		return d, err
	}
	d.AllowedNetworks = nets
	m, err := checkMapping(ctx, q, d.Mapping(), c)
	if err != nil {
		return d, err
	}
	d.SetMapping(m)
	return d, nil
}

// SaveDirectory checks and saves the settings. Only the owner may change
// the rules that give system roles, and a change of the server (SameServer)
// needs a new bind password (ErrBindPassword).
func SaveDirectory(ctx context.Context, tx *store.Tx, proof signinproof.Proof, d Directory, c Checker, now time.Time) (Directory, error) {
	if err := signinproof.Require(proof); err != nil {
		return d, err
	}
	old, err := LoadDirectory(ctx, tx)
	if err != nil {
		return d, err
	}
	if !c.MayAssignSystem {
		before, err := systemRulesOf(ctx, tx, old.Mapping().Rules)
		if err != nil {
			return d, err
		}
		after, err := systemRulesOf(ctx, tx, d.Mapping().Rules)
		if err != nil {
			return d, err
		}
		if !sameRules(before, after) {
			return d, ErrOwnerOnly
		}
		c.MayAssignSystem = true
	}
	d, err = checkDirectory(ctx, tx, d, c)
	if err != nil {
		return d, err
	}
	if !c.Owner {
		mapped, err := systemRulesOf(ctx, tx, old.Mapping().Rules)
		if err != nil {
			return d, err
		}
		groups := d.GroupBaseDN != old.GroupBaseDN || d.GroupFilter != old.GroupFilter || d.AttrGroupName != old.AttrGroupName
		if !SameConnection(old, d) || len(mapped) > 0 && groups {
			return d, ErrOwnerSetting
		}
	}
	if d.SealedBindPassword != "" && d.SealedBindPassword == old.SealedBindPassword && !SameServer(old, d) {
		return d, ErrBindPassword
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	err = store.PutConfigProved(ctx, tx, proof, DirectoryKey, string(raw), now)
	return d, err
}

// LDAPConfig is the client's configuration of the settings, with the
// bind password opened.
func (s *Service) LDAPConfig(d Directory) (ldap.Config, error) { return LDAPConfigOf(s.sealer, d) }

// LDAPConfigOf is LDAPConfig with the sealer of the server's secret.
func LDAPConfigOf(sealer *auth.Sealer, d Directory) (ldap.Config, error) {
	pw := ""
	if d.SealedBindPassword != "" {
		var err error
		if pw, err = sealer.Open(d.SealedBindPassword); err != nil {
			return ldap.Config{}, err
		}
	}
	return ldap.Config{
		Host: d.Host, Port: d.Port, Security: d.Security, SkipVerify: d.SkipVerify, CACertificate: d.CACertificate,
		BindDN: d.BindDN, BindPassword: pw, BaseDN: d.BaseDN, UserFilter: d.UserFilter, DirectBindDN: d.DirectBindDN,
		AttrUsername: d.AttrUsername, AttrEmail: d.AttrEmail, AttrName: d.AttrName, GroupBaseDN: d.GroupBaseDN,
		GroupFilter: d.GroupFilter, AttrGroupName: d.AttrGroupName, AttrEntryID: d.AttrEntryID,
		Timeout: time.Duration(d.TimeoutSeconds) * time.Second,
	}, nil
}

// Dialer is the dialer for the directory: public addresses, and the
// private ones in its allowed networks.
func Dialer(d Directory) ldap.Dialer {
	nets, _ := ssrfguard.ParseNetworks(d.AllowedNetworks)
	return ssrfguard.Policy{Allowed: nets}.Dialer(time.Duration(max(d.TimeoutSeconds, 1)) * time.Second)
}

// directory is the authn.Directory of the service.
type directory struct{ s *Service }

func (d directory) Enabled(ctx context.Context) bool {
	set, err := LoadDirectory(ctx, d.s.db)
	return err == nil && set.Enabled
}

// SignIn checks the password at the directory, then finds or makes the
// account (Account) and records what changed.
func (d directory) SignIn(ctx context.Context, username, password, ip string) (authn.Account, error) {
	set, err := LoadDirectory(ctx, d.s.db)
	if err != nil {
		return authn.Account{}, err
	}
	cfg, err := d.s.LDAPConfig(set)
	if err != nil {
		return authn.Account{}, authn.ErrDirectoryDown
	}
	person, err := ldap.Authenticate(ctx, cfg, Dialer(set), username, password)
	switch {
	case errors.Is(err, ldap.ErrCredentials):
		return authn.Account{}, authn.ErrCredentials
	case err != nil:
		d.s.log("directory sign-in: %v", err)
		return authn.Account{}, authn.ErrDirectoryDown
	}
	if person.GroupsErr != nil && len(set.GroupMap) > 0 {
		d.s.log("directory sign-in: the groups of %s could not be read, so no role is given or taken: %v", person.Username, person.GroupsErr)
	}
	p := personOfEntry(person)
	var a authn.Account
	var out Outcome
	actor := auditlog.Actor{Via: auditlog.ViaSession, IP: ip}
	err = d.s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		a, out, err = Account(ctx, tx, directoryProof(), p, Rules{Create: set.AutoCreate, Mapping: set.Mapping(), Promoted: d.s.promoted, Moved: d.s.moved}, actor, d.s.now())
		return err
	})
	if err == nil {
		d.s.appsEnded(out)
	}
	var changed *EntryError
	if errors.As(err, &changed) {
		// Outside the sign-in's transaction, which the refusal rolls back
		if werr := auditlog.Write(ctx, d.s.db, actor, auditlog.Entry{Action: "auth.directory_entry_refused", TargetType: "account",
			TargetID: itoa(changed.AccountID), Details: map[string]any{"username": changed.Username, "account_dn": changed.StoredDN,
				"sign_in_dn": changed.SignInDN, "account_entry_id": changed.StoredID, "sign_in_entry_id": changed.SignInID}}); werr != nil {
			d.s.log("audit: %v", werr)
		}
	}
	if err == nil {
		d.s.takePicture(a, p, set.AllowedNetworks)
	}
	return a, err
}

// CheckDirectory checks settings for a connection test, without saving.
func CheckDirectory(ctx context.Context, q store.Querier, d Directory) (Directory, error) {
	return checkDirectory(ctx, q, d, Checker{MayAssignSystem: true})
}
