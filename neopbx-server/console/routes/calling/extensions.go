package calling

import (
	"database/sql"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"maps"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

func (h *handlers) registerExtensions() {
	d := h.d
	d.Router.Get("/api/extensions", h.listExtensions, d.RequirePermission("extension.view"))
	d.Router.Post("/api/extensions", h.createExtension, d.RequirePermission("extension.edit"))
	d.Router.Post("/api/extensions/bulk", h.bulkExtensions, d.RequirePermission("extension.edit"))
	d.Router.Post("/api/extensions/bulk/update", h.bulkUpdateExtensions, d.RequirePermission("extension.edit"))
	d.Router.Post("/api/extensions/import", h.importExtensions, d.RequirePermission("extension.edit"), routeutil.ImportUpload())
	d.Router.Get("/api/extensions/{id}", h.getExtension, d.RequirePermission("extension.view"))
	d.Router.Patch("/api/extensions/{id}", h.updateExtension, d.RequirePermission("extension.edit"))
	d.Router.Delete("/api/extensions/{id}", h.deleteExtension, d.RequirePermission("extension.delete"))

	d.Router.Get("/api/devices", h.listDevices, d.RequirePermission("device.view"))
	// Adding a device and making a new password hand out a working SIP
	// login, as Show password does: a browser session proves the password
	// first, an API token with device.edit does not (decision P26, #372).
	d.Router.Post("/api/devices", h.createDevice, d.RequirePermission("device.edit"), h.a.StepUpForSessions)
	d.Router.Get("/api/devices/{id}", h.getDevice, d.RequirePermission("device.view"))
	d.Router.Patch("/api/devices/{id}", h.updateDevice, d.RequirePermission("device.edit"))
	// A device of the phone app ends the app's sign-in: for an account with
	// a system role a sign-in setting (P151d)
	d.Router.Delete("/api/devices/{id}", h.deleteDevice, d.RequirePermission("device.edit"),
		signinsettings.ChangesPart(d, h.a, signinsettings.AreaRoles))
	d.Router.Post("/api/devices/{id}/password", h.regenerateDevicePassword, d.RequirePermission("device.edit"), h.a.StepUpForSessions)
	d.Router.Post("/api/devices/passwords", h.newDevicePasswords, d.RequirePermission("device.edit"), h.a.StepUpForSessions)
	d.Router.Post("/api/devices/{id}/password/reveal", h.revealDevicePassword, d.RequirePermission("device.edit"))
	// What to type into a phone set up by hand, without the password
	d.Router.Get("/api/devices/{id}/sip", h.deviceSIP, d.RequirePermission("device.view"))

	d.Router.Get("/api/numbers", h.listNumbers, d.RequirePermission("extension.view"))
	d.Router.Get("/api/numbers/free", h.freeNumbers, d.RequirePermission("extension.view"))
	h.registerPages()
	d.Router.Get("/api/numbers/{number}", h.lookupNumber, d.RequirePermission("extension.view"))
}

// Extensions.

func (h *handlers) listExtensions(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f, bad := extensionFilter(r)
	if bad != "" {
		routeutil.BadFilter(w, r, bad)
		return
	}
	items, total, err := calling.ListExtensions(r.Context(), h.d.Store, authn.Grants(r).Scope("extension.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type extensionFields struct {
	Number            *string `json:"number"`
	DepartmentID      *string `json:"department_id"`
	AccountID         *string `json:"account_id"`
	Name              *string `json:"name"`
	Enabled           *bool   `json:"enabled"`
	OutboundCallerID  *string `json:"outbound_caller_id"`
	EmergencyCallerID *string `json:"emergency_caller_id"`
	OutboundCalls     *string `json:"outbound_calls"`
	ShowNumber        *string `json:"show_number"`
	ForwardedCaller   *string `json:"forwarded_caller"`
	RingSeconds       *int    `json:"ring_seconds"`
	HideInPhonebook   *bool   `json:"hide_in_phonebook"`
	RecordingMail     *bool   `json:"recording_mail"`
	// RecordingTranscripts of an existing extension is saved by
	// calling.SetTranscripts
	RecordingTranscripts *string `json:"recording_transcripts"`
	// VoicemailTranscripts is saved by setMailboxTranscripts
	VoicemailTranscripts *string `json:"voicemail_transcripts"`
	PromptSetID          *string `json:"prompt_set_id"`
}

// apply puts the sent fields onto x. An empty account_id removes the link.
func (f extensionFields) apply(x *calling.Extension) error {
	if f.Number != nil {
		x.Number = *f.Number
	}
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		x.DepartmentID = id
	}
	if f.AccountID != nil {
		if *f.AccountID == "" {
			x.AccountID = nil
		} else {
			id, ok := routeutil.ParseID(*f.AccountID)
			if !ok {
				return calling.ErrAccountNotInDept
			}
			x.AccountID = &id
		}
	}
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.Enabled != nil {
		x.Enabled = *f.Enabled
	}
	if f.OutboundCallerID != nil {
		x.OutboundCallerID = *f.OutboundCallerID
	}
	if f.EmergencyCallerID != nil {
		x.EmergencyCallerID = *f.EmergencyCallerID
	}
	if f.OutboundCalls != nil {
		x.OutboundCalls = *f.OutboundCalls
	}
	if f.ShowNumber != nil {
		x.ShowNumber = *f.ShowNumber
	}
	if f.ForwardedCaller != nil {
		x.ForwardedCaller = *f.ForwardedCaller
	}
	if f.RingSeconds != nil {
		x.RingSeconds = *f.RingSeconds
	}
	if f.HideInPhonebook != nil {
		x.HideInPhonebook = *f.HideInPhonebook
	}
	if f.RecordingMail != nil {
		x.RecordingMail = *f.RecordingMail
	}
	if f.RecordingTranscripts != nil {
		x.RecordingTranscripts = *f.RecordingTranscripts
	}
	if f.VoicemailTranscripts != nil {
		x.VoicemailTranscripts = *f.VoicemailTranscripts
	}
	if f.PromptSetID != nil {
		x.PromptSetID = *f.PromptSetID
	}
	return nil
}

// newExtension builds an extension from the fields of a create.
func (h *handlers) newExtension(r *http.Request, in extensionFields) (calling.Extension, error) {
	x := calling.Extension{Enabled: true, OutboundCalls: calling.OutboundAll, ShowNumber: calling.ShowDepartment, ForwardedCaller: calling.ForwardedServer, RecordingTranscripts: calling.TranscriptsServer,
		VoicemailTranscripts: calling.TranscriptsServer}
	asked := ""
	if in.DepartmentID != nil {
		asked = *in.DepartmentID
	}
	dept, err := h.departmentFor(r, asked)
	if err != nil {
		return x, err
	}
	x.DepartmentID = dept
	in.DepartmentID = nil
	if err = in.apply(&x); err == nil && x.RecordingTranscripts == calling.TranscriptsOn {
		err = routeutil.MayTurnTranscriptsOn(r, h.a)
	}
	return x, err
}

// mayLink refuses to make an account with a system role the person of an
// extension in a department it is not a member of, as for any other account:
// its role reaches the department, but whoever edits the extensions there does
// not decide over it. The account itself, whoever may manage it and whoever
// edits the extensions of every department may. A person the extension has
// already stays.
func mayLink(r *http.Request, q store.Querier, x calling.Extension) error {
	p := authn.From(r)
	if x.AccountID == nil || p == nil || p.Grants.Scope("extension.edit").All || p.Impersonator == nil && p.Account.ID == *x.AccountID {
		return nil
	}
	ctx := r.Context()
	if x.ID != 0 {
		var has int
		if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM extensions WHERE id = ? AND account_id = ?`, x.ID, *x.AccountID).Scan(&has); err != nil || has > 0 {
			return err
		}
	}
	account, err := access.Load(ctx, q, *x.AccountID)
	if errors.Is(err, access.ErrNoAccount) {
		return calling.ErrAccountNotInDept
	}
	if err != nil || account.SystemRole == "" || account.Member(x.DepartmentID) || p.Grants.CanManage(account, "account.edit") {
		return err
	}
	return calling.ErrAccountNotInDept
}

func (h *handlers) createExtension(w http.ResponseWriter, r *http.Request) {
	var in extensionFields
	if !kit.Bind(w, r, &in) {
		return
	}
	x, err := h.newExtension(r, in)
	if err != nil {
		problem(w, r, err)
		return
	}
	if !authn.Grants(r).HasIn("extension.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "extension.edit")
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		if err := routeutil.MayNamePromptSet(r, tx, x.PromptSetID, ""); err != nil {
			return err
		}
		var err error
		if err = mayLink(r, tx, x); err != nil {
			return err
		}
		if id, err = h.s.CreateExtension(r.Context(), tx, x); err != nil {
			return err
		}
		if err := h.setMailboxTranscripts(r, tx, id, &x.VoicemailTranscripts, nil); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.created", TargetType: "extension", TargetID: idText(id),
			DepartmentID: x.DepartmentID, Details: createdDetails(x, false)})
	}) {
		return
	}
	if x.AccountID != nil {
		h.d.AccessChanged()
	}
	h.promptSetsChanged(r, "", x.PromptSetID)
	h.answerExtension(w, r, id, http.StatusCreated)
}

// createdDetails are the audit details of a new extension; transcripts of
// its own are named, as a change of them is.
func createdDetails(x calling.Extension, bulk bool) map[string]any {
	out := map[string]any{"number": x.Number, "name": x.Name}
	if bulk {
		out["bulk"] = true
	}
	if x.RecordingTranscripts != calling.TranscriptsServer {
		out["recording_transcripts"] = x.RecordingTranscripts
	}
	if x.VoicemailTranscripts != calling.TranscriptsServer {
		out["voicemail_transcripts"] = x.VoicemailTranscripts
	}
	return out
}

func (h *handlers) answerExtension(w http.ResponseWriter, r *http.Request, id int64, status int) {
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, x)
		return
	}
	kit.OK(w, r, x)
}

// promptSetsChanged tells the prompts that an extension speaks with
// another set.
func (h *handlers) promptSetsChanged(r *http.Request, was, now string) {
	if was != now && h.d.Media != nil {
		h.d.Media.Changed(r.Context())
	}
}

// maxBulk is how many extensions one bulk request makes.
const maxBulk = 500

type bulkResult struct {
	Items []calling.Extension `json:"items"`
}

func (h *handlers) bulkExtensions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []extensionFields `json:"items"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxBulk {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_size", "bulk_size")
		return
	}
	g := authn.Grants(r)
	list := make([]calling.Extension, 0, len(in.Items))
	for i, f := range in.Items {
		x, err := h.newExtension(r, f)
		if err == nil && !g.HasIn("extension.edit", x.DepartmentID) {
			routeutil.Forbidden(w, r, "extension.edit")
			return
		}
		if err != nil {
			bulkFail(w, r, i, err)
			return
		}
		list = append(list, x)
	}
	var ids []int64
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for i, x := range list {
			if err := routeutil.MayNamePromptSet(r, tx, x.PromptSetID, ""); err != nil {
				return bulkError{index: i, err: err}
			}
			if err := mayLink(r, tx, x); err != nil {
				return bulkError{index: i, err: err}
			}
			id, err := h.s.CreateExtension(r.Context(), tx, x)
			if err != nil {
				return bulkError{index: i, err: err}
			}
			if err := h.setMailboxTranscripts(r, tx, id, &x.VoicemailTranscripts, nil); err != nil {
				return bulkError{index: i, err: err}
			}
			ids = append(ids, id)
			if err := audit(r, tx, auditlog.Entry{Action: "extension.created", TargetType: "extension", TargetID: idText(id),
				DepartmentID: x.DepartmentID, Details: createdDetails(x, true)}); err != nil {
				return err
			}
		}
		return nil
	})
	if be, ok := err.(bulkError); ok {
		bulkFail(w, r, be.index, be.err)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "bulk", err)
		return
	}
	h.s.Changed()
	h.d.AccessChanged()
	for _, x := range list {
		if x.PromptSetID != "" {
			h.promptSetsChanged(r, "", x.PromptSetID)
			break
		}
	}
	out := bulkResult{Items: []calling.Extension{}}
	for _, id := range ids {
		x, err := calling.GetExtension(r.Context(), h.d.Store, id)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return
		}
		out.Items = append(out.Items, x)
	}
	kit.Created(w, r, out)
}

type bulkError struct {
	index int
	err   error
}

func (b bulkError) Error() string { return b.err.Error() }

// bulkFail answers the refusal of one item of a bulk request; nothing was
// made. The text names the item, counted from 1.
func bulkFail(w http.ResponseWriter, r *http.Request, index int, err error) {
	p, ok := calling.AsProblem(err)
	if !ok {
		routeutil.Internal(w, r, "bulk", err)
		return
	}
	msg := kit.T(r, "api_errors.bulk_item", kit.Vars{"item": index + 1, "error": kit.T(r, "api_errors."+p.Code, nil)})
	kit.FailCode(w, r, p.Status, msg, p.Code)
}

func (h *handlers) extension(w http.ResponseWriter, r *http.Request, need string) (calling.Extension, bool) {
	id, ok := pathID(w, r, "id", calling.ErrExtensionNotFound)
	if !ok {
		return calling.Extension{}, false
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	return x, reach(w, r, "extension.view", need, x.DepartmentID, calling.ErrExtensionNotFound)
}

// extensionDetail is an extension with the lines a hidden call of it
// never uses, which its sheet names while hiding is on.
type extensionDetail struct {
	calling.Extension
	LinesThatCannotHide []routeutil.NamedLine `json:"lines_that_cannot_hide,omitempty"`
	// LinesWithOwnNumber are the lines where a call it forwards shows our
	// number although the caller's is chosen (#3188).
	LinesWithOwnNumber []routeutil.NamedLine `json:"lines_with_own_number,omitempty"`
}

func (h *handlers) getExtension(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, "extension.view")
	if !ok {
		return
	}
	lines, err := routeutil.LinesThatCannotHide(r, h.s, x.DepartmentID, x.Number)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	own, err := routeutil.LinesWithOwnNumberOnly(r, h.s, x)
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	kit.OK(w, r, extensionDetail{x, lines, own})
}

func (h *handlers) updateExtension(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, "extension.edit")
	if !ok {
		return
	}
	var in extensionFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if !routeutil.Unchanged(w, r, x.UpdatedAt) {
		return
	}
	from, spoke := x.DepartmentID, x.PromptSetID
	if err := in.apply(&x); err != nil {
		problem(w, r, err)
		return
	}
	if x.DepartmentID != from && !authn.Grants(r).HasIn("extension.edit", x.DepartmentID) {
		routeutil.Forbidden(w, r, "extension.edit")
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	var keys routeutil.PhoneKeys
	var change extensionChange
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(r.Context(), tx, r, "extensions", x.ID); err != nil {
			return err
		}
		if err := routeutil.MayNamePromptSet(r, tx, x.PromptSetID, spoke); err != nil {
			return err
		}
		if err := keys.Before(r.Context(), tx); err != nil {
			return err
		}
		var err error
		if change, err = h.saveExtension(r, tx, x, from, &keys, in, nil); err != nil {
			return err
		}
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, change.keep...) {
			return routeutil.ErrAnswered
		}
		return keys.After(r.Context(), tx)
	}) {
		return
	}
	h.extensionsSaved(r, []extensionChange{change}, &keys)
	h.promptSetsChanged(r, spoke, x.PromptSetID)
	h.answerExtension(w, r, x.ID, http.StatusOK)
}

// extensionChange is what a changed extension leaves to do once the
// transaction is committed (extensionsSaved).
type extensionChange struct {
	from, to int64
	moved    calling.MoveEffect
	// keep is what a move does to the recordings of its calls
	keep []authn.Keep
}

// setMailboxTranscripts saves whether the messages in an extension's
// voicemail box get a transcript (#2843), nil for no change: with the right
// to edit the extension, and on with what the server's own switch needs.
// It makes the box when the extension has none yet, and adds a change to
// the audit details.
func (h *handlers) setMailboxTranscripts(r *http.Request, tx *store.Tx, extension int64, value *string, details map[string]any) error {
	if value == nil || details == nil && *value == calling.TranscriptsServer {
		return nil
	}
	ctx, now := r.Context(), time.Now()
	set, err := voicemail.LoadSettings(ctx, tx)
	if err != nil {
		return err
	}
	box, err := voicemail.EnsureBox(ctx, tx, extension, set.DefaultDelivery, now)
	if err != nil {
		return err
	}
	before, err := voicemail.SetTranscripts(ctx, tx, box, *value, func() error {
		if *value != calling.TranscriptsOn {
			return nil
		}
		return routeutil.MayTurnVoicemailTranscriptsOn(r, h.a)
	}, now)
	if err == nil && details != nil && before != *value {
		details["voicemail_transcripts"], details["voicemail_transcripts_before"] = *value, before
	}
	return err
}

// saveExtension saves a changed extension, whose department was from, and
// writes the audit entries of everything the change took with it. The
// caller reads keys Before the first and After the last extension of the
// transaction. One extension (PATCH) and several at once
// (POST /api/extensions/bulk/update) both go through it; bulk is what the
// change of several does beside the extension itself, in the same
// transaction, and what it adds to the one audit entry.
func (h *handlers) saveExtension(r *http.Request, tx *store.Tx, x calling.Extension, from int64, keys *routeutil.PhoneKeys, in extensionFields, bulk func(calling.Extension) (map[string]any, error)) (extensionChange, error) {
	c := extensionChange{from: from}
	before, err := calling.Transcripts(r.Context(), tx, "extensions", x.ID)
	if err != nil {
		return c, err
	}
	var rules routeutil.RecordingMove
	moves := x.DepartmentID != from
	if moves {
		if rules, err = routeutil.BeforeMove(r.Context(), tx); err != nil {
			return c, err
		}
	}
	if err := mayLink(r, tx, x); err != nil {
		return c, err
	}
	moved, err := h.s.UpdateExtension(r.Context(), tx, x)
	if err != nil {
		return c, err
	}
	if moves {
		if c.keep, err = rules.Keep(r.Context(), tx, recording.Moved{ExtensionID: idText(x.ID), From: idText(from), To: idText(x.DepartmentID)}); err != nil {
			return c, err
		}
	}
	// In multi-company mode a move to another company leaves the
	// person behind (#766)
	if x, err = calling.GetExtension(r.Context(), tx, x.ID); err != nil {
		return c, err
	}
	c.moved, c.to = moved, x.DepartmentID
	if err := keys.Emptied(r.Context(), tx, moved.LeftKeyDevices); err != nil {
		return c, err
	}
	// The phones' own keys across companies, by position: a reader of
	// the log may not see every key's target (#2576)
	for _, p := range moved.PhoneKeys {
		keys.Told(p.PhoneID)
		if err := audit(r, tx, auditlog.Entry{Action: "phone.updated", TargetType: "phone", TargetID: p.PhoneID, DepartmentID: p.DepartmentID,
			Details: map[string]any{"reason": "extension_moved", "positions_emptied": p.Positions}}); err != nil {
			return c, err
		}
	}
	// A device the move took off a DECT base of the department it
	// left, or off its own base, got a new SIP password (#1246). One
	// left behind on a base stays in its own department
	for _, id := range moved.Devices {
		dept := x.DepartmentID
		if d, err := calling.GetDevice(r.Context(), tx, id); err == nil {
			dept = d.DepartmentID
		}
		if err := audit(r, tx, auditlog.Entry{Action: "device.password_regenerated", TargetType: "device", TargetID: idText(id),
			DepartmentID: dept, Details: map[string]any{"reason": "extension_moved", "extension_id": x.ID}}); err != nil {
			return c, err
		}
	}
	// The previous person's own devices left with them, and the
	// devices an administrator set up got new SIP passwords
	for _, d := range moved.Removed {
		if err := audit(r, tx, auditlog.Entry{Action: "device.deleted", TargetType: "device", TargetID: idText(d.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"name": d.Name, "reason": "extension_reassigned", "extension_id": x.ID}}); err != nil {
			return c, err
		}
	}
	for _, id := range moved.Renewed {
		if err := audit(r, tx, auditlog.Entry{Action: "device.password_regenerated", TargetType: "device", TargetID: idText(id),
			DepartmentID: x.DepartmentID, Details: map[string]any{"reason": "extension_reassigned", "extension_id": x.ID}}); err != nil {
			return c, err
		}
	}
	// A device that left after an emergency call has a new one in its place
	for _, d := range moved.Added {
		if err := audit(r, tx, auditlog.Entry{Action: "device.created", TargetType: "device", TargetID: idText(d.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"extension": x.Number, "name": d.Name, "kind": d.Kind, "reason": "extension_reassigned"}}); err != nil {
			return c, err
		}
	}
	// What it left of the old company, in the old company's log (#512)
	// What only readers of the whole log may see (a server-wide
	// recording rule) goes into an entry outside any department (#2536)
	left, serverWide := []calling.LeftMembership{}, []calling.LeftMembership{}
	for _, m := range moved.Left {
		if m.ServerWide {
			serverWide = append(serverWide, m)
		} else {
			left = append(left, m)
		}
	}
	if len(left) > 0 || moved.LeftKeys > 0 {
		if err := audit(r, tx, auditlog.Entry{Action: "extension.left_company", TargetType: "extension", TargetID: idText(x.ID),
			DepartmentID: from, Details: map[string]any{"number": x.Number, "memberships": left, "emptied_buttons": moved.LeftKeys}}); err != nil {
			return c, err
		}
	}
	if len(serverWide) > 0 {
		if err := audit(r, tx, auditlog.Entry{Action: "extension.left_company", TargetType: "extension", TargetID: idText(x.ID),
			Details: map[string]any{"number": x.Number, "memberships": serverWide, "emptied_buttons": 0}}); err != nil {
			return c, err
		}
	}
	details := map[string]any{"number": x.Number}
	authn.KeepAudit(details, c.keep...)
	if in.RecordingTranscripts != nil {
		if err := calling.SetTranscripts(r.Context(), tx, "extensions", x.ID, *in.RecordingTranscripts,
			func() error { return routeutil.MayTurnTranscriptsOn(r, h.a) }); err != nil {
			return c, err
		}
	}
	if err := calling.TranscriptsChanged(r.Context(), tx, "extensions", x.ID, before, details); err != nil {
		return c, err
	}
	if err := h.setMailboxTranscripts(r, tx, x.ID, in.VoicemailTranscripts, details); err != nil {
		return c, err
	}
	if bulk != nil {
		more, err := bulk(x)
		if err != nil {
			return c, err
		}
		maps.Copy(details, more)
		details["bulk"] = true
	}
	if moved.Reassigned {
		details["previous_account_id"], details["account_id"] = accountText(moved.PreviousAccount), accountText(x.AccountID)
	}
	return c, audit(r, tx, auditlog.Entry{Action: "extension.updated", TargetType: "extension", TargetID: idText(x.ID),
		DepartmentID: x.DepartmentID, Details: details})
}

// extensionsSaved tells everyone who holds something of the changed
// extensions, after the commit.
func (h *handlers) extensionsSaved(r *http.Request, changes []extensionChange, keys *routeutil.PhoneKeys) {
	access, queues := false, false
	var phones []calling.MovedPhone
	for _, c := range changes {
		h.s.DevicesRemoved(c.moved.Removed)
		// The hot desking pages hear of the logins the move ended (#2536)
		for _, m := range c.moved.Left {
			if m.Kind == "hotdesk_login" {
				hotdesk.PublishOn(h.d.Bus, idText(m.Device), "", idText(m.DeviceDepartment), hotdesk.ByCompanyMove)
			}
		}
		phones = append(phones, c.moved.Phones...)
		access = access || c.moved.Reassigned || c.to != c.from
		queues = queues || len(c.moved.Left) > 0
	}
	if len(phones) > 0 && h.d.TellPhones != nil {
		h.d.TellPhones(r, phones)
	}
	if access {
		h.d.AccessChanged()
	}
	if queues && h.d.Queues != nil {
		h.d.Queues.Store.Changed()
	}
	keys.Resync(r, h.d, "extension_moved")
}

func (h *handlers) deleteExtension(w http.ResponseWriter, r *http.Request) {
	x, ok := h.extension(w, r, "extension.delete")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		rel, err := h.s.DeleteExtension(r.Context(), tx, x.ID)
		if err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "extension.deleted", TargetType: "extension", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"number": x.Number, "name": x.Name,
				"references_cleared": rel.Cleared, "references_deleted": rel.Deleted}})
	}) {
		return
	}
	if x.AccountID != nil {
		h.d.AccessChanged()
	}
	kit.OK(w, r, nil)
}

// Devices.

func (h *handlers) listDevices(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var ext int64
	if v := r.URL.Query().Get("extension_id"); v != "" {
		if ext, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "extension_id")
			return
		}
	}
	items, total, err := calling.ListDevices(r.Context(), h.d.Store, authn.Grants(r).Scope("device.view"), ext, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type deviceFields struct {
	ExtensionID       *string `json:"extension_id"`
	Name              *string `json:"name"`
	Kind              *string `json:"kind"`
	Transport         *string `json:"transport"`
	EmergencyCallerID *string `json:"emergency_caller_id"`
	Enabled           *bool   `json:"enabled"`
}

func (f deviceFields) apply(d *calling.Device) {
	if f.Name != nil {
		d.Name = *f.Name
	}
	if f.Kind != nil {
		d.Kind = *f.Kind
	}
	if f.Transport != nil {
		d.Transport = *f.Transport
	}
	if f.EmergencyCallerID != nil {
		d.EmergencyCallerID = *f.EmergencyCallerID
	}
	if f.Enabled != nil {
		d.Enabled = *f.Enabled
	}
}

func (h *handlers) createDevice(w http.ResponseWriter, r *http.Request) {
	var in deviceFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.ExtensionID == nil {
		problem(w, r, calling.ErrExtensionNotFound)
		return
	}
	extID, ok := routeutil.ParseID(*in.ExtensionID)
	if !ok {
		problem(w, r, calling.ErrExtensionNotFound)
		return
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, extID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !reach(w, r, "device.view", "device.edit", x.DepartmentID, calling.ErrExtensionNotFound) {
		return
	}
	if err := doors.MayActFor(r.Context(), h.d.Store, x.ID); err != nil {
		fail(w, r, "read", err)
		return
	}
	// A new device answers a working login: counted with its own limit
	// (decision P98)
	recordDevice, ok := h.logins.Device(w, r)
	if !ok {
		if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
			return audit(r, tx, auditlog.Entry{Action: "device.add_refused", TargetType: "extension", TargetID: idText(x.ID),
				DepartmentID: x.DepartmentID, Details: map[string]any{"per_hour": siplogins.DevicesPerHour}})
		}); err != nil {
			logging.Logf("api", "ERROR: audit a refused device: %v", err)
		}
		return
	}
	dev := calling.Device{ExtensionID: x.ID, Enabled: true, Kind: calling.DeviceSIP}
	if in.Kind != nil {
		dev.Kind = *in.Kind
	}
	in.Kind = nil
	in.apply(&dev)
	var id int64
	var password string
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, password, err = h.s.CreateDevice(r.Context(), tx, dev); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "device.created", TargetType: "device", TargetID: idText(id),
			DepartmentID: x.DepartmentID, Details: map[string]any{"extension": x.Number, "name": dev.Name, "kind": dev.Kind}})
	}) {
		return
	}
	created, err := calling.GetDevice(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	recordDevice(idText(id))
	kit.Created(w, r, h.secret(r, created, password))
}

func (h *handlers) device(w http.ResponseWriter, r *http.Request, need string) (calling.Device, bool) {
	id, ok := pathID(w, r, "id", calling.ErrDeviceNotFound)
	if !ok {
		return calling.Device{}, false
	}
	dev, err := calling.GetDevice(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return dev, false
	}
	return dev, reach(w, r, "device.view", need, dev.DepartmentID, calling.ErrDeviceNotFound)
}

func (h *handlers) getDevice(w http.ResponseWriter, r *http.Request) {
	if dev, ok := h.device(w, r, "device.view"); ok {
		kit.OK(w, r, dev)
	}
}

// deviceSIP is what a phone set up by hand needs, except the password:
// the server, the port of the device's transport, the transport and the
// user name, which is also the authentication name. PhoneID names the
// provisioned phone that uses the device, null for none.
type deviceSIP struct {
	DeviceID  string  `json:"device_id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Server    string  `json:"sip_server"`
	Port      int     `json:"sip_port"`
	Transport string  `json:"transport"`
	Username  string  `json:"sip_username"`
	PhoneID   *string `json:"phone_id"`
	// The extension whose device it is
	ExtensionID     string `json:"extension_id"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
	// Registration is online, offline or unknown (no link to Asterisk),
	// as in the desk phone list
	Registration string `json:"registration"`
}

func (h *handlers) deviceSIP(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.view")
	if !ok {
		return
	}
	s := h.secret(r, dev, "")
	out := deviceSIP{DeviceID: idText(dev.ID), Name: dev.Name, Kind: dev.Kind, Server: s.Server, Port: s.Port,
		Transport: dev.Transport, Username: dev.Username, ExtensionID: idText(dev.ExtensionID), Registration: "unknown"}
	ext, err := calling.GetExtension(r.Context(), h.d.Store, dev.ExtensionID)
	if err != nil {
		routeutil.Internal(w, r, "extension of the device", err)
		return
	}
	out.ExtensionNumber, out.ExtensionName = ext.Number, ext.Name
	online, connected, err := h.d.PBX.Registered([]string{dev.Username})
	switch {
	case errors.Is(err, pbx.ErrOff):
	case err != nil:
		routeutil.Internal(w, r, "registration", err)
		return
	case connected && online[dev.Username]:
		out.Registration = "online"
	case connected:
		out.Registration = "offline"
	}
	// The phones table of desk phone provisioning (provisioning/dbstore),
	// also for a device on a DECT base's handset
	var phone int64
	err = h.d.Store.QueryRow(r.Context(), `SELECT id FROM phones WHERE device_id = ?
		UNION SELECT phone_id FROM phone_handsets WHERE device_id = ?`, dev.ID, dev.ID).Scan(&phone)
	switch {
	case err == nil:
		id := idText(phone)
		out.PhoneID = &id
	case !errors.Is(err, sql.ErrNoRows):
		routeutil.Internal(w, r, "phone of the device", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) updateDevice(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	var in deviceFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.ExtensionID != nil || (in.Kind != nil && *in.Kind != dev.Kind) {
		// A device stays with its extension and its kind; make a new one.
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.device_fixed", "device_fixed")
		return
	}
	in.apply(&dev)
	phones := routeutil.PhoneEndpointsOf(h.d)
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := phones.Before(r.Context(), tx); err != nil {
			return err
		}
		if err := h.s.UpdateDevice(r.Context(), tx, dev); err != nil {
			return err
		}
		// The handsets of a base with one transport for all move with it
		if err := routeutil.HandsetsFollow(r, tx, h.d, "base_transport", func(_, baseDevice int64) bool { return baseDevice == dev.ID }); err != nil {
			return err
		}
		if err := phones.After(r.Context(), tx); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "device.updated", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: map[string]any{"name": dev.Name}})
	}) {
		return
	}
	// A new transport goes into the files of the device's phone (#436)
	phones.Resync(r, h.d)
	dev, err := calling.GetDevice(r.Context(), h.d.Store, dev.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, dev)
}

func (h *handlers) deleteDevice(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	ctx := r.Context()
	var proof signinproof.Proof
	if sid := dev.AppSessionID(); sid != "" {
		// Removing a device linked to an app session ends that session too,
		// so require the same account.sessions rank rule unless the caller is
		// removing their own install directly.
		var accountID int64
		err := h.d.Store.QueryRow(ctx, `SELECT account_id FROM app_sessions WHERE id = ?`, sid).Scan(&accountID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			routeutil.Internal(w, r, "read app session", err)
			return
		}
		if err == nil {
			pr := authn.From(r)
			// From the phone app, ending another install needs the app's
			// step-up, as on Sessions (#1026)
			if pr != nil && pr.App != nil && pr.App.ID != sid && !h.a.SessionSteppedUp(r) {
				routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
				return
			}
			ownDirect := pr != nil && pr.Impersonator == nil && pr.Account.ID == accountID &&
				(pr.Token == nil || pr.Token.Full || authn.Grants(r).Has("account.sessions"))
			if ownDirect {
				if proof, ok = signinsettings.OwnChange(w, r, h.a, true); !ok {
					return
				}
			} else if owner, _, err := authn.GetAccount(ctx, h.d.Store, accountID); err != nil {
				routeutil.Internal(w, r, "read account", err)
				return
			} else if owner.SystemRole != "" {
				if !signinsettings.ChangeRoles(w, r) {
					return
				}
				proof = signinsettings.ProofOf(r)
			}
			if !ownDirect {
				target, err := access.Load(ctx, h.d.Store, accountID)
				if err != nil {
					routeutil.Internal(w, r, "account grants", err)
					return
				}
				if !authn.Grants(r).CanManage(target, "account.sessions") {
					routeutil.Fail(w, r, http.StatusForbidden, "api_errors.cannot_manage_account", "permission_denied")
					return
				}
			}
		}
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteDevice(ctx, tx, proof, dev.ID); err != nil {
			return err
		}
		if sid := dev.AppSessionID(); sid != "" {
			if err := audit(r, tx, auditlog.Entry{Action: "app_session.removed", TargetType: "app_session", TargetID: sid,
				DepartmentID: dev.DepartmentID, Details: map[string]any{"reason": "device_deleted"}}); err != nil {
				return err
			}
		}
		return audit(r, tx, auditlog.Entry{Action: "device.deleted", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: map[string]any{"name": dev.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) regenerateDevicePassword(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	if err := doors.MayActFor(r.Context(), h.d.Store, dev.ExtensionID); err != nil {
		fail(w, r, "read", err)
		return
	}
	// A new password hands out a working login too (decision P91)
	if !h.allowPassword(w, r, dev, siplogins.NewPassword) {
		return
	}
	var password string
	if !h.write(w, r, "regenerate", func(tx *store.Tx) error {
		var err error
		if password, err = h.s.RegeneratePassword(r.Context(), tx, dev.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "device.password_regenerated", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID})
	}) {
		return
	}
	dev, err := calling.GetDevice(r.Context(), h.d.Store, dev.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	// A provisioned phone fetches its file with the new password
	h.resyncPhonesOf(r, []calling.Device{dev})
	kit.OK(w, r, h.secret(r, dev, password))
}

// revealDevicePassword shows a device's SIP password again. A browser or
// app session must have proven the password within the last minutes (the
// step-up, as for an immediate restart, decision P26); an API token made
// for automation may read it without.
func (h *handlers) revealDevicePassword(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	if p := authn.From(r); p != nil && (p.Session != nil || p.App != nil) && !h.a.SessionSteppedUp(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
		return
	}
	if err := doors.MayActFor(r.Context(), h.d.Store, dev.ExtensionID); err != nil {
		fail(w, r, "read", err)
		return
	}
	if !h.allowPassword(w, r, dev, siplogins.ShowPassword) {
		return
	}
	password, err := h.s.RevealPassword(dev)
	if err != nil {
		routeutil.Internal(w, r, "reveal", err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "device.password_revealed", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, h.secret(r, dev, password))
}

// The number space.

func (h *handlers) listNumbers(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	f, ok := numberFilter(r)
	if !ok {
		routeutil.BadFilter(w, r, "department_id")
		return
	}
	items, total, err := calling.ListNumbers(r.Context(), h.d.Store, authn.Grants(r).Scope("extension.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type freeAnswer struct {
	DepartmentID string   `json:"department_id"`
	Numbers      []string `json:"numbers"`
}

func (h *handlers) freeNumbers(w http.ResponseWriter, r *http.Request) {
	dept, err := h.departmentFor(r, r.URL.Query().Get("department_id"))
	if err != nil {
		problem(w, r, err)
		return
	}
	if !authn.Grants(r).HasIn("extension.view", dept) {
		problem(w, r, calling.ErrDepartmentInvalid)
		return
	}
	n := 10
	if v := r.URL.Query().Get("count"); v != "" {
		c, err := strconv.Atoi(v)
		if err != nil || c < 1 || c > 100 {
			routeutil.BadFilter(w, r, "count")
			return
		}
		n = c
	}
	list, err := calling.FreeNumbers(r.Context(), h.d.Store, dept, n)
	if err != nil {
		fail(w, r, "free", err)
		return
	}
	kit.OK(w, r, freeAnswer{DepartmentID: idText(dept), Numbers: list})
}

type numberAnswer struct {
	Number string               `json:"number"`
	Free   bool                 `json:"free"`
	Owner  *calling.NumberEntry `json:"owner"`
}

func (h *handlers) lookupNumber(w http.ResponseWriter, r *http.Request) {
	number := r.PathValue("number")
	e, found, err := calling.Lookup(r.Context(), h.d.Store, number)
	if err != nil {
		routeutil.Internal(w, r, "lookup", err)
		return
	}
	out := numberAnswer{Number: number, Free: !found}
	if found {
		// A number of a department the account cannot see is taken, and
		// nothing more is said.
		if authn.Grants(r).Scope("extension.view").Contains(e.DepartmentID) {
			out.Owner = &e
		}
	}
	kit.OK(w, r, out)
}

// allowPassword counts a SIP password the request gets against the acting
// account's limit (RevealsPerHour) and answers 429 password_reveal_limited
// past it. A burst shows in the audit log, once per refused request.
func (h *handlers) allowPassword(w http.ResponseWriter, r *http.Request, dev calling.Device, what siplogins.Action) bool {
	if h.logins.Logins(w, r, what, 1) {
		return true
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "device.password_reveal_refused", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: map[string]any{"per_hour": RevealsPerHour, "what": what}})
	}); err != nil {
		logging.Logf("api", "ERROR: audit a refused password: %v", err)
	}
	return false
}

// accountText is an account id for the audit, "" for none.
func accountText(id *int64) string {
	if id == nil {
		return ""
	}
	return idText(*id)
}
