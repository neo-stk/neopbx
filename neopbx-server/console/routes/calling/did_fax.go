package calling

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// didAnswer is a DID as the routes of numbers answer it: with whether it
// listens for fax machines and into which box (null when it does not),
// so a page can say where the number is that it takes faxes too.
type didAnswer struct {
	calling.DID
	FaxDetection *fax.DIDFax `json:"fax_detection"`
}

// withFax adds the fax detection to DIDs.
func (h *handlers) withFax(r *http.Request, dids []calling.DID) ([]didAnswer, error) {
	ids := make([]int64, len(dids))
	for i, d := range dids {
		ids[i] = d.ID
	}
	listening, err := fax.DetectionByDID(r.Context(), h.d.Store, ids)
	if err != nil {
		return nil, err
	}
	out := make([]didAnswer, len(dids))
	for i, d := range dids {
		out[i] = didAnswer{DID: d}
		if x, ok := listening[d.ID]; ok {
			out[i].FaxDetection = &x
		}
	}
	return out, nil
}

// answerDIDs answers a page of DIDs with their fax detection.
func (h *handlers) answerDIDs(w http.ResponseWriter, r *http.Request, items []calling.DID, total, limit, offset int) {
	out, err := h.withFax(r, items)
	if err != nil {
		routeutil.Internal(w, r, "fax detection", err)
		return
	}
	kit.OK(w, r, page(out, total, limit, offset))
}

// answerDID answers one DID with its fax detection, with status.
func (h *handlers) answerDID(w http.ResponseWriter, r *http.Request, d calling.DID, status int) {
	out, err := h.withFax(r, []calling.DID{d})
	if err != nil {
		routeutil.Internal(w, r, "fax detection", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, out[0])
		return
	}
	kit.OK(w, r, out[0])
}
