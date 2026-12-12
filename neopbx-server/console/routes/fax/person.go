package fax

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// A person's own numbers in one step (#1300): GET /api/users/{id}/fax
// says which entered numbers lead straight to the person's extension and
// whether each takes faxes; PUT lets all of them listen for fax machines
// into the person's own box; DELETE stops them listening and keeps the
// box and its faxes. The numbers are changed with number.edit in their
// departments, as one number at a time is. The box is the person's own,
// which the request need not read (decision P107): the switch only sends
// the person's faxes to the person.

type personNumber struct {
	DIDID        string      `json:"did_id"`
	Number       string      `json:"number"`
	DepartmentID string      `json:"department_id"`
	FaxDetection *fax.DIDFax `json:"fax_detection"`
}

type personAnswer struct {
	UserID      string         `json:"user_id"`
	ExtensionID string         `json:"extension_id"`
	BoxID       string         `json:"box_id"`
	BoxName     string         `json:"box_name"`
	Numbers     []personNumber `json:"numbers"`
}

// person reads the person of the path: their extension in a department
// need reaches (else 404 as an account the request does not know), their
// own box and the direct numbers in reach of need.
func (h *handlers) person(w http.ResponseWriter, r *http.Request, need string) (fax.Person, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	notFound := func() {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.account_not_found", "account_not_found")
	}
	if !ok {
		notFound()
		return fax.Person{}, false
	}
	var n int
	if err := h.d.Store.QueryRow(r.Context(), `SELECT COUNT(*) FROM accounts WHERE id = ?`, id).Scan(&n); err != nil {
		routeutil.Internal(w, r, "read person", err)
		return fax.Person{}, false
	}
	if n == 0 {
		notFound()
		return fax.Person{}, false
	}
	if !h.ensure(w, r) {
		return fax.Person{}, false
	}
	p, err := fax.LoadPerson(r.Context(), h.d.Store, id)
	if errors.Is(err, fax.ErrNoExtension) {
		// Without an extension there is no department to check: the
		// person's departments are, so nobody learns of an account their
		// permissions do not reach.
		reached, err := h.reachesMember(r, id, need)
		if err != nil {
			routeutil.Internal(w, r, "read person", err)
			return p, false
		}
		if !reached {
			notFound()
			return p, false
		}
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.fax_person_no_extension", "fax_person_no_extension")
		return p, false
	}
	if err != nil {
		fail(w, r, "read person", err)
		return p, false
	}
	g := authn.Grants(r)
	if !g.HasIn("number.view", p.Extension.DepartmentID) && !g.HasIn(need, p.Extension.DepartmentID) {
		notFound()
		return p, false
	}
	return p, true
}

// reachesMember reports whether number.view or need reaches a department
// the account is a member of.
func (h *handlers) reachesMember(r *http.Request, accountID int64, need string) (bool, error) {
	rows, err := h.d.Store.Query(r.Context(), `SELECT department_id FROM memberships WHERE account_id = ?`, accountID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	g := authn.Grants(r)
	for rows.Next() {
		var dept int64
		if err := rows.Scan(&dept); err != nil {
			return false, err
		}
		if g.HasIn("number.view", dept) || g.HasIn(need, dept) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (h *handlers) answerPerson(w http.ResponseWriter, r *http.Request, accountID int64) {
	p, err := fax.LoadPerson(r.Context(), h.d.Store, accountID)
	if err != nil {
		fail(w, r, "read person", err)
		return
	}
	ids := make([]int64, 0, len(p.Numbers))
	for _, d := range p.Numbers {
		ids = append(ids, d.ID)
	}
	listening, err := fax.DetectionByDID(r.Context(), h.d.Store, ids)
	if err != nil {
		routeutil.Internal(w, r, "read detection", err)
		return
	}
	out := personAnswer{UserID: idText(accountID), ExtensionID: idText(p.Extension.ID), BoxID: idText(p.Box.ID), BoxName: p.Box.Name,
		Numbers: []personNumber{}}
	g := authn.Grants(r)
	for _, d := range p.Numbers {
		if !g.HasIn("number.view", d.DepartmentID) && !g.HasIn("number.edit", d.DepartmentID) {
			continue
		}
		n := personNumber{DIDID: idText(d.ID), Number: d.Number, DepartmentID: idText(d.DepartmentID)}
		if x, ok := listening[d.ID]; ok {
			n.FaxDetection = &x
		}
		out.Numbers = append(out.Numbers, n)
	}
	kit.OK(w, r, out)
}

func (h *handlers) getPerson(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.person(w, r, "number.view"); ok {
		h.answerPerson(w, r, *p.Extension.AccountID)
	}
}

// covers checks number.edit in the department of every number: the
// switch changes all of a person's numbers or none.
func (h *handlers) covers(w http.ResponseWriter, r *http.Request, p fax.Person) bool {
	for _, d := range p.Numbers {
		if !authn.Grants(r).HasIn("number.edit", d.DepartmentID) {
			fail(w, r, "", fax.ErrNumbersNotCovered)
			return false
		}
	}
	return true
}

func (h *handlers) setPerson(w http.ResponseWriter, r *http.Request) {
	p, ok := h.person(w, r, "number.edit")
	if !ok {
		return
	}
	if len(p.Numbers) == 0 {
		fail(w, r, "", fax.ErrNoDirectNumber)
		return
	}
	if !h.covers(w, r, p) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		changed, err := fax.SetPersonDetection(r.Context(), tx, p, h.a.Now())
		if err != nil {
			return err
		}
		for _, d := range changed {
			if err := audit(r, tx, auditlog.Entry{Action: "fax_detection.set", TargetType: "did", TargetID: idText(d.ID), DepartmentID: d.DepartmentID,
				Details: map[string]any{"did": d.Number, "box": p.Box.Name, "person": true}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, "set detection", err)
		return
	}
	h.s.Changed(r.Context())
	h.answerPerson(w, r, *p.Extension.AccountID)
}

func (h *handlers) deletePerson(w http.ResponseWriter, r *http.Request) {
	p, ok := h.person(w, r, "number.edit")
	if !ok {
		return
	}
	if !h.covers(w, r, p) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for _, d := range p.Numbers {
			removed, err := fax.DeleteDetection(r.Context(), tx, d.ID)
			if err != nil {
				return err
			}
			if !removed {
				continue
			}
			if err := audit(r, tx, auditlog.Entry{Action: "fax_detection.removed", TargetType: "did", TargetID: idText(d.ID), DepartmentID: d.DepartmentID,
				Details: map[string]any{"did": d.Number, "person": true}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, "remove detection", err)
		return
	}
	h.s.Changed(r.Context())
	h.answerPerson(w, r, *p.Extension.AccountID)
}
