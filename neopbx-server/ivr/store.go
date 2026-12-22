package ivr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func init() {
	calling.RegisterDestinationKind(calling.DestinationKind{Name: Kind,
		Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
			m, err := Get(ctx, q, id)
			if errors.Is(err, ErrNotFound) {
				return 0, calling.ErrDestinationInvalid
			}
			return m.DepartmentID, err
		}, Departments: calling.DepartmentsIn("ivr_menus"), Retarget: func(ctx context.Context, tx *store.Tx, from, to calling.Destination) error {
			_, err := changeOptions(ctx, tx, from, &to)
			return err
		}})
	for _, c := range []string{"timeout", "invalid", "closed", "break", "holiday"} {
		calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "ivr_menus", KindColumn: c + "_kind",
			IDColumn: c + "_id", OnRelease: calling.ReleaseClear, Department: "department_id", Owner: Kind})
	}
	calling.RegisterDestinationRelease(releaseOptions)
	calling.RegisterOnward(Kind, func(ctx context.Context, q store.Querier, id int64) ([]calling.Destination, error) {
		m, err := Get(ctx, q, id)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		var out []calling.Destination
		for _, o := range m.Options {
			if o.Destination != nil {
				out = append(out, *o.Destination)
			}
		}
		return out, err
	})
	calling.RegisterMoveCheck(optionsOutside)
	announcements.RegisterUse(func(ctx context.Context, q store.Querier, add func(string, announcements.Use)) error {
		all, _, err := List(ctx, q, access.Scope{All: true}, 1000000, 0)
		for _, m := range all {
			for _, key := range m.prompts() {
				add(key, announcements.Use{Kind: Kind, ID: strconv.FormatInt(m.ID, 10), Name: m.Name, DepartmentID: m.DepartmentID})
			}
		}
		return err
	})
	// The number space names an IVR menu's number by the menu.
	calling.RegisterNumberNames(string(Kind), "ivr_menus")
}

// releaseOptions takes the keys that send calls to a destination that is
// being deleted out of every menu.
func releaseOptions(ctx context.Context, tx *store.Tx, d calling.Destination) (calling.Released, error) {
	return changeOptions(ctx, tx, d, nil)
}

func changeOptions(ctx context.Context, tx *store.Tx, d calling.Destination, replacement *calling.Destination) (calling.Released, error) {
	var out calling.Released
	all, _, err := List(ctx, tx, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return out, err
	}
	for _, m := range all {
		kept := m.Options[:0:0]
		changed := false
		for _, o := range m.Options {
			if o.Destination != nil && *o.Destination == d {
				changed = true
				if replacement == nil {
					out.Cleared++
					continue
				}
				o.Destination = replacement
			}
			kept = append(kept, o)
		}
		if !changed {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE ivr_menus SET options = ? WHERE id = ?`, jsonText(kept), m.ID); err != nil {
			return out, err
		}
	}
	return out, nil
}

// optionsOutside counts the menus outside the department dept whose keys
// send calls to the destination d.
func optionsOutside(ctx context.Context, q store.Querier, d calling.Destination, dept int64) (int, error) {
	all, _, err := List(ctx, q, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range all {
		if m.DepartmentID == dept {
			continue
		}
		for _, o := range m.Options {
			if o.Destination != nil && *o.Destination == d {
				n++
				break
			}
		}
	}
	return n, nil
}

// Store reads and writes menus. Writes take the route's transaction;
// after the commit the route calls calling.Store.Changed, which empties
// the cache the engine reads (Invalidate).
type Store struct {
	db  *store.DB
	now func() time.Time

	// cache is every menu and the departments' languages, read again in
	// the background after each change (Run), so the engine never waits
	// for the database (#383).
	cache *refresh.Cache[menuSnapshot]
}

// menuSnapshot is one reading of the menus.
type menuSnapshot struct {
	menus map[int64]Menu
	langs map[int64]string // the departments' languages
	// hidden are the extensions an admin hid in the phonebook, by id.
	hidden map[string]bool
}

// New returns the store of the menus.
func New(db *store.DB) *Store {
	s := &Store{db: db, now: time.Now}
	s.cache = refresh.New("ivr", s.load)
	return s
}

// Invalidate says the menus changed: Run reads them again in the
// background, or without Run the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// Run keeps the engine's reading of the menus current until ctx ends; the
// server runs it as a job.
func (s *Store) Run(ctx context.Context) { s.cache.Run(ctx) }

// Reads counts the readings of the table, for tests.
func (s *Store) Reads() int64 { return s.cache.Reads() }

func (s *Store) load(ctx context.Context) (menuSnapshot, error) {
	list, _, err := List(ctx, s.db, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return menuSnapshot{}, err
	}
	snap := menuSnapshot{menus: make(map[int64]Menu, len(list)), langs: map[int64]string{}}
	for _, x := range list {
		snap.menus[x.ID] = x
	}
	depts, _, err := access.ListDepartments(ctx, s.db, access.Scope{All: true}, 100000, 0)
	if err != nil {
		return menuSnapshot{}, err
	}
	for _, d := range depts {
		snap.langs[d.ID] = d.Language
	}
	if err := ownPromptSets(ctx, s.db, snap.menus); err != nil {
		return menuSnapshot{}, err
	}
	rows, err := s.db.Query(ctx, `SELECT id FROM extensions WHERE hide_in_phonebook = 1`)
	if err != nil {
		return menuSnapshot{}, err
	}
	defer rows.Close()
	snap.hidden = map[string]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return menuSnapshot{}, err
		}
		snap.hidden[strconv.FormatInt(id, 10)] = true
	}
	return snap, rows.Err()
}

// ownPromptSets lets no menu speak with another company's prompt set, also
// one it named before multi-company mode was switched on.
func ownPromptSets(ctx context.Context, q store.Querier, menus map[int64]Menu) error {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil || !multi {
		return err
	}
	rows, err := q.Query(ctx, `SELECT m.id FROM ivr_menus m JOIN prompt_sets p ON p.id = m.prompt_set_id
		WHERE p.department_id <> m.department_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		m := menus[id]
		m.PromptSetID = ""
		menus[id] = m
	}
	return rows.Err()
}

// Hidden lists the extensions an admin hid in the phonebook, from memory:
// no caller finds them by name (Resolver.Hidden).
func (s *Store) Hidden(ctx context.Context) (map[string]bool, error) {
	snap, err := s.cache.Get(ctx)
	return snap.hidden, err
}

// DepartmentLanguage is a department's language as the last reading has
// it; "" when it has none.
func (s *Store) DepartmentLanguage(id int64) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := s.cache.Get(ctx)
	if err != nil {
		return ""
	}
	return snap.langs[id]
}

// Menu returns a menu from memory, for the engine.
func (s *Store) Menu(ctx context.Context, id int64) (Menu, error) {
	snap, err := s.cache.Get(ctx)
	if err != nil {
		return Menu{}, err
	}
	m, ok := snap.menus[id]
	if !ok {
		return Menu{}, ErrNotFound
	}
	return m, nil
}

var columns = `m.id, m.number, m.department_id, m.name, m.language, m.prompt_set_id, m.greetings, m.options, m.language_rules, m.direct_dial,
	m.timeout_seconds, m.repeats, m.max_invalid, m.timeout_kind, m.timeout_id, m.invalid_kind, m.invalid_id, ` +
	calling.HoursColumns("m") + `, m.created_at, m.updated_at`

func optDest(kind, id string) *calling.Destination {
	if kind == "" {
		return nil
	}
	return &calling.Destination{Kind: kind, ID: id}
}

func destParts(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

func scan(row interface{ Scan(...any) error }) (Menu, error) {
	var m Menu
	var greetings, options, rules string
	var direct int
	var set sql.NullInt64
	var tk, ti, ik, ii string
	var h calling.ScanHours
	err := row.Scan(append(append([]any{&m.ID, &m.Number, &m.DepartmentID, &m.Name, &m.Language, &set, &greetings, &options, &rules,
		&direct, &m.TimeoutSeconds, &m.Repeats, &m.MaxInvalid, &tk, &ti, &ik, &ii}, h.Targets()...), &m.CreatedAt, &m.UpdatedAt)...)
	if err != nil {
		return m, err
	}
	m.DirectDial = direct == 1
	if set.Valid {
		m.PromptSetID = strconv.FormatInt(set.Int64, 10)
	}
	m.TimeoutDestination, m.InvalidDestination = optDest(tk, ti), optDest(ik, ii)
	m.OfficeHours = h.Hours()
	m.Greetings, m.Options, m.LanguageRules = []Greeting{}, []Option{}, []LanguageRule{}
	for _, f := range []struct {
		raw string
		to  any
	}{{greetings, &m.Greetings}, {options, &m.Options}, {rules, &m.LanguageRules}} {
		if err := json.Unmarshal([]byte(f.raw), f.to); err != nil {
			return m, fmt.Errorf("ivr menu %d: %w", m.ID, err)
		}
	}
	return m, nil
}

func count(ctx context.Context, q store.Querier, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRow(ctx, query, args...).Scan(&n)
	return n, err
}

// List lists the menus in scope by number, with the total.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Menu, int, error) {
	cond, args := scope.SQL("m.department_id")
	total, err := count(ctx, q, `SELECT COUNT(*) FROM ivr_menus m WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count ivr menus: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM ivr_menus m WHERE `+cond+` ORDER BY length(m.number), m.number LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list ivr menus: %w", err)
	}
	defer rows.Close()
	out := []Menu{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// Get reads one menu.
func Get(ctx context.Context, q store.Querier, id int64) (Menu, error) {
	m, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM ivr_menus m WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

var (
	rePrompt   = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)
	reLanguage = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
)

// ValidLanguage reports whether s is a language code a menu can take.
func ValidLanguage(s string) bool { return reLanguage.MatchString(s) }

// ValidPrompt reports whether s names a prompt.
func ValidPrompt(s string) bool { return rePrompt.MatchString(s) }

// check checks a menu before it is saved. old is the saved menu (nil for
// a new one), whose recordings the greetings keep.
func check(ctx context.Context, q store.Querier, m *Menu, old *Menu) error {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || utf8.RuneCountInString(m.Name) > 80 || strings.ContainsAny(m.Name, "\"<>\\;") ||
		strings.IndexFunc(m.Name, unicode.IsControl) >= 0 {
		return calling.ErrNameInvalid
	}
	if _, ok, err := access.GetDepartment(ctx, q, m.DepartmentID); err != nil {
		return err
	} else if !ok {
		return calling.ErrDepartmentInvalid
	}
	if err := calling.CheckInternalNumber(ctx, q, m.Number, m.DepartmentID); err != nil {
		return err
	}
	if m.Language != "" && !ValidLanguage(m.Language) {
		return ErrLanguageInvalid
	}
	if m.TimeoutSeconds == 0 {
		m.TimeoutSeconds = DefaultTimeoutSeconds
	}
	if m.MaxInvalid == 0 {
		m.MaxInvalid = DefaultMaxInvalid
	}
	if m.TimeoutSeconds < 1 || m.TimeoutSeconds > 60 || m.Repeats < 0 || m.Repeats > 5 || m.MaxInvalid < 1 || m.MaxInvalid > 10 {
		return ErrSettingsInvalid
	}
	if err := checkPromptSet(ctx, q, m); err != nil {
		return err
	}
	// Greetings: one per language; a recording stays with its language.
	if len(m.Greetings) > 30 {
		return ErrGreetingInvalid
	}
	seen := map[string]bool{}
	for i := range m.Greetings {
		g := &m.Greetings[i]
		if seen[g.Language] || (g.Language != "" && !ValidLanguage(g.Language)) || (g.Prompt != "" && !ValidPrompt(g.Prompt)) {
			return ErrGreetingInvalid
		}
		seen[g.Language] = true
		g.HasRecording = false
		if old != nil {
			for _, og := range old.Greetings {
				if og.Language == g.Language {
					g.HasRecording = og.HasRecording
				}
			}
		}
	}
	// Options: one per key.
	if len(m.Options) > len(Keys) {
		return ErrOptionInvalid
	}
	keys := map[string]bool{}
	for i := range m.Options {
		o := &m.Options[i]
		if !slices.Contains(Keys, o.Key) || keys[o.Key] || !slices.Contains(Actions, o.Action) ||
			(o.Prompt != "" && !ValidPrompt(o.Prompt)) {
			return ErrOptionInvalid
		}
		keys[o.Key] = true
		switch o.Action {
		case ActionDestination:
			if o.Destination == nil {
				return ErrOptionInvalid
			}
		case ActionLanguage:
			if !ValidLanguage(o.Language) {
				return ErrOptionInvalid
			}
		default:
			o.Destination = nil
		}
		if o.Action != ActionLanguage {
			o.Language = ""
		}
		if err := calling.CheckDestination(ctx, q, o.Destination, m.DepartmentID); err != nil {
			return err
		}
	}
	slices.SortStableFunc(m.Options, func(a, b Option) int {
		return slices.Index(Keys, a.Key) - slices.Index(Keys, b.Key)
	})
	if err := announcements.Check(ctx, q, m.DepartmentID, m.prompts()...); errors.Is(err, announcements.ErrInvalid) {
		return ErrAnnouncementInvalid
	} else if err != nil {
		return err
	}
	if len(m.LanguageRules) > 20 {
		return ErrLanguageInvalid
	}
	for _, r := range m.LanguageRules {
		if !numbering.ValidPattern(r.CallerPattern) || !ValidLanguage(r.Language) {
			return ErrLanguageInvalid
		}
	}
	for _, d := range []*calling.Destination{m.TimeoutDestination, m.InvalidDestination} {
		if err := calling.CheckDestination(ctx, q, d, m.DepartmentID); err != nil {
			return err
		}
	}
	if err := m.OfficeHours.Check(ctx, q, m.DepartmentID); err != nil {
		return err
	}
	return checkLoop(ctx, q, *m)
}

// prompts are the prompts the menu's greetings and options name.
func (m Menu) prompts() []string {
	var out []string
	for _, g := range m.Greetings {
		out = append(out, g.Prompt)
	}
	for _, o := range m.Options {
		out = append(out, o.Prompt)
	}
	return out
}

// checkPromptSet refuses a prompt set that does not exist or, in
// multi-company mode, is another company's.
func checkPromptSet(ctx context.Context, q store.Querier, m *Menu) error {
	if m.PromptSetID == "" {
		return nil
	}
	id, err := strconv.ParseInt(m.PromptSetID, 10, 64)
	if err != nil || id <= 0 {
		return ErrPromptSetInvalid
	}
	var dept int64
	err = q.QueryRow(ctx, `SELECT department_id FROM prompt_sets WHERE id = ?`, id).Scan(&dept)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPromptSetInvalid
	}
	if err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if multi && dept != m.DepartmentID {
		return ErrPromptSetInvalid
	}
	return nil
}

// checkLoop refuses a menu from which a caller who presses nothing comes
// back to it: through timeout destinations and the destinations of
// office hours, which take calls without a key.
func checkLoop(ctx context.Context, q store.Querier, m Menu) error {
	all, _, err := List(ctx, q, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return err
	}
	byID := map[string]Menu{}
	for _, x := range all {
		byID[strconv.FormatInt(x.ID, 10)] = x
	}
	self := strconv.FormatInt(m.ID, 10)
	if m.ID != 0 {
		byID[self] = m
	}
	next := func(x Menu) []string {
		var out []string
		for _, d := range []*calling.Destination{x.TimeoutDestination, x.ClosedDestination, x.BreakDestination, x.HolidayDestination} {
			if d != nil && d.Kind == Kind {
				out = append(out, d.ID)
			}
		}
		return out
	}
	seen := map[string]bool{}
	queue := next(m)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == self && m.ID != 0 {
			return ErrLoop
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if x, ok := byID[id]; ok {
			queue = append(queue, next(x)...)
		}
	}
	return nil
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m Menu) values() []any {
	tk, ti := destParts(m.TimeoutDestination)
	ik, ii := destParts(m.InvalidDestination)
	var set any
	if id, err := strconv.ParseInt(m.PromptSetID, 10, 64); err == nil {
		set = id
	}
	return append([]any{m.Number, m.DepartmentID, m.Name, m.Language, set, jsonText(m.Greetings), jsonText(m.Options),
		jsonText(m.LanguageRules), boolInt(m.DirectDial), m.TimeoutSeconds, m.Repeats, m.MaxInvalid, tk, ti, ik, ii},
		m.OfficeHours.Values()...)
}

const fieldColumns = `number, department_id, name, language, prompt_set_id, greetings, options, language_rules, direct_dial, timeout_seconds,
	repeats, max_invalid, timeout_kind, timeout_id, invalid_kind, invalid_id, schedule_id, closed_kind, closed_id, break_kind,
	break_id, holiday_kind, holiday_id`

// Create adds a menu and reserves its number.
func (s *Store) Create(ctx context.Context, tx *store.Tx, m Menu) (int64, error) {
	if m.Greetings == nil {
		m.Greetings = []Greeting{{Prompt: "ivr.welcome"}}
	}
	if m.Options == nil {
		m.Options = []Option{}
	}
	if m.LanguageRules == nil {
		m.LanguageRules = []LanguageRule{}
	}
	if err := check(ctx, tx, &m, nil); err != nil {
		return 0, err
	}
	if _, taken, err := calling.Lookup(ctx, tx, m.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, calling.ErrNumberTaken
	}
	now := store.TimeValue(s.now())
	args := append(m.values(), now, now)
	id, err := tx.Insert(ctx, `INSERT INTO ivr_menus (`+fieldColumns+`, created_at, updated_at) VALUES (`+
		strings.TrimSuffix(strings.Repeat("?, ", len(args)), ", ")+`)`, args...)
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, m.Number, Kind, id, m.DepartmentID, s.now); err != nil {
		return 0, err
	}
	return id, nil
}

// Update saves a menu and moves its number.
func (s *Store) Update(ctx context.Context, tx *store.Tx, m Menu) error {
	old, err := Get(ctx, tx, m.ID)
	if err != nil {
		return err
	}
	if err := check(ctx, tx, &m, &old); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, Kind, m.ID, m.Number, m.DepartmentID); err != nil {
		return err
	}
	sets := strings.ReplaceAll(fieldColumns, ",", " = ?,") + " = ?"
	_, err = tx.Exec(ctx, `UPDATE ivr_menus SET `+sets+`, updated_at = ? WHERE id = ?`,
		append(m.values(), store.TimeValue(s.now()), m.ID)...)
	return err
}

// SetRecording marks whether a greeting of a language ("" for the
// default one) has a recording. A greeting the menu lacks is added.
func (s *Store) SetRecording(ctx context.Context, tx *store.Tx, id int64, language string, has bool) error {
	m, err := Get(ctx, tx, id)
	if err != nil {
		return err
	}
	found := false
	for i := range m.Greetings {
		if m.Greetings[i].Language == language {
			m.Greetings[i].HasRecording, found = has, true
		}
	}
	if !found {
		if !has {
			return nil
		}
		m.Greetings = append(m.Greetings, Greeting{Language: language, HasRecording: true})
	}
	_, err = tx.Exec(ctx, `UPDATE ivr_menus SET greetings = ?, updated_at = ? WHERE id = ?`, jsonText(m.Greetings),
		store.TimeValue(s.now()), id)
	return err
}

// Delete removes a menu and frees its number. What sent calls to it lets
// go: DIDs and trunks lose the destination, inbound rules go, keys of
// other menus are taken out (calling.ReleaseDestination).
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM ivr_menus WHERE id = ?`, id)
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
