// Package webhooks holds the routes of the webhooks and the event
// catalogue (docs/webhooks.md). Webhooks are server settings: seeing them
// takes integration.view, changing them integration.edit from a system
// role, and changes from a browser session a step-up (decisions P26 and
// P34). The test button and redelivery are no settings changes and need
// no step-up. The events carry people's data, so subscribing a webhook to
// a group of events and reading the request bodies of its deliveries also
// need the permission over that group's data (decision P130,
// webhooks.ViewPermission). One check decides it, webhooks.MayRead, from
// an event's type and the department it came from (P151b): for a webhook's
// events that is the webhook's department, for a delivery the department
// of its event. A webhook belongs to its department, not to whoever made
// it: changing where its deliveries go (address, allowed networks,
// department, secret) and switching it on need the permission over every
// event type it carried and carries, in the department it was in and the
// one it goes to (P151, P151a, P151b). A test delivery carries sample data
// and needs only the integration permission.
package webhooks

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

type handlers struct {
	d *kit.Deps
	s *webhooks.Service
}

// Register adds the routes. s may be nil on a server without a store; the
// group is then not registered.
func Register(d *kit.Deps, a *authn.Service, s *webhooks.Service) {
	if s == nil {
		return
	}
	h := &handlers{d: d, s: s}
	view, edit := d.RequirePermission("integration.view"), d.RequirePermission("integration.edit")
	d.Router.Get("/api/event-types", h.eventTypes, d.RequireAuth)
	d.Router.Get("/api/webhooks", h.list, view)
	d.Router.Post("/api/webhooks", h.create, edit, a.StepUpForSessions)
	d.Router.Get("/api/webhooks/{id}", h.get, view)
	d.Router.Patch("/api/webhooks/{id}", h.update, edit, a.StepUpForSessions)
	d.Router.Delete("/api/webhooks/{id}", h.remove, edit, a.StepUpForSessions)
	d.Router.Post("/api/webhooks/{id}/secret", h.rotate, edit, a.StepUpForSessions)
	d.Router.Post("/api/webhooks/{id}/test", h.test, edit)
	d.Router.Get("/api/webhooks/{id}/deliveries", h.deliveries, view)
	d.Router.Get("/api/webhooks/{id}/deliveries/{delivery_id}", h.delivery, view)
	d.Router.Post("/api/webhooks/{id}/deliveries/{delivery_id}/redeliver", h.redeliver, edit)
}

// EventTypeOut is an entry of the catalogue as the API answers it.
type EventTypeOut struct {
	Type         string `json:"type"`
	Group        string `json:"group"`
	Subscribable bool   `json:"subscribable"`
	// Description is a sentence in the request's language.
	Description string `json:"description"`
	// Example is an example of the event's data.
	Example any `json:"example"`
}

// DescriptionKey is the language key of a type's description.
func DescriptionKey(typ string) string {
	return "server.events." + strings.NewReplacer(".", "_").Replace(typ)
}

func (h *handlers) eventTypes(w http.ResponseWriter, r *http.Request) {
	out := make([]EventTypeOut, 0, len(webhooks.Catalogue))
	for _, t := range webhooks.Catalogue {
		out = append(out, EventTypeOut{Type: t.Type, Group: t.Group, Subscribable: t.Subscribable,
			Description: kit.T(r, DescriptionKey(t.Type), nil), Example: t.Example()})
	}
	kit.OK(w, r, kit.Page[EventTypeOut]{Items: out, Total: len(out), Limit: len(out)})
}

// problem answers a refusal of the webhooks store.
func problem(w http.ResponseWriter, r *http.Request, where string, err error) {
	codes := []struct {
		err    error
		status int
		code   string
	}{
		{webhooks.ErrNotFound, http.StatusNotFound, "webhook_not_found"},
		{webhooks.ErrNoDeliver, http.StatusNotFound, "delivery_not_found"},
		{webhooks.ErrName, http.StatusBadRequest, "webhook_name_invalid"},
		{webhooks.ErrURL, http.StatusBadRequest, "webhook_url_invalid"},
		{webhooks.ErrEvents, http.StatusBadRequest, "webhook_events_invalid"},
		{webhooks.ErrNetworks, http.StatusBadRequest, "networks_invalid"},
		{webhooks.ErrDept, http.StatusBadRequest, "department_invalid"},
	}
	for _, c := range codes {
		if errors.Is(err, c.err) {
			routeutil.Fail(w, r, c.status, "api_errors."+c.code, c.code)
			return
		}
	}
	routeutil.Internal(w, r, where, err)
}

// webhookID reads the webhook in the path; a bad id answers 404.
func webhookID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := webhooks.ParseID(r.PathValue("id"))
	if !ok {
		problem(w, r, "", webhooks.ErrNotFound)
	}
	return id, ok
}

// mayEvents answers 403 webhook_events_not_allowed and reports false when
// the person may not read one of the event types from the department
// (webhooks.MayRead).
func mayEvents(w http.ResponseWriter, r *http.Request, types []string, department int64) bool {
	g := authn.Grants(r)
	for _, typ := range types {
		if !webhooks.MayRead(g, typ, department) {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.webhook_events_not_allowed", "webhook_events_not_allowed")
			return false
		}
	}
	return true
}

// shown leaves out what a delivery sent and got back when the person may
// not see the data of its event, by its type and the department it came
// from: they see that it happened, when, and how it ended.
func shown(r *http.Request, d webhooks.Delivery) webhooks.Delivery {
	if webhooks.MayRead(authn.Grants(r), d.EventType, d.EventDepartment()) {
		return d
	}
	d.Request.Body = ""
	if d.Response != nil {
		answer := *d.Response
		answer.Body = ""
		d.Response = &answer
	}
	d.BodyHidden = true
	return d
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	items, total, err := webhooks.List(r.Context(), h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list webhooks", err)
		return
	}
	kit.OK(w, r, kit.Page[webhooks.Webhook]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	hook, err := webhooks.Get(r.Context(), h.d.Store, id)
	if err != nil {
		problem(w, r, "read webhook", err)
		return
	}
	kit.OK(w, r, hook)
}

// webhookIn is the body of create and update. Every member is optional on
// update.
type webhookIn struct {
	Name            *string   `json:"name"`
	URL             *string   `json:"url"`
	Events          *[]string `json:"events"`
	DepartmentID    *string   `json:"department_id"`
	AllowedNetworks *[]string `json:"allowed_networks"`
	Enabled         *bool     `json:"enabled"`
}

// apply puts the members that were sent over an input.
func (in webhookIn) apply(w http.ResponseWriter, r *http.Request, base webhooks.Input) (webhooks.Input, bool) {
	if in.Name != nil {
		base.Name = *in.Name
	}
	if in.URL != nil {
		base.URL = *in.URL
	}
	if in.Events != nil {
		base.Events = *in.Events
	}
	if in.AllowedNetworks != nil {
		base.AllowedNetworks = *in.AllowedNetworks
	}
	if in.Enabled != nil {
		base.Enabled = *in.Enabled
	}
	if in.DepartmentID != nil {
		base.DepartmentID = 0
		if *in.DepartmentID != "" {
			id, ok := webhooks.ParseID(*in.DepartmentID)
			if !ok {
				problem(w, r, "", webhooks.ErrDept)
				return base, false
			}
			base.DepartmentID = id
		}
	}
	return base, true
}

func inputOf(hook webhooks.Webhook) webhooks.Input {
	return webhooks.Input{Name: hook.Name, URL: hook.URL, Events: hook.Events, DepartmentID: hook.Department(),
		AllowedNetworks: hook.AllowedNetworks, Enabled: hook.Enabled}
}

// WithSecret is a webhook with its secret, answered once: on create and
// on a new secret.
type WithSecret struct {
	Webhook webhooks.Webhook `json:"webhook"`
	Secret  string           `json:"secret"`
}

// details are the members of a webhook the audit entry names.
func details(hook webhooks.Webhook) map[string]any {
	return map[string]any{"name": hook.Name, "url": redactURL(hook.URL), "events": hook.Events,
		"department_id": hook.DepartmentID, "enabled": hook.Enabled}
}

// redactURL leaves the query out of an address in the audit log: it can
// hold a key.
func redactURL(raw string) string {
	base, _, _ := strings.Cut(raw, "?")
	return base
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in webhookIn
	if !kit.Bind(w, r, &in) {
		return
	}
	input, ok := in.apply(w, r, webhooks.Input{Enabled: true})
	if !ok || !mayEvents(w, r, input.Events, input.DepartmentID) {
		return
	}
	var out WithSecret
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if out.Webhook, out.Secret, err = h.s.Create(r.Context(), tx, input); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "webhook.created", TargetType: "webhook", TargetID: out.Webhook.ID,
			DepartmentID: out.Webhook.Department(), Details: details(out.Webhook)})
	})
	if err != nil {
		problem(w, r, "create webhook", err)
		return
	}
	h.s.Changed()
	kit.Created(w, r, out)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	var in webhookIn
	if !kit.Bind(w, r, &in) {
		return
	}
	var out webhooks.Webhook
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		old, err := webhooks.Get(r.Context(), tx, id)
		if err != nil {
			return err
		}
		input, ok := in.apply(w, r, inputOf(old))
		if !ok {
			return errAnswered
		}
		// Changing where the deliveries go (address, networks,
		// department) or switching it on needs the permission over the
		// events it carried, in the department it was in, and over the
		// ones it carries, in the department it goes to (P151a, P151b);
		// else over the events added
		where := input.URL != old.URL || !slices.Equal(input.AllowedNetworks, old.AllowedNetworks) ||
			input.DepartmentID != old.Department() || (input.Enabled && !old.Enabled)
		if where && !mayEvents(w, r, old.Events, old.Department()) {
			return errAnswered
		}
		check := input.Events
		if !where {
			check = nil
			for _, typ := range input.Events {
				if !slices.Contains(old.Events, typ) {
					check = append(check, typ)
				}
			}
		}
		if !mayEvents(w, r, check, input.DepartmentID) {
			return errAnswered
		}
		if out, err = h.s.Update(r.Context(), tx, id, input); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "webhook.updated", TargetType: "webhook", TargetID: out.ID,
			DepartmentID: out.Department(), Details: details(out)})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if err != nil {
		problem(w, r, "update webhook", err)
		return
	}
	h.s.Changed()
	kit.OK(w, r, out)
}

var errAnswered = errors.New("answered")

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		old, err := h.s.Delete(r.Context(), tx, id)
		if err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "webhook.deleted", TargetType: "webhook", TargetID: old.ID,
			DepartmentID: old.Department(), Details: map[string]any{"name": old.Name, "url": redactURL(old.URL)}})
	})
	if err != nil {
		problem(w, r, "delete webhook", err)
		return
	}
	h.s.Changed()
	kit.OK(w, r, nil)
}

func (h *handlers) rotate(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	var out WithSecret
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		// A new secret lets its holder take the events as the receiver:
		// only for whoever may read all of them (P151)
		old, err := webhooks.Get(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if !mayEvents(w, r, old.Events, old.Department()) {
			return errAnswered
		}
		if out.Webhook, out.Secret, err = h.s.RotateSecret(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "webhook.secret_rotated", TargetType: "webhook", TargetID: out.Webhook.ID,
			DepartmentID: out.Webhook.Department(), Details: map[string]any{"name": out.Webhook.Name}})
	})
	if errors.Is(err, errAnswered) {
		return
	}
	if err != nil {
		problem(w, r, "rotate secret", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	by := ""
	if p := authn.From(r); p != nil {
		by = p.Account.Username
	}
	d, err := h.s.Test(r.Context(), id, by)
	if err != nil {
		problem(w, r, "test webhook", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "webhook.tested", d.WebhookID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "webhook.tested", TargetType: "webhook", TargetID: d.WebhookID,
			Details: map[string]any{"delivery_id": d.ID, "status": d.Status}})
	})
	kit.OK(w, r, d)
}

func (h *handlers) deliveries(w http.ResponseWriter, r *http.Request) {
	id, ok := webhookID(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", webhooks.StatusPending, webhooks.StatusSucceeded, webhooks.StatusFailed, webhooks.StatusCancelled:
	default:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
		return
	}
	if _, err := webhooks.Get(r.Context(), h.d.Store, id); err != nil {
		problem(w, r, "read webhook", err)
		return
	}
	items, total, err := webhooks.Deliveries(r.Context(), h.d.Store, id, status, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list deliveries", err)
		return
	}
	for i := range items {
		items[i] = shown(r, items[i])
	}
	kit.OK(w, r, kit.Page[webhooks.Delivery]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func deliveryID(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	hook, ok := webhookID(w, r)
	if !ok {
		return 0, 0, false
	}
	id, ok := webhooks.ParseID(r.PathValue("delivery_id"))
	if !ok {
		problem(w, r, "", webhooks.ErrNoDeliver)
	}
	return hook, id, ok
}

func (h *handlers) delivery(w http.ResponseWriter, r *http.Request) {
	hook, id, ok := deliveryID(w, r)
	if !ok {
		return
	}
	d, err := webhooks.GetDelivery(r.Context(), h.d.Store, hook, id)
	if err != nil {
		problem(w, r, "read delivery", err)
		return
	}
	kit.OK(w, r, shown(r, d))
}

func (h *handlers) redeliver(w http.ResponseWriter, r *http.Request) {
	hook, id, ok := deliveryID(w, r)
	if !ok {
		return
	}
	// A redelivery sends the delivery's event again: only for whoever may
	// read it, by its type and the department it came from (P151b). The
	// webhook sends it only while it still reaches the event
	// (webhooks.Webhook.Reaches)
	old, err := webhooks.GetDelivery(r.Context(), h.d.Store, hook, id)
	if err != nil {
		problem(w, r, "read delivery", err)
		return
	}
	if !mayEvents(w, r, []string{old.EventType}, old.EventDepartment()) {
		return
	}
	d, err := h.s.Redeliver(r.Context(), hook, id)
	if err != nil {
		problem(w, r, "redeliver", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "webhook.redelivered", d.WebhookID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "webhook.redelivered", TargetType: "webhook", TargetID: d.WebhookID,
			Details: map[string]any{"delivery_id": d.ID, "event_type": d.EventType}})
	})
	kit.OK(w, r, shown(r, d))
}
