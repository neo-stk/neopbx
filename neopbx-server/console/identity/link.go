package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An admin decides by hand where an account signs in (#181): at a
// provider as one of its people (the provider's sub), at the directory as
// one of its entries, or with a password here. Whoever that is may be
// another person than before, so every way into the account that existed
// ends, as when a provider's person takes over a local account by its
// address (Account) or an account gets another entry (BindEntry).

// The refusals of LinkAccount, each a code of the API.
var (
	ErrSource           = errors.New("sign_in_source_invalid")
	ErrSubject          = errors.New("provider_subject_invalid")
	ErrSubjectTaken     = errors.New("provider_subject_taken")
	ErrProviderDisabled = errors.New("provider_not_enabled")
	// ErrLastLocalOwner keeps one active owner who signs in with a
	// password here: when the provider or the directory is down or set up
	// wrongly, someone still gets in and can repair it.
	ErrLastLocalOwner = errors.New("last_local_owner")
	// ErrAccountChanged: the account signs in elsewhere since it was read.
	ErrAccountChanged = errors.New("account_changed_meanwhile")
)

// MaxSubject is the longest sub OpenID Connect allows.
const MaxSubject = 255

// LinkTo is where an account is to sign in.
type LinkTo struct {
	// Source is authn.SourceLocal, SourceLDAP or SourceOIDC.
	Source string
	// ProviderID and Subject are the provider and its id of the person,
	// for SourceOIDC.
	ProviderID int64
	Subject    string
	// DN is the directory entry, for SourceLDAP; empty takes the only
	// entry the directory has for the account's name.
	DN string
}

// LinkResult is what LinkAccount did.
type LinkResult struct {
	// Unchanged: the account signed in there already, and nothing ended.
	Unchanged bool
	// Provider is the provider's name, "" for the others.
	Provider string
	Ended    lifecycle.Ended
}

// LinkAccount makes the account sign in where to says and ends every way
// into it that existed before (lifecycle.EndCredentials). An account that
// signs in with a password here again has none until someone makes a
// password link. told runs in the transaction, for the notice to the
// person. For an account with a system role it needs proof (decision P151d).
func LinkAccount(ctx context.Context, db *store.DB, proof signinproof.Proof, sealer *auth.Sealer, id int64, to LinkTo,
	told func(ctx context.Context, tx *store.Tx, a authn.Account, r LinkResult) error, actor auditlog.Actor, now time.Time) (LinkResult, error) {
	var out LinkResult
	a, found, err := authn.GetAccount(ctx, db, id)
	if err != nil {
		return out, err
	}
	if !found {
		return out, authn.ErrNoAccount
	}
	external, entryID, key := "", "", ""
	var provider any
	switch to.Source {
	case authn.SourceLocal:
		out.Unchanged = a.IdentitySource == authn.SourceLocal
	case authn.SourceOIDC:
		external = strings.TrimSpace(to.Subject)
		if external == "" || len(external) > MaxSubject || strings.ContainsAny(external, "\r\n\t\x00") {
			return out, ErrSubject
		}
		p, found, err := GetProvider(ctx, db, to.ProviderID)
		if err != nil {
			return out, err
		}
		if !found {
			return out, ErrProviderMissing
		}
		if !p.Enabled {
			return out, ErrProviderDisabled
		}
		out.Provider, provider = p.Name, p.ID
		out.Unchanged = a.IdentitySource == authn.SourceOIDC && a.IdentityProviderID == p.ID && a.ExternalID == external
	case authn.SourceLDAP:
		// Asked before the transaction: the directory may take its time
		set, err := LoadDirectory(ctx, db)
		if err != nil {
			return out, err
		}
		if !set.Enabled {
			return out, ErrDirectoryOff
		}
		if external, entryID, err = entryFor(ctx, set, sealer, a.Username, to.DN); err != nil {
			var refusal *EntryRefusal
			if !errors.As(err, &refusal) && !errors.Is(err, ErrNoEntry) && !errors.Is(err, ErrDirectoryOff) {
				err = fmt.Errorf("%w: %w", authn.ErrDirectoryDown, err)
			}
			return out, err
		}
		key = ldap.DNKey(external)
		out.Unchanged = a.IdentitySource == authn.SourceLDAP && ldap.SameDN(external, a.ExternalID) &&
			(entryID == a.DirectoryEntryID || !ldap.SameKindOfID(entryID, a.DirectoryEntryID))
	default:
		return out, ErrSource
	}
	if out.Unchanged {
		return out, nil
	}
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.ProvedFor(ctx, tx, proof, id); err != nil {
			return err
		}
		if to.Source != authn.SourceLocal {
			if err := keepLocalOwner(ctx, tx, id); err != nil {
				return err
			}
		} else if err := lifecycle.GuardOwner(ctx, tx, id); err != nil {
			// It has no password here until a link sets one
			return err
		}
		switch to.Source {
		case authn.SourceOIDC:
			if _, taken, err := accountID(ctx, tx, `SELECT id FROM accounts WHERE identity_source = 'oidc' AND identity_provider_id = ?
				AND external_id = ?`, provider, external); err != nil {
				return err
			} else if taken {
				return ErrSubjectTaken
			}
		case authn.SourceLDAP:
			if err := checkEntryAvailable(ctx, tx, id, external, entryID); err != nil {
				return err
			}
		}
		// Only while it signs in where the admin saw it: a sign-in may have
		// linked it meanwhile
		if err := setSource(ctx, tx, proof, a, to.Source, provider, external, key, entryID, now); err != nil {
			return err
		}
		var err error
		if out.Ended, err = lifecycle.EndCredentials(ctx, tx, proof, id, now); err != nil {
			return err
		}
		name := out.Provider
		if name == "" {
			name = to.Source
		}
		if err := notePhones(ctx, tx, a.Username, name, out.Ended, now); err != nil {
			return err
		}
		if told != nil {
			if err := told(ctx, tx, a, out); err != nil {
				return err
			}
		}
		// The previous and the new sign-in, by their own names: a
		// department's manager does not see directory names (auditlog)
		details := map[string]any{"username": a.Username, "identity_source": to.Source, "previous_source": a.IdentitySource, "by_hand": true}
		action := "account.identity_linked"
		switch to.Source {
		case authn.SourceOIDC:
			details["provider_id"], details["provider"], details["subject"] = itoa(to.ProviderID), out.Provider, external
		case authn.SourceLDAP:
			details["dn"], details["entry_id"] = external, entryID
		default:
			action = "account.identity_unlinked"
		}
		previousDetails(details, a)
		return auditlog.WriteForAccount(ctx, tx, actor, id, auditlog.Entry{Action: action, TargetType: "account",
			TargetID: itoa(id), Details: endedDetails(details, out.Ended)})
	})
	return out, err
}

// ErrNotOwner: only an owner is let back in on the server (SignInHere).
var ErrNotOwner = errors.New("only an owner is let back in on the server")

// SignInHere makes an owner of a provider or the directory sign in with a
// password here, for root on the server when they cannot sign in there
// (neopbx-server reset-password --sign-in-here). The caller sets the
// password in the same transaction. The account stays the same person's, so
// an authenticator app stays its second factor; one that was a passkey is off.
// Everything else that signed in to it ends: what
// the provider's word had stopped must not work again without it. No sign-in
// at the provider links the account again, as it has a system role
// (Account); an owner can by hand (LinkAccount).
func SignInHere(ctx context.Context, tx *store.Tx, proof signinproof.Proof, a authn.Account, actor auditlog.Actor, now time.Time) (lifecycle.Ended, error) {
	var ended lifecycle.Ended
	if err := setSource(ctx, tx, proof, a, authn.SourceLocal, nil, "", "", "", now); err != nil {
		return ended, err
	}
	// Read after the write above, which holds the row: nobody takes the role
	// away in between
	var role, factor string
	if err := tx.QueryRow(ctx, `SELECT system_role, second_factor FROM accounts WHERE id = ?`, a.ID).Scan(&role, &factor); err != nil {
		return ended, err
	}
	if role != auth.RoleOwner {
		return ended, ErrNotOwner
	}
	ended, err := lifecycle.EndWaysIn(ctx, tx, proof, a.ID, now)
	if err != nil {
		return ended, err
	}
	still, err := authn.SyncSecondFactor(ctx, tx, proof, a.ID, now)
	if err != nil {
		return ended, err
	}
	ended.SecondFactor = factor != "" && !still
	details := map[string]any{"username": a.Username, "identity_source": authn.SourceLocal, "previous_source": a.IdentitySource, "by_hand": true}
	previousDetails(details, a)
	return ended, auditlog.WriteForAccount(ctx, tx, actor, a.ID, auditlog.Entry{Action: "account.identity_unlinked", TargetType: "account",
		TargetID: itoa(a.ID), Details: endedDetails(details, ended)})
}

// setSource writes where the account signs in and clears what the source
// before said about it. ErrAccountChanged when it signs in elsewhere since a
// was read.
func setSource(ctx context.Context, tx *store.Tx, proof signinproof.Proof, a authn.Account, source string, provider any, external, key, entryID string, now time.Time) error {
	if err := authn.ProvedFor(ctx, tx, proof, a.ID); err != nil {
		return err
	}
	ok, err := claim(ctx, tx, `UPDATE accounts SET identity_source = ?, identity_provider_id = ?, external_id = ?, directory_dn_key = ?,
		directory_entry_id = ?, provider_signed_in_at = NULL, provider_sign_in_due = NULL, directory_gone_since = NULL, directory_unchecked_since = NULL,
		directory_unchecked_late = 0, directory_disabled_at = CASE WHEN identity_source = ? THEN directory_disabled_at ELSE NULL END, updated_at = ?
		WHERE id = ? AND identity_source = ? AND external_id = ?`,
		source, provider, external, key, entryID, source, store.TimeValue(now), a.ID, a.IdentitySource, a.ExternalID)
	if err == nil && !ok {
		err = ErrAccountChanged
	}
	return err
}

// previousDetails adds the sign-in the account had to an audit entry.
func previousDetails(details map[string]any, a authn.Account) {
	switch a.IdentitySource {
	case authn.SourceOIDC:
		details["previous_provider_id"], details["previous_subject"] = itoa(a.IdentityProviderID), a.ExternalID
	case authn.SourceLDAP:
		details["previous_dn"] = a.ExternalID
	}
}

// keepLocalOwner refuses to take the last active owner who signs in with a
// password here away from it. One who was put back to a password and has
// none yet does not count.
func keepLocalOwner(ctx context.Context, tx *store.Tx, id int64) error {
	lock := ""
	if tx.Dialect() == store.Postgres {
		lock = " FOR UPDATE"
	}
	rows, err := tx.Query(ctx, `SELECT id FROM accounts WHERE system_role = ? AND status = ? AND identity_source = 'local' AND password_hash <> '' ORDER BY id`+lock,
		auth.RoleOwner, access.StatusActive)
	if err != nil {
		return err
	}
	defer rows.Close()
	others, is := 0, false
	for rows.Next() {
		var owner int64
		if err := rows.Scan(&owner); err != nil {
			return err
		}
		if owner == id {
			is = true
		} else {
			others++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if is && others == 0 {
		return ErrLastLocalOwner
	}
	return nil
}
