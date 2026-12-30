// Package livechat holds the routes of the live chat widget
// (docs/live-chat.md): the widgets of the console (chat.view to see,
// chat.edit to change, both counted in the widget's department; a widget
// the permission does not reach answers 404), what agents see of a
// visitor and the block of a visitor's address, and the public routes the
// widget on a company's website talks to (public.go).
package livechat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	lookuproutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

type handlers struct {
	d *kit.Deps
	s *widget.Service
	// chat carries the visitors' conversations; nil without it.
	chat *chat.Service
}

// Register adds the console's routes, the housekeeping rules for expired
// department blocks and old visitor sessions, and the public routes, and
// connects the widgets to the chat (c, nil without it).
func Register(d *kit.Deps, a *authn.Service, s *widget.Service, c *chat.Service) {
	if s == nil || d.Store == nil {
		return
	}
	h := &handlers{d: d, s: s, chat: c}
	connect(c, s)
	// Widgets and department visitor blocks are the chat's settings
	// (chat.edit). Agents read visitors with chat.view, which every
	// built-in role has, so those routes need a sign-in and check the
	// permission in the visitor's department.
	edit, signedIn, step := d.RequirePermission("chat.edit"), d.RequireAuth, a.StepUpForSessions
	d.Router.Get("/api/live-chat/widgets", h.list, edit)
	d.Router.Post("/api/live-chat/widgets", h.create, edit)
	d.Router.Get("/api/live-chat/widgets/{id}", h.get, edit)
	d.Router.Patch("/api/live-chat/widgets/{id}", h.update, edit)
	d.Router.Delete("/api/live-chat/widgets/{id}", h.remove, edit)
	d.Router.Post("/api/live-chat/widgets/{id}/key", h.newKey, edit)
	d.Router.Get("/api/live-chat/widgets/{id}/embed", h.embed, edit)
	d.Router.Get("/api/live-chat/widgets/{id}/icon", h.icon, edit)
	d.Router.Put("/api/live-chat/widgets/{id}/icon", h.setIcon, edit, d.Limits.Picture.Middleware, kit.TakesUpload("*/*"))
	d.Router.Delete("/api/live-chat/widgets/{id}/icon", h.removeIcon, edit)
	d.Router.Get("/api/live-chat/busy", h.busy, signedIn)
	d.Router.Get("/api/live-chat/visitors", h.visitors, signedIn, a.NotSignedInAs)
	d.Router.Get("/api/live-chat/visitors/{id}", h.visitor, signedIn, a.NotSignedInAs)
	d.Router.Get("/api/live-chat/conversations/{id}/visitor", h.conversationVisitor, signedIn, a.NotSignedInAs)
	d.Router.Get("/api/live-chat/conversations/{id}/contact", h.conversationContact, signedIn, a.NotSignedInAs)
	d.Router.Post("/api/live-chat/visitors/{id}/end", h.endVisitor, signedIn, a.NotSignedInAs)
	d.Router.Post("/api/live-chat/visitors/{id}/block", h.block, edit, step)
	d.Router.Post("/api/live-chat/widgets/{id}/block-waiting", h.blockWaiting, edit, step)
	d.Router.Get("/api/live-chat/blocks", h.listBlocks, edit)
	d.Router.Delete("/api/live-chat/blocks/{id}", h.deleteBlock, edit, step)
	if d.Housekeeping != nil {
		d.Housekeeping.Add(housekeeping.Rule{
			Name: "live chat blocks", Table: "chat_widget_blocks", Column: "expires_at",
			Keep: func(context.Context) time.Duration { return time.Millisecond },
		})
	}
	if d.Jobs != nil {
		d.Jobs.Every("live chat unanswered", time.Minute, func(ctx context.Context) {
			// Notes which widgets are full before their unanswered chats
			// end and make room for a moment (widget.FullGap).
			if _, err := s.FullWidgets(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("live-chat", "ERROR: note full widgets: %v", err)
			}
			if _, err := s.EndUnanswered(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("live-chat", "ERROR: end unanswered chats: %v", err)
			}
		})
		d.Jobs.Every("live chat visitors", housekeeping.Interval, func(ctx context.Context) {
			if _, err := PurgeVisitors(ctx, d.Store, c, s.Now()); err != nil && ctx.Err() == nil {
				logging.Logf("live-chat", "ERROR: delete old visitors: %v", err)
			}
			// Sessions kept before #1032 lose the full browser string.
			if _, err := widget.ShortenBrowsers(ctx, d.Store); err != nil && ctx.Err() == nil {
				logging.Logf("live-chat", "ERROR: shorten what visitors' sessions keep of the browser: %v", err)
			}
		})
	}
	registerPublic(d, s)
}

func idText(id int64) string { return routeutil.IDText(id) }

// fail answers an error of the widget or core calling with its code,
// anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := widget.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	// The chat's refusals of a visitor's file or message (chat_file_*).
	if p, ok := chat.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func audit(r *http.Request, q store.Querier, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), q, authn.Actor(r), e)
}

// reach checks a record of a department: one neither chat.view nor need
// reaches is missing (404), one it reaches without need is 403.
func reach(w http.ResponseWriter, r *http.Request, need string, department int64, missing error) bool {
	g := authn.Grants(r)
	if !g.HasIn("chat.view", department) && !g.HasIn(need, department) {
		fail(w, r, "", missing)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

func (h *handlers) widgetOf(w http.ResponseWriter, r *http.Request, need string) (widget.Widget, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", widget.ErrNotFound)
		return widget.Widget{}, false
	}
	x, err := widget.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read widget", err)
		return x, false
	}
	// Only need (chat.edit) lists widgets, so a widget it does not reach
	// is missing, whatever else the caller holds there (#742).
	dept, _ := widget.ParseID(x.DepartmentID)
	if !authn.Grants(r).HasIn(need, dept) {
		fail(w, r, "", widget.ErrNotFound)
		return x, false
	}
	return x, true
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f := widget.Filter{Search: r.URL.Query().Get("q")}
	if v := r.URL.Query().Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
		f.DepartmentID = id
	}
	items, total, err := widget.List(r.Context(), h.d.Store, authn.Grants(r).Scope("chat.edit"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list widgets", err)
		return
	}
	kit.OK(w, r, kit.Page[widget.Widget]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	kit.OK(w, r, x)
}

// fields are the members a create or a change sends; a member left out
// keeps its value.
type fields struct {
	Name              *string                  `json:"name"`
	DepartmentID      *string                  `json:"department_id"`
	Enabled           *bool                    `json:"enabled"`
	Destination       calling.DestPatch        `json:"destination"`
	CallEnabled       *bool                    `json:"call_enabled"`
	CallDestination   calling.DestPatch        `json:"call_destination"`
	ScheduleID        *string                  `json:"schedule_id"`
	Language          *string                  `json:"language"`
	AllowedOrigins    *[]string                `json:"allowed_origins"`
	Look              *widget.Look             `json:"look"`
	Texts             *map[string]widget.Texts `json:"texts"`
	Prechat           *widget.Prechat          `json:"prechat"`
	OfflineForm       *bool                    `json:"offline_form"`
	OfflineMailTo     *string                  `json:"offline_mail_to"`
	RatingsEnabled    *bool                    `json:"ratings_enabled"`
	TranscriptEnabled *bool                    `json:"transcript_enabled"`
	Challenge         *string                  `json:"challenge"`
	Limits            *widget.Limits           `json:"limits"`
	// VisitorFilesMBPerDay is the widget's daily MB of visitor files.
	VisitorFilesMBPerDay *int `json:"visitor_files_mb_per_day"`
	// OfferCallAfterSeconds is when the widget offers a call; 0 never.
	OfferCallAfterSeconds *int `json:"offer_call_after_seconds"`
}

func (f fields) apply(x *widget.Widget) {
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.DepartmentID != nil {
		x.DepartmentID = *f.DepartmentID
	}
	set(&x.Enabled, f.Enabled)
	set(&x.CallEnabled, f.CallEnabled)
	set(&x.OfflineForm, f.OfflineForm)
	set(&x.RatingsEnabled, f.RatingsEnabled)
	set(&x.TranscriptEnabled, f.TranscriptEnabled)
	clean := func(d *calling.Destination) *calling.Destination {
		if d == nil || d.IsZero() {
			return nil
		}
		return d
	}
	if f.Destination.Set {
		x.Destination = clean(f.Destination.Value)
	}
	if f.CallDestination.Set {
		x.CallDestination = clean(f.CallDestination.Value)
	}
	if f.ScheduleID != nil {
		x.ScheduleID = strings.TrimSpace(*f.ScheduleID)
	}
	if f.Language != nil {
		x.Language = *f.Language
	}
	if f.AllowedOrigins != nil {
		x.AllowedOrigins = *f.AllowedOrigins
	}
	if f.Look != nil {
		x.Look = *f.Look
	}
	if f.Texts != nil {
		x.Texts = *f.Texts
	}
	if f.Prechat != nil {
		x.Prechat = *f.Prechat
	}
	if f.OfflineMailTo != nil {
		x.OfflineMailTo = *f.OfflineMailTo
	}
	if f.Challenge != nil {
		x.Challenge = *f.Challenge
	}
	if f.Limits != nil {
		x.Limits = *f.Limits
	}
	if f.VisitorFilesMBPerDay != nil {
		x.VisitorFilesMBPerDay = *f.VisitorFilesMBPerDay
	}
	if f.OfferCallAfterSeconds != nil {
		x.OfferCallAfterSeconds = *f.OfferCallAfterSeconds
	} else if !x.CallEnabled {
		// Turning calls off without naming the offer turns it off too,
		// since it needs calls on.
		x.OfferCallAfterSeconds = 0
	}
}

func bind(w http.ResponseWriter, r *http.Request, v any) bool { return kit.Bind(w, r, v) }

// urlOrigin is the origin of an address.
func urlOrigin(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	return u.Scheme + "://" + u.Host, nil
}

// sees checks that the editor may send chats and calls to the widget's
// destinations: they can see their department as a chat or extension
// editor would.
func (h *handlers) sees(w http.ResponseWriter, r *http.Request, x widget.Widget) bool {
	g := authn.Grants(r)
	for _, d := range []*calling.Destination{x.Destination, x.CallDestination} {
		if d == nil {
			continue
		}
		dept, err := calling.DestinationDepartment(r.Context(), h.d.Store, *d)
		if err != nil {
			fail(w, r, "", widget.ErrDestinationInvalid)
			return false
		}
		if !g.HasIn("chat.view", dept) && !g.HasIn("extension.view", dept) {
			fail(w, r, "", widget.ErrDestinationInvalid)
			return false
		}
	}
	return true
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !bind(w, r, &in) {
		return
	}
	x := widget.New()
	in.apply(&x)
	if x.DepartmentID == "" {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "default department", err)
			return
		}
		x.DepartmentID = idText(dept)
	}
	dept, ok := widget.ParseID(x.DepartmentID)
	if !ok {
		fail(w, r, "", calling.ErrDepartmentInvalid)
		return
	}
	if !authn.Grants(r).HasIn("chat.edit", dept) {
		routeutil.Forbidden(w, r, "chat.edit")
		return
	}
	if !h.sees(w, r, x) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if _, err := widget.Create(r.Context(), tx, time.Now(), &x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "live_chat.widget_created", TargetType: "chat_widget", TargetID: x.ID,
			DepartmentID: dept, Details: map[string]any{"name": x.Name}})
	})
	if err != nil {
		fail(w, r, "create widget", err)
		return
	}
	h.s.Changed()
	id, _ := widget.ParseID(x.ID)
	created, err := widget.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read widget", err)
		return
	}
	kit.Created(w, r, created)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	var in fields
	if !bind(w, r, &in) {
		return
	}
	before := x
	in.apply(&x)
	dept, ok := widget.ParseID(x.DepartmentID)
	if !ok {
		fail(w, r, "", calling.ErrDepartmentInvalid)
		return
	}
	if x.DepartmentID != before.DepartmentID && !authn.Grants(r).HasIn("chat.edit", dept) {
		routeutil.Forbidden(w, r, "chat.edit")
		return
	}
	if !h.sees(w, r, x) {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := widget.Update(r.Context(), tx, time.Now(), &x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "live_chat.widget_updated", TargetType: "chat_widget", TargetID: x.ID,
			DepartmentID: dept, Details: map[string]any{"name": x.Name, "changed": changedMembers(before, x)}})
	})
	if err != nil {
		fail(w, r, "change widget", err)
		return
	}
	h.s.Changed()
	id, _ := widget.ParseID(x.ID)
	out, err := widget.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read widget", err)
		return
	}
	kit.OK(w, r, out)
}

// changedMembers names the members of a widget a change touched, for the
// audit entry; the values stay out.
func changedMembers(a, b widget.Widget) []string {
	ma, mb := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	_ = json.Unmarshal(ra, &ma)
	_ = json.Unmarshal(rb, &mb)
	out := []string{}
	for _, k := range []string{"name", "department_id", "enabled", "destination", "call_enabled", "call_destination", "schedule_id",
		"language", "allowed_origins", "look", "texts", "prechat", "offline_form", "offline_mail_to", "ratings_enabled",
		"transcript_enabled", "challenge", "limits", "visitor_files_mb_per_day",
		"offer_call_after_seconds"} {
		if string(ma[k]) != string(mb[k]) {
			out = append(out, k)
		}
	}
	return out
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	dept, _ := widget.ParseID(x.DepartmentID)
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := widget.Delete(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "live_chat.widget_deleted", TargetType: "chat_widget", TargetID: x.ID,
			DepartmentID: dept, Details: map[string]any{"name": x.Name}})
	})
	if err != nil {
		fail(w, r, "delete widget", err)
		return
	}
	h.s.Changed()
	kit.OK(w, r, nil)
}

func (h *handlers) newKey(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	id, _ := widget.ParseID(x.ID)
	dept, _ := widget.ParseID(x.DepartmentID)
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if _, err := widget.NewKey(r.Context(), tx, time.Now(), id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "live_chat.widget_key_changed", TargetType: "chat_widget", TargetID: x.ID,
			DepartmentID: dept, Details: map[string]any{"name": x.Name}})
	})
	if err != nil {
		fail(w, r, "new widget key", err)
		return
	}
	out, err := widget.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read widget", err)
		return
	}
	kit.OK(w, r, out)
}

// Embed is the embed code of a widget.
type Embed struct {
	ScriptURL string `json:"script_url"`
	Snippet   string `json:"snippet"`
	PublicKey string `json:"public_key"`
}

// EmbedOf is the embed code of a widget on a server whose console is at
// base.
func EmbedOf(base string, x widget.Widget) Embed {
	src := strings.TrimSuffix(base, "/") + ScriptPath
	return Embed{ScriptURL: src, PublicKey: x.PublicKey,
		Snippet: `<script src="` + src + `" data-neopbx-widget="` + x.PublicKey + `" async></script>`}
}

func (h *handlers) embed(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	public := ""
	if h.d.Config != nil {
		public = h.d.Config.PublicURL
	}
	kit.OK(w, r, EmbedOf(routeutil.BaseURL(r, public), x))
}

// Visitor is what an agent sees of a visitor.
type Visitor struct {
	widget.Session
	WidgetName string `json:"widget_name"`
	// PageOnSite is true when the visitor's page lies on one of the
	// widget's origins, so the console may show it as a link.
	PageOnSite bool `json:"page_on_site"`
	Active     bool `json:"active"`
}

func (h *handlers) visitorOf(r *http.Request, x widget.Session) (Visitor, int64, error) {
	wid, _ := widget.ParseID(x.WidgetID)
	wg, err := widget.Get(r.Context(), h.d.Store, wid)
	if err != nil {
		return Visitor{}, 0, err
	}
	dept, _ := widget.ParseID(wg.DepartmentID)
	v := Visitor{Session: x, WidgetName: wg.Name, Active: x.EndedAt == nil && time.Since(x.LastSeenAt.Time) < time.Minute}
	// The address is for blocking it, which takes chat.edit in the
	// widget's department; agents answer without it (#1032).
	if !authn.Grants(r).HasIn("chat.edit", dept) {
		v.Address = ""
	}
	if x.PageURL != "" {
		if u, err := urlOrigin(x.PageURL); err == nil {
			v.PageOnSite = wg.AllowsOrigin(u)
		}
	}
	return v, dept, nil
}

func (h *handlers) sessionOf(w http.ResponseWriter, r *http.Request, need string) (Visitor, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", widget.ErrVisitorNotFound)
		return Visitor{}, false
	}
	x, err := widget.GetSession(r.Context(), h.d.Store, id)
	if errors.Is(err, widget.ErrSessionNotFound) {
		err = widget.ErrVisitorNotFound
	}
	if err != nil {
		fail(w, r, "read visitor", err)
		return Visitor{}, false
	}
	v, dept, err := h.visitorOf(r, x)
	if err != nil {
		fail(w, r, "read visitor", err)
		return v, false
	}
	return v, reach(w, r, need, dept, widget.ErrVisitorNotFound)
}

func (h *handlers) visitor(w http.ResponseWriter, r *http.Request) {
	v, ok := h.sessionOf(w, r, "chat.view")
	if !ok {
		return
	}
	kit.OK(w, r, v)
}

func (h *handlers) conversationVisitor(w http.ResponseWriter, r *http.Request) {
	if v, _, ok := h.visitorOfConversation(w, r); ok {
		kit.OK(w, r, v)
	}
}

// contactWait is how long an agent's page waits for the lookup providers.
const contactWait = 4 * time.Second

// conversationContact answers who the lookup providers of the widget's
// department know under the e-mail address the visitor gave (#2842), to
// whoever sees the visitor. The address is the one the visitor's session
// holds, so nobody asks a provider about any other this way.
func (h *handlers) conversationContact(w http.ResponseWriter, r *http.Request) {
	v, dept, ok := h.visitorOfConversation(w, r)
	if !ok {
		return
	}
	out := struct {
		Contact *lookuproutes.ContactView `json:"contact"`
	}{}
	if h.d.Lookup != nil && v.Email != "" {
		ctx, cancel := context.WithTimeout(r.Context(), contactWait)
		defer cancel()
		c, err := h.d.Lookup.ByEmail(ctx, []int64{dept}, v.Email)
		if err != nil {
			routeutil.Internal(w, r, "look the visitor up", err)
			return
		}
		out.Contact = lookuproutes.ContactOf(c)
	}
	kit.OK(w, r, out)
}

// visitorOfConversation reads the visitor of the conversation in the path
// with their widget's department, or answers the refusal.
func (h *handlers) visitorOfConversation(w http.ResponseWriter, r *http.Request) (v Visitor, dept int64, ok bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", widget.ErrVisitorNotFound)
		return v, 0, false
	}
	x, err := widget.SessionOfConversation(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read visitor", err)
		return v, 0, false
	}
	v, dept, err = h.visitorOf(r, x)
	if err != nil {
		fail(w, r, "read visitor", err)
		return v, 0, false
	}
	// Whoever reads the conversation in the chat (the agent it is offered
	// to or who took it, a supervisor of its department) sees who they
	// chat with; so does chat.view in the widget's department, which
	// lists the widget's visitors. Everyone else gets 404.
	if !authn.Grants(r).HasIn("chat.view", dept) && !h.readsConversation(r, id) {
		fail(w, r, "", widget.ErrVisitorNotFound)
		return v, 0, false
	}
	return v, dept, true
}

// readsConversation reports whether the caller may read the chat's
// conversation.
func (h *handlers) readsConversation(r *http.Request, id int64) bool {
	p := authn.From(r)
	if h.chat == nil || p == nil {
		return false
	}
	v, err := chat.ViewerOf(r.Context(), h.d.Store, p.Account.ID, authn.Grants(r))
	if err != nil {
		return false
	}
	c, err := h.chat.Get(r.Context(), v, id)
	return err == nil && c.Channel == chat.ChannelWeb
}

func (h *handlers) visitors(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f := widget.VisitorFilter{Active: r.URL.Query().Get("active") == "true"}
	if v := r.URL.Query().Get("widget_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.BadFilter(w, r, "widget_id")
			return
		}
		f.WidgetID = id
	}
	if f.Blocked, ok = widget.ParseBlocked(r.URL.Query().Get("blocked")); !ok {
		routeutil.BadFilter(w, r, "blocked")
		return
	}
	missedOf, err := widget.ReadBlockedMissed(r.Context(), h.d.Store, h.s.Now())
	if err != nil {
		routeutil.Internal(w, r, "list visitors", err)
		return
	}
	f.BlockedMissed = missedOf.Sessions
	list, total, missed, err := widget.ListSessions(r.Context(), h.d.Store, authn.Grants(r).Scope("chat.view"), f, time.Now(), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list visitors", err)
		return
	}
	items := make([]Visitor, 0, len(list))
	for _, x := range list {
		v, _, err := h.visitorOf(r, x)
		if err != nil {
			routeutil.Internal(w, r, "list visitors", err)
			return
		}
		items = append(items, v)
	}
	kit.OK(w, r, routeutil.BlockedPage[Visitor]{Items: items, Total: total, Limit: limit, Offset: offset, BlockedMissed: missed})
}

func (h *handlers) endVisitor(w http.ResponseWriter, r *http.Request) {
	v, ok := h.sessionOf(w, r, "chat.view")
	if !ok {
		return
	}
	wid, _ := widget.ParseID(v.WidgetID)
	if err := h.s.AgentEnd(r.Context(), v.Session); err != nil {
		fail(w, r, "end visitor", err)
		return
	}
	if err := audit(r, h.d.Store, auditlog.Entry{Action: "live_chat.visitor_ended", TargetType: "chat_widget_session", TargetID: v.ID,
		DepartmentID: h.departmentOf(r, wid)}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	sid, _ := widget.ParseID(v.ID)
	x, _ := widget.GetSession(r.Context(), h.d.Store, sid)
	out, _, _ := h.visitorOf(r, x)
	kit.OK(w, r, out)
}

// departmentOf is the department of a widget, for audit entries.
func (h *handlers) departmentOf(r *http.Request, widgetID int64) int64 {
	wg, err := widget.Get(r.Context(), h.d.Store, widgetID)
	if err != nil {
		return 0
	}
	dept, _ := widget.ParseID(wg.DepartmentID)
	return dept
}

type blockInput struct {
	Reason string `json:"reason"`
	Hours  *int   `json:"hours"`
}

// MaxBlockHours is the longest block an agent sets: 30 days.
const MaxBlockHours = 720

// bindBlock reads how long and why to block: 24 hours when left out.
func bindBlock(w http.ResponseWriter, r *http.Request) (blockInput, int, bool) {
	var in blockInput
	if !bind(w, r, &in) {
		return in, 0, false
	}
	hours := 24
	if in.Hours != nil {
		hours = *in.Hours
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if hours < 1 || hours > MaxBlockHours || utf8.RuneCountInString(in.Reason) > 200 {
		fail(w, r, "", widget.ErrBlockInvalid)
		return in, 0, false
	}
	return in, hours, true
}

// block shuts the visitor's address out of the widget's department's live
// chat widgets (chat and guest calls) for some hours, without touching the
// console, SIP or other departments' widgets. Active sessions and guest
// call grants from that address in this department end immediately.
func (h *handlers) block(w http.ResponseWriter, r *http.Request) {
	v, ok := h.sessionOf(w, r, "chat.edit")
	if !ok {
		return
	}
	in, hours, ok := bindBlock(w, r)
	if !ok {
		return
	}
	wid, _ := widget.ParseID(v.WidgetID)
	dept := h.departmentOf(r, wid)
	actor := authn.Actor(r)
	now := h.s.Now()
	var created widget.Block
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		created, err = widget.CreateBlock(r.Context(), tx, now, widget.NewBlock{
			DepartmentID:  dept,
			Address:       v.Address,
			Reason:        in.Reason,
			CreatedByID:   actor.ID,
			CreatedByName: actor.Name,
			ExpiresAt:     now.Add(time.Duration(hours) * time.Hour),
		})
		if err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "live_chat.visitor_blocked",
			TargetType:   "chat_widget_block",
			TargetID:     created.ID,
			DepartmentID: dept,
			Details:      map[string]any{"address": created.Address, "hours": hours, "visitor_id": v.ID},
		})
	})
	if err != nil {
		fail(w, r, "block visitor", err)
		return
	}
	h.s.EndBlockedAddress(r.Context(), dept, created.Address)
	kit.OK(w, r, created)
}

// BlockedWaiting answers a block of a widget's waiting visitors: how
// many addresses (an IPv6 address by its /64) it blocked, and how many
// were blocked already.
type BlockedWaiting struct {
	Blocked int `json:"blocked"`
	Skipped int `json:"skipped"`
}

// blockWaiting blocks the addresses of every visitor whose chat waits on
// the widget (open and nobody answered it: what its waiting_chats
// counts), as block does for one visitor, in one action for a full widget
// (#1069). Like block, it ends those addresses' sessions and call grants
// in the department, so their waiting chats end as ended by an agent.
// One audit entry names the addresses.
func (h *handlers) blockWaiting(w http.ResponseWriter, r *http.Request) {
	x, ok := h.widgetOf(w, r, "chat.edit")
	if !ok {
		return
	}
	in, hours, ok := bindBlock(w, r)
	if !ok {
		return
	}
	wid, _ := widget.ParseID(x.ID)
	dept, _ := widget.ParseID(x.DepartmentID)
	addrs, err := h.s.WaitingAddresses(r.Context(), wid)
	if err != nil {
		routeutil.Internal(w, r, "read waiting visitors", err)
		return
	}
	actor := authn.Actor(r)
	now := h.s.Now()
	var out BlockedWaiting
	var blocked []string
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		out, blocked = BlockedWaiting{}, []string{}
		seen := map[string]bool{}
		for _, a := range addrs {
			key, ok := widget.BlockAddress(a)
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			_, err := widget.CreateBlock(r.Context(), tx, now, widget.NewBlock{
				DepartmentID:  dept,
				Address:       key,
				Reason:        in.Reason,
				CreatedByID:   actor.ID,
				CreatedByName: actor.Name,
				ExpiresAt:     now.Add(time.Duration(hours) * time.Hour),
			})
			if errors.Is(err, widget.ErrBlockExists) {
				out.Skipped++
				continue
			}
			if err != nil {
				return err
			}
			out.Blocked++
			blocked = append(blocked, key)
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "live_chat.waiting_blocked",
			TargetType:   "chat_widget",
			TargetID:     x.ID,
			DepartmentID: dept,
			Details:      map[string]any{"blocked": out.Blocked, "skipped": out.Skipped, "hours": hours, "addresses": blocked},
		})
	})
	if err != nil {
		fail(w, r, "block waiting visitors", err)
		return
	}
	h.s.EndBlockedAddresses(r.Context(), dept, blocked)
	kit.OK(w, r, out)
}

func (h *handlers) listBlocks(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var f widget.BlockFilter
	if v := r.URL.Query().Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
		f.DepartmentID = id
	}
	items, total, err := widget.ListBlocks(r.Context(), h.d.Store, authn.Grants(r).Scope("chat.edit"), f, h.s.Now(), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list blocks", err)
		return
	}
	kit.OK(w, r, kit.Page[widget.Block]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) deleteBlock(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", widget.ErrBlockNotFound)
		return
	}
	b, err := widget.GetBlock(r.Context(), h.d.Store, id)
	if err == nil && b.ExpiresAt != nil && !b.ExpiresAt.Time.After(h.s.Now()) {
		err = widget.ErrBlockNotFound
	}
	if err != nil {
		fail(w, r, "read block", err)
		return
	}
	dept, _ := widget.ParseID(b.DepartmentID)
	if !authn.Grants(r).HasIn("chat.edit", dept) {
		fail(w, r, "", widget.ErrBlockNotFound)
		return
	}
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := widget.DeleteBlock(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{
			Action:       "live_chat.block_removed",
			TargetType:   "chat_widget_block",
			TargetID:     b.ID,
			DepartmentID: dept,
			Details:      map[string]any{"address": b.Address},
		})
	})
	if err != nil {
		fail(w, r, "delete block", err)
		return
	}
	kit.OK(w, r, nil)
}

// PurgeVisitors deletes the website visitors last seen longer ago than
// the chat's visitor retention (chat.visitor_retention_days): each
// session with its messages, and the chat's conversation with them (c,
// nil without the chat). The chat's visitors whose session went with its
// widget go once their conversations were quiet that long. A visitor
// whose conversation has messages the chat archive has not written yet
// stays until it has (#519). One audit entry counts what went, without
// who or what was written. It answers how many sessions went.
func PurgeVisitors(ctx context.Context, db *store.DB, c *chat.Service, now time.Time) (int, error) {
	st, err := chat.ReadSettings(ctx, db)
	if err != nil {
		return 0, err
	}
	before := now.Add(-time.Duration(st.VisitorRetentionDays) * 24 * time.Hour)
	// waiting: the chat archive has not written the messages from then
	// on yet.
	var waiting []any
	if c != nil {
		from, ok, err := c.ArchiveWaitsFrom(ctx)
		if err != nil {
			return 0, err
		}
		if ok {
			waiting = []any{store.TimeValue(from)}
		}
	}
	unless := ""
	if waiting != nil {
		unless = `EXISTS (SELECT 1 FROM chat_contacts ct JOIN chat_conversations cv ON cv.contact_id = ct.id
			JOIN chat_messages m ON m.conversation_id = cv.id
			WHERE ct.channel = 'web' AND ct.address = 'session-' || CAST(chat_widget_sessions.id AS TEXT) AND m.created_at >= ?)`
	}
	sessions, contacts := 0, 0
	err = func() error {
		for {
			ids, err := widget.OldSessions(ctx, db, before, 200, unless, waiting...)
			if err != nil || len(ids) == 0 {
				return err
			}
			if c != nil {
				k, err := c.ForgetWeb(ctx, ids)
				contacts += k
				if err != nil {
					return err
				}
			}
			n, err := widget.PurgeSessions(ctx, db, ids)
			sessions += n
			if err != nil {
				return err
			}
		}
	}()
	if err == nil {
		var k int
		k, err = forgetOrphanVisitors(ctx, db, before, waiting)
		contacts += k
	}
	if sessions+contacts > 0 {
		if aerr := auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "live_chat.visitors_deleted",
			TargetType: "chat_widget_session", Details: map[string]any{"sessions": sessions, "chat_contacts": contacts,
				"retention_days": st.VisitorRetentionDays}}); aerr != nil && err == nil {
			err = aerr
		}
	}
	return sessions, err
}

// forgetOrphanVisitors deletes the chat's website visitors whose session
// is gone (its widget or department was deleted), with their
// conversations, once none of those changed since before. waiting, when
// not nil, is the moment from which on the chat archive has not written
// the messages yet: a visitor with messages from then on stays.
func forgetOrphanVisitors(ctx context.Context, db *store.DB, before time.Time, waiting []any) (int, error) {
	query, args := `DELETE FROM chat_contacts WHERE channel = 'web'
		AND NOT EXISTS (SELECT 1 FROM chat_widget_sessions s WHERE 'session-' || CAST(s.id AS TEXT) = chat_contacts.address)
		AND NOT EXISTS (SELECT 1 FROM chat_conversations c WHERE c.contact_id = chat_contacts.id AND c.updated_at >= ?)`, []any{store.TimeValue(before)}
	if waiting != nil {
		query += `
		AND NOT EXISTS (SELECT 1 FROM chat_conversations c JOIN chat_messages m ON m.conversation_id = c.id
			WHERE c.contact_id = chat_contacts.id AND m.created_at >= ?)`
		args = append(args, waiting...)
	}
	res, err := db.Exec(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// Busy is a widget that holds as many chats nobody answered as it may,
// for the agents' list: new visitors are asked to try later.
type Busy struct {
	WidgetID   string `json:"widget_id"`
	WidgetName string `json:"widget_name"`
	Waiting    int    `json:"waiting"`
	// WaitingChats is the widget's limit.
	WaitingChats int `json:"waiting_chats"`
	// CanBlock tells whether the caller may block the waiting visitors
	// (chat.edit in the widget's department).
	CanBlock bool `json:"can_block"`
}

// busy lists the full widgets whose chats the caller may see: chat.view in
// the widget's department or in its destination's.
func (h *handlers) busy(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	g := authn.Grants(r)
	all, _, err := widget.List(r.Context(), h.d.Store, access.Scope{All: true}, widget.Filter{}, 1000, 0)
	if err != nil {
		routeutil.Internal(w, r, "list widgets", err)
		return
	}
	waiting, err := h.s.WaitingByWidget(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "count waiting chats", err)
		return
	}
	items := []Busy{}
	for _, x := range all {
		dept, _ := widget.ParseID(x.DepartmentID)
		sees := g.HasIn("chat.view", dept)
		if !sees && x.Destination != nil {
			if dd, err := calling.DestinationDepartment(r.Context(), h.d.Store, *x.Destination); err == nil {
				sees = g.HasIn("chat.view", dd)
			}
		}
		if !sees {
			continue
		}
		id, _ := widget.ParseID(x.ID)
		if n := waiting[id]; n >= x.Limits.WaitingChats {
			items = append(items, Busy{WidgetID: x.ID, WidgetName: x.Name, Waiting: n, WaitingChats: x.Limits.WaitingChats,
				CanBlock: g.HasIn("chat.edit", dept)})
		}
	}
	total := len(items)
	if offset >= len(items) {
		items = []Busy{}
	} else {
		items = items[offset:]
		if len(items) > limit {
			items = items[:limit]
		}
	}
	kit.OK(w, r, kit.Page[Busy]{Items: items, Total: total, Limit: limit, Offset: offset})
}
