package admintoken

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
)

// The gitleaks rule in .github/gitleaks.toml.
var gitleaks = regexp.MustCompile(`\bnpt_[a-km-z2-9]{12}_[A-Za-z0-9]{40}\b`)

func TestTokensAreStoredAsHashesAndCheckedWhole(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	id, err := db.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('mia', '2026-12-05T00:00:00.000Z', '2026-12-05T00:00:00.000Z')`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore(db, nil)
	full, tok, err := s.Create(ctx, New{AccountID: id, Name: "ci", Permissions: []string{"account.view"}, Holds: []string{"account.view", "account.edit"}})
	if err != nil {
		t.Fatal(err)
	}
	if !gitleaks.MatchString(full) || tok.Full || len(tok.Permissions) != 1 {
		t.Fatalf("token %q %+v", full, tok)
	}
	var stored string
	_ = db.QueryRow(ctx, `SELECT token_hash FROM api_tokens WHERE public_id = ?`, tok.ID).Scan(&stored)
	if strings.Contains(stored, full[len(Prefix)+idLength+1:]) || len(stored) != 64 {
		t.Errorf("the store holds %q", stored)
	}
	if _, err := s.Verify(ctx, full, "192.0.2.1"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	// The right id with another secret
	wrong := full[:len(full)-1] + map[bool]string{true: "B", false: "A"}[strings.HasSuffix(full, "A")]
	if _, err := s.Verify(ctx, wrong, "192.0.2.1"); !errors.Is(err, ErrInvalid) {
		t.Errorf("another secret: %v", err)
	}
	if _, _, err := s.Create(ctx, New{AccountID: id, Name: "x", Permissions: []string{"server.config"}, Holds: []string{"account.view"}}); !errors.Is(err, ErrPermission) {
		t.Errorf("a permission the creator lacks: %v", err)
	}
	if _, _, err := s.Create(ctx, New{AccountID: id, Name: "x", Full: true, ExpiresAt: time.Now().Add(400 * 24 * time.Hour)}); !errors.Is(err, ErrExpiry) {
		t.Errorf("an end after a year: %v", err)
	}
	if _, _, err := s.Create(ctx, New{AccountID: id, Name: "x"}); !errors.Is(err, ErrNoPerms) {
		t.Errorf("a scoped token without permissions: %v", err)
	}
}
