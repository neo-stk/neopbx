package meetings

import (
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

// What the meeting looks at together: a document or a whiteboard, and what
// people draw on it (docs/meetings.md).
func registerShown(h *handlers) {
	r := h.d.Router
	r.Get("/api/meet/{link}/shown", h.shown)
	r.Post("/api/meet/{link}/shown/board", h.showBoard)
	r.Post("/api/meet/{link}/shown/files", h.showFile, kit.TakesUpload("multipart/form-data"))
	r.Delete("/api/meet/{link}/shown/{shown}", h.endShown)
	r.Post("/api/meet/{link}/shown/{shown}/page", h.turnPage)
	r.Get("/api/meet/{link}/shown/{shown}/pages/{page}", h.pagePicture)
	r.Post("/api/meet/{link}/shown/{shown}/strokes", h.drawStroke)
	r.Delete("/api/meet/{link}/shown/{shown}/strokes", h.eraseAll)
	r.Delete("/api/meet/{link}/shown/{shown}/strokes/{stroke}", h.eraseStroke)
}

// ShownAnswer is what is shown now, null for nothing.
type ShownAnswer struct {
	Shown *meetings.Shown `json:"shown"`
	// PDF says whether the server can show PDFs, besides pictures.
	PDF bool `json:"pdf"`
}

// answerShown answers what is shown after what was done.
func (h *handlers) answerShown(w http.ResponseWriter, r *http.Request, m *meetings.Meeting, p *meetings.Participant, err error) {
	out := ShownAnswer{PDF: h.svc.ShowsPDF()}
	if err == nil {
		out.Shown, err = h.svc.Showing(r.Context(), m, p)
	}
	if err != nil {
		fail(w, r, "what is shown", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) shown(w http.ResponseWriter, r *http.Request) {
	if m, p, ok := h.attend(w, r); ok {
		h.answerShown(w, r, m, p, nil)
	}
}

func (h *handlers) showBoard(w http.ResponseWriter, r *http.Request) {
	if m, p, ok := h.attend(w, r); ok {
		h.answerShown(w, r, m, p, h.svc.ShowBoard(r.Context(), m, p, kit.ClientIP(r)))
	}
}

func (h *handlers) showFile(w http.ResponseWriter, r *http.Request) {
	m, p, ok := h.attend(w, r)
	if !ok {
		return
	}
	name, data, done, ok := h.takeFile(w, r, h.svc.MayShow(m, p))
	if !ok {
		return
	}
	defer done()
	h.answerShown(w, r, m, p, h.svc.ShowFile(r.Context(), m, p, kit.ClientIP(r), name, data))
}

// onShown reads who asks and what of the path's shown document they mean.
func (h *handlers) onShown(w http.ResponseWriter, r *http.Request) (m *meetings.Meeting, p *meetings.Participant, id int64, ok bool) {
	if m, p, ok = h.attend(w, r); !ok {
		return
	}
	id, ok = routeutil.ID(w, r, "shown", "api_errors.meeting_nothing_shown", "meeting_nothing_shown")
	return
}

func (h *handlers) endShown(w http.ResponseWriter, r *http.Request) {
	if m, p, id, ok := h.onShown(w, r); ok {
		h.answerShown(w, r, m, p, h.svc.EndShown(r.Context(), m, p, id))
	}
}

type pageInput struct {
	Page int `json:"page"`
}

func (h *handlers) turnPage(w http.ResponseWriter, r *http.Request) {
	m, p, id, ok := h.onShown(w, r)
	if !ok {
		return
	}
	var in pageInput
	if kit.Bind(w, r, &in) {
		h.answerShown(w, r, m, p, h.svc.TurnPage(r.Context(), m, p, id, in.Page))
	}
}

func (h *handlers) pagePicture(w http.ResponseWriter, r *http.Request) {
	m, p, id, ok := h.onShown(w, r)
	if !ok {
		return
	}
	page, ok := routeutil.ID(w, r, "page", "api_errors.meeting_page_not_found", "meeting_page_not_found")
	if !ok {
		return
	}
	// Drawing a large page may take longer than the pipeline's 30 seconds
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	data, err := h.svc.PagePicture(r.Context(), m, p, id, int(page))
	if err != nil {
		if r.Context().Err() == nil {
			fail(w, r, "draw a page", err)
		}
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}

type strokeInput struct {
	Page int `json:"page"`
	meetings.Shape
}

func (h *handlers) drawStroke(w http.ResponseWriter, r *http.Request) {
	m, p, id, ok := h.onShown(w, r)
	if !ok {
		return
	}
	var in strokeInput
	if !kit.Bind(w, r, &in) {
		return
	}
	st, err := h.svc.Draw(r.Context(), m, p, id, in.Page, in.Shape)
	if err != nil {
		fail(w, r, "draw", err)
		return
	}
	kit.Created(w, r, st)
}

func (h *handlers) eraseAll(w http.ResponseWriter, r *http.Request) {
	if m, p, id, ok := h.onShown(w, r); ok {
		h.answerShown(w, r, m, p, h.svc.Erase(r.Context(), m, p, id, 0))
	}
}

func (h *handlers) eraseStroke(w http.ResponseWriter, r *http.Request) {
	m, p, id, ok := h.onShown(w, r)
	if !ok {
		return
	}
	stroke, ok := routeutil.ID(w, r, "stroke", "api_errors.meeting_stroke_invalid", "meeting_stroke_invalid")
	if ok {
		h.answerShown(w, r, m, p, h.svc.Erase(r.Context(), m, p, id, stroke))
	}
}
