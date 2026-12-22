package pictures

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// KeyFromSignIn is the server_config row of the system switch: take
// pictures from the sign-in provider and the directory. On unless saved
// as "0".
const KeyFromSignIn = "auth.pictures_from_sign_in"

// FromSignIn reports whether the system takes pictures from the sign-in
// provider and the directory.
func FromSignIn(ctx context.Context, q store.Querier) (bool, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, KeyFromSignIn).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return v != "0", err
}

// MaxTaking is how many pictures are taken at once; a sign-in beyond it
// takes none, and the next sign-in tries again.
const MaxTaking = 4

// Service takes the pictures of sign-ins beside them: a sign-in never
// waits for one.
type Service struct {
	db   *store.DB
	now  func() time.Time
	slot chan struct{}
	wg   sync.WaitGroup
	// changed runs after an account's picture changed
	changed func(accountID int64)
}

// New makes the service.
func New(db *store.DB, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{db: db, now: now, slot: make(chan struct{}, MaxTaking)}
}

// OnChange sets what runs after an account's picture changed: taken from
// a sign-in, or set or removed by the person or an admin (Changed).
func (s *Service) OnChange(fn func(accountID int64)) { s.changed = fn }

// Changed says an account's picture changed outside the service, after
// the change was committed.
func (s *Service) Changed(accountID int64) {
	if s != nil && s.changed != nil {
		s.changed(accountID)
	}
}

// DB is the service's database.
func (s *Service) DB() *store.DB { return s.db }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.now() }

// Wait waits for the pictures being taken (tests, shutdown).
func (s *Service) Wait() { s.wg.Wait() }

// Take takes the picture a sign-in named for an account, beside the
// sign-in: ref names the picture (Ref), get reads its bytes. A picture
// the server saw before (the same ref) is not taken again, also not after
// the person removed it; the person's own picture is kept. A picture that
// cannot be read leaves everything as it was.
func (s *Service) Take(accountID int64, source, ref string, get func(ctx context.Context) ([]byte, error)) {
	if s == nil || ref == "" {
		return
	}
	select {
	case s.slot <- struct{}{}:
	default:
		s.log("picture of account %d: too many pictures being taken; the next sign-in tries again", accountID)
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() { <-s.slot }()
		ctx, cancel := context.WithTimeout(context.Background(), FetchTimeout+5*time.Second)
		defer cancel()
		changed, err := s.take(ctx, accountID, source, ref, get)
		if err != nil {
			s.log("picture of account %d from the %s: %v", accountID, source, err)
		}
		if changed && s.changed != nil {
			s.changed(accountID)
		}
	}()
}

// TakeNow is Take for a picture whose bytes the caller has, and waits for
// it: for a job that goes through many accounts one by one.
func (s *Service) TakeNow(ctx context.Context, accountID int64, source string, data []byte) {
	if s == nil || len(data) == 0 {
		return
	}
	changed, err := s.take(ctx, accountID, source, Ref(source, data), func(context.Context) ([]byte, error) { return data, nil })
	if err != nil {
		s.log("picture of account %d from the %s: %v", accountID, source, err)
	}
	if changed && s.changed != nil {
		s.changed(accountID)
	}
}

// Drop removes the picture an account has from source, after the source
// said that it has none any more. A picture of another source stays, a
// person's own first of all. The same picture is taken again when the
// source names it again.
func (s *Service) Drop(accountID int64, source string) {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dropped, err := drop(ctx, s.db, accountID, source, s.now())
	if err != nil {
		s.log("picture of account %d from the %s: %v", accountID, source, err)
	}
	if dropped && s.changed != nil {
		s.changed(accountID)
	}
}

func (s *Service) take(ctx context.Context, accountID int64, source, ref string, get func(ctx context.Context) ([]byte, error)) (bool, error) {
	on, err := FromSignIn(ctx, s.db)
	if err != nil || !on {
		return false, err
	}
	row, _, err := Get(ctx, s.db, accountID)
	if err != nil || row.SourceRef == ref {
		return false, err
	}
	if row.Own() {
		return false, remember(ctx, s.db, accountID, ref, s.now())
	}
	data, err := get(ctx)
	var p Picture
	if err == nil {
		p, err = Make(data, MaxFetchBytes)
	}
	if err != nil {
		if errors.Is(err, ErrFetch) || ctx.Err() != nil {
			// The host may answer next time
			return false, err
		}
		// A picture that is refused for what it is stays refused until
		// it changes
		return false, errors.Join(err, remember(ctx, s.db, accountID, ref, s.now()))
	}
	taken := false
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		row, _, err := Get(ctx, tx, accountID)
		if err != nil {
			return err
		}
		if row.Own() || row.SourceRef == ref {
			return remember(ctx, tx, accountID, ref, s.now())
		}
		var exists int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE id = ?`, accountID).Scan(&exists); err != nil || exists == 0 {
			return err
		}
		taken = true
		return Put(ctx, tx, accountID, source, p, ref, s.now())
	})
	return taken && err == nil, err
}

func (s *Service) log(format string, args ...any) { logging.Logf("pictures", format, args...) }
