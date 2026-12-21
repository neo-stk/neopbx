package branding

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The server_config keys of the appearance settings.
const (
	KeyAppName        = "branding.app_name"
	KeyAppDescription = "branding.app_description"
	KeyFooterText     = "branding.footer_text"
	KeyThemeMode      = "branding.theme_mode"
	KeyThemeID        = "branding.theme_id"
	KeyAccentLight    = "branding.accent_light"
	KeyAccentDark     = "branding.accent_dark"
)

// Keys are every appearance key of server_config.
var Keys = []string{KeyAppName, KeyAppDescription, KeyFooterText, KeyThemeMode, KeyThemeID, KeyAccentLight, KeyAccentDark}

// DefaultAppName is the product name the console shows until an admin
// sets another.
const DefaultAppName = "NeoPBX"

// Limits of the texts, in characters.
const (
	MaxAppName        = 50
	MaxAppDescription = 120
	MaxFooterText     = 200
	MaxThemeName      = 60
)

// Settings are the appearance settings as stored. Empty texts mean the
// defaults: the NeoPBX name, no description, no footer, the system theme,
// the built-in palettes, the palettes' own accents.
type Settings struct {
	AppName        string
	AppDescription string
	FooterText     string
	// ThemeMode is the console's default: light, dark or system. Each
	// account may pick its own.
	ThemeMode string
	// ThemeID is the admin's own theme in use, 0 for the built-in one.
	ThemeID     int64
	AccentLight string
	AccentDark  string
}

// ShownAppName is the name the console shows.
func (s Settings) ShownAppName() string {
	if strings.TrimSpace(s.AppName) == "" {
		return DefaultAppName
	}
	return s.AppName
}

// ShownThemeMode is the default theme the console shows.
func (s Settings) ShownThemeMode() string {
	if ValidThemeMode(s.ThemeMode) {
		return s.ThemeMode
	}
	return "system"
}

// ValidThemeMode reports light, dark or system.
func ValidThemeMode(m string) bool { return m == "light" || m == "dark" || m == "system" }

// Theme is a theme an admin made: the editable colours of its light and
// dark palette.
type Theme struct {
	ID        int64
	Name      string
	Light     Palette
	Dark      Palette
	CreatedAt httpx.Time
	UpdatedAt httpx.Time
}

// Palettes is the theme's two full palettes.
func (t Theme) Palettes() Palettes {
	return Palettes{Light: t.Light.Derive(false), Dark: t.Dark.Derive(true)}
}

// State is what the console shows now: the settings, the palettes in
// effect (the built-in or the admin's theme, with the accents laid over),
// the uploaded pictures and a revision that changes with any of them.
type State struct {
	Settings Settings
	Palettes Palettes
	Files    map[string]File
	Revision string
}

// FileURL is the address of an uploaded picture with its version, "" when
// there is none. The favicon keeps its fixed address.
func (s State) FileURL(kind string) string {
	f, ok := s.Files[kind]
	if !ok {
		return ""
	}
	path := map[string]string{KindLogo: "/branding/logo", KindLogoDark: "/branding/logo-dark", KindFavicon: "/branding/favicon.svg"}[kind]
	return path + "?v=" + f.SHA256[:12]
}

// Service keeps the appearance in memory. Load reads it from the store at
// the start and after every change; the readers never touch the store.
type Service struct {
	db   *store.DB
	base Palettes

	mu  sync.RWMutex
	cur State
	// loadMu makes one Load run at a time, so a Load that read an older
	// state never stores it over one that read a newer state.
	loadMu sync.Mutex
}

// New is a service over the store with the built-in palettes. Call Load.
func New(db *store.DB, base Palettes) *Service {
	s := &Service{db: db, base: base}
	s.cur = State{Settings: Settings{ThemeMode: "system"}, Palettes: base, Files: map[string]File{}}
	s.cur.Revision = revision(s.cur)
	return s
}

// Base is the built-in palettes.
func (s *Service) Base() Palettes { return s.base }

// State is the appearance now.
func (s *Service) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// Load reads the appearance from the store. A failure keeps what was
// there.
func (s *Service) Load(ctx context.Context) error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	set, err := ReadSettings(ctx, s.db)
	if err != nil {
		return err
	}
	pal, err := s.Effective(ctx, s.db, set)
	if err != nil {
		return err
	}
	files, err := readFiles(ctx, s.db)
	if err != nil {
		return err
	}
	st := State{Settings: set, Palettes: pal, Files: files}
	st.Revision = revision(st)
	s.mu.Lock()
	s.cur = st
	s.mu.Unlock()
	return nil
}

// Effective is the palettes the settings would show: the admin's theme
// when one is set and exists, else the built-in palettes, with the
// accents laid over.
func (s *Service) Effective(ctx context.Context, q store.Querier, set Settings) (Palettes, error) {
	base := s.base
	if set.ThemeID != 0 {
		th, ok, err := GetTheme(ctx, q, set.ThemeID)
		if err != nil {
			return Palettes{}, err
		}
		if ok {
			base = th.Palettes()
		}
	}
	return Palettes{Light: base.Light.WithAccent(set.AccentLight, false), Dark: base.Dark.WithAccent(set.AccentDark, true)}, nil
}

func revision(st State) string {
	h := sha256.New()
	_ = json.NewEncoder(h).Encode(struct {
		S Settings
		P Palettes
	}{st.Settings, st.Palettes})
	for _, k := range []string{KindLogo, KindLogoDark, KindFavicon} {
		h.Write([]byte(k + "=" + st.Files[k].SHA256 + ";"))
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// ReadSettings reads the stored appearance settings.
func ReadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key LIKE 'branding.%'`)
	if err != nil {
		return Settings{}, fmt.Errorf("read the appearance: %w", err)
	}
	defer rows.Close()
	var set Settings
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return Settings{}, err
		}
		switch k {
		case KeyAppName:
			set.AppName = v
		case KeyAppDescription:
			set.AppDescription = v
		case KeyFooterText:
			set.FooterText = v
		case KeyThemeMode:
			set.ThemeMode = v
		case KeyThemeID:
			set.ThemeID, _ = strconv.ParseInt(v, 10, 64)
		case KeyAccentLight:
			set.AccentLight = v
		case KeyAccentDark:
			set.AccentDark = v
		}
	}
	if err := rows.Err(); err != nil {
		return Settings{}, err
	}
	if !ValidThemeMode(set.ThemeMode) {
		set.ThemeMode = "system"
	}
	return set, nil
}

// WriteSettings stores the settings in a transaction: a text that is
// empty removes its row.
func WriteSettings(ctx context.Context, q store.Querier, set Settings, now time.Time) error {
	id := ""
	if set.ThemeID != 0 {
		id = strconv.FormatInt(set.ThemeID, 10)
	}
	for k, v := range map[string]string{
		KeyAppName: set.AppName, KeyAppDescription: set.AppDescription, KeyFooterText: set.FooterText,
		KeyThemeMode: set.ThemeMode, KeyThemeID: id, KeyAccentLight: set.AccentLight, KeyAccentDark: set.AccentDark,
	} {
		if err := SetConfig(ctx, q, k, v, now); err != nil {
			return err
		}
	}
	return nil
}

// SetConfig saves one row of server_config inside a transaction; an empty
// value removes the row, so the default applies again.
func SetConfig(ctx context.Context, q store.Querier, key, value string, now time.Time) error {
	if value == "" {
		return store.DropConfig(ctx, q, key)
	}
	err := store.PutConfig(ctx, q, key, value, now)
	return err
}

// ErrThemeNotFound is a theme id no row has.
var ErrThemeNotFound = errors.New("branding: no such theme")

// GetTheme reads one theme.
func GetTheme(ctx context.Context, q store.Querier, id int64) (Theme, bool, error) {
	t, err := scanTheme(q.QueryRow(ctx, `SELECT id, name, light, dark, created_at, updated_at FROM branding_themes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Theme{}, false, nil
	}
	return t, err == nil, err
}

// ListThemes reads every theme, by name.
func ListThemes(ctx context.Context, q store.Querier) ([]Theme, error) {
	rows, err := q.Query(ctx, `SELECT id, name, light, dark, created_at, updated_at FROM branding_themes ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Theme{}
	for rows.Next() {
		t, err := scanTheme(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func scanTheme(s interface{ Scan(...any) error }) (Theme, error) {
	var t Theme
	var light, dark string
	if err := s.Scan(&t.ID, &t.Name, &light, &dark, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return Theme{}, err
	}
	if err := json.Unmarshal([]byte(light), &t.Light); err != nil {
		return Theme{}, fmt.Errorf("theme %d: %w", t.ID, err)
	}
	if err := json.Unmarshal([]byte(dark), &t.Dark); err != nil {
		return Theme{}, fmt.Errorf("theme %d: %w", t.ID, err)
	}
	return t, nil
}

// SaveTheme makes a theme (id 0) or changes one, and returns its id.
func SaveTheme(ctx context.Context, q store.Querier, t Theme, now time.Time) (int64, error) {
	light, _ := json.Marshal(t.Light.Editable())
	dark, _ := json.Marshal(t.Dark.Editable())
	if t.ID == 0 {
		return q.Insert(ctx, `INSERT INTO branding_themes (name, light, dark, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			t.Name, string(light), string(dark), store.TimeValue(now), store.TimeValue(now))
	}
	res, err := q.Exec(ctx, `UPDATE branding_themes SET name = ?, light = ?, dark = ?, updated_at = ? WHERE id = ?`,
		t.Name, string(light), string(dark), store.TimeValue(now), t.ID)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrThemeNotFound
	}
	return t.ID, nil
}

// DeleteTheme removes a theme.
func DeleteTheme(ctx context.Context, q store.Querier, id int64) error {
	res, err := q.Exec(ctx, `DELETE FROM branding_themes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrThemeNotFound
	}
	return nil
}

// HoldTheme tells whether the theme exists and, inside a transaction,
// holds its row until the commit, so a delete running at the same time
// waits for it (and the transaction that picks the theme waits for a
// delete that came first and then finds no theme).
func HoldTheme(ctx context.Context, q store.Querier, id int64) (bool, error) {
	res, err := q.Exec(ctx, `UPDATE branding_themes SET id = id WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ThemeNameTaken reports whether another theme than id has the name, in
// any case.
func ThemeNameTaken(ctx context.Context, q store.Querier, name string, id int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM branding_themes WHERE lower(name) = lower(?) AND id <> ?`, name, id).Scan(&n)
	return n > 0, err
}
