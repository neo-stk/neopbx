package calling

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// KeyKeptDevices holds the devices that were on an emergency call within the
// last hour, with their SIP passwords: a sealed list that is there only while
// the emergency service may call back (pbx.KeptDevices, #2854).
const KeyKeptDevices = "emergency.kept_devices"

var _ pbx.KeptDevices = (*Store)(nil)

// LoadKeptDevices implements pbx.KeptDevices.
func (s *Store) LoadKeptDevices(ctx context.Context) ([]pbx.KeptDevice, error) {
	sealed, ok, err := s.db.GetConfig(ctx, KeyKeptDevices)
	if err != nil || !ok {
		return nil, err
	}
	text, err := s.sealer.Open(sealed)
	if err != nil {
		return nil, fmt.Errorf("open the devices kept for an emergency call back: %w", err)
	}
	var list []pbx.KeptDevice
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, fmt.Errorf("read the devices kept for an emergency call back: %w", err)
	}
	return list, nil
}

// SaveKeptDevices implements pbx.KeptDevices.
func (s *Store) SaveKeptDevices(ctx context.Context, list []pbx.KeptDevice) error {
	if len(list) == 0 {
		return s.db.DeleteConfig(ctx, KeyKeptDevices)
	}
	text, err := json.Marshal(list)
	if err != nil {
		return err
	}
	sealed, err := s.sealer.Seal(string(text))
	if err != nil {
		return err
	}
	return s.db.SetConfig(ctx, KeyKeptDevices, sealed)
}
