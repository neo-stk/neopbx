package main

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/mediaconf"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
)

// The sample data of bridges, the media settings and music on hold
// (docs/bridges.md, docs/media.md). Addresses are from the documentation
// ranges, so nothing of the sample reaches anyone.

// seedBridges makes a bridge the Hamburg office registers at, and one by
// address to a Munich branch that is off.
func seedBridges(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	hamburg := bridges.Bridge{Name: "Hamburg office", Mode: bridges.ModeAccept, Prefix: "95", Exposed: "200-299",
		Enabled: true, Inbound: true, Outbound: true, CallLimit: 8}
	if _, err := bridges.Create(ctx, tx, s.calling, hamburg, ""); err != nil {
		return "", fmt.Errorf("hamburg: %w", err)
	}
	sales := s.departments["Sales"]
	munich := bridges.Bridge{Name: "Munich branch", Mode: bridges.ModeAddress, Host: "198.51.100.40", Prefix: "76",
		Enabled: false, Inbound: true, Outbound: true, DepartmentID: &sales}
	if _, err := bridges.Create(ctx, tx, s.calling, munich, ""); err != nil {
		return "", fmt.Errorf("munich: %w", err)
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.bridges_seeded", TargetType: "bridge"}); err != nil {
		return "", err
	}
	return "2 bridges, Hamburg office (they register here, prefix 95) and Munich branch (by address, off)", nil
}

// seedMedia sets desk phones to offer SRTP over TLS, a STUN server, and
// gives one desk phone a DTMF mode of its own.
func seedMedia(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	set, err := mediaconf.Load(ctx, tx, s.calling)
	if err != nil {
		return "", err
	}
	set.Kinds[calling.DeviceDeskPhone] = mediaconf.Profile{Codecs: []string{"g722", "alaw", "ulaw"}, SRTP: mediaconf.Optional,
		TLS: mediaconf.Optional, DTMF: "rfc4733", NAT: mediaconf.NATAuto}
	// The STUN server is made up: a real Asterisk asks it for the media of
	// every call and waits until it gives up, so it gets none.
	if !realAsterisk() {
		set.STUNServer = "stun.example.net:3478"
	}
	if err := mediaconf.Save(ctx, tx, s.calling, set); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.media_seeded", TargetType: "settings"}); err != nil {
		return "", err
	}
	var device int64
	err = tx.QueryRow(ctx, `SELECT id FROM devices WHERE kind = ? ORDER BY id LIMIT 1`, calling.DeviceDeskPhone).Scan(&device)
	switch {
	case err == sql.ErrNoRows:
		return "desk phone defaults", nil
	case err != nil:
		return "", err
	}
	if err := mediaconf.SetOverride(ctx, tx, mediaconf.OverrideDevice, device, mediaconf.Profile{DTMF: "info"}); err != nil {
		return "", err
	}
	return "desk phone defaults and one desk phone with DTMF over SIP INFO", nil
}

// melody is a few seconds of soft notes, the sample music of a class.
func melody(notes []float64) []byte {
	const rate = 16000
	const noteSeconds = 0.6
	out := make([]float64, int(float64(len(notes))*noteSeconds*rate))
	for i := range out {
		t := float64(i) / rate
		n := int(t / noteSeconds)
		start := float64(n) * noteSeconds
		f := notes[n%len(notes)]
		env := math.Exp(-(t - start) * 3)
		out[i] = 0.3 * env * math.Sin(2*math.Pi*f*(t-start))
	}
	return audio.WAV(audio.Signal{Rate: rate, Samples: out})
}

// seedMusic makes two classes of music on hold with sample files, and gives
// Sales its own class. The files go into the media folder the server's
// settings name, so Asterisk plays them.
func seedMusic(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	// The files go into the media folder only when the environment names
	// the server's folders, as the test stack does; otherwise the classes
	// are rows without sound.
	mediaDir := ""
	if os.Getenv("NEOPBX_DATA_DIR") != "" || os.Getenv("NEOPBX_MEDIA_DIR") != "" {
		if cfg, _ := config.Load(os.Getenv, nil); cfg != nil {
			mediaDir = cfg.MediaDir
		}
	}
	svc := music.New(nil, consolemedia.New(mediaDir, nil, nil))
	classes := []struct {
		name, sort string
		files      map[string][]float64
	}{
		{"fernhill-lobby", music.SortAlpha, map[string][]float64{
			"Morning theme": {523.25, 659.25, 783.99, 659.25}, "Evening theme": {440, 554.37, 659.25, 554.37}}},
		{"fernhill-sales", music.SortRandom, map[string][]float64{"Sales jingle": {392, 493.88, 587.33, 783.99}}},
	}
	files := 0
	for _, c := range classes {
		if err := svc.CreateClass(ctx, tx, c.name, c.sort); err != nil {
			return "", fmt.Errorf("%s: %w", c.name, err)
		}
		for _, title := range []string{"Morning theme", "Evening theme", "Sales jingle"} {
			notes, ok := c.files[title]
			if !ok {
				continue
			}
			if err := seedMusicFile(ctx, s, tx, mediaDir, c.name, title, melody(notes)); err != nil {
				return "", err
			}
			files++
		}
	}
	if err := svc.SetDepartmentClass(ctx, tx, s.departments["Sales"], "fernhill-sales"); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.music_seeded", TargetType: "music_class"}); err != nil {
		return "", err
	}
	return fmt.Sprintf("2 music on hold classes with %d files, Sales plays fernhill-sales", files), nil
}

// seedMusicFile converts a sample and adds it to a class inside the step's
// transaction.
func seedMusicFile(ctx context.Context, s *seeder, tx *store.Tx, mediaDir, class, title string, data []byte) error {
	enc, err := music.Convert(ctx, data)
	if err != nil {
		return err
	}
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM music_classes WHERE name = ?`, class).Scan(&id); err != nil {
		return err
	}
	var position int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM music_files WHERE class_id = ?`, id).Scan(&position); err != nil {
		return err
	}
	token := fmt.Sprintf("seed%04d%02d", id, position)
	var size int64
	for _, format := range audio.Formats {
		size += int64(len(enc.Files[format]))
	}
	if mediaDir != "" {
		dir := filepath.Join(mediaDir, consolemedia.MOHDir, fmt.Sprintf("class-%d", id))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		for _, format := range audio.Formats {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d-%s.%s", position, token, format)), enc.Files[format], 0o640); err != nil {
				return err
			}
		}
	}
	_, err = tx.Insert(ctx, `INSERT INTO music_files (class_id, position, title, token, duration_ms, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id, position, title, token, enc.DurationMS, size, store.TimeValue(s.now))
	return err
}
