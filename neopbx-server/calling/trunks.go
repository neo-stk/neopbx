package calling

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
)

// placeholderNumber stands in for a trunk's numbers while it has none: the
// template converter needs one, and nothing is dialled with it. Area code
// 000 does not exist in the North American plan, so it is no one's number.
const placeholderNumber = "+10000000000"

// GenericTemplate is the template id of a trunk made by hand.
const GenericTemplate = "generic"

// reHeaderName is a SIP header name a generic trunk may read the dialled
// number from.
var reHeaderName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

const trunkColumns = `t.id, t.name, t.template_id, t.variant, t.transport, t.enabled, t.inputs, t.settings, t.password,
	t.main_number, t.call_limit, t.inbound, t.outbound, t.foreign_numbers, t.default_destination_kind, t.default_destination_id,
	t.emergency_location, t.created_at, t.updated_at`

func scanTrunk(s interface{ Scan(...any) error }) (Trunk, error) {
	var t Trunk
	var enabled, inbound, outbound, foreign, location int
	var inputs, settings, kind, dest string
	err := s.Scan(&t.ID, &t.Name, &t.TemplateID, &t.Variant, &t.Transport, &enabled, &inputs, &settings, &t.sealed,
		&t.MainNumber, &t.CallLimit, &inbound, &outbound, &foreign, &kind, &dest, &location, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return t, err
	}
	t.Enabled, t.Inbound, t.Outbound, t.ForeignNumbers, t.EmergencyLocation = enabled == 1, inbound == 1, outbound == 1, foreign == 1, location == 1
	t.HasPassword = t.sealed != ""
	if err := json.Unmarshal([]byte(inputs), &t.Inputs); err != nil {
		return t, fmt.Errorf("trunk %d inputs: %w", t.ID, err)
	}
	if err := json.Unmarshal([]byte(settings), &t.Settings); err != nil {
		return t, fmt.Errorf("trunk %d settings: %w", t.ID, err)
	}
	if t.Settings.Match == nil {
		t.Settings.Match = []string{}
	}
	if t.Settings.Codecs == nil {
		t.Settings.Codecs = []string{}
	}
	if kind != "" {
		t.DefaultDestination = &Destination{Kind: kind, ID: dest}
	}
	t.Departments = []TrunkDepartment{}
	if t.Inputs.BulkRegistration == nil && providers.RegistersBlock(t.TemplateID, t.Variant) {
		t.Inputs.BulkRegistration = new(bool)
	}
	return t, nil
}

// settleBulkRegistration fills in TrunkInputs.BulkRegistration of a line
// that is saved: a line new to a variant for a whole block of numbers signs
// in for the block unless it says otherwise, and no other line has it.
func settleBulkRegistration(t *Trunk) {
	if !providers.RegistersBlock(t.TemplateID, t.Variant) {
		t.Inputs.BulkRegistration = nil
	} else if t.Inputs.BulkRegistration == nil {
		block := true
		t.Inputs.BulkRegistration = &block
	}
}

// ForeignNumbersAlways reports whether the provider of a line's template takes
// numbers that are not the line's on every line, so a new one has it on.
func ForeignNumbersAlways(t Trunk) bool {
	tpl, err := providers.Get(t.TemplateID)
	if err != nil {
		return false
	}
	p, err := tpl.Profile(t.Variant)
	return err == nil && p.ForeignNumbers
}

func loadTrunkDepartments(ctx context.Context, q store.Querier, trunks []Trunk) error {
	if len(trunks) == 0 {
		return nil
	}
	byID := map[int64]*Trunk{}
	for i := range trunks {
		byID[trunks[i].ID] = &trunks[i]
	}
	rows, err := q.Query(ctx, `SELECT trunk_id, department_id, call_limit FROM trunk_departments ORDER BY trunk_id, department_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var trunk int64
		var d TrunkDepartment
		if err := rows.Scan(&trunk, &d.DepartmentID, &d.CallLimit); err != nil {
			return err
		}
		if t := byID[trunk]; t != nil {
			t.Departments = append(t.Departments, d)
		}
	}
	return rows.Err()
}

// TrunkOpenTo is the one rule of which department may use a trunk: one
// it is assigned to, or, in single-company mode, any department while the
// trunk is assigned to none. The engine routes calls by the same rule
// (engine.Routing), and every list, read and check of the store follows
// it.
func TrunkOpenTo(t Trunk, departmentID int64, multiCompany bool) bool {
	if len(t.Departments) == 0 {
		return !multiCompany
	}
	return slices.ContainsFunc(t.Departments, func(d TrunkDepartment) bool { return d.DepartmentID == departmentID })
}

// ListTrunks lists the trunks a scope may see: every trunk for a scope of
// all, else the trunks one of its departments may use (TrunkOpenTo).
func ListTrunks(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Trunk, int, error) {
	cond := "1=1"
	var args []any
	if !scope.All {
		c, a := scope.SQL("td.department_id")
		cond = `EXISTS (SELECT 1 FROM trunk_departments td WHERE td.trunk_id = t.id AND ` + c + `)`
		args = a
		multi, err := access.MultiCompany(ctx, q)
		if err != nil {
			return nil, 0, err
		}
		if !multi && !scope.None() {
			cond = `(` + cond + ` OR NOT EXISTS (SELECT 1 FROM trunk_departments td WHERE td.trunk_id = t.id))`
		}
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM trunks t WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count trunks: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+trunkColumns+` FROM trunks t WHERE `+cond+` ORDER BY lower(t.name), t.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list trunks: %w", err)
	}
	out := []Trunk{}
	for rows.Next() {
		t, err := scanTrunk(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, loadTrunkDepartments(ctx, q, out)
}

// GetTrunk reads one trunk with its departments.
func GetTrunk(ctx context.Context, q store.Querier, id int64) (Trunk, error) {
	t, err := scanTrunk(q.QueryRow(ctx, `SELECT `+trunkColumns+` FROM trunks t WHERE t.id = ?`, id))
	if isNoRows(err) {
		return t, ErrTrunkNotFound
	}
	if err != nil {
		return t, err
	}
	list := []Trunk{t}
	err = loadTrunkDepartments(ctx, q, list)
	return list[0], err
}

// TrunkVisible reports whether a scope may see a trunk: a scope of all,
// or one of its departments may use the trunk (TrunkOpenTo).
func TrunkVisible(t Trunk, scope access.Scope, multiCompany bool) bool {
	if scope.All {
		return true
	}
	return slices.ContainsFunc(scope.IDs, func(id int64) bool { return TrunkOpenTo(t, id, multiCompany) })
}

// TrunkUsableBy refuses with ErrTrunkNotAssigned a trunk the department
// may not use (TrunkOpenTo).
func TrunkUsableBy(ctx context.Context, q store.Querier, trunkID, departmentID int64) error {
	t, err := GetTrunk(ctx, q, trunkID)
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if !TrunkOpenTo(t, departmentID, multi) {
		return ErrTrunkNotAssigned
	}
	return nil
}

// TrunkConfig turns a trunk into Asterisk's trunk, with its password and
// DIDs, and the provider profile the engine follows.
func TrunkConfig(t Trunk, password string, dids []string) (astconf.Trunk, providers.Profile, error) {
	id := idText(t.ID)
	if t.TemplateID == GenericTemplate {
		g := t.Settings
		codecs := g.Codecs
		if len(codecs) == 0 {
			codecs = slices.Clone(providers.DefaultCodecs)
		}
		header := ""
		switch g.CallerIDMode {
		case "", providers.HeaderFrom:
		case providers.HeaderPAI, providers.HeaderPPI:
			header = g.CallerIDMode
		default:
			return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
		}
		format := numbering.Format(g.NumberFormat)
		if format != "" && !numbering.ValidFormat(format) {
			return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
		}
		profile := providers.GenericProfile(header, format)
		switch g.InboundSource {
		case "", "request_uri", "to":
			if g.InboundHeader != "" {
				return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
			}
		case "header":
			if !reHeaderName.MatchString(g.InboundHeader) {
				return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
			}
		default:
			return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
		}
		if g.InboundSource != "" {
			profile.InboundSource, profile.InboundHeader = g.InboundSource, g.InboundHeader
		}
		at := astconf.Trunk{
			ID: id, Mode: astconf.TrunkMode(g.Mode), Host: g.Host, Port: g.Port, Transport: astconf.Transport(t.Transport),
			Username: g.Username, Password: password, AuthUsername: g.AuthUsername, FromUser: g.FromUser,
			FromDomain: g.FromDomain, Match: slices.Clone(g.Match), Codecs: slices.Clone(codecs),
			SRTP: g.SRTP, T38: g.T38, DTMF: g.DTMF, SendPAI: header == providers.HeaderPAI, SendPPI: header == providers.HeaderPPI, DIDs: dids,
			OutboundProxy: g.OutboundProxy, OutboundProxyPort: g.OutboundProxyPort,
			BulkRegistration: g.BulkRegistration && g.Mode == string(astconf.TrunkRegister),
			IPVersion:        astconf.IPVersion(g.IPVersion),
			ForeignNumbers:   t.ForeignNumbers,
		}
		if sec := g.SecondServer; sec != nil {
			switch sec.Register {
			case "", RegisterSecondOnFailure:
			case RegisterSecondAlways:
				at.SecondRegisters = at.Mode == astconf.TrunkRegister
			default:
				return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
			}
			at.Second = &astconf.TrunkServer{Host: sec.Host, Port: sec.Port,
				OutboundProxy: sec.OutboundProxy, OutboundProxyPort: sec.OutboundProxyPort}
		}
		return at, profile, nil
	}
	tpl, err := providers.Get(t.TemplateID)
	if err != nil {
		return astconf.Trunk{}, providers.Profile{}, ErrTemplateNotFound
	}
	numbers := dids
	if len(numbers) == 0 {
		// The template needs one number; a trunk without DIDs yet still
		// registers.
		numbers = []string{orDefault(t.MainNumber, placeholderNumber)}
	}
	in := providers.Inputs{
		ID: id, Variant: t.Variant, Transport: t.Transport, Login: t.Inputs.Login, AuthLogin: t.Inputs.AuthLogin,
		Password: password, Numbers: numbers, Domain: t.Inputs.Domain, Host: t.Inputs.Host, Proxy: t.Inputs.Proxy,
		RegistrationUser: t.Inputs.RegistrationUser,
	}
	at, _, err := tpl.ToTrunk(in)
	if err != nil {
		return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
	}
	at.DIDs = dids
	at.ForeignNumbers = t.ForeignNumbers
	at.IPVersion = astconf.IPVersion(t.Inputs.IPVersion)
	at.BulkRegistration = at.BulkRegistration && t.Inputs.BulkRegistration != nil && *t.Inputs.BulkRegistration
	profile, err := tpl.Profile(t.Variant)
	if err != nil {
		return astconf.Trunk{}, providers.Profile{}, ErrTrunkInvalid
	}
	at.ForeignDisplay = profile.ForeignDisplay
	if t.Inputs.RegistrationUser != "" {
		// The line keeps its contact with 00, and how its called numbers
		// are read with it
		profile.InboundFormat = numbering.FormatE164
	}
	return at, profile, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// checkTrunk checks a trunk's fields and that Asterisk would take it.
func checkTrunk(t Trunk, password string) error {
	if err := checkName(t.Name); err != nil {
		return err
	}
	if err := checkE164(t.MainNumber); err != nil {
		return err
	}
	if t.CallLimit < 0 || t.CallLimit > 10000 {
		return ErrLimitInvalid
	}
	if t.DefaultDestination != nil && !slices.Contains(DestinationKinds(), t.DefaultDestination.Kind) {
		return ErrDestinationInvalid
	}
	if t.TemplateID == "" {
		return ErrTemplateNotFound
	}
	at, _, err := TrunkConfig(t, password, nil)
	if err != nil {
		return err
	}
	if t.EmergencyLocation && !overConnection(at) {
		return ErrLocationTransport
	}
	if t.ForeignNumbers && at.FromUser != "" && !at.ForeignDisplay {
		return ErrForeignNumbersFixedFrom
	}
	// Every transport is on here: whether the server offers TLS is the
	// server's setting, and Part leaves out what it does not offer.
	cfg := astconf.Defaults()
	cfg.System.TLS.Enabled = true
	cfg.System.TLSCertFile, cfg.System.TLSKeyFile = "/etc/asterisk/check.pem", "/etc/asterisk/check.key"
	// The same for IPv6: Part leaves out a trunk to an IPv6 address while
	// SIP over IPv6 is off.
	cfg.System.IPv6Address = "::"
	cfg.Trunks = []astconf.Trunk{at}
	if err := astconf.Validate(cfg); err != nil {
		// Only the trunk's own fields count here; the rest of this sample
		// configuration is incomplete on purpose.
		if strings.Contains(err.Error(), "trunks[0]") {
			return ErrTrunkInvalid
		}
	}
	return nil
}

// TakesLocation reports whether a line can send the caller's location with an
// emergency call: over TCP or TLS. Over UDP the call would not fit one packet,
// and networks drop the parts.
func (t Trunk) TakesLocation() bool {
	at, _, err := TrunkConfig(t, "transport-check", nil)
	return err == nil && overConnection(at)
}

// overConnection reports whether a line goes over TCP or TLS.
func overConnection(at astconf.Trunk) bool {
	return at.Transport == astconf.TransportTCP || at.Transport == astconf.TransportTLS
}

// IPVersion is what a line says about the IP version to its provider.
func (t Trunk) IPVersion() string {
	if t.TemplateID == GenericTemplate {
		return t.Settings.IPVersion
	}
	return t.Inputs.IPVersion
}

// SetLookup sets the resolver CheckTrunkHosts asks.
func (s *Store) SetLookup(lookup astconf.Lookup) { s.lookup = lookup }

// trunkHostsWait is how long a save waits for the names of its line.
const trunkHostsWait = 300 * time.Millisecond

// CheckTrunkHosts resolves the trunk's host and match names and refuses a
// name with a loopback, link-local or other address no provider calls
// from (#112). The routes call it before their transaction, so a slow
// resolver does not hold the database, and a name without an answer within
// trunkHostsWait passes, so it does not hold the save (#2798). The server
// checks the names again, with more time, before it writes Asterisk's
// configuration, and leaves such a line out.
func (s *Store) CheckTrunkHosts(ctx context.Context, t Trunk) error {
	if s.lookup == nil {
		return nil
	}
	// The password does not change the hosts; checkTrunk checks the rest.
	at, _, err := TrunkConfig(t, "host-check", nil)
	if err != nil {
		return nil
	}
	cfg := astconf.Defaults()
	cfg.Trunks = []astconf.Trunk{at}
	ctx, cancel := context.WithTimeout(ctx, trunkHostsWait)
	defer cancel()
	if err := astconf.CheckTrunkNames(ctx, cfg, s.lookup); err != nil {
		return ErrTrunkHostIsLocal
	}
	return nil
}

func (s *Store) writeTrunk(ctx context.Context, tx *store.Tx, t Trunk, sealed string, insert bool) (int64, error) {
	inputs, err := json.Marshal(t.Inputs)
	if err != nil {
		return 0, err
	}
	if sec := t.Settings.SecondServer; sec != nil && sec.Register == "" {
		c := *sec
		c.Register = RegisterSecondOnFailure
		t.Settings.SecondServer = &c
	}
	settings, err := json.Marshal(t.Settings)
	if err != nil {
		return 0, err
	}
	kind, dest := "", ""
	if t.DefaultDestination != nil {
		kind, dest = t.DefaultDestination.Kind, t.DefaultDestination.ID
	}
	taken, err := store.NameTaken(ctx, tx, "trunks", t.Name, t.ID, "")
	if err != nil {
		return 0, err
	}
	if taken {
		return 0, ErrTrunkNameTaken
	}
	now := store.TimeValue(s.now())
	if insert {
		return tx.Insert(ctx, `INSERT INTO trunks (name, template_id, variant, transport, enabled, inputs, settings, password,
			main_number, call_limit, inbound, outbound, foreign_numbers, default_destination_kind, default_destination_id, emergency_location, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.Name, t.TemplateID, t.Variant, t.Transport, boolInt(t.Enabled), string(inputs), string(settings), sealed,
			t.MainNumber, t.CallLimit, boolInt(t.Inbound), boolInt(t.Outbound), boolInt(t.ForeignNumbers), kind, dest, boolInt(t.EmergencyLocation), now, now)
	}
	_, err = tx.Exec(ctx, `UPDATE trunks SET name = ?, variant = ?, transport = ?, enabled = ?, inputs = ?, settings = ?,
		password = ?, main_number = ?, call_limit = ?, inbound = ?, outbound = ?, foreign_numbers = ?, default_destination_kind = ?,
		default_destination_id = ?, emergency_location = ?, updated_at = ? WHERE id = ?`,
		t.Name, t.Variant, t.Transport, boolInt(t.Enabled), string(inputs), string(settings), sealed, t.MainNumber,
		t.CallLimit, boolInt(t.Inbound), boolInt(t.Outbound), boolInt(t.ForeignNumbers), kind, dest, boolInt(t.EmergencyLocation), now, t.ID)
	return t.ID, err
}

// checkShortHosts refuses a host in a short form of an IPv4 address, except one
// the trunk had before, in old.
func checkShortHosts(t Trunk, old []string) error {
	for _, h := range shortHosts(t) {
		if !slices.Contains(old, h) {
			return ErrTrunkHostShort
		}
	}
	return nil
}

func shortHosts(t Trunk) []string {
	at, _, err := TrunkConfig(t, "host-check", nil)
	if err != nil {
		return nil
	}
	return astconf.ShortHosts(at)
}

// CreateTrunk adds a trunk with its password, sealed.
func (s *Store) CreateTrunk(ctx context.Context, tx *store.Tx, t Trunk, password string) (int64, error) {
	settleBulkRegistration(&t)
	if err := checkTrunk(t, password); err != nil {
		return 0, err
	}
	if err := checkShortHosts(t, nil); err != nil {
		return 0, err
	}
	if err := checkDestination(ctx, tx, t.DefaultDestination); err != nil {
		return 0, err
	}
	sealed := ""
	if password != "" {
		var err error
		if sealed, err = s.sealer.Seal(password); err != nil {
			return 0, err
		}
	}
	return s.writeTrunk(ctx, tx, t, sealed, true)
}

// UpdateTrunk saves a trunk. A nil password keeps the old one.
func (s *Store) UpdateTrunk(ctx context.Context, tx *store.Tx, t Trunk, password *string) error {
	settleBulkRegistration(&t)
	old, err := GetTrunk(ctx, tx, t.ID)
	if err != nil {
		return err
	}
	sealed := old.sealed
	plain := ""
	if password != nil {
		plain = *password
		sealed = ""
		if plain != "" {
			if sealed, err = s.sealer.Seal(plain); err != nil {
				return err
			}
		}
	} else if old.sealed != "" {
		if plain, err = s.sealer.Open(old.sealed); err != nil {
			return err
		}
	}
	if err := checkTrunk(t, plain); err != nil {
		return err
	}
	if err := checkShortHosts(t, shortHosts(old)); err != nil {
		return err
	}
	// An emergency line keeps carrying the emergency caller ID: a change
	// that would lose it waits until another line is chosen (#921). A
	// line that did not carry it before (chosen before the check) still
	// takes every other edit (P42a)
	if carriesCallerID(old) && !carriesCallerID(t) {
		if is, err := emergencyLine(ctx, tx, t.ID); err != nil {
			return err
		} else if is {
			return ErrEmergencyLineHidesCallerID
		}
	}
	if err := checkDestination(ctx, tx, t.DefaultDestination); err != nil {
		return err
	}
	if _, err = s.writeTrunk(ctx, tx, t, sealed, false); err != nil {
		return err
	}
	if slices.Equal(trunkHosts(old), trunkHosts(t)) {
		return nil
	}
	return s.forgetHosts(ctx, tx)
}

// TrunkPassword opens a trunk's password.
func (s *Store) TrunkPassword(t Trunk) (string, error) {
	if t.sealed == "" {
		return "", nil
	}
	return s.sealer.Open(t.sealed)
}

// DeleteTrunk removes a trunk that has no DIDs any more. Outbound rules
// forget it; emergency settings that name it lose it.
func (s *Store) DeleteTrunk(ctx context.Context, tx *store.Tx, id int64) error {
	n, err := count(ctx, tx, `SELECT COUNT(*) FROM dids WHERE trunk_id = ?`, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrTrunkInUse
	}
	if v, err := config(ctx, tx, KeyEmergencyTrunk); err != nil {
		return err
	} else if v == idText(id) {
		return ErrTrunkInUse
	}
	if err := ForgetRoute(ctx, tx, idText(id)); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM trunks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTrunkNotFound
	}
	if err := store.DropConfig(ctx, tx, keyHostsWaiting+idText(id)); err != nil {
		return err
	}
	return s.forgetHosts(ctx, tx)
}

// ForgetRoute takes a trunk or a bridge ("b<id>") that goes out of every
// outbound rule.
func ForgetRoute(ctx context.Context, tx *store.Tx, route string) error {
	rules, err := listOutboundRules(ctx, tx, access.Scope{All: true})
	if err != nil {
		return err
	}
	for _, r := range rules {
		if i := slices.Index(r.TrunkIDs, route); i >= 0 {
			r.TrunkIDs = slices.Delete(r.TrunkIDs, i, i+1)
			ids, _ := json.Marshal(r.TrunkIDs)
			if _, err := tx.Exec(ctx, `UPDATE outbound_rules SET trunk_ids = ? WHERE id = ?`, string(ids), r.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// SetTrunkDepartments replaces the departments that may use a trunk.
func (s *Store) SetTrunkDepartments(ctx context.Context, tx *store.Tx, trunkID int64, list []TrunkDepartment) error {
	seen := map[int64]bool{}
	for _, d := range list {
		if seen[d.DepartmentID] || d.CallLimit < 0 || d.CallLimit > 10000 {
			return ErrLimitInvalid
		}
		seen[d.DepartmentID] = true
		if err := checkDepartment(ctx, tx, d.DepartmentID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM trunk_departments WHERE trunk_id = ?`, trunkID); err != nil {
		return err
	}
	for _, d := range list {
		if _, err := tx.Exec(ctx, `INSERT INTO trunk_departments (trunk_id, department_id, call_limit, created_at) VALUES (?, ?, ?, ?)`,
			trunkID, d.DepartmentID, d.CallLimit, store.TimeValue(s.now())); err != nil {
			return err
		}
	}
	return nil
}
