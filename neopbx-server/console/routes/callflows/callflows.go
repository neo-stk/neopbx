// Package callflows holds the routes of the call flow designer: flows with
// their number, the draft, published versions with rollback, secrets, the
// check of a document, the component catalogue and the test run.
// docs/call-flows.md describes the model.
//
// A flow belongs to a department: callflow.view and callflow.edit reach
// the flows of the departments they hold there. A flow the permission
// does not reach answers 404. The settings of every flow's HTTP requests
// need server.config and, from a browser session, a step-up.
package callflows

import (
	"context"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

type handlers struct {
	d   *kit.Deps
	s   *callflows.Store
	dbg *callflows.Debugger
	mu  sync.Mutex
	// trials keeps one "call my phone" per person at a time
	trials trials
	cat    *prompts.Catalogue
	kinds  func() []string
}

// Providers are the lookup providers the server has.
var Providers = callflows.Providers

// Register adds the group's routes. flows is nil on a server without a
// store.
func Register(d *kit.Deps, a *authn.Service, flows *callflows.Store) {
	if d.Store == nil || a == nil || flows == nil {
		return
	}
	h := &handlers{d: d, s: flows}
	h.dbg = &callflows.Debugger{Requests: callflows.HTTPRequester{Settings: func(ctx context.Context) (callflows.Settings, error) {
		return callflows.LoadSettings(ctx, d.Store)
	}},
		// A try at a time the script names no state for asks the office
		// hours themselves, from a fresh read.
		Hours: func(ctx context.Context, id string, at time.Time) (engine.HoursState, error) {
			return schedules.New(d.Store).HoursState(ctx, id, at)
		},
		// A try runs the published versions of the flows it runs.
		Flows: flows}
	// The prompts play as long as on a call: call.seconds and time-outs
	// come out the same in a try
	if d.Media != nil && d.Media.Library() != nil {
		lib := d.Media.Library()
		h.dbg.Speaker = callflows.PromptSpeaker{Library: lib}
		h.dbg.Length = func(media string) time.Duration {
			l, _ := lib.Length(media)
			return l
		}
	}
	view, edit := d.RequirePermission("callflow.view"), d.RequirePermission("callflow.edit")
	d.Router.Get("/api/call-flows", h.list, view)
	d.Router.Post("/api/call-flows", h.create, edit)
	d.Router.Post("/api/call-flows/from-menu", h.fromMenu, edit)
	d.Router.Post("/api/call-flows/{id}/call-me", h.callMe, edit)
	d.Router.Get("/api/call-flows/{id}/figures", h.figures, view)
	d.Router.Get("/api/call-flows/components", h.components, view)
	d.Router.Get("/api/call-flows/schema", h.schema, view)
	d.Router.Get("/api/call-flows/templates", h.templates, view)
	d.Router.Post("/api/call-flows/check", h.check, view)
	d.Router.Get("/api/call-flows/settings", h.settings, d.RequirePermission("server.config"))
	// A browser session proves the password again before a change; an API
	// token with server.config does not (decisions P26, P43).
	d.Router.Patch("/api/call-flows/settings", h.saveSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
	d.Router.Get("/api/call-flows/{id}", h.get, view)
	d.Router.Patch("/api/call-flows/{id}", h.update, edit)
	d.Router.Delete("/api/call-flows/{id}", h.delete, edit)
	d.Router.Put("/api/call-flows/{id}/draft", h.saveDraft, edit)
	d.Router.Post("/api/call-flows/{id}/publish", h.publish, edit)
	d.Router.Post("/api/call-flows/{id}/test", h.test, edit)
	d.Router.Get("/api/call-flows/{id}/versions", h.versions, view)
	d.Router.Get("/api/call-flows/{id}/versions/{version}", h.version, view)
	d.Router.Post("/api/call-flows/{id}/versions/{version}/publish", h.rollback, edit)
	d.Router.Post("/api/call-flows/{id}/versions/{version}/restore", h.restore, edit)
	d.Router.Get("/api/call-flows/{id}/secrets", h.secrets, view)
	d.Router.Put("/api/call-flows/{id}/secrets/{name}", h.setSecret, edit)
	d.Router.Delete("/api/call-flows/{id}/secrets/{name}", h.deleteSecret, edit)
}

// mayText reports whether the person may send texts in a department:
// adding or changing a flow's SMS step, or publishing a flow that has
// one, needs it besides callflow.edit (P99). It is the permission that
// lets a person text a number from the chat (chat.view).
func mayText(r *http.Request, departmentID int64) bool {
	return authn.Grants(r).HasIn(chat.PermAgent, departmentID)
}

func (h *handlers) smsRestriction(w http.ResponseWriter, r *http.Request, departmentID int64) (string, bool) {
	if mayText(r, departmentID) {
		return "", true
	}
	department, found, err := access.GetDepartment(r.Context(), h.d.Store, departmentID)
	if err != nil {
		routeutil.Internal(w, r, "flow department", err)
		return "", false
	}
	if !found {
		fail(w, r, "", callflows.ErrNotFound)
		return "", false
	}
	return department.Name, true
}

func smsReason(r *http.Request, department string, doc callflows.Document) string {
	if department == "" {
		return ""
	}
	for _, node := range doc.Nodes {
		if node.Type != callflows.TypeSendSMS {
			continue
		}
		name := strings.TrimSpace(node.Label)
		if name == "" {
			name = node.ID
		}
		return kit.T(r, "api_errors.call_flow_sms_publish_permission", kit.Vars{"step": name, "department": department})
	}
	return ""
}

func (h *handlers) mayPublishTexts(w http.ResponseWriter, r *http.Request, departmentID int64, doc callflows.Document) bool {
	if mayText(r, departmentID) || !callflows.HasTexts(doc) {
		return true
	}
	department, ok := h.smsRestriction(w, r, departmentID)
	if !ok {
		return false
	}
	problem := callflows.ErrTextNotAllowed
	kit.FailCode(w, r, problem.Status, smsReason(r, department, doc), problem.Code)
	return false
}

// hasTexts reports whether a flow's draft or published version has an
// SMS step.
func (h *handlers) hasTexts(ctx context.Context, f callflows.Flow) (bool, error) {
	draft, err := callflows.Draft(ctx, h.d.Store, f.ID)
	if err != nil {
		return false, err
	}
	if callflows.HasTexts(draft) {
		return true, nil
	}
	if f.PublishedVersion == 0 {
		return false, nil
	}
	doc, _, err := callflows.GetVersion(ctx, h.d.Store, f.ID, f.PublishedVersion)
	return err == nil && callflows.HasTexts(doc), err
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := callflows.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func (h *handlers) catalogue() *prompts.Catalogue {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cat == nil {
		if h.d.Media != nil && h.d.Media.Library() != nil {
			h.cat = h.d.Media.Library().Catalogue
		} else if c, err := prompts.Load(); err == nil {
			h.cat = c
		}
	}
	return h.cat
}

// speechReady says whether Settings › Speech has a ready engine for text
// to speech and for speech to text (docs/speech.md).
func (h *handlers) speechReady() (tts, stt bool) {
	if h.d.Speech == nil {
		return false, false
	}
	return h.d.Speech.Ready(speech.RoleTextToSpeech), h.d.Speech.Ready(speech.RoleSpeechToText)
}

// env is the check's view of the store for a flow of a department.
func (h *handlers) env(ctx context.Context, flowID, dept int64) (callflows.Env, error) {
	return h.envOn(ctx, h.d.Store, flowID, dept)
}

// envOn is env reading the store through q, a transaction's for a
// publish.
func (h *handlers) envOn(ctx context.Context, q store.Querier, flowID, dept int64) (callflows.Env, error) {
	env, err := callflows.ScopedEnv(ctx, q, flowID, dept)
	if err != nil {
		return callflows.Env{}, err
	}
	env.Language = func(code string) bool {
		base, _, _ := strings.Cut(code, "-")
		if base == "en" || h.d.Media == nil || h.d.Media.Library() == nil {
			return true
		}
		return h.d.Media.Library().Pack(base) != nil
	}
	env.Providers = Providers
	env.TextToSpeech, env.SpeechToText = h.speechReady()
	if cat := h.catalogue(); cat != nil {
		env.Prompt = callflows.PromptsOf(cat)
	}
	return env, nil
}

// Finding is a finding with its sentence in the request's language.
type Finding struct {
	callflows.Finding
	Message string `json:"message"`
}

func findings(r *http.Request, fs []callflows.Finding) []Finding {
	out := make([]Finding, len(fs))
	for i, f := range fs {
		vars := kit.Vars{}
		for k, v := range f.Params {
			vars[k] = v
		}
		if port, ok := f.Params["port"]; ok {
			vars["port"] = portLabel(r, port)
		}
		out[i] = Finding{Finding: f, Message: kit.T(r, "server.callflows.problem."+f.Code, vars)}
	}
	return out
}

// fixedPorts are the outputs a component has by its type; the console has a
// label for each under callflows.port.
var fixedPorts = func() map[string]bool {
	out := map[string]bool{}
	for _, c := range callflows.Components {
		for _, p := range c.Ports {
			out[p.Name] = true
		}
	}
	return out
}()

// portLabel names an output the way the designer labels it: "Key 1" for a
// menu key, "No key" for timeout. A condition's branch keeps its own id.
func portLabel(r *http.Request, port string) string {
	for _, k := range callflows.Keys {
		if port == k {
			return kit.T(r, "callflows.port_key", kit.Vars{"key": port})
		}
	}
	if fixedPorts[port] {
		return kit.T(r, "callflows.port."+port, nil)
	}
	return port
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := callflows.List(r.Context(), h.d.Store, authn.Grants(r).Scope("callflow.view"), limit, offset, r.URL.Query().Get("q"))
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[callflows.Flow]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func reach(w http.ResponseWriter, r *http.Request, need string, department int64) bool {
	g := authn.Grants(r)
	if !g.HasIn("callflow.view", department) && !g.HasIn(need, department) {
		fail(w, r, "", callflows.ErrNotFound)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

func (h *handlers) flow(w http.ResponseWriter, r *http.Request, need string) (callflows.Flow, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", callflows.ErrNotFound)
		return callflows.Flow{}, false
	}
	f, err := callflows.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return f, false
	}
	return f, reach(w, r, need, f.DepartmentID)
}

func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	return true
}

func audit(r *http.Request, tx *store.Tx, f callflows.Flow, action string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	details["number"], details["name"] = f.Number, f.Name
	return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "call_flow",
		TargetID: routeutil.IDText(f.ID), DepartmentID: f.DepartmentID, Details: details})
}

// Detail is a flow with its draft, the draft's findings and the names of
// its secrets.
type Detail struct {
	callflows.Flow
	SMSPermissionRequiredIn string             `json:"sms_permission_required_in,omitempty"`
	Draft                   callflows.Document `json:"draft"`
	Findings                []Finding          `json:"findings"`
	SecretNames             []string           `json:"secret_names"`
}

func (h *handlers) detail(w http.ResponseWriter, r *http.Request, id int64, status int) {
	ctx := r.Context()
	f, err := callflows.Get(ctx, h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	draft, err := callflows.Draft(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "draft", err)
		return
	}
	env, err := h.env(ctx, id, f.DepartmentID)
	if err != nil {
		routeutil.Internal(w, r, "check", err)
		return
	}
	_, fs := callflows.Check(draft, env)
	var doc callflows.Document
	_ = json.Unmarshal(draft.JSON(), &doc)
	restricted, ok := h.smsRestriction(w, r, f.DepartmentID)
	if !ok {
		return
	}
	out := Detail{Flow: f, Draft: doc, Findings: findings(r, fs), SecretNames: env.Secrets, SMSPermissionRequiredIn: restricted}
	if status == http.StatusCreated {
		kit.Created(w, r, out)
		return
	}
	kit.OK(w, r, out)
}

// fields are the members a create or a PATCH sends.
type fields struct {
	Number       *string `json:"number"`
	DepartmentID *string `json:"department_id"`
	Name         *string `json:"name"`
	Description  *string `json:"description"`
}

func (in fields) apply(f *callflows.Flow) error {
	if in.Number != nil {
		f.Number = *in.Number
	}
	if in.DepartmentID != nil {
		id, ok := routeutil.ParseID(*in.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		f.DepartmentID = id
	}
	if in.Name != nil {
		f.Name = *in.Name
	}
	if in.Description != nil {
		f.Description = *in.Description
	}
	return nil
}

type createBody struct {
	fields
	// Template starts the draft from a ready-made flow; Document from a
	// document (an import). Neither is the new flow's default.
	Template string          `json:"template"`
	Document json.RawMessage `json:"document"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in createBody
	if !kit.Bind(w, r, &in) {
		return
	}
	var f callflows.Flow
	if err := in.apply(&f); err != nil {
		fail(w, r, "", err)
		return
	}
	if f.DepartmentID == 0 {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		f.DepartmentID = dept
	}
	if !authn.Grants(r).HasIn("callflow.edit", f.DepartmentID) {
		routeutil.Forbidden(w, r, "callflow.edit")
		return
	}
	doc := callflows.NewDocument()
	switch {
	case in.Template != "" && len(in.Document) > 0:
		fail(w, r, "", callflows.ErrDocumentInvalid)
		return
	case in.Template != "":
		t, ok := callflows.TemplateByID(in.Template)
		if !ok {
			fail(w, r, "", callflows.ErrTemplateNotFound)
			return
		}
		doc = t
	case len(in.Document) > 0:
		d, err := callflows.ParseDocument(in.Document)
		if err != nil {
			fail(w, r, "", err)
			return
		}
		doc = d
	}
	if callflows.HasTexts(doc) && !mayText(r, f.DepartmentID) {
		fail(w, r, "", callflows.ErrTextNotAllowed)
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.Create(r.Context(), tx, f, doc, authn.Actor(r).Name); err != nil {
			return err
		}
		f.ID = id
		return audit(r, tx, f, "call_flow.created", map[string]any{"template": in.Template, "imported": len(in.Document) > 0})
	}) {
		return
	}
	h.detail(w, r, id, http.StatusCreated)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if f, ok := h.flow(w, r, "callflow.view"); ok {
		h.detail(w, r, f.ID, http.StatusOK)
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	from := f.DepartmentID
	if err := in.apply(&f); err != nil {
		fail(w, r, "", err)
		return
	}
	if f.DepartmentID != from && !authn.Grants(r).HasIn("callflow.edit", f.DepartmentID) {
		routeutil.Forbidden(w, r, "callflow.edit")
		return
	}
	if f.DepartmentID != from && !mayText(r, f.DepartmentID) {
		texts, err := h.hasTexts(r.Context(), f)
		if err != nil {
			routeutil.Internal(w, r, "draft", err)
			return
		}
		if texts {
			fail(w, r, "", callflows.ErrTextNotAllowed)
			return
		}
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.s.Update(r.Context(), tx, f); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.updated", nil)
	}) {
		return
	}
	h.detail(w, r, f.ID, http.StatusOK)
}

func (h *handlers) delete(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.Delete(r.Context(), tx, f.ID); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.deleted", nil)
	}) {
		return
	}
	kit.OK(w, r, nil)
}

type documentBody struct {
	Document json.RawMessage `json:"document"`
	// DraftUpdatedAt is the draft the editor started from (the flow's
	// draft_updated_at); a save over a newer one is refused (#1019).
	DraftUpdatedAt string `json:"draft_updated_at"`
}

func readDocument(w http.ResponseWriter, r *http.Request) (callflows.Document, string, bool) {
	var in documentBody
	if !kit.Bind(w, r, &in) {
		return callflows.Document{}, "", false
	}
	if len(in.Document) == 0 {
		fail(w, r, "", callflows.ErrDocumentInvalid)
		return callflows.Document{}, "", false
	}
	d, err := callflows.ParseDocument(in.Document)
	if err != nil {
		fail(w, r, "", err)
		return d, "", false
	}
	return d, in.DraftUpdatedAt, true
}

func (h *handlers) saveDraft(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	d, since, ok := readDocument(w, r)
	if !ok {
		return
	}
	if !mayText(r, f.DepartmentID) {
		before, err := callflows.Draft(r.Context(), h.d.Store, f.ID)
		if err != nil {
			routeutil.Internal(w, r, "draft", err)
			return
		}
		if callflows.ChangesTexts(before, d) {
			fail(w, r, "", callflows.ErrTextNotAllowed)
			return
		}
	}
	if !h.write(w, r, "save draft", func(tx *store.Tx) error {
		if err := callflows.CheckDraftSince(r.Context(), tx, f.ID, since); err != nil {
			return err
		}
		cleared, err := h.s.SaveDraft(r.Context(), tx, f.ID, d, authn.Actor(r).Name)
		if err != nil {
			return err
		}
		// A request sent to another host lost the secrets it names (#587).
		for _, name := range cleared {
			if err := audit(r, tx, f, "call_flow.secret_deleted", map[string]any{"secret": name, "reason": "host_changed"}); err != nil {
				return err
			}
		}
		return audit(r, tx, f, "call_flow.draft_saved", map[string]any{"nodes": len(d.Nodes)})
	}) {
		return
	}
	h.detail(w, r, f.ID, http.StatusOK)
}

type noteBody struct {
	Note string `json:"note"`
	// DraftUpdatedAt is the draft the person saw; a publish of a newer
	// one is refused (#1019).
	DraftUpdatedAt string `json:"draft_updated_at"`
}

func readNote(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var in noteBody
	if !kit.BindOptional(w, r, &in) {
		return "", "", false
	}
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 200 || strings.ContainsAny(in.Note, "\r\n") {
		fail(w, r, "", callflows.ErrNoteInvalid)
		return "", "", false
	}
	return in.Note, in.DraftUpdatedAt, true
}

// runnable checks a document for a test run: it answers 422 when the
// document has errors.
func (h *handlers) runnable(w http.ResponseWriter, r *http.Request, f callflows.Flow, d callflows.Document) (*callflows.Program, bool) {
	env, err := h.env(r.Context(), f.ID, f.DepartmentID)
	if err != nil {
		routeutil.Internal(w, r, "check", err)
		return nil, false
	}
	prog, fs := callflows.Check(d, env)
	if callflows.HasErrors(fs) {
		fail(w, r, "", callflows.ErrNotPublishable)
		return nil, false
	}
	return prog, true
}

// publishable checks a document for publishing in the transaction that
// publishes it, after LockPublishing, so nothing it names can be deleted
// between the check and the save (#1763): ErrNotPublishable (422) when it
// has errors.
func (h *handlers) publishable(ctx context.Context, tx *store.Tx, f callflows.Flow, d callflows.Document) error {
	if err := callflows.LockPublishing(ctx, tx); err != nil {
		return err
	}
	env, err := h.envOn(ctx, tx, f.ID, f.DepartmentID)
	if err != nil {
		return err
	}
	if _, fs := callflows.Check(d, env); callflows.HasErrors(fs) {
		return callflows.ErrNotPublishable
	}
	return nil
}

// Published is the answer of a publish and a rollback: the version calls
// run now.
type Published struct {
	Version int `json:"version"`
}

func (h *handlers) publish(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	note, since, ok := readNote(w, r)
	if !ok {
		return
	}
	draft, err := callflows.Draft(r.Context(), h.d.Store, f.ID)
	if err != nil {
		routeutil.Internal(w, r, "draft", err)
		return
	}
	if !h.mayPublishTexts(w, r, f.DepartmentID, draft) {
		return
	}
	var version int
	if !h.write(w, r, "publish", func(tx *store.Tx) error {
		if err := callflows.CheckDraftSince(r.Context(), tx, f.ID, since); err != nil {
			return err
		}
		if err := h.publishable(r.Context(), tx, f, draft); err != nil {
			return err
		}
		var err error
		if version, err = h.s.Publish(r.Context(), tx, f.ID, draft, note, authn.Actor(r).Name); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.published", map[string]any{"version": version, "note": note})
	}) {
		return
	}
	kit.OK(w, r, Published{Version: version})
}

func versionOf(w http.ResponseWriter, r *http.Request) (int, bool) {
	v, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || v <= 0 {
		fail(w, r, "", callflows.ErrVersionNotFound)
		return 0, false
	}
	return v, true
}

func (h *handlers) rollback(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	v, ok := versionOf(w, r)
	if !ok {
		return
	}
	note, _, ok := readNote(w, r)
	if !ok {
		return
	}
	doc, _, err := callflows.GetVersion(r.Context(), h.d.Store, f.ID, v)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !h.mayPublishTexts(w, r, f.DepartmentID, doc) {
		return
	}
	var version int
	if !h.write(w, r, "rollback", func(tx *store.Tx) error {
		// The old version must still fit today's store: a destination
		// it names may be gone.
		if err := h.publishable(r.Context(), tx, f, doc); err != nil {
			return err
		}
		var err error
		if version, err = h.s.Publish(r.Context(), tx, f.ID, doc, note, authn.Actor(r).Name); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.rolled_back", map[string]any{"version": version, "from_version": v})
	}) {
		return
	}
	kit.OK(w, r, Published{Version: version})
}

func (h *handlers) restore(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	v, ok := versionOf(w, r)
	if !ok {
		return
	}
	if !mayText(r, f.DepartmentID) {
		before, err := callflows.Draft(r.Context(), h.d.Store, f.ID)
		if err != nil {
			routeutil.Internal(w, r, "draft", err)
			return
		}
		doc, _, err := callflows.GetVersion(r.Context(), h.d.Store, f.ID, v)
		if err != nil {
			fail(w, r, "read", err)
			return
		}
		if callflows.ChangesTexts(before, doc) {
			fail(w, r, "", callflows.ErrTextNotAllowed)
			return
		}
	}
	if !h.write(w, r, "restore", func(tx *store.Tx) error {
		if err := h.s.LoadVersion(r.Context(), tx, f.ID, v, authn.Actor(r).Name); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.version_restored", map[string]any{"version": v})
	}) {
		return
	}
	h.detail(w, r, f.ID, http.StatusOK)
}

func (h *handlers) versions(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.view")
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	department, ok := h.smsRestriction(w, r, f.DepartmentID)
	if !ok {
		return
	}
	var restriction func(callflows.Document) string
	if department != "" {
		restriction = func(doc callflows.Document) string { return smsReason(r, department, doc) }
	}
	items, total, err := callflows.Versions(r.Context(), h.d.Store, f.ID, limit, offset, restriction)
	if err != nil {
		routeutil.Internal(w, r, "versions", err)
		return
	}
	kit.OK(w, r, kit.Page[callflows.Version]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// VersionDetail is a published version with its document.
type VersionDetail struct {
	callflows.Version
	Document callflows.Document `json:"document"`
}

func (h *handlers) version(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.view")
	if !ok {
		return
	}
	v, ok := versionOf(w, r)
	if !ok {
		return
	}
	doc, ver, err := callflows.GetVersion(r.Context(), h.d.Store, f.ID, v)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	var canon callflows.Document
	_ = json.Unmarshal(doc.JSON(), &canon)
	department, ok := h.smsRestriction(w, r, f.DepartmentID)
	if !ok {
		return
	}
	ver.SMSUnavailable = smsReason(r, department, doc)
	kit.OK(w, r, VersionDetail{Version: ver, Document: canon})
}

type testBody struct {
	// Source is draft or published.
	Source string           `json:"source"`
	Script callflows.Script `json:"script"`
}

func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	var in testBody
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	var doc callflows.Document
	var err error
	switch in.Source {
	case "", "draft":
		in.Source = "draft"
		doc, err = callflows.Draft(ctx, h.d.Store, f.ID)
	case "published":
		if f.PublishedVersion == 0 {
			fail(w, r, "", callflows.ErrNotPublished)
			return
		}
		doc, _, err = callflows.GetVersion(ctx, h.d.Store, f.ID, f.PublishedVersion)
	default:
		fail(w, r, "", callflows.ErrScriptInvalid)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	prog, ok := h.runnable(w, r, f, doc)
	if !ok {
		return
	}
	secrets, hosts, err := h.s.SecretValues(ctx, f.ID)
	if err != nil {
		routeutil.Internal(w, r, "secrets", err)
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	run, err := h.dbg.Test(runCtx, f, prog, callflows.SecretSet{Values: secrets, Hosts: hosts}, in.Script)
	if err != nil {
		fail(w, r, "test", err)
		return
	}
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return audit(r, tx, f, "call_flow.tested", map[string]any{"source": in.Source, "result": run.Result,
			"live_requests": in.Script.LiveRequests})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, run)
}

func (h *handlers) secrets(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.view")
	if !ok {
		return
	}
	items, err := callflows.Secrets(r.Context(), h.d.Store, f.ID)
	if err != nil {
		routeutil.Internal(w, r, "secrets", err)
		return
	}
	kit.OK(w, r, kit.Page[callflows.Secret]{Items: items, Total: len(items), Limit: callflows.MaxSecrets, Offset: 0})
}

type secretBody struct {
	Value string `json:"value"`
	// Host is the one host requests may send the secret to; empty takes
	// the host of the draft's requests that name it (#587).
	Host string `json:"host"`
}

func (h *handlers) setSecret(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	var in secretBody
	if !kit.Bind(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	var saved callflows.Secret
	if !h.write(w, r, "secret", func(tx *store.Tx) error {
		var err error
		var created bool
		if saved, created, err = h.s.SetSecret(r.Context(), tx, f.ID, name, in.Value, in.Host); err != nil {
			return err
		}
		// The value never goes into the audit log.
		return audit(r, tx, f, "call_flow.secret_set", map[string]any{"secret": name, "created": created, "host": saved.Host})
	}) {
		return
	}
	kit.OK(w, r, saved)
}

func (h *handlers) deleteSecret(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !h.write(w, r, "secret", func(tx *store.Tx) error {
		if err := h.s.DeleteSecret(r.Context(), tx, f.ID, name); err != nil {
			return err
		}
		return audit(r, tx, f, "call_flow.secret_deleted", map[string]any{"secret": name})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// CheckBody is a document to check without saving it, for the import.
type checkBody struct {
	Document     json.RawMessage `json:"document"`
	DepartmentID string          `json:"department_id"`
	// FlowID checks the document as that flow's draft: with its
	// department and its secrets.
	FlowID string `json:"flow_id"`
}

// CheckResult is the findings of a document.
type CheckResult struct {
	Findings                []Finding `json:"findings"`
	SMSPermissionRequiredIn string    `json:"sms_permission_required_in,omitempty"`
}

func (h *handlers) check(w http.ResponseWriter, r *http.Request) {
	var in checkBody
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.Document) == 0 {
		fail(w, r, "", callflows.ErrDocumentInvalid)
		return
	}
	d, err := callflows.ParseDocument(in.Document)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	dept, flowID := int64(0), int64(0)
	var restricted int64
	if in.FlowID != "" {
		id, ok := routeutil.ParseID(in.FlowID)
		if !ok {
			fail(w, r, "", callflows.ErrNotFound)
			return
		}
		f, err := callflows.Get(r.Context(), h.d.Store, id)
		if err != nil {
			fail(w, r, "read", err)
			return
		}
		if !reach(w, r, "callflow.view", f.DepartmentID) {
			return
		}
		dept, flowID = f.DepartmentID, f.ID
		if in.DepartmentID != "" {
			target, valid := routeutil.ParseID(in.DepartmentID)
			if !valid || !authn.Grants(r).HasIn("callflow.edit", target) {
				fail(w, r, "", calling.ErrDepartmentInvalid)
				return
			}
			if target != dept && !mayText(r, target) {
				texts, err := h.hasTexts(r.Context(), f)
				if err != nil {
					routeutil.Internal(w, r, "draft", err)
					return
				}
				if texts {
					restricted = target
				}
			}
		}
	} else if in.DepartmentID != "" {
		id, ok := routeutil.ParseID(in.DepartmentID)
		if !ok || !authn.Grants(r).HasIn("callflow.view", id) {
			fail(w, r, "", calling.ErrDepartmentInvalid)
			return
		}
		dept = id
	} else {
		id, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		// The findings tell which extensions, schedules and destinations
		// exist in the department, so it must be one the person reaches.
		if !authn.Grants(r).HasIn("callflow.view", id) {
			fail(w, r, "", calling.ErrDepartmentInvalid)
			return
		}
		dept = id
	}
	env, err := h.env(r.Context(), flowID, dept)
	if err != nil {
		routeutil.Internal(w, r, "check", err)
		return
	}
	// A document from elsewhere names secrets its new flow does not have
	// yet; those findings stay, so the person sees what to add.
	_, fs := callflows.Check(d, env)
	out := CheckResult{Findings: findings(r, fs)}
	if flowID == 0 && !mayText(r, dept) && callflows.HasTexts(d) {
		restricted = dept
	}
	if restricted != 0 {
		department, ok := h.smsRestriction(w, r, restricted)
		if !ok {
			return
		}
		out.SMSPermissionRequiredIn = department
	}
	kit.OK(w, r, out)
}

// Catalogue is what the designer needs to know: the components, the
// functions and built-in variables of the expression language, the lookup
// providers, whether speech engines exist, the keys and the limits.
type Catalogue struct {
	Components    []callflows.Component `json:"components"`
	Functions     []Function            `json:"functions"`
	Builtins      []Builtin             `json:"builtins"`
	Providers     []string              `json:"providers"`
	TextToSpeech  bool                  `json:"text_to_speech"`
	SpeechToText  bool                  `json:"speech_to_text"`
	Keys          []string              `json:"keys"`
	DefaultLimits callflows.Limits      `json:"default_limits"`
	MaxLimits     callflows.Limits      `json:"max_limits"`
}

// Function is one function of the expression language.
type Function struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
}

// Builtin is a variable every flow can read.
type Builtin struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func (h *handlers) components(w http.ResponseWriter, r *http.Request) {
	out := Catalogue{Components: callflows.Components, Providers: Providers, Keys: callflows.Keys,
		DefaultLimits: callflows.DefaultLimits, MaxLimits: callflows.MaxLimits}
	out.TextToSpeech, out.SpeechToText = h.speechReady()
	for _, n := range expr.FunctionNames() {
		out.Functions = append(out.Functions, Function{Name: n, Signature: expr.Functions[n].Signature()})
	}
	for _, n := range callflows.BuiltinNames {
		out.Builtins = append(out.Builtins, Builtin{Name: n, Type: callflows.Builtins[n].String()})
	}
	kit.OK(w, r, out)
}

func (h *handlers) schema(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, callflows.DocumentSchema())
}

func (h *handlers) templates(w http.ResponseWriter, r *http.Request) {
	list := callflows.Templates()
	kit.OK(w, r, kit.Page[callflows.Template]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	s, err := callflows.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, s)
}

type settingsBody struct {
	AllowedNetworks      *[]string `json:"allowed_networks"`
	AllowHTTP            *bool     `json:"allow_http"`
	SMSPerFlowHour       *int      `json:"sms_per_flow_hour"`
	SMSPerRecipientDay   *int      `json:"sms_per_recipient_day"`
	MailsPerFlowHour     *int      `json:"mails_per_flow_hour"`
	MailsPerRecipientDay *int      `json:"mails_per_recipient_day"`
	PostsPerFlowHour     *int      `json:"posts_per_flow_hour"`
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsBody
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	s, err := callflows.LoadSettings(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if in.AllowedNetworks != nil {
		s.AllowedNetworks = *in.AllowedNetworks
	}
	if in.AllowHTTP != nil {
		s.AllowHTTP = *in.AllowHTTP
	}
	for _, x := range []struct{ in, to *int }{{in.SMSPerFlowHour, &s.SMSPerFlowHour}, {in.SMSPerRecipientDay, &s.SMSPerRecipientDay},
		{in.MailsPerFlowHour, &s.MailsPerFlowHour}, {in.MailsPerRecipientDay, &s.MailsPerRecipientDay}, {in.PostsPerFlowHour, &s.PostsPerFlowHour}} {
		if x.in != nil {
			*x.to = *x.in
		}
	}
	if s, err = callflows.CheckSettings(s); err != nil {
		fail(w, r, "", err)
		return
	}
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := callflows.SaveSettings(ctx, tx, s, time.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "call_flow.settings_updated", TargetType: "settings",
			TargetID: "call_flows", Details: map[string]any{"allowed_networks": s.AllowedNetworks, "allow_http": s.AllowHTTP,
				"sms_per_flow_hour": s.SMSPerFlowHour, "sms_per_recipient_day": s.SMSPerRecipientDay, "mails_per_flow_hour": s.MailsPerFlowHour,
				"mails_per_recipient_day": s.MailsPerRecipientDay, "posts_per_flow_hour": s.PostsPerFlowHour}})
	}); err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, s)
}
