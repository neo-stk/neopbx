package supervision

import (
	"net/http"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// KioskHeader carries a wallboard's kiosk token.
const KioskHeader = "X-NeoPBX-Kiosk"

type wallboardOut struct {
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	DepartmentID   string      `json:"department_id"`
	QueueIDs       []string    `json:"queue_ids"`
	Kiosk          bool        `json:"kiosk"`
	KioskHint      string      `json:"kiosk_hint"`
	KioskCreatedAt *httpx.Time `json:"kiosk_created_at"`
	MayEdit        bool        `json:"may_edit"`
	CreatedAt      httpx.Time  `json:"created_at"`
	UpdatedAt      httpx.Time  `json:"updated_at"`
}

func wallboardView(r *http.Request, w supervisor.Wallboard) wallboardOut {
	out := wallboardOut{ID: idText(w.ID), Name: w.Name, DepartmentID: idText(w.DepartmentID), QueueIDs: []string{},
		Kiosk: w.Kiosk, KioskHint: w.KioskHint, KioskCreatedAt: w.KioskCreatedAt.Ptr(),
		MayEdit: authn.Grants(r).HasIn("queue.edit", w.DepartmentID), CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
	for _, id := range w.QueueIDs {
		out.QueueIDs = append(out.QueueIDs, idText(id))
	}
	return out
}

// mayWatch reports whether the person may see a wallboard: queue.view in
// its department, or their extension supervises every queue on it.
func mayWatch(r *http.Request, w supervisor.Wallboard, supervised []int64) bool {
	if authn.Grants(r).HasIn("queue.view", w.DepartmentID) {
		return true
	}
	if len(w.QueueIDs) == 0 {
		return false
	}
	for _, q := range w.QueueIDs {
		if !slices.Contains(supervised, q) {
			return false
		}
	}
	return true
}

func (h *handlers) listWallboards(w http.ResponseWriter, r *http.Request) {
	sup, err := h.supervisedBy(r)
	if err != nil {
		routeutil.Internal(w, r, "supervised", err)
		return
	}
	scope := authn.Grants(r).Scope("queue.view")
	if len(sup) > 0 {
		// Supervisors also see boards of their queues in other
		// departments; mayWatch decides each.
		scope.All = true
	}
	list, err := supervisor.ListWallboards(r.Context(), h.d.Store, scope)
	if err != nil {
		routeutil.Internal(w, r, "wallboards", err)
		return
	}
	out := kit.Page[wallboardOut]{Items: []wallboardOut{}}
	for _, b := range list {
		if mayWatch(r, b, sup) {
			out.Items = append(out.Items, wallboardView(r, b))
		}
	}
	out.Total, out.Limit = len(out.Items), len(out.Items)
	kit.OK(w, r, out)
}

// wallboard reads a wallboard the person may watch; with need set, the
// person must also hold need in its department (403 otherwise).
func (h *handlers) wallboard(w http.ResponseWriter, r *http.Request, need string) (supervisor.Wallboard, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", supervisor.ErrWallboardNotFound)
		return supervisor.Wallboard{}, false
	}
	b, err := supervisor.GetWallboard(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return b, false
	}
	sup, err := h.supervisedBy(r)
	if err != nil {
		routeutil.Internal(w, r, "supervised", err)
		return b, false
	}
	g := authn.Grants(r)
	if !mayWatch(r, b, sup) && (need == "" || !g.HasIn(need, b.DepartmentID)) {
		fail(w, r, "", supervisor.ErrWallboardNotFound)
		return b, false
	}
	if need != "" && !g.HasIn(need, b.DepartmentID) {
		routeutil.Forbidden(w, r, need)
		return b, false
	}
	return b, true
}

func (h *handlers) getWallboard(w http.ResponseWriter, r *http.Request) {
	b, ok := h.wallboard(w, r, "")
	if !ok {
		return
	}
	kit.OK(w, r, wallboardView(r, b))
}

type wallboardIn struct {
	Name         *string   `json:"name"`
	DepartmentID *string   `json:"department_id"`
	QueueIDs     *[]string `json:"queue_ids"`
}

func (in wallboardIn) apply(b *supervisor.Wallboard) error {
	if in.Name != nil {
		b.Name = strings.TrimSpace(*in.Name)
	}
	if in.QueueIDs != nil {
		b.QueueIDs = nil
		for _, s := range *in.QueueIDs {
			id, ok := routeutil.ParseID(s)
			if !ok {
				return supervisor.ErrWallboardQueues
			}
			b.QueueIDs = append(b.QueueIDs, id)
		}
	}
	return nil
}

func (h *handlers) createWallboard(w http.ResponseWriter, r *http.Request) {
	var in wallboardIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Name == nil || in.QueueIDs == nil || in.DepartmentID == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	dept, ok := routeutil.ParseID(*in.DepartmentID)
	if !ok || !authn.Grants(r).HasIn("queue.edit", dept) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return
	}
	b := supervisor.Wallboard{DepartmentID: dept}
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	var id int64
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if id, err = supervisor.CreateWallboard(r.Context(), tx, b, h.now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "wallboard.created", TargetType: "wallboard", TargetID: idText(id),
			DepartmentID: dept, Details: map[string]any{"name": b.Name}})
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	b, err = supervisor.GetWallboard(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, wallboardView(r, b))
}

func (h *handlers) updateWallboard(w http.ResponseWriter, r *http.Request) {
	var in wallboardIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.DepartmentID != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	b, ok := h.wallboard(w, r, "queue.edit")
	if !ok {
		return
	}
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := supervisor.UpdateWallboard(r.Context(), tx, b, h.now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "wallboard.updated", TargetType: "wallboard", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name}})
	})
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	b, err = supervisor.GetWallboard(r.Context(), h.d.Store, b.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, wallboardView(r, b))
}

func (h *handlers) deleteWallboard(w http.ResponseWriter, r *http.Request) {
	b, ok := h.wallboard(w, r, "queue.edit")
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := supervisor.DeleteWallboard(r.Context(), tx, b.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "wallboard.deleted", TargetType: "wallboard", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name}})
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) wallboardLive(w http.ResponseWriter, r *http.Request) {
	b, ok := h.wallboard(w, r, "")
	if !ok {
		return
	}
	h.answerBoard(w, r, b)
}

func (h *handlers) answerBoard(w http.ResponseWriter, r *http.Request, b supervisor.Wallboard) {
	board, err := supervisor.BuildBoard(r.Context(), h.d.Store, h.d.Queues.Manager, b, h.now())
	if err != nil {
		routeutil.Internal(w, r, "board", err)
		return
	}
	kit.OK(w, r, board)
}

type kioskLink struct {
	Token string `json:"token"`
	// Path is the console address that shows the board with the token.
	Path string `json:"path"`
}

func (h *handlers) newKioskLink(w http.ResponseWriter, r *http.Request) {
	b, ok := h.wallboard(w, r, "queue.edit")
	if !ok {
		return
	}
	var token string
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if token, err = supervisor.NewKioskToken(r.Context(), tx, b.ID, h.now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "wallboard.kiosk_link_created", TargetType: "wallboard", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name, "replaced": b.Kiosk}})
	})
	if err != nil {
		fail(w, r, "kiosk", err)
		return
	}
	kit.OK(w, r, kioskLink{Token: token, Path: h.d.ConsolePath("/kiosk#" + token)})
}

func (h *handlers) revokeKioskLink(w http.ResponseWriter, r *http.Request) {
	b, ok := h.wallboard(w, r, "queue.edit")
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		revoked, err := supervisor.RevokeKioskToken(r.Context(), tx, b.ID, h.now())
		if err != nil || !revoked {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "wallboard.kiosk_link_revoked", TargetType: "wallboard", TargetID: idText(b.ID),
			DepartmentID: b.DepartmentID, Details: map[string]any{"name": b.Name}})
	})
	if err != nil {
		fail(w, r, "kiosk", err)
		return
	}
	kit.OK(w, r, nil)
}

// kioskBoard answers the board of a kiosk token, without a sign-in. The
// token reads this one board and nothing else.
func (h *handlers) kioskBoard(w http.ResponseWriter, r *http.Request) {
	b, err := supervisor.WallboardByKiosk(r.Context(), h.d.Store, r.Header.Get(KioskHeader))
	if err != nil {
		fail(w, r, "kiosk", err)
		return
	}
	h.answerBoard(w, r, b)
}
