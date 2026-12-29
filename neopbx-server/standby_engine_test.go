package main

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
)

// A standby server starts no call engine, so its orphan scan cannot end a
// channel of the active server's Asterisk; an active server starts one.
func TestAStandbyStartsNoCallEngine(t *testing.T) {
	standby := map[string]string{failover.SettingsKey: `{"role":"standby","active_url":"https://a.example","target_id":"1","sync_minutes":15,"probe_seconds":30,"failures_to_take_over":6}`}
	cfg := &config.Config{Asterisk: true}
	if !standbyLeavesAsteriskOff(standby, cfg) || cfg.Asterisk || !cfg.AsteriskWaits {
		t.Fatalf("a standby keeps the link to Asterisk, or a restore would leave Asterisk's files out: %v, %v", cfg.Asterisk, cfg.AsteriskWaits)
	}
	svc, err := startPBX(context.Background(), cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if err != nil || svc != nil {
		t.Fatalf("a standby started the link to Asterisk: %v, %v", svc, err)
	}
	for _, saved := range []map[string]string{{}, {failover.SettingsKey: `{"role":"active"}`}} {
		cfg := &config.Config{Asterisk: true}
		if standbyLeavesAsteriskOff(saved, cfg) || !cfg.Asterisk {
			t.Errorf("an active server (%v) lost the link to Asterisk", saved)
		}
	}
}
