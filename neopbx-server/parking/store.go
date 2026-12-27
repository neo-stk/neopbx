// Package parking keeps the shared parking slots in the store and gives
// them to the call engine (engine/park.go), to Asterisk's configuration
// (a BLF hint per slot) and to the API. docs/parking.md describes the
// feature.
package parking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
)

// Slot is a shared parking slot as the API answers it.
type Slot struct {
	ID             string `json:"id"`
	DepartmentID   string `json:"department_id"`
	Number         string `json:"number"`
	Name           string `json:"name"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Capacity       int    `json:"capacity"`
	MusicClass     string `json:"music_class"`
	// ReturnDestination is where a call goes when its time is up; nil
	// rings the parker.
	ReturnDestination *calling.Destination `json:"return_destination"`
	// Calls are the calls parked there now, oldest first.
	Calls     []ParkedCall `json:"calls"`
	CreatedAt httpx.Time   `json:"created_at"`
	UpdatedAt httpx.Time   `json:"updated_at"`
}

// Party is one side of a parked call.
type Party struct {
	ExtensionID string `json:"extension_id"`
	Extension   string `json:"extension"`
	Name        string `json:"name"`
	Number      string `json:"number"`
}

// ParkedCall is a call that waits on a slot.
type ParkedCall struct {
	CallID    string     `json:"call_id"`
	SlotID    string     `json:"slot_id"`
	Party     Party      `json:"party"`
	Parker    Party      `json:"parker"`
	ParkedAt  httpx.Time `json:"parked_at"`
	ReturnsAt httpx.Time `json:"returns_at"`
}

// Settings are the server's parking settings.
type Settings struct {
	ParkCode       string `json:"park_code"`
	RetrieveCode   string `json:"retrieve_code"`
	MaxParkedCalls int    `json:"max_parked_calls"`
}

// KeyMaxParked is the setting of the limit in server_config. The codes
// are rows of the feature code table (package forwarding), features
// FeaturePark and FeatureRetrieve.
const KeyMaxParked = "parking.max_parked_calls"

// The features of the parking codes in the feature code table.
const (
	FeaturePark     = "park"
	FeatureRetrieve = "park.retrieve"
)

// Limits of a slot.
const (
	MinTimeout     = 10
	MaxTimeout     = 3600
	DefaultTimeout = 180
	MaxCapacity    = 20
	MaxParkedLimit = 1000
)

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>.
var (
	ErrSlotNotFound     = problem(http.StatusNotFound, "park_slot_not_found")
	ErrTimeoutInvalid   = problem(http.StatusBadRequest, "park_timeout_invalid")
	ErrCapacityInvalid  = problem(http.StatusBadRequest, "park_capacity_invalid")
	ErrMusicInvalid     = problem(http.StatusBadRequest, "music_class_invalid")
	ErrCodeInvalid      = problem(http.StatusBadRequest, "dial_code_invalid")
	ErrMaxParkedInvalid = problem(http.StatusBadRequest, "max_parked_invalid")
)

// Refusals lists the refusals above, for the test that each has its text.
var Refusals = []error{ErrSlotNotFound, ErrTimeoutInvalid, ErrCapacityInvalid, ErrMusicInvalid, ErrCodeInvalid, ErrMaxParkedInvalid}

var (
	reMusic = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	reCode  = regexp.MustCompile(`^[*#][0-9*#]{1,7}$`)
)

// Store reads and writes the slots and the settings, and keeps what the
// engine asks for in memory until the next write.
type Store struct {
	calls *calling.Store
	db    *store.DB
	now   func() time.Time

	// cache is read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[snapshot]
}

// snapshot is what the engine needs.
type snapshot struct {
	slots    []engine.ParkSlot
	settings Settings
	multi    bool
}

// storeKey is the key of this part's store in calling.Store.Shared.
type storeKey struct{}

// For returns the parking store of a calling store: the same one for the
// routes and the engine, so a write reaches the engine.
func For(c *calling.Store) *Store {
	return c.Shared(storeKey{}, func() any {
		s := &Store{calls: c, db: c.DB(), now: time.Now}
		s.cache = refresh.New("parking", s.read)
		c.OnChange(s.Invalidate)
		return s
	}).(*Store)
}

// Invalidate says the tables changed: KeepCurrent reads them again in the
// background, or without it the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job.
func (s *Store) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Changed says a write was committed: the engine's cache, the directory
// and Asterisk's configuration (the slots' hints) follow.
func (s *Store) Changed() { s.calls.Changed() }

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

const slotColumns = `s.id, s.department_id, s.number, s.name, s.timeout_seconds, s.capacity, s.music_class,
	s.return_destination_kind, s.return_destination_id, s.created_at, s.updated_at`

func scanSlot(row interface{ Scan(...any) error }) (Slot, error) {
	var x Slot
	var id, dept int64
	var kind, rid string
	err := row.Scan(&id, &dept, &x.Number, &x.Name, &x.TimeoutSeconds, &x.Capacity, &x.MusicClass, &kind, &rid, &x.CreatedAt, &x.UpdatedAt)
	x.ID, x.DepartmentID = idText(id), idText(dept)
	if kind != "" {
		x.ReturnDestination = &calling.Destination{Kind: kind, ID: rid}
	}
	x.Calls = []ParkedCall{}
	return x, err
}

// List lists the slots in scope by number.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Slot, int, error) {
	cond, args := scope.SQL("s.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM park_slots s WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count slots: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+slotColumns+` FROM park_slots s WHERE `+cond+
		` ORDER BY length(s.number), s.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list slots: %w", err)
	}
	defer rows.Close()
	out := []Slot{}
	for rows.Next() {
		x, err := scanSlot(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// Get reads one slot.
func Get(ctx context.Context, q store.Querier, id int64) (Slot, error) {
	x, err := scanSlot(q.QueryRow(ctx, `SELECT `+slotColumns+` FROM park_slots s WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrSlotNotFound
	}
	return x, err
}

// check checks every field of a slot.
func check(ctx context.Context, q store.Querier, x Slot, dept int64) error {
	if err := calling.CheckRecordName(x.Name); err != nil {
		return err
	}
	if _, found, err := access.GetDepartment(ctx, q, dept); err != nil {
		return err
	} else if !found {
		return calling.ErrDepartmentInvalid
	}
	if err := calling.CheckInternalNumber(ctx, q, x.Number, dept); err != nil {
		return err
	}
	if x.TimeoutSeconds < MinTimeout || x.TimeoutSeconds > MaxTimeout {
		return ErrTimeoutInvalid
	}
	if x.Capacity < 1 || x.Capacity > MaxCapacity {
		return ErrCapacityInvalid
	}
	if x.MusicClass != "" && !reMusic.MatchString(x.MusicClass) {
		return ErrMusicInvalid
	}
	return calling.CheckDestinationFor(ctx, q, x.ReturnDestination, dept)
}

func destColumns(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// Create adds a slot and takes its number.
func (s *Store) Create(ctx context.Context, tx *store.Tx, x Slot) (int64, error) {
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return 0, calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return 0, err
	}
	if _, taken, err := calling.Lookup(ctx, tx, x.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, calling.ErrNumberTaken
	}
	now := s.now()
	kind, rid := destColumns(x.ReturnDestination)
	id, err := tx.Insert(ctx, `INSERT INTO park_slots (department_id, number, name, timeout_seconds, capacity, music_class,
		return_destination_kind, return_destination_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dept, x.Number, x.Name, x.TimeoutSeconds, x.Capacity, x.MusicClass, kind, rid, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, x.Number, calling.KindParkSlot, id, dept, s.now); err != nil {
		return 0, err
	}
	return id, nil
}

// Update saves a slot and moves its number with it.
func (s *Store) Update(ctx context.Context, tx *store.Tx, x Slot) error {
	id, ok := parseID(x.ID)
	if !ok {
		return ErrSlotNotFound
	}
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, calling.KindParkSlot, id, x.Number, dept); err != nil {
		return err
	}
	kind, rid := destColumns(x.ReturnDestination)
	res, err := tx.Exec(ctx, `UPDATE park_slots SET department_id = ?, number = ?, name = ?, timeout_seconds = ?, capacity = ?,
		music_class = ?, return_destination_kind = ?, return_destination_id = ?, updated_at = ? WHERE id = ?`,
		dept, x.Number, x.Name, x.TimeoutSeconds, x.Capacity, x.MusicClass, kind, rid, store.TimeValue(s.now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSlotNotFound
	}
	return nil
}

// Delete removes a slot and frees its number. Keys that name the slot
// keep their value.
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM park_slots WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSlotNotFound
	}
	return calling.Release(ctx, tx, calling.KindParkSlot, id)
}

// GetSettings reads the parking settings: the codes from the feature code
// table ("" for one that is off), the limit from server_config.
func GetSettings(ctx context.Context, q store.Querier) (Settings, error) {
	out := Settings{ParkCode: engine.DefaultParkCodes.Park, RetrieveCode: engine.DefaultParkCodes.Retrieve}
	for feature, dst := range map[string]*string{FeaturePark: &out.ParkCode, FeatureRetrieve: &out.RetrieveCode} {
		code, on, found, err := forwarding.FeatureCodeOf(ctx, q, feature)
		if err != nil {
			return out, err
		}
		if found {
			*dst = code
			if !on {
				*dst = ""
			}
		}
	}
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyMaxParked).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	out.MaxParkedCalls, _ = strconv.Atoi(v)
	return out, err
}

// CheckSettings refuses codes that are not dial codes or that one would
// hide the other, and a limit out of range.
func CheckSettings(x Settings) error {
	for _, c := range []string{x.ParkCode, x.RetrieveCode} {
		if c != "" && !reCode.MatchString(c) {
			return ErrCodeInvalid
		}
	}
	if x.ParkCode != "" && x.RetrieveCode != "" &&
		(strings.HasPrefix(x.ParkCode, x.RetrieveCode) || strings.HasPrefix(x.RetrieveCode, x.ParkCode)) {
		return ErrCodeInvalid
	}
	if x.MaxParkedCalls < 0 || x.MaxParkedCalls > MaxParkedLimit {
		return ErrMaxParkedInvalid
	}
	return nil
}

// SaveSettings saves the parking settings. The codes follow the rules of
// the feature code table too: no code there may equal or start another.
func (s *Store) SaveSettings(ctx context.Context, tx *store.Tx, x Settings) error {
	if err := CheckSettings(x); err != nil {
		return err
	}
	if err := calling.LockNumbering(ctx, tx); err != nil {
		return err
	}
	// A park code that changes frees its old one first: the retrieve code
	// may take it, and the other way round
	if x.ParkCode != "" {
		if _, err := tx.Exec(ctx, `UPDATE feature_codes SET code = 'changing' WHERE feature = ? AND code <> ?`, FeaturePark, x.ParkCode); err != nil {
			return err
		}
	}
	if err := forwarding.SetFeatureCodeOf(ctx, tx, FeatureRetrieve, x.RetrieveCode, s.now()); err != nil {
		return err
	}
	if err := forwarding.SetFeatureCodeOf(ctx, tx, FeaturePark, x.ParkCode, s.now()); err != nil {
		return err
	}
	return s.calls.SetConfig(ctx, tx, KeyMaxParked, strconv.Itoa(x.MaxParkedCalls))
}

// departmentMusic is each department's music on hold class, by
// department id; departments without one are left out.
func departmentMusic(ctx context.Context, q store.Querier) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT department_id, class FROM department_music`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id int64
		var class string
		if err := rows.Scan(&id, &class); err != nil {
			return nil, err
		}
		out[idText(id)] = class
	}
	return out, rows.Err()
}

// load is what the engine needs, from memory.
func (s *Store) load(ctx context.Context) ([]engine.ParkSlot, Settings, bool, error) {
	snap, err := s.cache.Get(ctx)
	return snap.slots, snap.settings, snap.multi, err
}

func (s *Store) read(ctx context.Context) (snapshot, error) {
	list, _, err := List(ctx, s.db, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return snapshot{}, err
	}
	settings, err := GetSettings(ctx, s.db)
	if err != nil {
		return snapshot{}, err
	}
	multi, err := access.MultiCompany(ctx, s.db)
	if err != nil {
		return snapshot{}, err
	}
	music, err := departmentMusic(ctx, s.db)
	if err != nil {
		return snapshot{}, err
	}
	slots := make([]engine.ParkSlot, 0, len(list))
	for _, x := range list {
		es := engine.ParkSlot{ID: x.ID, Number: x.Number, Name: x.Name, DepartmentID: x.DepartmentID,
			Timeout: time.Duration(x.TimeoutSeconds) * time.Second, Capacity: x.Capacity, MusicClass: x.MusicClass}
		if es.MusicClass == "" {
			// A slot without a class of its own plays its department's
			// music, as its department's phones do (#455).
			es.MusicClass = music[x.DepartmentID]
		}
		if d := x.ReturnDestination; d != nil {
			es.Return = engine.Ref{Kind: engine.DestinationKind(d.Kind), ID: d.ID}
		}
		slots = append(slots, es)
	}
	return snapshot{slots, settings, multi}, nil
}
