package fax

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// What a request may do with a box and its faxes. Each rule is one
// function that the routes run before they act and that the box answers'
// `allowed` member reports (docs/fax.md, "Who reaches a box"), so a page
// that offers what `allowed` says is never refused by the route. reads is
// whether the account reads the box itself (fax.Reads, fax.ReadsBoxes).

// maySendFrom: a department or shared box where the request holds
// fax.send (sendsByPermission), or a box the account reads itself when the
// request may send from those (sendsOwnBoxes). A person's own box is sent
// from by that person only (decision P107).
func maySendFrom(r *http.Request, b fax.Box, reads bool) bool {
	return sendsByPermission(r, b) || (reads && sendsOwnBoxes(r))
}

// mayResend: send a fax of the box again or stop it: whoever may send
// from the box, and fax.edit in its department, which helps when a fax
// fails (decision P107).
func mayResend(r *http.Request, b fax.Box, reads bool) bool {
	return authn.Grants(r).HasIn("fax.edit", b.DepartmentID) || maySendFrom(r, b, reads)
}

// mayDeleteFaxes: fax.edit in the box's department, or reading the box
// itself where the request may change those (sendsOwnBoxes: a token made
// to read faxes deletes none).
func mayDeleteFaxes(r *http.Request, b fax.Box, reads bool) bool {
	return authn.Grants(r).HasIn("fax.edit", b.DepartmentID) || (reads && sendsOwnBoxes(r))
}

// forwardsBox: the document leaves the system, so a request forwards what
// it may send from or, for a session, what it reads; never while an admin
// is signed in as the person, since the mail names them.
func forwardsBox(r *http.Request, b fax.Box) bool {
	return authn.From(r).Impersonator == nil && (sendsOwnBoxes(r) || sendsByPermission(r, b))
}

// mayForward: forwardsBox while the server lets faxes be forwarded at all
// (the setting forward, decision P109); with it off the route answers
// fax_forward_off.
func mayForward(r *http.Request, b fax.Box, set fax.Settings) bool {
	return set.Forward != fax.ForwardOff && forwardsBox(r, b)
}

// mayEdit: fax.edit in the box's department.
func mayEdit(r *http.Request, b fax.Box) bool {
	return authn.Grants(r).HasIn("fax.edit", b.DepartmentID)
}

// mayPrint: whoever reads the box, a token as for sending a fax: one made to
// read faxes takes no paper.
func mayPrint(r *http.Request) bool { return writes(r) && sendsOwnBoxes(r) }

// picksPrinter: whoever reads the box, as printing on its own printer (#3049),
// while the box may use more than one. Which ones is PrintFax's to check.
func picksPrinter(printers int) bool { return printers > 1 }

// allowedOn is the `allowed` member of a box the request sees. hasExtension
// is whether the account has an extension: a person's own box is sent from
// only with one (decision P108, as GET /api/fax/boxes?sendable=true and
// sending decide); from a department or shared box a person without one
// still reaches the server's other boxes, and is refused an outside number
// when sending. printers is how many printers the box may use (fax.PrintersFor).
func allowedOn(r *http.Request, b fax.Box, set fax.Settings, reads, hasExtension bool, printers int) *fax.Allowed {
	w := writes(r)
	return &fax.Allowed{
		Read:        true,
		Send:        w && maySendFrom(r, b, reads) && (hasExtension || b.Kind != fax.KindUser),
		Retry:       w && mayResend(r, b, reads),
		Cancel:      w && mayResend(r, b, reads),
		Delete:      w && mayDeleteFaxes(r, b, reads),
		Unread:      w,
		Forward:     w && mayForward(r, b, set),
		Print:       mayPrint(r) && b.PrinterID != nil,
		PickPrinter: mayPrint(r) && picksPrinter(printers),
		Edit:        w && mayEdit(r, b),
	}
}

// writes reports whether the request may change anything at all: a
// read-only token is refused every request that is not a read before any
// route runs (authn, token_read_only), so its boxes allow only reading.
func writes(r *http.Request) bool {
	p := authn.From(r)
	return p == nil || p.Token == nil || !p.Token.ReadOnly
}

// holdsMailSecret: reading and renewing the secret of a person's address for
// faxes by mail takes the right to send from their own box.
func holdsMailSecret(r *http.Request) bool {
	return writes(r) && sendsOwnBoxes(r)
}

// withAllowed sets `allowed` on boxes the request sees, with one query for
// the boxes the account reads, one for its extension and one for the printers.
func (h *handlers) withAllowed(r *http.Request, boxes []fax.Box) error {
	ids := make([]int64, len(boxes))
	for i, b := range boxes {
		ids[i] = b.ID
	}
	reads, err := fax.ReadsBoxes(r.Context(), h.d.Store, accountID(r), ids)
	if err != nil {
		return err
	}
	ext, err := fax.HasExtension(r.Context(), h.d.Store, accountID(r))
	if err != nil {
		return err
	}
	printers, err := fax.PrintersFor(r.Context(), h.d.Store)
	if err != nil {
		return err
	}
	set := h.s.Settings()
	for i := range boxes {
		boxes[i].Allowed = allowedOn(r, boxes[i], set, reads[boxes[i].ID], ext, printers(boxes[i].DepartmentID))
	}
	return nil
}

// withRetryable sets, on faxes the request reads, their reason as a
// sentence in the request's language (error_text) and retryable: true
// where POST /api/faxes/{id}/retry would go through, from the same checks
// (writes, mayResend on the box as the route runs it, then
// fax.RetryCheck, each sender and box asked once).
// Whether a colleague who sent a fax may still send is told only to a
// request that may send the fax again itself, which the retry route
// would tell it too (#1576).
func (h *handlers) withRetryable(r *http.Request, faxes []fax.Fax) ([]fax.Fax, error) {
	ctx := r.Context()
	boxes := map[int64]*fax.Box{}
	resend := map[int64]bool{}
	check := h.s.RetryChecks(accountID(r))
	var printers func(department int64) int
	for i := range faxes {
		f := &faxes[i]
		if f.Error != "" {
			// The page a line dropped at is the one after those that went
			// over whole, as the delivery report says it
			f.ErrorText = kit.T(r, fax.ErrorKey(f.Error), kit.Vars{"page": f.PagesDone + 1})
		}
		if f.Print != nil {
			f.Print.ReasonText = reasonText(r, f.Print.Reason)
			if f.Print.Reason == fax.PrintComputerGone && f.Print.FinishedAt.IsZero() && mayPrint(r) {
				if printers == nil {
					var err error
					if printers, err = fax.PrintersFor(ctx, h.d.Store); err != nil {
						return nil, err
					}
				}
				f.Print.Elsewhere = picksPrinter(printers(f.DepartmentID))
			}
		}
		yes := false
		f.Retryable = &yes
		// A read-only token is refused the route before it runs
		if !writes(r) || f.Direction != fax.DirectionOut || (f.Status != fax.StatusFailed && f.Status != fax.StatusCancelled) {
			continue
		}
		may, seen := resend[f.BoxID]
		if !seen {
			b, ok := boxes[f.BoxID]
			if !ok {
				got, err := fax.GetBox(ctx, h.d.Store, f.BoxID)
				if err != nil {
					return nil, err
				}
				b = &got
				boxes[f.BoxID] = b
			}
			may = mayResend(r, *b, false)
			if !may {
				reads, err := fax.Reads(ctx, h.d.Store, accountID(r), *b)
				if err != nil {
					return nil, err
				}
				may = mayResend(r, *b, reads)
			}
			resend[f.BoxID] = may
		}
		if !may {
			continue
		}
		err := check(ctx, *f)
		if _, refused := fax.AsProblem(err); err != nil && !refused {
			return nil, err
		}
		yes = err == nil
	}
	return faxes, nil
}

// answerFax answers a fax with its live state and retryable.
func (h *handlers) answerFax(w http.ResponseWriter, r *http.Request, status int, f fax.Fax) {
	list, err := h.withRetryable(r, []fax.Fax{h.s.Overlay(f)})
	if err != nil {
		routeutil.Internal(w, r, "read fax", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, list[0])
		return
	}
	kit.OK(w, r, list[0])
}
