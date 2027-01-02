package callflows

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

func init() {
	calling.RegisterDestinationKind(calling.DestinationKind{Name: Kind,
		Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
			f, err := Get(ctx, q, id)
			if errors.Is(err, ErrNotFound) {
				return 0, calling.ErrDestinationInvalid
			}
			return f.DepartmentID, err
		}, Departments: calling.DepartmentsIn("call_flows")})
	// The number space names a call flow's number by the flow.
	calling.RegisterNumberNames(Kind, "call_flows")
	calling.RegisterOnward(Kind, func(ctx context.Context, q store.Querier, id int64) ([]calling.Destination, error) {
		f, err := Get(ctx, q, id)
		if errors.Is(err, ErrNotFound) || (err == nil && f.PublishedVersion == 0) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		d, _, err := GetVersion(ctx, q, id, f.PublishedVersion)
		if err != nil {
			return nil, err
		}
		return Targets(d), nil
	})
}

// Flow is a row of call_flows: the flow's number and name, and which
// version is published.
type Flow struct {
	ID           int64  `json:"id,string"`
	Number       string `json:"number"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	// PublishedVersion is the version calls run; 0 while none is
	// published, and calls to the number then hear that the service is
	// not available.
	PublishedVersion int `json:"published_version"`
	// DraftChanged is true while the draft differs from the published
	// version.
	DraftChanged   bool       `json:"draft_changed"`
	DraftUpdatedAt httpx.Time `json:"draft_updated_at"`
	DraftUpdatedBy string     `json:"draft_updated_by"`
	CreatedAt      httpx.Time `json:"created_at"`
	UpdatedAt      httpx.Time `json:"updated_at"`
}

// Version is a published version of a flow.
type Version struct {
	Version        int        `json:"version"`
	Note           string     `json:"note"`
	PublishedAt    httpx.Time `json:"published_at"`
	PublishedBy    string     `json:"published_by"`
	SMSUnavailable string     `json:"sms_unavailable,omitempty"`
}

// SealPurpose is the purpose of the key the flows' secrets are sealed
// with.
const SealPurpose = "neopbx call flow secrets"

// MaxSecrets is how many secrets one flow may keep.
const MaxSecrets = 20

var reSecretName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// Store reads and writes call flows. Writes take the route's transaction;
// after the commit the route calls calling.Store.Changed, which empties
// the programs the engine keeps (Invalidate).
type Store struct {
	db     *store.DB
	sealer *auth.Sealer
	now    func() time.Time
	// Runtime runs the flows in the engine; the routes give it the calls
	// that try a draft.
	Runtime *Runtime

	// cache is every flow, read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[map[int64]*Running]
}

// Running is what the engine runs for a flow: its published version,
// compiled, and the flow's secrets in the clear with the host each may
// go to.
type Running struct {
	Flow    Flow
	Program *Program
	Secrets map[string]string
	// Hosts names the host of each secret; a request to any other host
	// does not get it (#587).
	Hosts map[string]string
}

// New returns the store of call flows. serverSecret seals their secrets.
func New(db *store.DB, serverSecret string) (*Store, error) {
	sealer, err := auth.NewSealerFor(serverSecret, SealPurpose)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, sealer: sealer, now: time.Now}
	s.cache = refresh.New("callflows", s.load)
	return s, nil
}

// DB is the database.
func (s *Store) DB() *store.DB { return s.db }

// Invalidate says the tables changed: KeepCurrent reads them again in the
// background, or without it the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job.
func (s *Store) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Running returns a flow's published version for the engine, compiled,
// from memory. ErrNotPublished when the flow has none.
func (s *Store) Running(ctx context.Context, id int64) (*Running, error) {
	flows, err := s.cache.Get(ctx)
	if err != nil {
		return nil, err
	}
	r, ok := flows[id]
	if !ok {
		return nil, ErrNotFound
	}
	if r.Program == nil {
		return r, ErrNotPublished
	}
	return r, nil
}

func ScopedEnv(ctx context.Context, q store.Querier, flowID, dept int64) (Env, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return Env{}, err
	}
	names := []string{}
	if flowID != 0 {
		if names, err = SecretNames(ctx, q, flowID); err != nil {
			return Env{}, err
		}
	}
	env := Env{
		Destination:  func(d calling.Destination) error { return calling.CheckDestination(ctx, q, &d, dept) },
		Announcement: func(key string) bool { return announcements.Check(ctx, q, dept, key) == nil },
		Schedule: func(id string) bool {
			s, err := schedules.GetText(ctx, q, id)
			return err == nil && (!multi || s.DepartmentID == dept)
		},
		Extension: func(id string) bool {
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil {
				return false
			}
			x, err := calling.GetExtension(ctx, q, n)
			return err == nil && (!multi || x.DepartmentID == dept)
		},
		Queue: func(id string) bool {
			return calling.CheckDestination(ctx, q, &calling.Destination{Kind: "queue", ID: id}, dept) == nil
		},
		Flow: func(id string) bool {
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil || n == flowID {
				return false
			}
			f, err := Get(ctx, q, n)
			return err == nil && f.DepartmentID == dept
		},
		Others: func() (map[string]*Program, error) {
			return publishedPrograms(ctx, q, `f.department_id = ? AND f.id <> ?`, dept, flowID)
		},
		Self: func() string {
			if flowID == 0 {
				return ""
			}
			return strconv.FormatInt(flowID, 10)
		}(),
		SendsTo: func(d calling.Destination) []calling.Destination {
			out, _ := calling.Onward(ctx, q, d)
			return out
		},
		Secrets: names,
	}
	return env, nil
}

// ErrDraftHasProblems says a draft has errors, so no call can run it.
var ErrDraftHasProblems = &Problem{Status: 422, Code: "call_flow_has_problems"}

// DraftRunning is a flow's draft as the engine runs it, with the flow's
// secrets, for a call the person who edits it places to try it. A draft
// with errors answers ErrDraftHasProblems.
func (s *Store) DraftRunning(ctx context.Context, id int64) (*Running, error) {
	f, err := Get(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	doc, err := Draft(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	secrets, hosts, err := s.secretValues(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	env, err := ScopedEnv(ctx, s.db, id, f.DepartmentID)
	if err != nil {
		return nil, err
	}
	env.Providers, env.TextToSpeech, env.SpeechToText = Providers, true, true
	prog, fs := Check(doc, env)
	if HasErrors(fs) {
		return nil, ErrDraftHasProblems
	}
	return &Running{Flow: f, Program: prog, Secrets: secrets, Hosts: hosts}, nil
}

func (s *Store) load(ctx context.Context) (map[int64]*Running, error) {
	flows, _, err := List(ctx, s.db, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*Running, len(flows))
	for _, f := range flows {
		r := &Running{Flow: f, Secrets: map[string]string{}, Hosts: map[string]string{}}
		out[f.ID] = r
		if f.PublishedVersion == 0 {
			continue
		}
		doc, _, err := GetVersion(ctx, s.db, f.ID, f.PublishedVersion)
		if err != nil {
			return nil, err
		}
		secrets, hosts, err := s.secretValues(ctx, s.db, f.ID)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(secrets))
		for n := range secrets {
			names = append(names, n)
		}
		prog, _ := Check(doc, Env{Secrets: names, Providers: Providers, TextToSpeech: true, SpeechToText: true})
		r.Program, r.Secrets, r.Hosts = prog, secrets, hosts
	}
	return out, nil
}

// LimitedNumbers lists the flows of the scope, by name, whose published
// version has a step that reaches internal numbers because the number comes
// from the caller and nobody chose what the step may reach.
func LimitedNumbers(ctx context.Context, q store.Querier, scope access.Scope) ([]Flow, error) {
	programs, err := publishedPrograms(ctx, q, `1 = 1`)
	if err != nil {
		return nil, err
	}
	var out []Flow
	for id, o := range originsAcross(programs) {
		if !programs[id].limitedNumbers(o) {
			continue
		}
		n, _ := strconv.ParseInt(id, 10, 64)
		f, err := Get(ctx, q, n)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err == nil && scope.Contains(f.DepartmentID) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b Flow) int { return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

// unreadable are the published versions publishedPrograms warned about, by flow
// and version: once each is enough.
var unreadable sync.Map

// publishedPrograms compiles the published versions of the flows (f) a condition
// takes, by id. A stored one that cannot be read is left out and logged.
func publishedPrograms(ctx context.Context, q store.Querier, cond string, args ...any) (map[string]*Program, error) {
	rows, err := q.Query(ctx, `SELECT f.id, v.version, v.document FROM call_flows f JOIN call_flow_versions v ON v.flow_id = f.id AND v.version = f.published_version
		WHERE `+cond, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*Program{}
	for rows.Next() {
		var id int64
		var version int
		var raw string
		if err := rows.Scan(&id, &version, &raw); err != nil {
			return nil, err
		}
		doc, err := readStored(raw)
		if err != nil {
			if _, said := unreadable.LoadOrStore([2]int64{id, int64(version)}, true); !said {
				slog.Warn("call flows: a published version cannot be read", "flow", id, "version", version, "err", err)
			}
			continue
		}
		out[strconv.FormatInt(id, 10)], _ = Check(doc, Env{})
	}
	return out, rows.Err()
}

const columns = `f.id, f.number, f.department_id, f.name, f.description, f.published_version, f.draft_changed,
	f.draft_updated_at, f.draft_updated_by, f.created_at, f.updated_at`

func scan(row interface{ Scan(...any) error }) (Flow, error) {
	var f Flow
	var changed int
	err := row.Scan(&f.ID, &f.Number, &f.DepartmentID, &f.Name, &f.Description, &f.PublishedVersion, &changed,
		&f.DraftUpdatedAt, &f.DraftUpdatedBy, &f.CreatedAt, &f.UpdatedAt)
	f.DraftChanged = changed == 1
	return f, err
}

// List lists the flows in scope by number, with the total. search, when
// not empty, keeps those whose number or name holds it.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int, search ...string) ([]Flow, int, error) {
	cond, args := scope.SQL("f.department_id")
	if len(search) > 0 && strings.TrimSpace(search[0]) != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(strings.TrimSpace(search[0]))) + "%"
		cond += ` AND (` + store.LowerFor("f.name", search[0]) + ` LIKE ? ESCAPE '\' OR f.number LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM call_flows f WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count call flows: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM call_flows f WHERE `+cond+
		` ORDER BY length(f.number), f.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list call flows: %w", err)
	}
	defer rows.Close()
	out := []Flow{}
	for rows.Next() {
		f, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// Get reads one flow.
func Get(ctx context.Context, q store.Querier, id int64) (Flow, error) {
	f, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM call_flows f WHERE f.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// Draft reads a flow's draft.
func Draft(ctx context.Context, q store.Querier, id int64) (Document, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT draft FROM call_flows WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, err
	}
	return readStored(raw)
}

// readStored reads a document the server wrote. It was checked against
// the format when it was saved, so it reads without the strict rules.
func readStored(raw string) (Document, error) {
	var d Document
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return d, fmt.Errorf("call flow document: %w", err)
	}
	d.normalize()
	return d, nil
}

// Versions lists a flow's published versions, newest first.
func Versions(ctx context.Context, q store.Querier, id int64, limit, offset int, restriction func(Document) string) ([]Version, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_versions WHERE flow_id = ?`, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	document := "''"
	if restriction != nil {
		document = "document"
	}
	rows, err := q.Query(ctx, `SELECT version, note, published_at, published_by, `+document+` FROM call_flow_versions WHERE flow_id = ?
		ORDER BY version DESC LIMIT ? OFFSET ?`, id, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		var raw string
		if err := rows.Scan(&v.Version, &v.Note, &v.PublishedAt, &v.PublishedBy, &raw); err != nil {
			return nil, 0, err
		}
		if restriction != nil {
			doc, err := readStored(raw)
			if err != nil {
				return nil, 0, err
			}
			v.SMSUnavailable = restriction(doc)
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

// GetVersion reads one published version with its document.
func GetVersion(ctx context.Context, q store.Querier, id int64, version int) (Document, Version, error) {
	var raw string
	v := Version{Version: version}
	err := q.QueryRow(ctx, `SELECT document, note, published_at, published_by FROM call_flow_versions WHERE flow_id = ? AND version = ?`,
		id, version).Scan(&raw, &v.Note, &v.PublishedAt, &v.PublishedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, v, ErrVersionNotFound
	}
	if err != nil {
		return Document{}, v, err
	}
	d, err := readStored(raw)
	return d, v, err
}

// ErrNameInvalid and the other checks of a flow's fields come from core
// calling, so they read the same as for every other numbered thing.

func checkFlow(ctx context.Context, q store.Querier, f *Flow) error {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" || utf8.RuneCountInString(f.Name) > 80 || strings.ContainsAny(f.Name, "\"<>\\;") ||
		strings.IndexFunc(f.Name, unicode.IsControl) >= 0 {
		return calling.ErrNameInvalid
	}
	f.Description = strings.TrimSpace(f.Description)
	if utf8.RuneCountInString(f.Description) > 500 || strings.IndexFunc(f.Description, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n'
	}) >= 0 {
		return ErrDescriptionInvalid
	}
	if _, ok, err := access.GetDepartment(ctx, q, f.DepartmentID); err != nil {
		return err
	} else if !ok {
		return calling.ErrDepartmentInvalid
	}
	return calling.CheckInternalNumber(ctx, q, f.Number, f.DepartmentID)
}

// ErrDescriptionInvalid refuses a description that is too long or holds
// control characters.
var ErrDescriptionInvalid = &Problem{Status: 400, Code: "call_flow_description_invalid"}

func init() { Refusals = append(Refusals, ErrDescriptionInvalid) }

// Create adds a flow with a draft and reserves its number.
func (s *Store) Create(ctx context.Context, tx *store.Tx, f Flow, draft Document, by string) (int64, error) {
	if err := checkFlow(ctx, tx, &f); err != nil {
		return 0, err
	}
	if err := checkChildren(ctx, tx, f.DepartmentID, draft); err != nil {
		return 0, err
	}
	if _, taken, err := calling.Lookup(ctx, tx, f.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, calling.ErrNumberTaken
	}
	now := store.TimeValue(s.now())
	id, err := tx.Insert(ctx, `INSERT INTO call_flows (number, department_id, name, description, draft, published_version,
		draft_changed, draft_updated_at, draft_updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, 1, ?, ?, ?, ?)`,
		f.Number, f.DepartmentID, f.Name, f.Description, string(draft.JSON()), now, by, now, now)
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, f.Number, Kind, id, f.DepartmentID, s.now); err != nil {
		return 0, err
	}
	return id, nil
}

// Update saves a flow's number, name, description and department, and
// moves its number.
func (s *Store) Update(ctx context.Context, tx *store.Tx, f Flow) error {
	if _, err := Get(ctx, tx, f.ID); err != nil {
		return err
	}
	if err := checkFlow(ctx, tx, &f); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, Kind, f.ID, f.Number, f.DepartmentID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE call_flows SET number = ?, department_id = ?, name = ?, description = ?, updated_at = ? WHERE id = ?`,
		f.Number, f.DepartmentID, f.Name, f.Description, store.TimeValue(s.now()), f.ID)
	return err
}

func checkChildren(ctx context.Context, tx *store.Tx, department int64, doc Document) error {
	for _, node := range doc.Nodes {
		if node.Type != TypeSubFlow {
			continue
		}
		var config SubFlowConfig
		if json.Unmarshal(node.Config, &config) != nil || config.FlowID == "" {
			continue
		}
		id, err := strconv.ParseInt(config.FlowID, 10, 64)
		if err != nil {
			return ErrDraftHasProblems
		}
		child, err := Get(ctx, tx, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err != nil || child.DepartmentID != department {
			return ErrDraftHasProblems
		}
	}
	return nil
}

// SaveDraft replaces a flow's draft. A draft with problems is saved too;
// only publishing needs a clean one. A request whose URL now goes to
// another host loses the secrets it names, unless they are already bound
// to the new host (#587); cleared lists them.
func (s *Store) SaveDraft(ctx context.Context, tx *store.Tx, id int64, d Document, by string) (cleared []string, err error) {
	f, err := Get(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := checkChildren(ctx, tx, f.DepartmentID, d); err != nil {
		return nil, err
	}
	before, err := Draft(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if cleared, err = s.clearMovedSecrets(ctx, tx, id, before, d); err != nil {
		return nil, err
	}
	raw := d.JSON()
	changed, err := s.differs(ctx, tx, f, raw)
	if err != nil {
		return nil, err
	}
	now := store.TimeValue(s.now())
	_, err = tx.Exec(ctx, `UPDATE call_flows SET draft = ?, draft_changed = ?, draft_updated_at = ?, draft_updated_by = ?, updated_at = ?
		WHERE id = ?`, string(raw), boolInt(changed), now, by, now, id)
	return cleared, err
}

// clearMovedSecrets removes the secrets of requests whose host the new
// draft changed, unless a secret is bound to the new host already.
func (s *Store) clearMovedSecrets(ctx context.Context, tx *store.Tx, id int64, before, after Document) ([]string, error) {
	moved := movedSecrets(before, after)
	if len(moved) == 0 {
		return nil, nil
	}
	_, hosts, err := s.secretHosts(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var out []string
	for name, host := range moved {
		bound, ok := hosts[name]
		if !ok || (host != "" && bound == host) {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM call_flow_secrets WHERE flow_id = ? AND name = ?`, id, name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// differs reports whether a draft differs from the published version.
func (s *Store) differs(ctx context.Context, q store.Querier, f Flow, draft []byte) (bool, error) {
	if f.PublishedVersion == 0 {
		return true, nil
	}
	var raw string
	if err := q.QueryRow(ctx, `SELECT document FROM call_flow_versions WHERE flow_id = ? AND version = ?`, f.ID,
		f.PublishedVersion).Scan(&raw); err != nil {
		return false, err
	}
	return !sameForCalls([]byte(raw), draft), nil
}

// sameForCalls tells whether two stored documents do the same with a call:
// a step that only stands elsewhere on the map is nothing to publish.
func sameForCalls(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	bare := func(raw []byte) []byte {
		var d Document
		if json.Unmarshal(raw, &d) != nil {
			return raw
		}
		for i := range d.Nodes {
			d.Nodes[i].Offset = nil
		}
		return d.JSON()
	}
	return bytes.Equal(bare(a), bare(b))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// publishLockClass is the class of the PostgreSQL transaction lock that
// LockPublishing takes.
const publishLockClass = 1314150489

// LockPublishing makes publishing a flow and deleting a destination wait
// for each other until the end of the transaction, so a delete cannot
// slip between a publish's check of what the flow names and its save, nor
// a publish between a delete's check of the published flows and the
// delete (#1763). A publisher takes it before it checks the document in
// the same transaction; refuseWhilePublished takes it before it reads the
// published flows. SQLite has one writer, so it takes nothing there.
func LockPublishing(ctx context.Context, tx *store.Tx) error {
	if tx.Pick("", "postgres") == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(?, 0)`, publishLockClass)
	return err
}

// Publish makes a document the flow's next version, which calls run from
// the commit on. The caller took LockPublishing and checked the document
// in the same transaction.
func (s *Store) Publish(ctx context.Context, tx *store.Tx, id int64, d Document, note, by string) (int, error) {
	if err := LockPublishing(ctx, tx); err != nil {
		return 0, err
	}
	f, err := Get(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if err := checkChildren(ctx, tx, f.DepartmentID, d); err != nil {
		return 0, err
	}
	var last int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM call_flow_versions WHERE flow_id = ?`, id).Scan(&last); err != nil {
		return 0, err
	}
	version := last + 1
	now := store.TimeValue(s.now())
	raw := d.JSON()
	if _, err := tx.Insert(ctx, `INSERT INTO call_flow_versions (flow_id, version, document, note, published_at, published_by)
		VALUES (?, ?, ?, ?, ?, ?)`, id, version, string(raw), strings.TrimSpace(note), now, by); err != nil {
		return 0, err
	}
	var draft string
	if err := tx.QueryRow(ctx, `SELECT draft FROM call_flows WHERE id = ?`, id).Scan(&draft); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `UPDATE call_flows SET published_version = ?, draft_changed = ?, updated_at = ? WHERE id = ?`,
		version, boolInt(!sameForCalls([]byte(draft), raw)), now, f.ID)
	return version, err
}

// LoadVersion puts a published version into the draft, for editing it
// again.
func (s *Store) LoadVersion(ctx context.Context, tx *store.Tx, id int64, version int, by string) error {
	d, _, err := GetVersion(ctx, tx, id, version)
	if err != nil {
		return err
	}
	_, err = s.SaveDraft(ctx, tx, id, d, by)
	return err
}

// Delete removes a flow with its versions and secrets, frees its number,
// and lets go of what sent calls to it.
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	// Before any row: a publish of this flow holds the lock and then
	// writes the flow's row.
	if err := LockPublishing(ctx, tx); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM call_flow_secrets WHERE flow_id = ?`, `DELETE FROM call_flow_versions WHERE flow_id = ?`} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(ctx, `DELETE FROM call_flows WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: Kind, ID: strconv.FormatInt(id, 10)}); err != nil {
		return err
	}
	return calling.Release(ctx, tx, Kind, id)
}

// Secret is a secret of a flow without its value: its name and the one
// host requests may send it to.
type Secret struct {
	Name string `json:"name"`
	Host string `json:"host"`
}

// Secrets lists a flow's secrets, sorted by name. Their values never
// leave the server except in the requests the flow sends to their host.
func Secrets(ctx context.Context, q store.Querier, id int64) ([]Secret, error) {
	rows, err := q.Query(ctx, `SELECT name, host FROM call_flow_secrets WHERE flow_id = ? ORDER BY name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Secret{}
	for rows.Next() {
		var x Secret
		if err := rows.Scan(&x.Name, &x.Host); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SecretNames lists the names of a flow's secrets, sorted.
func SecretNames(ctx context.Context, q store.Querier, id int64) ([]string, error) {
	list, err := Secrets(ctx, q, id)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.Name
	}
	return out, nil
}

// secretHosts reads the sealed values and the hosts of a flow's secrets.
func (s *Store) secretHosts(ctx context.Context, q store.Querier, id int64) (map[string]string, map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT name, value, host FROM call_flow_secrets WHERE flow_id = ?`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	sealed, hosts := map[string]string{}, map[string]string{}
	for rows.Next() {
		var n, v, h string
		if err := rows.Scan(&n, &v, &h); err != nil {
			return nil, nil, err
		}
		sealed[n], hosts[n] = v, h
	}
	return sealed, hosts, rows.Err()
}

func (s *Store) secretValues(ctx context.Context, q store.Querier, id int64) (map[string]string, map[string]string, error) {
	sealed, hosts, err := s.secretHosts(ctx, q, id)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]string, len(sealed))
	for n, v := range sealed {
		plain, err := s.sealer.Open(v)
		if err != nil {
			return nil, nil, fmt.Errorf("call flow %d secret %s: %w", id, n, err)
		}
		out[n] = plain
	}
	return out, hosts, nil
}

// SecretValues returns a flow's secrets in the clear and the host of
// each, for a test run.
func (s *Store) SecretValues(ctx context.Context, id int64) (map[string]string, map[string]string, error) {
	return s.secretValues(ctx, s.db, id)
}

// SetSecret keeps a secret of a flow, sealed, bound to one host (#587).
// Without a host it takes the host the draft's requests that name it go
// to; ErrSecretHost when they name none or several. created is true for
// a new name.
func (s *Store) SetSecret(ctx context.Context, tx *store.Tx, id int64, name, value, host string) (Secret, bool, error) {
	if !reSecretName.MatchString(name) || value == "" || len(value) > 4096 || strings.ContainsAny(value, "\r\n") {
		return Secret{}, false, ErrSecretInvalid
	}
	if _, err := Get(ctx, tx, id); err != nil {
		return Secret{}, false, err
	}
	if strings.TrimSpace(host) != "" {
		h, ok := NormalizeHost(host)
		if !ok {
			return Secret{}, false, ErrSecretHost
		}
		host = h
	} else {
		draft, err := Draft(ctx, tx, id)
		if err != nil {
			return Secret{}, false, err
		}
		if host, err = SecretHostIn(draft, name); err != nil {
			return Secret{}, false, err
		}
	}
	out := Secret{Name: name, Host: host}
	sealed, err := s.sealer.Seal(value)
	if err != nil {
		return out, false, err
	}
	now := store.TimeValue(s.now())
	res, err := tx.Exec(ctx, `UPDATE call_flow_secrets SET value = ?, host = ?, updated_at = ? WHERE flow_id = ? AND name = ?`,
		sealed, host, now, id, name)
	if err != nil {
		return out, false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return out, false, nil
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_secrets WHERE flow_id = ?`, id).Scan(&count); err != nil {
		return out, false, err
	}
	if count >= MaxSecrets {
		return out, false, ErrTooManySecrets
	}
	_, err = tx.Insert(ctx, `INSERT INTO call_flow_secrets (flow_id, name, value, host, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, sealed, host, now)
	return out, true, err
}

// DeleteSecret removes a secret of a flow.
func (s *Store) DeleteSecret(ctx context.Context, tx *store.Tx, id int64, name string) error {
	res, err := tx.Exec(ctx, `DELETE FROM call_flow_secrets WHERE flow_id = ? AND name = ?`, id, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSecretNotFound
	}
	return nil
}

// CheckDraftSince refuses a save or a publish that started from a draft
// older than the stored one (since is the draft_updated_at the editor
// loaded; "" checks nothing): someone else saved it meanwhile (#1019).
// On PostgreSQL the row stays locked until the transaction ends, so two
// saves cannot both pass.
func CheckDraftSince(ctx context.Context, tx *store.Tx, id int64, since string) error {
	if since == "" {
		return nil
	}
	want, err := time.Parse(time.RFC3339Nano, since)
	if err != nil {
		return ErrDraftChanged
	}
	var cur httpx.Time
	if err := tx.QueryRow(ctx, `SELECT draft_updated_at FROM call_flows WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&cur); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !cur.Time.Truncate(time.Millisecond).Equal(want.Truncate(time.Millisecond)) {
		return ErrDraftChanged
	}
	return nil
}
