package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/clicktocall"
	"github.com/neo-stk/neopbx/neopbx-server/console/admintoken"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// seedClickToCall gives e2e_user a browser extension that was paired a
// week before the seed: the pairing, delivered, and its click to call
// token, so API tokens shows one. Nobody gets the token: its secret is
// random and only its hash is stored.
func seedClickToCall(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	var account int64
	if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE username = ?`, "e2e_user").Scan(&account); err != nil {
		return "", err
	}
	id, err := auth.RandomText(12, "abcdefghijkmnpqrstuvwxyz23456789")
	if err != nil {
		return "", err
	}
	secret, err := auth.RandomText(40, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789")
	if err != nil {
		return "", err
	}
	pairing, err := auth.RandomText(16, "abcdefghijkmnpqrstuvwxyz23456789")
	if err != nil {
		return "", err
	}
	code, err := auth.RandomText(64, "abcdef0123456789")
	if err != nil {
		return "", err
	}
	const client = "Firefox (Linux)"
	at := s.now.Add(-7 * 24 * time.Hour)
	if _, err := tx.Exec(ctx, `INSERT INTO api_tokens (public_id, token_hash, account_id, name, full_access, permissions, read_only, purpose, created_at, expires_at, last_used_at, last_used_ip)
		VALUES (?, ?, ?, ?, 0, '[]', 0, ?, ?, ?, ?, ?)`, id, auth.HashToken(admintoken.Prefix+id+"_"+secret), account, "Click to call: "+client,
		admintoken.PurposeClickToCall, store.TimeValue(at), store.TimeValue(at.Add(clicktocall.TokenLifetime)),
		store.TimeValue(s.now.Add(-2*time.Hour)), "198.51.100.20"); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO click_to_call_pairings (public_id, secret_hash, code_hash, client_name, client_ip, status, account_id, token_id, created_at, expires_at, decided_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pairing, auth.HashToken(secret+"poll"), code, client, "198.51.100.20",
		clicktocall.StatusDelivered, account, id, store.TimeValue(at), store.TimeValue(at.Add(clicktocall.PairingTTL)),
		store.TimeValue(at.Add(time.Minute))); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.click_to_call_seeded", TargetType: "click_to_call_pairing",
		TargetID: pairing, Details: map[string]any{"client": client, "account": "e2e_user"}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("a browser extension paired by e2e_user (%s) with its click to call token", client), nil
}
