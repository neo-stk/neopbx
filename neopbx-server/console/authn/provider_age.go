package authn

import (
	"context"
	"database/sql"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A provider has no lookup like the directory's: the server cannot ask it
// whether a person is still there. A provider with fresh_sign_in_days set
// makes its accounts sign in there again within that many days
// (Account.ProviderSignedInAt, written by console/identity at each sign-in
// and step-up at the provider). After that, what signs in without the
// provider stops until they do: passkey sign-in and step-up
// (ErrProviderSignInNeeded), sessions, app sessions, API tokens and their
// sockets (Usable). A person the provider no longer has cannot sign in
// there, so the account stops within that many days of leaving.
//
// A provider the server asks about each person (refresh_check_hours) stops the
// same things by its word, whatever the days: Account.ProviderSignInDue. The
// last owner who can sign in is let in all the same, for as long as there is no
// other (lifecycle.LastOwner), so a provider's answer never locks a server.

// ErrProviderSignInNeeded: a provider account whose last sign-in at its
// provider is older than the provider allows.
var ErrProviderSignInNeeded = errors.New("authn: sign in at the identity provider again")

// ProviderStale reports whether a provider account must sign in at its
// provider again before anything else lets it in. Other accounts never
// must. A store that cannot be read counts as stale.
func (s *Service) ProviderStale(ctx context.Context, a Account) bool {
	if a.IdentitySource != SourceOIDC || a.IdentityProviderID == 0 {
		return false
	}
	if auth.ProviderSignInDue(a.ProviderSignInDue.Time, s.now()) {
		last, err := lifecycle.LastOwner(ctx, s.db, a.ID, s.now())
		if err != nil {
			logging.Logf("authn", "ERROR: read whether %s is the last owner: %v", a.Username, err)
		}
		if err != nil || !last {
			return true
		}
	}
	var days int
	err := s.db.QueryRow(ctx, `SELECT fresh_sign_in_days FROM oidc_providers WHERE id = ?`, a.IdentityProviderID).Scan(&days)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		logging.Logf("authn", "ERROR: read the provider of %s: %v", a.Username, err)
		return true
	}
	return auth.ProviderSignInStale(a.ProviderSignedInAt.Time, s.now(), days)
}

// Usable reports whether an account may use what it signed in with
// before: it is active and, for a provider account, signed in at its
// provider recently enough.
func (s *Service) Usable(ctx context.Context, a Account) bool {
	return a.Status == "active" && !s.ProviderStale(ctx, a)
}

// appAccountUsable is Usable for the account of an app session whose
// socket is open: a provider account that turned stale meanwhile closes
// it. A store that does not answer keeps it; the next check decides.
func (s *Service) appAccountUsable(ctx context.Context, id int64) bool {
	a, found, err := GetAccount(ctx, s.db, id)
	if err != nil {
		return true
	}
	return found && s.Usable(ctx, a)
}
