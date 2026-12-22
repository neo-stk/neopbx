package calling

import (
	"context"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Settings keys of the call handling in server_config.
const (
	KeyMusicClass          = "calling.music_on_hold_class"
	KeyTransferRingSeconds = "calling.transfer_ring_seconds"
	KeyTransferRingBack    = "calling.transfer_ring_back"
	KeyDialByNamePerDay    = "calling.dial_by_name_per_day"
)

// CallHandling are the server's settings for hold, transfer and dial by
// name.
type CallHandling struct {
	// MusicClass is the music on hold class held parties hear.
	MusicClass string `json:"music_on_hold_class"`
	// TransferRingSeconds is how long the target of a blind transfer
	// rings; 0 means the target's own ring time.
	TransferRingSeconds int `json:"transfer_ring_seconds"`
	// TransferRingBack rings the transferrer again when the target does
	// not take the call.
	TransferRingBack bool `json:"transfer_ring_back"`
	// DialByNamePerDay is how many names an outside caller looks for in 24
	// hours, over every call; 0 sets no limit.
	DialByNamePerDay int `json:"dial_by_name_per_day"`
}

// DefaultCallHandling is what a server that set nothing uses.
func DefaultCallHandling() CallHandling {
	d := engine.DefaultFeatures()
	return CallHandling{MusicClass: d.MusicClass, TransferRingSeconds: int(d.TransferRingTimeout / time.Second), TransferRingBack: d.TransferRingBack,
		DialByNamePerDay: DefaultDialByNamePerDay}
}

// The refusals of the settings. Each code has the text api_errors.<code>
// in every language file.
var (
	ErrMusicClassInvalid = invalid("music_class_invalid")
	ErrSettingOutOfRange = invalid("setting_out_of_range")
)

// CallHandlingRefusals lists the refusals above, for the test that each
// has its text.
var CallHandlingRefusals = []error{ErrMusicClassInvalid, ErrSettingOutOfRange}

// The limits of the settings, and how many names a day a caller looks for on
// a server that set nothing: enough for the people behind one company's
// number, too few to walk through the staff.
const (
	MaxTransferRingSeconds  = 300
	MaxDialByNamePerDay     = 1000
	DefaultDialByNamePerDay = 30
)

var reMusicClass = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Check refuses settings out of range.
func (c CallHandling) Check() error {
	if !reMusicClass.MatchString(c.MusicClass) {
		return ErrMusicClassInvalid
	}
	if c.TransferRingSeconds < 0 || c.TransferRingSeconds > MaxTransferRingSeconds || c.DialByNamePerDay < 0 || c.DialByNamePerDay > MaxDialByNamePerDay {
		return ErrSettingOutOfRange
	}
	return nil
}

// Features turns the settings into the engine's features.
func (c CallHandling) Features() engine.Features {
	return engine.Features{MusicClass: c.MusicClass, TransferRingTimeout: time.Duration(c.TransferRingSeconds) * time.Second,
		TransferRingBack: c.TransferRingBack}
}

// GetCallHandling reads the settings; a value that is not set has its
// default.
func GetCallHandling(ctx context.Context, q store.Querier) (CallHandling, error) {
	out := DefaultCallHandling()
	v, err := config(ctx, q, KeyMusicClass)
	if err != nil {
		return out, err
	}
	if v != "" {
		out.MusicClass = v
	}
	if v, err = config(ctx, q, KeyTransferRingSeconds); err != nil {
		return out, err
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		out.TransferRingSeconds = n
	}
	if v, err = config(ctx, q, KeyTransferRingBack); err != nil {
		return out, err
	}
	if b, err := strconv.ParseBool(v); err == nil {
		out.TransferRingBack = b
	}
	if v, err = config(ctx, q, KeyDialByNamePerDay); err != nil {
		return out, err
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		out.DialByNamePerDay = n
	}
	return out, nil
}

// SetCallHandling saves the settings in the route's transaction.
func (s *Store) SetCallHandling(ctx context.Context, tx *store.Tx, c CallHandling) error {
	if err := c.Check(); err != nil {
		return err
	}
	for key, value := range map[string]string{
		KeyMusicClass:          c.MusicClass,
		KeyTransferRingSeconds: strconv.Itoa(c.TransferRingSeconds),
		KeyTransferRingBack:    strconv.FormatBool(c.TransferRingBack),
		KeyDialByNamePerDay:    strconv.Itoa(c.DialByNamePerDay),
	} {
		if err := setConfig(ctx, tx, key, value, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// Features is the engine's FeatureSource: the settings from the store,
// read again after a write calls Changed.
type Features struct {
	s     *Store
	mu    sync.Mutex
	dirty bool
	cur   engine.Features
	names int
}

var _ engine.FeatureSource = (*Features)(nil)

// Features returns the store's FeatureSource.
func (s *Store) Features() *Features {
	s.featOnce.Do(func() {
		s.feat = &Features{s: s, dirty: true, cur: engine.DefaultFeatures(), names: DefaultDialByNamePerDay}
		s.OnChange(func() {
			s.feat.mu.Lock()
			s.feat.dirty = true
			s.feat.mu.Unlock()
		})
	})
	return s.feat
}

// Features returns the current features. When the store cannot be read it
// keeps what it knew.
func (f *Features) Features(ctx context.Context) (engine.Features, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirty {
		return f.cur, nil
	}
	c, err := GetCallHandling(ctx, f.s.db)
	if err != nil {
		logging.Logf("calling", "WARN: the call handling settings could not be read: %v", err)
		return f.cur, nil
	}
	f.cur, f.names, f.dirty = c.Features(), c.DialByNamePerDay, false
	return f.cur, nil
}

// DialByNamePerDay is the current setting of that name, for the menus.
func (f *Features) DialByNamePerDay() int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = f.Features(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names
}

// MusicPart is the pbx.Part that makes every device suggest the music on
// hold class of the settings, so a party whose phone holds the call plays
// that class to the others. A class Asterisk's configuration does not
// have is left out with a warning, and the devices keep "default". Add it
// after the Part of core calling.
type MusicPart struct{ s *Store }

var _ pbx.Part = MusicPart{}

// MusicPart returns the store's MusicPart.
func (s *Store) MusicPart() MusicPart { return MusicPart{s: s} }

// Fill sets the class on the devices already in the model.
func (p MusicPart) Fill(ctx context.Context, m *pbx.Model) error {
	c, err := GetCallHandling(ctx, p.s.db)
	if err != nil {
		return err
	}
	if c.MusicClass == "" || c.MusicClass == "default" {
		return nil
	}
	if !hasMusicClass(m.Asterisk.MusicOnHold, c.MusicClass) {
		logging.Logf("calling", "WARN: the music on hold class %q is not configured; devices keep the default class", c.MusicClass)
		return nil
	}
	for i := range m.Asterisk.Devices {
		if m.Asterisk.Devices[i].MusicOnHold == "" {
			m.Asterisk.Devices[i].MusicOnHold = c.MusicClass
		}
	}
	return nil
}

func hasMusicClass(classes []astconf.MusicOnHoldClass, name string) bool {
	for _, c := range classes {
		if c.Name == name {
			return true
		}
	}
	return false
}
