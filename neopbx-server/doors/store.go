// Package doors is door stations: an extension whose station opens a door
// when it hears a code during a call, the people who may open it, and the
// station's camera. The code goes out from the call engine alone
// (engine.OpenDoor and the key a person presses in the call); the camera's
// picture comes through the server, to people on a call with the door.
// docs/doors.md describes the feature.
package doors

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Door is a door station as the API answers it. The code and the camera's
// password are never answered.
type Door struct {
	ExtensionID  string `json:"extension_id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	HasCode      bool   `json:"has_code"`
	// OpenKey is the key a person presses in the call: 0-9, * or #.
	OpenKey string `json:"open_key"`
	// Tones is how the station gets the code: TonesRTP or TonesInfo.
	Tones string `json:"tones"`
	// Outside lets the phone number a listed person's call goes on to open
	// the door with the key.
	Outside   bool `json:"outside"`
	HasCamera bool `json:"has_camera"`
	// CameraURL and CameraUser are empty for a reader who may not change
	// the door.
	CameraURL         string `json:"camera_url"`
	CameraUser        string `json:"camera_user"`
	HasCameraPassword bool   `json:"has_camera_password"`
	// CameraCertificate is the SHA-256 of the only certificate the camera is
	// asked with, "" for any; CameraChangedAt is since when it shows another
	// one. Both are empty for a reader who may not change the door.
	CameraCertificate string      `json:"camera_certificate"`
	CameraChangedAt   *httpx.Time `json:"camera_changed_at"`
	// People may open the door and see its camera; OtherPeople counts
	// those the reader may not see.
	People      []Person   `json:"people"`
	OtherPeople int        `json:"other_people"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// Person is an extension whose person may open a door.
type Person struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
	// Holder is the person whose extension it is now, "" for nobody's: the
	// door goes with the extension, so its next holder opens it too.
	Holder string `json:"holder"`
	// Blocked is why the extension does not open the door now, "" when it
	// does: BlockedOff or BlockedHolder.
	Blocked string `json:"blocked"`
	// Department is for the routes' permission checks.
	Department int64 `json:"-"`
}

// Why a listed extension does not open a door.
const (
	// BlockedOff: the extension or its person's account is off.
	BlockedOff = "off"
	// BlockedHolder: it is no longer whose it was. Saving the door lets it
	// open again.
	BlockedHolder = "holder"
)

// sameHolder is the condition that a door_people row p still has the holder
// it was listed with, for its extension x.
const sameHolder = `COALESCE(p.account_id, 0) = COALESCE(x.account_id, 0)`

// How a code goes to a station.
const (
	// TonesRTP sends it as telephone events (RFC 4733).
	TonesRTP = "rfc4733"
	// TonesInfo sends it as SIP INFO requests.
	TonesInfo = "info"
)

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>.
var (
	ErrNotDoor       = problem(http.StatusNotFound, "door_not_found")
	ErrHasPerson     = problem(http.StatusConflict, "door_has_person")
	ErrCodeInvalid   = problem(http.StatusBadRequest, "door_code_invalid")
	ErrKeyInvalid    = problem(http.StatusBadRequest, "door_key_invalid")
	ErrTonesInvalid  = problem(http.StatusBadRequest, "door_tones_invalid")
	ErrCameraInvalid = problem(http.StatusBadRequest, "door_camera_invalid")
	ErrPersonInvalid = problem(http.StatusBadRequest, "door_person_invalid")
	ErrCameraFailed  = problem(http.StatusBadGateway, "door_camera_failed")
	// ErrCameraCertificate refuses a fingerprint that is no SHA-256, or one for
	// an address without TLS.
	ErrCameraCertificate = problem(http.StatusBadRequest, "door_camera_certificate_invalid")
	// ErrNoCertificate: nothing at the address shows a certificate.
	ErrNoCertificate   = problem(http.StatusBadGateway, "door_camera_no_certificate")
	ErrTooManyPictures = problem(http.StatusTooManyRequests, "door_picture_too_fast")

	errSecretUnavailable = errors.New("doors: no server secret to seal codes with")

	reCode = regexp.MustCompile(`^[0-9*#]{1,8}$`)
	reKey  = regexp.MustCompile(`^[0-9*#]$`)
)

// Refusals lists the refusals above that the API answers.
var Refusals = []error{ErrNotDoor, ErrHasPerson, ErrCodeInvalid, ErrKeyInvalid, ErrTonesInvalid, ErrCameraInvalid, ErrPersonInvalid,
	ErrCameraFailed, ErrTooManyPictures, ErrCameraCertificate, ErrNoCertificate}

// SealPurpose is the purpose of the key the codes and the cameras'
// passwords are sealed with.
const SealPurpose = "neopbx door codes"

// maxPeople is how many extensions a door lists.
const maxPeople = 1000

// Store reads and writes doors, and keeps what the engine asks for in
// memory.
type Store struct {
	calls *calling.Store
	db    *store.DB
	now   func() time.Time

	mu       sync.Mutex
	sealer   *auth.Sealer
	networks func(context.Context) []string
	// writes counts the changes; loaded is the count the doors in memory
	// were read at, so a slow read never puts back what a later one replaced
	writes, loaded uint64
	snap           map[string]saved
	cameras        cameras
}

// saved is a door in memory.
type saved struct {
	engine.Door
	name, department, tones string
	camera                  Camera
}

type storeKey struct{}

// For returns the doors of a calling store: the same ones for the routes,
// the engine and provisioning.
func For(c *calling.Store) *Store {
	return c.Shared(storeKey{}, func() any {
		s := &Store{calls: c, db: c.DB(), now: time.Now, writes: 1}
		c.OnChange(s.Invalidate)
		return s
	}).(*Store)
}

// UseSecret sets the server secret the codes are sealed with.
func (s *Store) UseSecret(secret string) error {
	sealer, err := auth.NewSealerFor(secret, SealPurpose)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.sealer = sealer
	s.writes++
	s.mu.Unlock()
	return nil
}

// UseNetworks sets where the networks the settings name as local come from.
func (s *Store) UseNetworks(fn func(context.Context) []string) {
	s.mu.Lock()
	s.networks = fn
	s.mu.Unlock()
}

// Invalidate makes the next question read the tables again.
func (s *Store) Invalidate() {
	s.mu.Lock()
	s.writes++
	s.mu.Unlock()
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

const columns = `d.extension_id, x.number, x.name, x.department_id, d.code, d.open_key, d.tones, d.outside, d.camera_url, d.camera_user,
	d.camera_password, d.camera_certificate, d.camera_changed_at, d.created_at, d.updated_at`

const from = ` FROM doors d JOIN extensions x ON x.id = d.extension_id`

func scan(row interface{ Scan(...any) error }) (Door, error) {
	d := Door{People: []Person{}}
	var id, dept int64
	var outside int
	var code, password string
	var changed sql.Null[httpx.Time]
	err := row.Scan(&id, &d.Number, &d.Name, &dept, &code, &d.OpenKey, &d.Tones, &outside, &d.CameraURL, &d.CameraUser, &password,
		&d.CameraCertificate, &changed, &d.CreatedAt, &d.UpdatedAt)
	d.ExtensionID, d.DepartmentID = idText(id), idText(dept)
	d.HasCode, d.Outside, d.HasCamera, d.HasCameraPassword = code != "", outside == 1, d.CameraURL != "", password != ""
	if changed.Valid {
		d.CameraChangedAt = &changed.V
	}
	return d, err
}

// people reads who may open the doors, by door.
func people(ctx context.Context, q store.Querier, doors ...string) (map[string][]Person, error) {
	out := map[string][]Person{}
	if len(doors) == 0 {
		return out, nil
	}
	in, args := store.In(doors)
	rows, err := q.Query(ctx, `SELECT p.door_id, x.id, x.number, x.name, x.department_id, COALESCE(a.first_name, ''), COALESCE(a.last_name, ''),
		COALESCE(a.username, ''), CASE WHEN x.enabled = 0 OR a.status <> 'active' THEN '`+BlockedOff+`' WHEN `+sameHolder+` THEN '' ELSE '`+BlockedHolder+`' END
		FROM door_people p JOIN extensions x ON x.id = p.extension_id LEFT JOIN accounts a ON a.id = x.account_id
		WHERE p.door_id IN `+in+` ORDER BY x.number, x.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list the people of doors: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var door, id int64
		var p Person
		var first, last, username string
		if err := rows.Scan(&door, &id, &p.Number, &p.Name, &p.Department, &first, &last, &username, &p.Blocked); err != nil {
			return nil, err
		}
		p.Holder = access.DisplayName(first, last, username)
		p.ExtensionID = idText(id)
		out[idText(door)] = append(out[idText(door)], p)
	}
	return out, rows.Err()
}

// List lists the doors whose department the scope reaches, by number;
// extension, when not 0, is the one to answer alone.
func List(ctx context.Context, q store.Querier, scope access.Scope, extension int64, limit, offset int) ([]Door, int, error) {
	cond, args := scope.SQL("x.department_id")
	if extension != 0 {
		cond, args = `(`+cond+`) AND d.extension_id = ?`, append(args, extension)
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from+` WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count doors: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+columns+from+` WHERE `+cond+` ORDER BY x.number, x.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list doors: %w", err)
	}
	defer rows.Close()
	out, ids := []Door{}, []string{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out, ids = append(out, d), append(ids, d.ExtensionID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	who, err := people(ctx, q, ids...)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].People = append(out[i].People, who[out[i].ExtensionID]...)
	}
	return out, total, nil
}

// Get reads one door.
func Get(ctx context.Context, q store.Querier, extension int64) (Door, error) {
	d, err := scan(q.QueryRow(ctx, `SELECT `+columns+from+` WHERE d.extension_id = ?`, extension))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotDoor
	}
	if err != nil {
		return d, err
	}
	who, err := people(ctx, q, d.ExtensionID)
	d.People = append(d.People, who[d.ExtensionID]...)
	return d, err
}

// Change is what a save sets. A nil field keeps what the door has, or the
// default of a new one; "" removes the code, the camera or its password.
type Change struct {
	Code, OpenKey, Tones                  *string
	Outside                               *bool
	CameraURL, CameraUser, CameraPassword *string
	// CameraCertificate is a SHA-256 as people copy it, with or without colons.
	CameraCertificate *string
	// People are the extensions, nil keeps them. Each is listed for the
	// person who has it now; those in Unseen, which the caller may not see,
	// for whom they were.
	People *[]int64
	Unseen []int64
}

// Save makes an extension a door station or changes it. Only an extension
// without a person can be one.
func (s *Store) Save(ctx context.Context, tx *store.Tx, x calling.Extension, c Change) (created bool, err error) {
	if x.AccountID != nil {
		return false, ErrHasPerson
	}
	switch {
	case c.Code != nil && *c.Code != "" && !reCode.MatchString(*c.Code):
		return false, ErrCodeInvalid
	case c.OpenKey != nil && !reKey.MatchString(*c.OpenKey):
		return false, ErrKeyInvalid
	case c.Tones != nil && *c.Tones != TonesRTP && *c.Tones != TonesInfo:
		return false, ErrTonesInvalid
	case c.CameraURL != nil && *c.CameraURL != "" && CheckCamera(*c.CameraURL) != nil,
		c.CameraUser != nil && !validLogin(*c.CameraUser, true), c.CameraPassword != nil && !validLogin(*c.CameraPassword, false):
		return false, ErrCameraInvalid
	}
	if c.CameraCertificate != nil {
		sum, ok := fingerprint(*c.CameraCertificate)
		if !ok {
			return false, ErrCameraCertificate
		}
		c.CameraCertificate = &sum
	}
	s.mu.Lock()
	sealer := s.sealer
	s.mu.Unlock()
	if sealer == nil {
		return false, errSecretUnavailable
	}
	now := store.TimeValue(s.now())
	res, err := tx.Exec(ctx, `INSERT INTO doors (extension_id, created_at, updated_at) SELECT ?, ?, ? WHERE NOT EXISTS
		(SELECT 1 FROM doors WHERE extension_id = ?)`, x.ID, now, now, x.ID)
	if err != nil {
		return false, fmt.Errorf("add a door: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		created = true
	}
	set := func(column string, v any) error {
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE doors SET `+column+` = ?, updated_at = ? WHERE extension_id = ?`, v, now, x.ID)
		return err
	}
	secret := func(column string, v *string) {
		if v == nil || err != nil {
			return
		}
		sealed := ""
		if *v != "" {
			if sealed, err = sealer.Seal(*v); err != nil {
				return
			}
		}
		_ = set(column, sealed)
	}
	text := func(column string, v *string) {
		if v != nil {
			_ = set(column, *v)
		}
	}
	var at, certificate string
	if err = tx.QueryRow(ctx, `SELECT camera_url, camera_certificate FROM doors WHERE extension_id = ?`, x.ID).Scan(&at, &certificate); err != nil {
		return created, err
	}
	if c.CameraURL != nil {
		if cameraHost(at) != cameraHost(*c.CameraURL) {
			// A password goes to the camera it was entered for, not to an
			// address somebody sets later, and the certificate is that camera's
			none := ""
			c.CameraPassword, c.CameraCertificate = cmp.Or(c.CameraPassword, &none), cmp.Or(c.CameraCertificate, &none)
		}
		at = *c.CameraURL
	}
	another := c.CameraCertificate != nil && *c.CameraCertificate != certificate
	if another {
		certificate = *c.CameraCertificate
	}
	if certificate != "" && !strings.HasPrefix(cameraHost(at), "https://") {
		// Without TLS nobody could check it, and the login would go to anybody
		return created, ErrCameraCertificate
	}
	secret("code", c.Code)
	text("open_key", c.OpenKey)
	text("tones", c.Tones)
	if c.Outside != nil {
		v := 0
		if *c.Outside {
			v = 1
		}
		_ = set("outside", v)
	}
	text("camera_url", c.CameraURL)
	text("camera_user", c.CameraUser)
	secret("camera_password", c.CameraPassword)
	if another {
		_ = set("camera_certificate", certificate)
		_ = set("camera_changed_at", nil)
	}
	if err != nil || c.People == nil {
		return created, err
	}
	return created, setPeople(ctx, tx, x, *c.People, c.Unseen)
}

// setPeople replaces who may open the door: extensions of the door's
// company, each once, and never the door itself.
func setPeople(ctx context.Context, tx *store.Tx, x calling.Extension, list, unseen []int64) error {
	list = slices.Clone(list)
	slices.Sort(list)
	list = slices.Compact(list)
	if len(list) > maxPeople || slices.Contains(list, x.ID) {
		return ErrPersonInvalid
	}
	was := map[int64]*int64{}
	rows, err := tx.Query(ctx, `SELECT extension_id, account_id FROM door_people WHERE door_id = ?`, x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var account *int64
		if err := rows.Scan(&id, &account); err != nil {
			return err
		}
		if slices.Contains(unseen, id) {
			was[id] = account
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM door_people WHERE door_id = ?`, x.ID); err != nil {
		return err
	}
	for _, id := range list {
		res, err := tx.Exec(ctx, `INSERT INTO door_people (door_id, extension_id, account_id) SELECT CAST(? AS BIGINT), p.id, p.account_id FROM extensions p WHERE p.id = ? AND `+
			access.ExtensionInCompanySQL("p.id", "?"), x.ID, id, x.DepartmentID)
		if err != nil {
			return fmt.Errorf("add to a door: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrPersonInvalid
		}
		if account, ok := was[id]; ok {
			if _, err := tx.Exec(ctx, `UPDATE door_people SET account_id = ? WHERE door_id = ? AND extension_id = ?`, account, x.ID, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Remove makes a door station an ordinary extension again.
func Remove(ctx context.Context, tx *store.Tx, extension int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM doors WHERE extension_id = ?`, extension)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotDoor
	}
	return nil
}

// load is the doors in memory, read again after a write. When they cannot
// be read the last ones stand.
func (s *Store) load(ctx context.Context) map[string]saved {
	doors, err := s.current(ctx)
	if err != nil {
		logging.Logf("doors", "ERROR: read the doors: %v", err)
	}
	return doors
}

// current is load, with the error when the doors are the last ones read.
func (s *Store) current(ctx context.Context) (map[string]saved, error) {
	s.mu.Lock()
	at, loaded, snap, sealer := s.writes, s.loaded, s.snap, s.sealer
	s.mu.Unlock()
	if at == loaded {
		return snap, nil
	}
	fresh, err := s.read(ctx, sealer)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		return s.snap, err
	}
	if at > s.loaded {
		s.snap, s.loaded = fresh, at
	}
	return s.snap, nil
}

func (s *Store) read(ctx context.Context, sealer *auth.Sealer) (map[string]saved, error) {
	rows, err := s.db.Query(ctx, `SELECT d.extension_id, x.name, x.department_id, d.code, d.open_key, d.tones, d.outside, d.camera_url, d.camera_user, d.camera_password, d.camera_certificate`+
		from+` WHERE x.account_id IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]saved{}
	open := func(door int64, sealed string) string {
		if sealed == "" || sealer == nil {
			return ""
		}
		plain, err := sealer.Open(sealed)
		if err != nil {
			// A restore under another server secret: the door stays shut
			logging.Logf("doors", "WARN: a secret of the door %d cannot be read, enter it again: %v", door, err)
			return ""
		}
		return plain
	}
	for rows.Next() {
		var id, dept int64
		var outside int
		var code, password string
		var d saved
		if err := rows.Scan(&id, &d.name, &dept, &code, &d.Key, &d.tones, &outside, &d.camera.URL, &d.camera.User, &password, &d.camera.Certificate); err != nil {
			return nil, err
		}
		d.ExtensionID, d.department, d.Outside, d.People = idText(id), idText(dept), outside == 1, map[string]bool{}
		d.Code, d.camera.Password = open(id, code), open(id, password)
		out[d.ExtensionID] = d
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Read again at every use whether an extension is on, still has the
	// person it was listed with and still is in the door's company, whatever
	// changed meanwhile
	rows, err = s.db.Query(ctx, `SELECT p.door_id, p.extension_id FROM door_people p JOIN extensions door ON door.id = p.door_id
		JOIN extensions x ON x.id = p.extension_id LEFT JOIN accounts a ON a.id = x.account_id
		WHERE x.enabled = 1 AND (a.id IS NULL OR a.status = 'active') AND `+sameHolder+` AND `+access.ExtensionInCompanySQL("p.extension_id", "door.department_id"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var door, person int64
		if err := rows.Scan(&door, &person); err != nil {
			return nil, err
		}
		if d, ok := out[idText(door)]; ok {
			d.People[idText(person)] = true
		}
	}
	return out, rows.Err()
}

func (s *Store) get(extensionID string) (saved, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	d, ok := s.load(ctx)[extensionID]
	return d, ok
}

// Engine answers engine.Config.Doors.
func (s *Store) Engine(extensionID string) (engine.Door, bool) {
	d, ok := s.get(extensionID)
	return d.Door, ok
}

// Code is the code of a station's file, "" for no door or none.
func (s *Store) Code(extensionID string) string {
	d, _ := s.get(extensionID)
	return d.Code
}

// On is what a person on a call with the door is told: its name and
// whether it has a camera. ok is false for no door.
func (s *Store) On(extensionID string) (name string, camera, ok bool) {
	d, ok := s.get(extensionID)
	return d.name, d.camera.URL != "", ok
}
