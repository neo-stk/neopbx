package users

import (
	"context"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// linkRefusals are the answers of a refused link: the status, the text's
// key and the code.
var linkRefusals = []struct {
	err       error
	status    int
	key, code string
}{
	{identity.ErrSource, http.StatusBadRequest, "api_errors.sign_in_source_invalid", "sign_in_source_invalid"},
	{identity.ErrSubject, http.StatusBadRequest, "api_errors.provider_subject_invalid", "provider_subject_invalid"},
	{identity.ErrProviderMissing, http.StatusNotFound, "api_errors.provider_not_found", "provider_not_found"},
	{identity.ErrProviderDisabled, http.StatusConflict, "api_errors.provider_not_enabled", "provider_not_enabled"},
	{identity.ErrSubjectTaken, http.StatusConflict, "api_errors.provider_subject_taken", "provider_subject_taken"},
	{identity.ErrDirectoryOff, http.StatusConflict, "api_errors.directory_off", "directory_off"},
	{identity.ErrNoEntry, http.StatusConflict, "api_errors.directory_entry_missing", "directory_entry_missing"},
	{identity.ErrSeveralEntries, http.StatusConflict, "api_errors.directory_entries_several", "directory_entries_several"},
	{identity.ErrEntryOfAnotherName, http.StatusConflict, "api_errors.directory_entry_other_name", "directory_entry_other_name"},
	{identity.ErrEntryTaken, http.StatusConflict, "api_errors.directory_entry_taken", "directory_entry_taken"},
	{identity.ErrLastLocalOwner, http.StatusConflict, "api_errors.last_local_owner", "last_local_owner"},
	{lifecycle.ErrLastOwner, http.StatusConflict, "api_errors.last_owner", "last_owner"},
	{identity.ErrAccountChanged, http.StatusConflict, "api_errors.changed_meanwhile", "changed_meanwhile"},
}

// setSource answers PUT /api/users/{id}/sign-in-source: where the account
// signs in from now on (identity.LinkAccount). Everything that signed in
// to it before ends, and the person gets a mail.
//
// It decides who gets in as whom and names providers and directory
// entries of the whole server, so it takes account.edit in every
// department, as letting a directory entry go does (decision P151).
func (h *handlers) setSource(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source     string `json:"source"`
		ProviderID string `json:"provider_id"`
		Subject    string `json:"subject"`
		DN         string `json:"dn"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	if !authn.Grants(r).Scope("account.edit").All {
		routeutil.ForbiddenServer(w, r, "account.edit")
		return
	}
	if !h.maySignIn(w, r, a) {
		return
	}
	// How one signs in as an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	provider, _ := routeutil.ParseID(in.ProviderID)
	ctx := r.Context()
	sender := securitymail.New(h.d)
	actor := authn.Actor(r)
	told := func(ctx context.Context, tx *store.Tx, a authn.Account, done identity.LinkResult) error {
		if in.Source == authn.SourceLocal {
			// The password link the person needs next says it
			return nil
		}
		_, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindIdentityLinked, Account: a, Name: done.Provider, By: actor.Name,
			BaseURL: h.a.MailURL(ctx), At: h.a.Now(), PINsReset: done.Ended.VoicemailPIN || done.Ended.HotDeskPIN})
		return err
	}
	done, err := identity.LinkAccount(ctx, h.d.Store, signinsettings.ProofOf(r), h.a.Sealer(), a.ID,
		identity.LinkTo{Source: in.Source, ProviderID: provider, Subject: in.Subject, DN: in.DN}, told, actor, h.a.Now())
	if err != nil {
		for _, no := range linkRefusals {
			if errors.Is(err, no.err) {
				routeutil.Fail(w, r, no.status, no.key, no.code)
				return
			}
		}
		if errors.Is(err, authn.ErrDirectoryDown) {
			// The reason is for the log
			logging.Logf("identity", "link account %d to the directory: %v", a.ID, err)
			routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.directory_unavailable", "directory_unavailable")
			return
		}
		routeutil.Internal(w, r, "link", err)
		return
	}
	if !done.Unchanged {
		sender.Wake()
		// The installer's file with a password that no longer works goes
		// (#2536)
		firstowner.Forget(h.d.Store, h.d.DataDir(), actor, a.ID, a.Username)(ctx)
		if h.d.Calling != nil {
			h.d.Calling.Changed()
		}
	}
	h.answer(w, r, a.ID)
}
