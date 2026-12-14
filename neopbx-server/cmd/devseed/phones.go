package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

// seedPhones gives Fernhill's people desk phones of the four vendors: a
// Yealink and a Snom that fetched their files, a Fanvil that waits for its
// first fetch with its window open, and a Grandstream without a device
// (only system roles see it). The fetch log has their requests, one
// refusal and a scanner's guess. The address for phones is a made-up name
// under the reserved .example domain; the MAC addresses use the vendors'
// prefixes with invented ends.
func seedPhones(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	sealer, err := auth.NewSealerFor(s.serverSecret, dbstore.SealPurpose)
	if err != nil {
		return "", err
	}
	desk := func(number string) (any, error) {
		devs, _, err := calling.ListDevices(ctx, tx, access.Scope{All: true}, s.extensions[number], 10, 0)
		if err != nil {
			return nil, err
		}
		for _, d := range devs {
			if d.Kind == calling.DeviceDeskPhone {
				return d.ID, nil
			}
		}
		return nil, fmt.Errorf("extension %s has no desk phone", number)
	}
	type phone struct {
		mac, model, number, address, agent, firmware string
		fetchedAgo                                   time.Duration
		windowOpen                                   bool
	}
	plan := []phone{
		{mac: "805ec0a1b201", model: "yealink-t54w", number: "202", address: "192.0.2.21", agent: "Yealink SIP-T54W 96.86.0.100 80:5e:c0:a1:b2:01", firmware: "96.86.0.100", fetchedAgo: 2 * time.Hour},
		{mac: "000413a1b200", model: "snom-d385", number: "200", address: "192.0.2.20", agent: "Mozilla/4.0 (compatible; snomD385-SIP 10.1.159.12 1.1.5 000413A1B200 SXM:0 UXM:0 UXMC:0)", firmware: "10.1.159.12", fetchedAgo: 26 * time.Hour},
		{mac: "0c383ea1b203", model: "fanvil-x303", number: "203", windowOpen: true},
		{mac: "c074ada1b299", model: "grandstream-grp2624"},
	}
	now := s.now.UTC().Truncate(time.Millisecond)
	ids := map[string]int64{}
	for _, p := range plan {
		var device any
		if p.number != "" {
			if device, err = desk(p.number); err != nil {
				return "", err
			}
		}
		pw, err := sealer.Seal("Fh" + p.mac[6:] + "x9Kq2mT")
		if err != nil {
			return "", err
		}
		var window, lastAt any
		if p.windowOpen {
			window = store.TimeValue(now.Add(20 * time.Hour))
		}
		known := []string{}
		if p.fetchedAgo > 0 {
			lastAt = store.TimeValue(now.Add(-p.fetchedAgo))
			known = append(known, p.address)
		}
		knownJSON, _ := json.Marshal(known)
		created := store.TimeValue(now.Add(-72 * time.Hour))
		id, err := tx.Insert(ctx, `INSERT INTO phones (mac, model, device_id, keys, settings, token_generation, window_until,
			known_addresses, admin_password, last_fetch_at, last_fetch_address, last_fetch_user_agent, last_fetch_firmware,
			created_at, updated_at) VALUES (?, ?, ?, '[]', '{}', 0, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.mac, p.model, device, window, string(knownJSON), pw, lastAt, p.address, p.agent, p.firmware, created, created)
		if err != nil {
			return "", fmt.Errorf("phone %s: %w", p.mac, err)
		}
		ids[p.mac] = id
	}
	dept := func(number string) any { return s.departmentOf(ctx, tx, number) }
	fetches := []struct {
		ago                               time.Duration
		mac, address, agent, file, reason string
		status                            int
		secure                            bool
		certificate                       string
		number                            string
	}{
		{26*time.Hour + time.Minute, "000413a1b200", "192.0.2.20", plan[1].agent, "snomD385-000413A1B200.htm", "bootstrap", 200, true, "verified", "200"},
		{26 * time.Hour, "000413a1b200", "192.0.2.20", plan[1].agent, "snom-000413A1B200.xml", "config", 200, true, "verified", "200"},
		{2*time.Hour + time.Minute, "805ec0a1b201", "192.0.2.21", plan[0].agent, "y000000000123.cfg", "config", 200, true, "none", "202"},
		{2 * time.Hour, "805ec0a1b201", "192.0.2.21", plan[0].agent, "805ec0a1b201.cfg", "config", 200, true, "none", "202"},
		{90 * time.Minute, "805ec0a1b201", "198.51.100.77", "curl/8.5.0", "805ec0a1b201.cfg", "user_agent_mismatch", 404, true, "none", "202"},
		{40 * time.Minute, "", "203.0.113.45", "Mozilla/5.0", "001122334455.cfg", "unknown_phone", 404, false, "none", ""},
	}
	for _, f := range fetches {
		var phoneID, department any
		if f.mac != "" {
			phoneID = ids[f.mac]
		}
		if f.number != "" {
			department = dept(f.number)
		}
		result := "refused"
		if f.status == 200 {
			result = "served"
			if f.certificate == "verified" {
				if _, err := tx.Exec(ctx, `UPDATE phones SET certified_mac = mac WHERE id = ?`, phoneID); err != nil {
					return "", err
				}
			}
		}
		secure := 0
		if f.secure {
			secure = 1
		}
		if _, err := tx.Exec(ctx, `INSERT INTO phone_fetches (at, phone_id, department_id, mac, address, user_agent, file, status,
			result, reason, secure, certificate) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			store.TimeValue(now.Add(-f.ago)), phoneID, department, f.mac, f.address, f.agent, f.file, f.status, result, f.reason,
			secure, f.certificate); err != nil {
			return "", err
		}
	}
	settings, _ := json.Marshal(map[string]any{"base_url": "https://pbx.fernhill.example", "transport": "tls", "srtp": "optional",
		"tls_min_version": "1.2", "first_contact": "window", "window_seconds": 86400, "client_certificates": "verify"})
	if _, err := tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		"provisioning.settings", string(settings), store.TimeValue(now)); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.phones_seeded", TargetType: "phone",
		Details: map[string]any{"phones": len(plan), "fetches": len(fetches)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d desk phones of four vendors and %d lines in their fetch log", len(plan), len(fetches)), nil
}

// departmentOf is the department of an extension the extensions step made.
func (s *seeder) departmentOf(ctx context.Context, tx *store.Tx, number string) any {
	var dept int64
	if err := tx.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`, s.extensions[number]).Scan(&dept); err != nil {
		return nil
	}
	return dept
}
