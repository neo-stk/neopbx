package appsession

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const Enrolment = "enrolment"

// Grant is a pending one-time app sign-in step. The secret sent to the
// client is only stored as a hash.
type Grant struct {
	AccountID   int64
	AuthVersion int64
	Purpose     string
	Data        json.RawMessage
	ExpiresAt   time.Time
}

func (s *Store) Issue(ctx context.Context, grant Grant, actor auditlog.Actor) (string, error) {
	secret, err := auth.NewToken()
	if err != nil {
		return "", err
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		var account any
		if grant.AccountID != 0 {
			var version int64
			err := tx.QueryRow(ctx, `SELECT app_auth_version FROM accounts WHERE id = ? AND status = 'active'`+
				s.db.Pick("", " FOR UPDATE"), grant.AccountID).Scan(&version)
			if errors.Is(err, sql.ErrNoRows) || err == nil && version != grant.AuthVersion {
				return ErrInvalid
			}
			if err != nil {
				return err
			}
			account = grant.AccountID
		}
		if grant.Purpose == Enrolment {
			// Only the latest enrolment shown by this account can sign in.
			if _, err := tx.Exec(ctx, `DELETE FROM app_grants WHERE account_id = ? AND purpose = ?`, account, Enrolment); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO app_grants (hash, purpose, account_id, auth_version, data, expires_at)
			VALUES (?, ?, ?, ?, ?, ?)`, digest(secret), grant.Purpose, account, grant.AuthVersion, string(grant.Data), store.TimeValue(grant.ExpiresAt)); err != nil {
			return err
		}
		if grant.Purpose == Enrolment {
			return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_enrolment.created", TargetType: "account",
				TargetID: strconv.FormatInt(grant.AccountID, 10)})
		}
		return nil
	})
	return secret, err
}

func (s *Store) PeekEnrolment(ctx context.Context, secret string, requireSecondFactor bool) (Grant, error) {
	return s.peek(ctx, s.db, secret, Enrolment, requireSecondFactor)
}

func (s *Store) peek(ctx context.Context, q store.Querier, secret, purpose string, requireSecondFactor bool) (Grant, error) {
	query := `SELECT account_id, auth_version, data, expires_at FROM app_grants
		WHERE hash = ? AND purpose = ? AND expires_at > ?`
	if purpose == Enrolment {
		query += ` AND EXISTS (SELECT 1 FROM accounts WHERE id = app_grants.account_id
			AND status = 'active' AND app_auth_version = app_grants.auth_version`
		if requireSecondFactor {
			query += ` AND (identity_source = 'oidc' OR second_factor <> '')`
		}
		query += `)`
	} else if len(secret) != 64 {
		return Grant{}, ErrInvalid
	}
	g := Grant{Purpose: purpose}
	var account sql.NullInt64
	var end httpx.Time
	var data string
	err := q.QueryRow(ctx, query, digest(secret), purpose, store.TimeValue(s.now())).
		Scan(&account, &g.AuthVersion, &data, &end)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrInvalid
	}
	g.AccountID, g.Data, g.ExpiresAt = account.Int64, json.RawMessage(data), end.Time
	return g, err
}

func (s *Store) Take(ctx context.Context, secret, purpose string) (Grant, error) {
	var g Grant
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		g, err = s.peek(ctx, tx, secret, purpose, false)
		if err != nil {
			return err
		}
		return s.take(ctx, tx, secret, purpose)
	})
	return g, err
}

func (s *Store) take(ctx context.Context, tx *store.Tx, secret, purpose string) error {
	res, err := tx.Exec(ctx, `DELETE FROM app_grants WHERE hash = ? AND purpose = ? AND expires_at > ?`,
		digest(secret), purpose, store.TimeValue(s.now()))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrInvalid
	}
	return nil
}

// CancelEnrolment removes any pending enrolment of this account so a
// shown QR code or link stops working immediately.
func (s *Store) CancelEnrolment(ctx context.Context, account int64, actor auditlog.Actor) error {
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE id = ?`+s.db.Pick("", " FOR UPDATE"), account).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `DELETE FROM app_grants WHERE account_id = ? AND purpose = ?`, account, Enrolment)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "app_enrolment.cancelled", TargetType: "account",
			TargetID: strconv.FormatInt(account, 10)})
	})
}

// Redeem uses a previously checked grant and creates a session atomically.
// The callback checks the grant's install binding or supplies its saved name.
// It returns the issued token pair and the session's saved install name.
func (s *Store) Redeem(ctx context.Context, secret, purpose string, in SignIn, check func(store.Querier, Grant, *SignIn) error) (Pair, string, error) {
	var pair Pair
	var savedName string
	var evicted bool
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		g, err := s.peek(ctx, tx, secret, purpose, in.EnrolmentRequiresSecondFactor)
		if err != nil {
			return err
		}
		in.AccountID, in.AuthVersion = g.AccountID, g.AuthVersion
		if err := check(tx, g, &in); err != nil {
			return err
		}
		// Take the account lock before deleting the grant. Account changes
		// and new enrolments also lock the account before deleting grants.
		var username string
		if pair, username, savedName, evicted, err = s.create(ctx, tx, in); err != nil {
			return err
		}
		if err := s.take(ctx, tx, secret, purpose); err != nil {
			return err
		}
		if purpose == Enrolment {
			return auditlog.Write(ctx, tx, auditlog.Actor{ID: g.AccountID, Name: username, Via: auditlog.ViaApp, IP: in.IP},
				auditlog.Entry{Action: "app_enrolment.redeemed", TargetType: "app_session", TargetID: pair.SessionID})
		}
		return nil
	})
	if err == nil && evicted {
		s.notifyRevoked()
	}
	return pair, savedName, err
}
