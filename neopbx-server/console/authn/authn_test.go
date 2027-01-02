package authn

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func service(t *testing.T) *Service {
	t.Helper()
	db := storetest.Migrated(t)
	cfg, err := config.Load(func(k string) string {
		if k == "NEOPBX_DATA_DIR" {
			return t.TempDir()
		}
		return ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Store: db, Config: cfg, Secret: "a-test-secret-of-length"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A sign-in for an unknown account does the work of a password check, all of
// it, so it takes as long as a wrong password and a username cannot be found
// by timing. The rounds are counted: a busy machine changes how long they
// take, never how many they are.
func TestAnUnknownAccountTakesAsLongAsAWrongPassword(t *testing.T) {
	s := service(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("the-right-one")
	if err != nil {
		t.Fatal(err)
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		_, err := CreateAccount(ctx, tx, signinproof.ForTest(), NewAccount{Username: "olivia", PasswordHash: hash}, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"olivia", "nobody"} {
		before := auth.SpentRounds()
		if _, err := s.CheckPassword(ctx, user, "a-wrong-one", "192.0.2.1"); !errors.Is(err, ErrCredentials) {
			t.Fatalf("%s: %v", user, err)
		}
		if n := auth.SpentRounds() - before; n != auth.PasswordIterations {
			t.Errorf("%s: the sign-in did %d rounds, want the %d of a password check", user, n, auth.PasswordIterations)
		}
	}
}

func TestAttemptsCountPerIPv6Network(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.7":            "192.0.2.7",
		"::ffff:192.0.2.7":     "192.0.2.7",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2::9":      "2001:db8:1:2::/64",
	} {
		if got := attemptAddress(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestAppSocketStaysActiveWhenStoreDoesNotAnswer(t *testing.T) {
	s := service(t)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	ss := SocketSession{AccountID: 1, App: &appsession.Session{ID: "sess-1", AccountID: 1}, ip: "192.0.2.10"}
	if !s.SocketSessionActive(canceled, ss) {
		t.Fatal("SocketSessionActive dropped app socket on store read failure")
	}
}
