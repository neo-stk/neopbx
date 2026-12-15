package appsession_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/apptest"
)

func TestDPoPChecksTargetTimeTokenAndReplay(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now()
		s := appsession.New(db, func() time.Time { return now })
		key, err := apptest.NewKey()
		if err != nil {
			t.Fatal(err)
		}
		const target = "https://pbx.example/api/app/refresh"
		const token = "test token"
		for _, test := range []struct {
			name, method, url, token string
			offset                   time.Duration
		}{
			{"wrong token", "POST", target, "different token", 0},
			{"wrong method", "GET", target, token, 0},
			{"wrong origin", "POST", "https://another.example/api/app/refresh", token, 0},
			{"old proof", "POST", target, token, -2 * time.Minute},
			{"future proof", "POST", target, token, 2 * time.Minute},
		} {
			p, err := apptest.Proof(key, now.Add(test.offset), test.method, test.url, test.token)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Prove(ctx, p, "POST", target, token); !errors.Is(err, appsession.ErrInvalid) {
				t.Errorf("%s: got %v, want invalid proof", test.name, err)
			}
		}
		proof, err := apptest.Proof(key, now, "POST", target, token)
		if err != nil {
			t.Fatal(err)
		}
		thumbprint, err := s.Prove(ctx, proof, "POST", target, token)
		if thumbprint == "" || err != nil {
			t.Fatalf("valid proof: %v", err)
		}
		if _, err := s.Prove(ctx, proof, "POST", target, token); !errors.Is(err, appsession.ErrInvalid) {
			t.Fatalf("replayed proof: %v", err)
		}
	})
}

func TestDPoPTargetUsesTheExternalOrigin(t *testing.T) {
	r := httptest.NewRequest("GET", "http://internal.example/api/me?limit=1", nil)
	if target := appsession.Target(r, "https", "[2001:DB8::1]:443"); target != "https://[2001:db8::1]/api/me" {
		t.Errorf("canonical IPv6 origin: %s", target)
	}
	if target := appsession.Target(r, "https", "PBX.EXAMPLE:8443"); target != "https://pbx.example:8443/api/me" {
		t.Errorf("canonical hostname with custom port: %s", target)
	}
	if origin, ok := appsession.SecureOrigin("HTTPS://PBX.EXAMPLE:443"); !ok || origin != "https://pbx.example" {
		t.Errorf("canonical secure origin: %q %v", origin, ok)
	}
	if _, ok := appsession.SecureOrigin("http://pbx.example"); ok {
		t.Error("non-loopback HTTP must be refused")
	}
	if _, ok := appsession.CleanName(`Bad "Phone";`); ok {
		t.Error("CleanName must refuse SIP-unsafe punctuation")
	}
}
