package livechat

import (
	"bytes"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// What a widget's look needs beside its settings (docs/live-chat.md): its
// own icon, the pictures of the agents who answered, and the font this
// server hands out, so that no website asks a third party for one.

// setIcon serves PUT /api/live-chat/widgets/{id}/icon: the image is the
// body. The server encodes it again as a small square.
func (h *handlers) setIcon(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	pic, ok := routeutil.ReadPicture(w, r)
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	h.changeIcon(w, r, x, func(tx *store.Tx) (bool, error) {
		return true, widget.SetIcon(r.Context(), tx, id, pic, h.s.Now())
	})
}

// removeIcon serves DELETE /api/live-chat/widgets/{id}/icon.
func (h *handlers) removeIcon(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	h.changeIcon(w, r, x, func(tx *store.Tx) (bool, error) { return widget.RemoveIcon(r.Context(), tx, id) })
}

func (h *handlers) changeIcon(w http.ResponseWriter, r *http.Request, x widget.Widget, change func(*store.Tx) (bool, error)) {
	id, _ := widget.ParseID(x.ID)
	dept, _ := widget.ParseID(x.DepartmentID)
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		changed, err := change(tx)
		if err != nil || !changed {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "live_chat.widget_updated", TargetType: "chat_widget", TargetID: x.ID,
			DepartmentID: dept, Details: map[string]any{"name": x.Name, "changed": []string{"icon"}}})
	})
	if err != nil {
		fail(w, r, "widget icon", err)
		return
	}
	out, err := widget.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read widget", err)
		return
	}
	kit.OK(w, r, out)
}

// icon serves GET /api/live-chat/widgets/{id}/icon, for the console.
func (h *handlers) icon(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	i, found, err := widget.IconOf(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read icon", err)
		return
	}
	if !found {
		fail(w, r, "", widget.ErrPictureNotFound)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	writePicture(w, r, i)
}

// icon serves GET w/{key}/icon to the websites of the widget. Its address
// carries the version (?v=), so a browser keeps it.
func (p *public) icon(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	i, found, err := widget.IconOf(r.Context(), p.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read icon", err)
		return
	}
	if !found {
		fail(w, r, "", widget.ErrPictureNotFound)
		return
	}
	if r.URL.Query().Get("v") == i.Version {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	writePicture(w, r, i)
}

type pictureInput struct {
	Token   string `json:"token"`
	Picture string `json:"picture"`
}

// picture answers the picture of an agent who wrote in the visitor's own
// chat (widget.Service.AgentPicture).
func (p *public) picture(w http.ResponseWriter, r *http.Request) {
	x, ok := p.widgetOf(w, r)
	if !ok {
		return
	}
	var in pictureInput
	if !read(w, r, &in) {
		return
	}
	sess, ok := p.session(w, r, x, in.Token)
	if !ok {
		return
	}
	i, err := p.s.AgentPicture(r.Context(), x, sess, in.Picture)
	if err != nil {
		fail(w, r, "agent's picture", err)
		return
	}
	writePicture(w, r, i)
}

func writePicture(w http.ResponseWriter, r *http.Request, i widget.Icon) {
	hd := w.Header()
	hd.Set("Content-Type", i.ContentType)
	hd.Set("Content-Length", strconv.Itoa(len(i.Data)))
	hd.Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(i.Data)
	}
}

// FontParts are the parts of IBM Plex Sans the widget may load, by the
// characters they hold; a browser loads those its text needs.
var FontParts = []string{"cyrillic", "greek", "latin", "latin-ext", "vietnamese"}

// font serves the console's IBM Plex Sans to the widget. A server without
// the web app has none, and the widget stays with the visitor's font.
func (p *public) font(w http.ResponseWriter, r *http.Request) {
	headers(w)
	part := r.PathValue("part")
	if p.d.WebFile == nil || !slices.Contains(FontParts, part) {
		fail(w, r, "", errFont)
		return
	}
	data, err := p.d.WebFile("fonts/IBMPlexSans-" + part + ".woff2")
	if err != nil {
		fail(w, r, "", errFont)
		return
	}
	hd := w.Header()
	hd.Set("Access-Control-Allow-Origin", "*")
	hd.Set("Cache-Control", "public, max-age=604800")
	hd.Set("Content-Type", "font/woff2")
	hd.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

var errFont = widget.ErrPictureNotFound
