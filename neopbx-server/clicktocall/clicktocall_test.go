package clicktocall

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

const secret = "aVeryRandomPollSecretOfTheExtension_0123456789"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T, db *store.DB) (*Store, *clock, int64) {
	t.Helper()
	ctx := context.Background()
	id, err := db.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ben', ?, ?)`,
		store.TimeValue(time.Now()), store.TimeValue(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)}
	return NewStore(db, admintoken.NewStore(db, c.now), c.now), c, id
}

func decide(t *testing.T, s *Store, db *store.DB, code string, account int64, approve bool) (Pairing, error) {
	t.Helper()
	var p Pairing
	err := db.InTx(context.Background(), func(tx *store.Tx) error {
		var err error
		p, err = s.Decide(context.Background(), tx, code, account, approve)
		return err
	})
	return p, err
}

func TestCodesAreReadAsPeopleTypeThem(t *testing.T) {
	for in, want := range map[string]string{"WDJB-MJHT": "WDJBMJHT", "wdjb mjht": "WDJBMJHT", " wdjbmjht ": "WDJBMJHT"} {
		if got, err := NormalizeCode(in); err != nil || got != want {
			t.Errorf("NormalizeCode(%q) = %q, %v", in, got, err)
		}
	}
	// Vowels and digits are not in the alphabet; seven or nine letters are
	// not a code
	for _, in := range []string{"WDJB-MJH", "WDJB-MJHTX", "WDJA-MJHT", "WDJB-MJH1", ""} {
		if _, err := NormalizeCode(in); !errors.Is(err, ErrCode) {
			t.Errorf("NormalizeCode(%q) = %v, want ErrCode", in, err)
		}
	}
	if FormatCode("WDJBMJHT") != "WDJB-MJHT" {
		t.Error("FormatCode")
	}
}

func TestAnApprovedPairingDeliversOneTokenForItsPurpose(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, _, ben := setup(t, db)
		st, err := s.Start(ctx, secret, "Firefox on Linux", "192.0.2.7")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Code) != 9 || st.Code[4] != '-' || st.Pairing.Status != StatusPending {
			t.Fatalf("started %+v", st)
		}
		// The store keeps neither the code nor the secret
		var hashes string
		_ = db.QueryRow(ctx, `SELECT secret_hash || code_hash FROM click_to_call_pairings`).Scan(&hashes)
		if strings.Contains(hashes, secret) || strings.Contains(hashes, strings.ReplaceAll(st.Code, "-", "")) {
			t.Fatal("the store holds the secret or the code")
		}
		if res, err := s.Poll(ctx, st.Pairing.ID, secret); err != nil || res.Status != StatusPending || res.Token != "" {
			t.Fatalf("poll before the decision: %+v %v", res, err)
		}
		if _, err := s.Poll(ctx, st.Pairing.ID, strings.ToUpper(secret)); !errors.Is(err, ErrUnknown) {
			t.Fatalf("poll with another secret: %v", err)
		}
		found, err := s.Find(ctx, strings.ToLower(st.Code))
		if err != nil || found.ID != st.Pairing.ID || found.ClientName != "Firefox on Linux" || found.ClientIP != "192.0.2.7" {
			t.Fatalf("find: %+v %v", found, err)
		}
		if _, err := decide(t, s, db, st.Code, ben, true); err != nil {
			t.Fatal(err)
		}
		// A decided pairing waits for no code any more
		if _, err := s.Find(ctx, st.Code); !errors.Is(err, ErrNotFound) {
			t.Fatalf("find after the approval: %v", err)
		}
		res, err := s.Poll(ctx, st.Pairing.ID, secret)
		if err != nil || res.Status != StatusDelivered || !strings.HasPrefix(res.Token, admintoken.Prefix) {
			t.Fatalf("poll after the approval: %+v %v", res, err)
		}
		tok, err := admintoken.NewStore(db, nil).Verify(ctx, res.Token, "192.0.2.7")
		if err != nil || tok.Purpose != admintoken.PurposeClickToCall || tok.Full || len(tok.Permissions) != 0 || tok.UserID != ben {
			t.Fatalf("the token: %+v %v", tok, err)
		}
		if tok.ExpiresAt == nil || tok.ExpiresAt.Sub(tok.CreatedAt.Time) != TokenLifetime {
			t.Fatalf("the token's end: %+v", tok.ExpiresAt)
		}
		// Once only
		if res, err := s.Poll(ctx, st.Pairing.ID, secret); err != nil || res.Status != StatusExpired || res.Token != "" {
			t.Fatalf("second poll: %+v %v", res, err)
		}
	})
}

func TestDeniedAndRunOutPairingsGiveNoToken(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, c, ben := setup(t, db)
		denied, _ := s.Start(ctx, secret, "Chrome", "192.0.2.8")
		if _, err := decide(t, s, db, denied.Code, ben, false); err != nil {
			t.Fatal(err)
		}
		if res, err := s.Poll(ctx, denied.Pairing.ID, secret); err != nil || res.Status != StatusDenied || res.Token != "" {
			t.Fatalf("denied: %+v %v", res, err)
		}
		late, _ := s.Start(ctx, secret, "Edge", "192.0.2.9")
		c.add(PairingTTL)
		if _, err := s.Find(ctx, late.Code); !errors.Is(err, ErrNotFound) {
			t.Fatalf("find after the end: %v", err)
		}
		if _, err := decide(t, s, db, late.Code, ben, true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("approve after the end: %v", err)
		}
		if res, err := s.Poll(ctx, late.Pairing.ID, secret); err != nil || res.Status != StatusExpired {
			t.Fatalf("poll after the end: %+v %v", res, err)
		}
		var tokens int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM api_tokens`).Scan(&tokens)
		if tokens != 0 {
			t.Fatalf("%d tokens", tokens)
		}
	})
}

// An approved pairing whose time ran out before the extension asked gives
// no token any more (#571).
func TestAnApprovedPairingGivesNoTokenAfterItsEnd(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, c, ben := setup(t, db)
		st, err := s.Start(ctx, secret, "Chrome on Windows", "192.0.2.10")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decide(t, s, db, st.Code, ben, true); err != nil {
			t.Fatal(err)
		}
		c.add(PairingTTL)
		res, err := s.Poll(ctx, st.Pairing.ID, secret)
		if err != nil || res.Status != StatusExpired || res.Token != "" {
			t.Fatalf("poll after the end: %+v %v", res, err)
		}
		var tokens int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM api_tokens`).Scan(&tokens)
		if tokens != 0 {
			t.Fatalf("%d tokens", tokens)
		}
	})
}

func TestAPairingNeedsASecretAndAName(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, _, _ := setup(t, db)
		if _, err := s.Start(ctx, "short", "Chrome", ""); !errors.Is(err, ErrSecret) {
			t.Errorf("short secret: %v", err)
		}
		if _, err := s.Start(ctx, secret+"!", "Chrome", ""); !errors.Is(err, ErrSecret) {
			t.Errorf("secret outside base64url: %v", err)
		}
		for _, name := range []string{"", "   ", strings.Repeat("x", MaxClientName+1), "Chrome\nEvil"} {
			if _, err := s.Start(ctx, secret, name, ""); !errors.Is(err, ErrClientName) {
				t.Errorf("name %q: %v", name, err)
			}
		}
	})
}

func TestATokenOfAPurposeHoldsNoPermissions(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		_, _, ben := setup(t, db)
		tokens := admintoken.NewStore(db, nil)
		for _, n := range []admintoken.New{
			{AccountID: ben, Name: "x", Purpose: admintoken.PurposeClickToCall, Full: true},
			{AccountID: ben, Name: "x", Purpose: admintoken.PurposeClickToCall, Permissions: []string{"account.view"}, Holds: []string{"account.view"}},
			{AccountID: ben, Name: "x", Purpose: admintoken.PurposeClickToCall, ReadOnly: true},
			{AccountID: ben, Name: "x", Purpose: "everything"},
		} {
			if _, _, err := tokens.Create(ctx, n); !errors.Is(err, admintoken.ErrPurpose) {
				t.Errorf("%+v: %v", n, err)
			}
		}
	})
}
