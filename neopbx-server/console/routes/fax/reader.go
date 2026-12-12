package fax

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// The routes of the web caller's fax reader and sender: a page of a fax
// as a picture, the pages of a fax before it is sent, marking a fax
// unread and forwarding it by mail. Each asks what reading the fax asks
// (pathFax); the preview what sending asks (sendable), and forwarding,
// which sends the document out of the system, what sending asks of an
// API token as well.

// page answers one page of a fax as a PNG picture, ?width= pixels wide
// (120 to 1728, 640 when left out; drawn at the next of a few steps).
// Looking at a page does not mark the fax read: the list shows first
// pages, and the caller marks a fax read when it opens it.
func (h *handlers) page(w http.ResponseWriter, r *http.Request) {
	f, _, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("page"))
	if err != nil {
		fail(w, r, "", fax.ErrNoDocument)
		return
	}
	width, ok := widthOf(r.URL.Query().Get("width"))
	if !ok {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
		return
	}
	data, err := h.s.PagePicture(r.Context(), f, n, width, holderOf(r))
	if err != nil {
		if err == fax.ErrPagesBusy || err == fax.ErrPagesYours {
			w.Header().Set("Retry-After", "5")
		}
		fail(w, r, "draw page", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	// Like the PDF: a browser keeps no copy for the next person on it
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// holderOf names who asks for page pictures and previews, which each
// draw one at a time: the account, whether it asks with a session, the
// app or any of its API tokens, so more tokens give no more turns. An
// admin signed in as a person asks as the admin and leaves the person's
// turn to the person.
func holderOf(r *http.Request) string {
	p := authn.From(r)
	if p == nil {
		return ""
	}
	if p.Impersonator != nil {
		return "account:" + strconv.FormatInt(p.Impersonator.ID, 10)
	}
	return "account:" + strconv.FormatInt(p.Account.ID, 10)
}

// allowanceOf is the account whose allowance of faxes from the console or
// the API a send counts against: the account, with any session or token,
// or the admin signed in as it.
func allowanceOf(r *http.Request) int64 {
	p := authn.From(r)
	if p == nil {
		return 0
	}
	if p.Impersonator != nil {
		return p.Impersonator.ID
	}
	return p.Account.ID
}

// mineOnly reads ?mine=true, which leaves out what fax.view and fax.edit
// reach: only the boxes the account reads itself, as the web caller's Fax
// tab shows.
func mineOnly(w http.ResponseWriter, r *http.Request, scopes ...*access.Scope) bool {
	switch r.URL.Query().Get("mine") {
	case "", "false":
		return true
	case "true":
		for _, s := range scopes {
			*s = access.Scope{}
		}
		return true
	}
	routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
	return false
}

// widthOf reads the width of a page picture: empty is 640.
func widthOf(v string) (int, bool) {
	if v == "" {
		return 640, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < fax.MinPictureWidth || n > fax.MaxPictureWidth {
		return 0, false
	}
	return n, true
}

// previewPages is the answer of POST /api/faxes/preview.
type previewPages struct {
	Pages  int      `json:"pages"`
	Width  int      `json:"width"`
	Images []string `json:"images"`
}

// preview makes the pages of a fax as sending it would, with the same
// checks and refusals, and answers them as PNG pictures; nothing is
// stored or queued.
func (h *handlers) preview(w http.ResponseWriter, r *http.Request) {
	form, uploads, ok := readForm(w, r)
	if !ok {
		return
	}
	width, ok := widthOf(form["width"])
	if !ok {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.fax_form_invalid", "fax_form_invalid")
		return
	}
	b, ok := h.sendBox(w, r, form["box_id"])
	if !ok {
		return
	}
	p := authn.From(r)
	in := fax.SendInput{Box: b, AccountID: p.Account.ID, Language: h.d.I18n.Pick(r, p.Account.Language, h.d.DefaultLanguage()),
		Number: form["number"], RecipientName: form["recipient_name"], Subject: form["subject"], Note: form["note"],
		Cover: form["cover"] == "true" || form["cover"] == "1", Uploads: uploads, Holder: holderOf(r)}
	pics, err := h.s.Preview(r.Context(), in, width, holderOf(r))
	if err != nil {
		switch err {
		case fax.ErrPagesBusy, fax.ErrPagesYours:
			w.Header().Set("Retry-After", "5")
		case fax.ErrBusy:
			w.Header().Set("Retry-After", "10")
		}
		fail(w, r, "preview fax", err)
		return
	}
	out := previewPages{Pages: len(pics), Width: width, Images: make([]string, len(pics))}
	for i, p := range pics {
		out.Images[i] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(p)
	}
	kit.OK(w, r, out)
}

// markUnread makes a received fax unread again, for everyone who reads
// its box; a sent fax stays as it is.
func (h *handlers) markUnread(w http.ResponseWriter, r *http.Request) {
	f, _, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	if f.Direction == fax.DirectionIn && !f.ReadAt.IsZero() {
		if err := fax.MarkUnread(r.Context(), h.d.Store, f.ID); err != nil {
			routeutil.Internal(w, r, "mark unread", err)
			return
		}
		h.s.Notify(r.Context(), "unread", f)
	}
	got, err := fax.GetFax(r.Context(), h.d.Store, f.ID)
	if err != nil {
		routeutil.Internal(w, r, "read fax", err)
		return
	}
	h.answerFax(w, r, http.StatusOK, got)
}

// forward mails a fax's PDF to addresses the person types (fax.Forward
// has the limits). A session forwards what it may read; an API token
// only when it may send faxes too, since the document leaves the system.
// The mail names the person, so an admin signed in as them forwards
// nothing in their name.
func (h *handlers) forward(w http.ResponseWriter, r *http.Request) {
	f, b, ok := h.pathFax(w, r)
	if !ok {
		return
	}
	if authn.From(r).Impersonator != nil {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
		return
	}
	if !forwardsBox(r, b) {
		routeutil.Forbidden(w, r)
		return
	}
	var in struct {
		To []string `json:"to"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	sent, wait, err := h.s.Forward(r.Context(), fax.ForwardInput{Fax: f, AccountID: p.Account.ID, By: p.Account.DisplayName(),
		To: in.To, Language: h.d.I18n.Pick(r, p.Account.Language, h.d.DefaultLanguage())})
	if err != nil {
		// The refusals name the server's limits and domains, as the settings have them (#1538)
		set := h.s.Settings()
		switch err {
		case fax.ErrForwardInvalid:
			kit.FailCode(w, r, http.StatusUnprocessableEntity, kit.T(r, "api_errors.fax_forward_invalid",
				kit.Vars{"max": set.ForwardAddresses}), "fax_forward_invalid")
			return
		case fax.ErrForwardLimited:
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(wait.Seconds()+0.999))))
			kit.FailCode(w, r, http.StatusTooManyRequests, kit.T(r, "api_errors.fax_forward_limited",
				kit.Vars{"max": set.ForwardsPerHour}), "fax_forward_limited")
			return
		case fax.ErrForwardDomain:
			kit.FailCode(w, r, http.StatusUnprocessableEntity, kit.T(r, "api_errors.fax_forward_domain",
				kit.Vars{"domains": strings.Join(set.ForwardDomainList, ", ")}), "fax_forward_domain")
			return
		}
		fail(w, r, "forward fax", err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "fax.forwarded", TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": f.BoxName, "to": sent, "pages": f.Pages}})
	}); err != nil {
		routeutil.Internal(w, r, "audit forward", err)
		return
	}
	kit.OK(w, r, map[string]any{"to": sent})
}
