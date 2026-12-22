package identity

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A provider with RefreshCheckHours set gives each sign-in a refresh token
// (scope offline_access), which the server keeps sealed, the newest per
// account. The job "provider people" uses it every that many hours. When
// the provider answers that it no longer takes it (invalid_grant), the
// person was disabled there, or their token ran out: the account's sign-ins
// end and its last sign-in at the provider counts as never, as after a
// logout token for the person. It stays an active account, since the answer
// does not prove that the person left; they sign in again if they can. Any
// other answer, and a provider that cannot be reached, changes nothing.
//
// When an answer is lost on the way, the provider may have replaced the
// token by one the server never got. If it refuses the old one then, the
// server only forgets it: the person stays signed in, and is asked about
// again after their next sign-in.

// MaxRefreshCheckHours is the longest RefreshCheckHours: a week.
const MaxRefreshCheckHours = 168

// refreshTick is how often the job looks for tokens that are due, and
// refreshBatch how many it uses at once at most, so a large provider's
// people spread over the hours.
const (
	refreshTick  = 5 * time.Minute
	refreshBatch = 500
)

// The values of Provider.RefreshTokenSent.
const (
	RefreshTokenUnknown = "unknown"
	RefreshTokenSent    = "sent"
	RefreshTokenMissing = "missing"
)

// keepRefreshToken stores the refresh token of a sign-in for the account,
// in place of the one before. A sign-in without one keeps the earlier. p is
// the provider the token came from: when its settings changed since
// (UpdateProvider), the token is of no use or not for the new address, and
// is not kept. The caller holds lockProvider.
func (s *Service) keepRefreshToken(ctx context.Context, tx *store.Tx, p Provider, account int64, token string, now time.Time) error {
	if p.RefreshCheckHours == 0 || token == "" {
		return nil
	}
	current, found, err := GetProvider(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	if !found || current.RefreshCheckHours == 0 || !sameGranter(p, current) {
		return nil
	}
	sealed, err := s.sealer.Seal(token)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO oidc_refresh_tokens (account_id, provider_id, sealed_token, checked_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET provider_id = excluded.provider_id, sealed_token = excluded.sealed_token,
		checked_at = excluded.checked_at, answer_lost = 0`, account, p.ID, sealed, store.TimeValue(now))
	return err
}

// sameGranter reports whether a refresh token of the provider as it was in
// a is still for the provider as it is in b.
func sameGranter(a, b Provider) bool {
	return a.IssuerURL == b.IssuerURL && a.ClientID == b.ClientID && a.TokenURL == b.TokenURL
}

// noteRefreshToken keeps whether the last sign-in brought a refresh token,
// for the provider's settings.
func (s *Service) noteRefreshToken(ctx context.Context, p Provider, sent bool) {
	if p.RefreshCheckHours == 0 {
		return
	}
	v := RefreshTokenMissing
	if sent {
		v = RefreshTokenSent
	}
	if _, err := s.db.Exec(ctx, `UPDATE oidc_providers SET refresh_token_sent = ? WHERE id = ? AND refresh_token_sent <> ?`, v, p.ID, v); err != nil {
		s.log("provider %d: noting the refresh token: %v", p.ID, err)
	}
}

// RefreshChecked is what CheckPeople did.
type RefreshChecked struct {
	// Asked counts the accounts the provider answered for, SignedOut names
	// those it no longer takes.
	Asked     int
	SignedOut []string
}

// dueToken is a refresh token whose turn it is.
type dueToken struct {
	account          int64
	username, sealed string
	// answerLost: the answer to its last use was lost (oidc.ErrAnswerLost).
	answerLost bool
}

// CheckPeople asks the providers for the accounts that are due.
func (s *Service) CheckPeople(ctx context.Context) (RefreshChecked, error) {
	var out RefreshChecked
	list, _, err := ListProviders(ctx, s.db, 1000, 0)
	if err != nil {
		return out, err
	}
	var failed error
	for _, p := range list {
		if !p.Enabled || p.RefreshCheckHours == 0 {
			continue
		}
		if err := s.checkPeopleOf(ctx, p, &out); err != nil {
			// The other providers still get their turn
			failed = errors.Join(failed, err)
		}
	}
	return out, failed
}

func (s *Service) checkPeopleOf(ctx context.Context, p Provider, out *RefreshChecked) error {
	due, err := s.dueTokens(ctx, p)
	if err != nil || len(due) == 0 {
		return err
	}
	client, err := s.Client(ctx, p)
	if err != nil {
		return err
	}
	apps := false
	defer func() {
		if apps && s.endedApps != nil {
			s.endedApps()
		}
	}()
	// One person's answer may fail alone; a provider that is down or set up
	// wrongly fails for everybody, and all are due again at the next run
	var failed error
	inARow := 0
	for _, d := range due {
		if inARow == 3 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		token, err := s.sealer.Open(d.sealed)
		if err != nil {
			failed, inARow = err, inARow+1
			continue
		}
		// A provider that rotates its tokens has ended this one once it
		// answers, so the server stopping neither cuts the question off nor
		// keeps the answer from being stored
		asked := context.WithoutCancel(ctx)
		next, err := client.Refresh(asked, token)
		now := s.now()
		switch {
		case errors.Is(err, oidc.ErrGrantEnded) && d.answerLost:
			if _, err := s.db.Exec(asked, `DELETE FROM oidc_refresh_tokens WHERE account_id = ? AND sealed_token = ?`, d.account, d.sealed); err != nil {
				return err
			}
			s.log("provider %d: the refresh token of %s was replaced in an answer that was lost; the next sign-in brings a new one", p.ID, d.username)
			out.Asked++
		case errors.Is(err, oidc.ErrGrantEnded):
			ended, did, err := s.refreshRefused(asked, p, d, now)
			if err != nil {
				return err
			}
			out.Asked++
			if did {
				out.SignedOut = append(out.SignedOut, d.username)
			}
			apps = apps || ended.AppSessions > 0
		case err != nil:
			if errors.Is(err, oidc.ErrAnswerLost) {
				if _, err := s.db.Exec(asked, `UPDATE oidc_refresh_tokens SET answer_lost = 1 WHERE account_id = ? AND sealed_token = ?`, d.account, d.sealed); err != nil {
					return err
				}
			}
			failed, inARow = err, inARow+1
			continue
		default:
			sealed := d.sealed
			if next != token {
				if sealed, err = s.sealer.Seal(next); err != nil {
					return err
				}
			}
			if err := s.keepRotated(asked, d, sealed, now); err != nil {
				return err
			}
			out.Asked++
		}
		inARow = 0
	}
	return failed
}

// keepRotated stores the token to use next. The one before may be ended
// already, so a write that fails is tried again. Only while the account's
// token is the one that was used: the person may have signed in meanwhile.
func (s *Service) keepRotated(ctx context.Context, d dueToken, sealed string, now time.Time) error {
	var err error
	for try := range 4 {
		time.Sleep(time.Duration(try) * 250 * time.Millisecond)
		if _, err = s.db.Exec(ctx, `UPDATE oidc_refresh_tokens SET sealed_token = ?, checked_at = ?, answer_lost = 0 WHERE account_id = ? AND sealed_token = ?`,
			sealed, store.TimeValue(now), d.account, d.sealed); err == nil {
			return nil
		}
	}
	return err
}

// dueTokens reads the tokens of the provider's active accounts it was not
// asked about for RefreshCheckHours, the longest first.
func (s *Service) dueTokens(ctx context.Context, p Provider) ([]dueToken, error) {
	before := s.now().Add(-time.Duration(p.RefreshCheckHours) * time.Hour)
	rows, err := s.db.Query(ctx, `SELECT a.id, a.username, t.sealed_token, t.answer_lost FROM oidc_refresh_tokens t JOIN accounts a ON a.id = t.account_id
		WHERE t.provider_id = ? AND a.identity_source = 'oidc' AND a.identity_provider_id = t.provider_id AND a.status = ? AND t.checked_at <= ?
		ORDER BY t.checked_at, a.id LIMIT ?`, p.ID, access.StatusActive, store.TimeValue(before), refreshBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dueToken
	for rows.Next() {
		var d dueToken
		var lost int
		if err := rows.Scan(&d.account, &d.username, &d.sealed, &lost); err != nil {
			return nil, err
		}
		d.answerLost = lost != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// refreshRefused ends the sign-ins of an account whose refresh token the
// provider no longer takes, unless the person signed in with a newer one
// meanwhile. It reports whether it did.
func (s *Service) refreshRefused(ctx context.Context, p Provider, d dueToken, now time.Time) (SignedOut, bool, error) {
	var ended SignedOut
	did := false
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		did = false
		// In lockProvider's order: the provider, the account, its token
		if err := lockProvider(ctx, tx, p.ID, true); err != nil {
			return err
		}
		if err := authn.ProvedFor(ctx, tx, providerLogoutProof(), d.account); err != nil {
			return err
		}
		ok, err := claim(ctx, tx, `DELETE FROM oidc_refresh_tokens WHERE account_id = ? AND sealed_token = ?`, d.account, d.sealed)
		if err != nil || !ok {
			return err
		}
		did = true
		ended, err = endProviderSignIns(ctx, tx, p, d.account, "", false, "refresh_refused", "", now)
		return err
	})
	return ended, did, err
}

// RunPeopleChecks runs CheckPeople every refreshTick.
func (s *Service) RunPeopleChecks(ctx context.Context) {
	t := time.NewTicker(refreshTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			got, err := s.CheckPeople(ctx)
			jobs.Ran(ctx, err)
			if err != nil {
				s.log("WARN: provider people: %v", err)
			}
			if len(got.SignedOut) > 0 {
				s.log("Signed out %d accounts whose provider no longer takes their refresh token: %v", len(got.SignedOut), got.SignedOut)
			}
		}
	}
}
