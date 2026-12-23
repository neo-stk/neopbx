// Package security holds the routes of the attack protection
// (docs/security.md): the address list, the thresholds of the automatic
// blocks, the feeds, the security events, the password rules and the
// limits of outside calls. It also holds the pipeline's step that refuses
// blocked addresses (Middleware) and the check of new passwords other
// route groups call (PasswordAllowed).
//
// Every route asks for server.config, a system permission. Changes need a
// step-up in a browser session and none with an API token (decision P26),
// and write an audit entry. No change made here can block the address of
// the request that makes it.
package security

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

type handlers struct {
	d      *kit.Deps
	s      *security.Service
	limits *security.CallLimits
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service, s *security.Service, limits *security.CallLimits) {
	h := &handlers{d: d, s: s, limits: limits}
	need := d.RequirePermission("server.config")
	step := a.StepUpForSessions
	d.Router.Get("/api/security/status", h.status, need)
	d.Router.Get("/api/security/addresses", h.listAddresses, need)
	d.Router.Post("/api/security/addresses", h.createAddress, need, step)
	d.Router.Post("/api/security/addresses/check", h.checkAddress, need)
	d.Router.Post("/api/security/addresses/remove", h.removeAddresses, need, step)
	d.Router.Get("/api/security/addresses/{id}", h.getAddress, need)
	d.Router.Patch("/api/security/addresses/{id}", h.updateAddress, need, step)
	d.Router.Delete("/api/security/addresses/{id}", h.deleteAddress, need, step)
	d.Router.Get("/api/security/settings", h.getSettings, need)
	d.Router.Patch("/api/security/settings", h.saveSettings, need, step)
	d.Router.Get("/api/security/events", h.listEvents, need)
	d.Router.Get("/api/security/feeds", h.listFeeds, need)
	d.Router.Post("/api/security/feeds", h.createFeed, need, step)
	d.Router.Patch("/api/security/feeds/{id}", h.updateFeed, need, step)
	d.Router.Delete("/api/security/feeds/{id}", h.deleteFeed, need, step)
	d.Router.Post("/api/security/feeds/{id}/fetch", h.fetchFeed, need)
	d.Router.Get("/api/security/password-policy", h.getPolicy, need)
	d.Router.Put("/api/security/password-policy", h.savePolicy, need, step)
	d.Router.Get("/api/security/weak-passwords", h.listWeak, need)
	d.Router.Get("/api/security/call-limits", h.getLimits, need)
	d.Router.Put("/api/security/call-limits", h.saveLimits, need, step)
	d.Router.Put("/api/security/call-limits/departments/{id}", h.saveDepartmentLimits, need, step)
	d.Router.Get("/api/security/countries", h.countries, need)
}

func (h *handlers) now() time.Time { return time.Now() }

func page[T any](items []T, total, limit, offset int) kit.Page[T] {
	return kit.Page[T]{Items: items, Total: total, Limit: limit, Offset: offset}
}

// fail answers the package's errors with their texts.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	var set *security.ErrSetting
	var lim *security.ErrLimits
	switch {
	case errors.Is(err, security.ErrNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.security_entry_not_found", "security_entry_not_found")
	case errors.Is(err, security.ErrExists):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.security_entry_exists", "security_entry_exists")
	case errors.Is(err, security.ErrTooWide):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_address_too_wide", "security_address_too_wide")
	case errors.Is(err, security.ErrProtected):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_address_protected", "security_address_protected")
	case errors.Is(err, security.ErrAddress):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_address_invalid", "security_address_invalid")
	case errors.Is(err, security.ErrAction):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_action_invalid", "security_action_invalid")
	case errors.Is(err, security.ErrReason):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_reason_invalid", "security_reason_invalid")
	case errors.Is(err, security.ErrExpiry):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_expiry_past", "security_expiry_past")
	case errors.Is(err, security.ErrFeedNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.security_feed_not_found", "security_feed_not_found")
	case errors.Is(err, security.ErrFeedURL):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_feed_url_invalid", "security_feed_url_invalid")
	case errors.Is(err, security.ErrFeedName):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_feed_name_invalid", "security_feed_name_invalid")
	case errors.Is(err, security.ErrFeedRefresh), errors.As(err, &set), errors.As(err, &lim), errors.Is(err, security.ErrPolicy):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.setting_out_of_range", "setting_out_of_range")
	case errors.Is(err, security.ErrRequestLimitLow):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_request_limit_low", "security_request_limit_low")
	case errors.Is(err, security.ErrFeedCount):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.security_feed_limit", "security_feed_limit")
	default:
		routeutil.Internal(w, r, where, err)
	}
}

// locksOut answers 409 when the change would block the request's own
// address, and reports whether it did.
func (h *handlers) locksOut(w http.ResponseWriter, r *http.Request, change func([]security.Rule) []security.Rule) bool {
	blocked, err := h.s.WouldBlock(r.Context(), kit.ClientIP(r), change)
	if err != nil {
		routeutil.Internal(w, r, "check", err)
		return true
	}
	if blocked {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.security_locks_you_out", "security_locks_you_out")
		return true
	}
	return false
}

// Status is the state of the protection.
type Status struct {
	BlockedEntries int `json:"blocked_entries"`
	AllowedEntries int `json:"allowed_entries"`
	FeedNetworks   int `json:"feed_networks"`
	// ACLDeny and ACLPermit are the networks the last configuration of
	// Asterisk denies and permits; ACLLeftOut counts feed networks left
	// out because the ACL was full.
	ACLDeny    int `json:"acl_deny"`
	ACLPermit  int `json:"acl_permit"`
	ACLLeftOut int `json:"acl_left_out"`
	// SIPEvents says whether Asterisk's security events reach the server:
	// "connected", "disconnected", or "off" without Asterisk or with
	// NEOPBX_ASTERISK_AMI_PORT 0.
	SIPEvents string `json:"sip_events"`
	// SIPBlock says how blocked addresses' SIP packets are kept out: the
	// firewall set or Asterisk's ACL (decision P154).
	SIPBlock    security.SIPBlockStatus `json:"sip_block"`
	YourAddress string                  `json:"your_address"`
	// YourAddressKnown says whether the request's address is spared from
	// automatic blocks (Settings.TrustKnownAddresses).
	YourAddressKnown bool `json:"your_address_known"`
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var st Status
	if err := h.d.Store.QueryRow(ctx, `SELECT
		COALESCE(SUM(CASE WHEN action = 'block' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN action = 'allow' THEN 1 ELSE 0 END), 0)
		FROM security_addresses WHERE expires_at IS NULL OR expires_at > ?`, store.TimeValue(h.now())).Scan(&st.BlockedEntries, &st.AllowedEntries); err != nil {
		routeutil.Internal(w, r, "status", err)
		return
	}
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM security_feed_addresses a JOIN security_feeds f ON f.id = a.feed_id
		WHERE f.enabled = 1`).Scan(&st.FeedNetworks); err != nil {
		routeutil.Internal(w, r, "status", err)
		return
	}
	st.ACLDeny, st.ACLPermit, st.ACLLeftOut = security.ACLStatus()
	st.SIPEvents = "off"
	if configured, connected := h.s.SIPWatching(); configured {
		st.SIPEvents = map[bool]string{true: "connected", false: "disconnected"}[connected]
	}
	st.SIPBlock = h.s.SIPBlockStatus()
	st.YourAddress = kit.ClientIP(r)
	st.YourAddressKnown = h.s.Known(st.YourAddress)
	kit.OK(w, r, st)
}

// The address list.

func (h *handlers) listAddresses(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := security.Filter{Action: q.Get("action"), Source: q.Get("source"), Query: strings.TrimSpace(q.Get("q")), Contains: strings.TrimSpace(q.Get("contains"))}
	if f.Action != "" && f.Action != security.ActionAllow && f.Action != security.ActionBlock {
		routeutil.BadFilter(w, r, "action")
		return
	}
	items, total, err := security.ListEntries(r.Context(), h.d.Store, h.now(), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

func (h *handlers) entryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.security_entry_not_found", "security_entry_not_found")
}

func (h *handlers) getAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	e, err := security.GetEntry(r.Context(), h.d.Store, id)
	if err == nil && e.ExpiresAt != nil && !e.ExpiresAt.After(h.now()) {
		err = security.ErrNotFound
	}
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, e)
}

// readExpiry reads an expires_at member: absent keeps (nil, false), null
// means never (zero time), a time in the API's form sets it.
func readExpiry(raw json.RawMessage) (*time.Time, bool, error) {
	if raw == nil {
		return nil, false, nil
	}
	if string(raw) == "null" {
		t := time.Time{}
		return &t, true, nil
	}
	var t httpx.Time
	if err := json.Unmarshal(raw, &t); err != nil || t.IsZero() {
		return nil, true, security.ErrExpiry
	}
	v := t.Time
	return &v, true, nil
}

func (h *handlers) createAddress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action    string          `json:"action"`
		Address   string          `json:"address"`
		Reason    string          `json:"reason"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	expires, _, err := readExpiry(in.ExpiresAt)
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	n, err := security.ParseAddress(in.Address)
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	if in.Action != security.ActionAllow && in.Action != security.ActionBlock {
		fail(w, r, "create", security.ErrAction)
		return
	}
	if in.Action == security.ActionBlock && h.locksOut(w, r, func(rules []security.Rule) []security.Rule {
		for _, p := range n.Prefixes {
			rules = append(rules, security.Rule{Action: security.ActionBlock, Prefix: p, EntryID: "new"})
		}
		return rules
	}) {
		return
	}
	actor := authn.Actor(r)
	ne := security.NewEntry{Action: in.Action, Address: in.Address, Reason: in.Reason, Source: security.SourceManual,
		CreatedByID: actor.ID, CreatedByName: actor.Name}
	if expires != nil {
		ne.ExpiresAt = *expires
	}
	ctx := r.Context()
	var id int64
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = security.CreateEntry(ctx, tx, h.now(), ne); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "security.address_added", TargetType: "security_address",
			TargetID: routeutil.IDText(id), Details: map[string]any{"action": in.Action, "address": n.Text, "reason": strings.TrimSpace(in.Reason)}})
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	h.s.Changed(ctx)
	e, err := security.GetEntry(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, e)
}

func (h *handlers) updateAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason    *string         `json:"reason"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	expires, _, err := readExpiry(in.ExpiresAt)
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	ctx := r.Context()
	old, err := security.GetEntry(ctx, h.d.Store, id)
	if err == nil && old.ExpiresAt != nil && !old.ExpiresAt.After(h.now()) {
		err = security.ErrNotFound
	}
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	// An allow entry whose new expiry is earlier than now is refused
	// below; one that ends later never locks anybody out now.
	changed := []string{}
	if in.Reason != nil {
		changed = append(changed, "reason")
	}
	if expires != nil {
		changed = append(changed, "expires_at")
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.UpdateEntry(ctx, tx, h.now(), id, in.Reason, expires); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.address_changed", TargetType: "security_address",
			TargetID: routeutil.IDText(id), Details: map[string]any{"address": old.Address, "changed": changed}})
	})
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	h.s.Changed(ctx)
	e, err := security.GetEntry(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, e)
}

func (h *handlers) deleteAddress(w http.ResponseWriter, r *http.Request) {
	id, ok := h.entryID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	old, err := security.GetEntry(ctx, h.d.Store, id)
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	if old.Action == security.ActionAllow && h.locksOut(w, r, func(rules []security.Rule) []security.Rule {
		out := rules[:0]
		for _, rule := range rules {
			if rule.EntryID != old.ID {
				out = append(out, rule)
			}
		}
		return out
	}) {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.DeleteEntry(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.address_removed", TargetType: "security_address",
			TargetID: routeutil.IDText(id), Details: map[string]any{"action": old.Action, "address": old.Address, "source": old.Source}})
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.s.Changed(ctx)
	kit.OK(w, r, nil)
}

// maxAuditAddresses is how many removed addresses one audit entry names.
const maxAuditAddresses = 100

// removeAddresses answers POST /api/security/addresses/remove: the entries
// of ids, or every entry of a source. All of them go or none: a selection
// whose allow entries keep the request's own address reachable is refused.
// An entry that is gone already is left out of the count.
func (h *handlers) removeAddresses(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []string `json:"ids"`
		Source string   `json:"source"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	sel := security.Selection{Source: in.Source}
	for _, s := range in.IDs {
		id, ok := routeutil.ParseID(s)
		if !ok {
			fail(w, r, "delete", security.ErrNotFound)
			return
		}
		sel.IDs = append(sel.IDs, id)
	}
	if (len(sel.IDs) == 0) == (sel.Source == "") || len(sel.IDs) > security.MaxRemove ||
		sel.Source != "" && !slices.Contains(security.Sources, sel.Source) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.security_selection_invalid", "security_selection_invalid")
		return
	}
	ctx := r.Context()
	picked, err := security.SelectEntries(ctx, h.d.Store, sel)
	if err != nil {
		routeutil.Internal(w, r, "delete", err)
		return
	}
	gone, allows := map[string]bool{}, false
	for _, e := range picked {
		gone[e.ID] = true
		allows = allows || e.Action == security.ActionAllow
	}
	if allows && h.locksOut(w, r, func(rules []security.Rule) []security.Rule {
		return slices.DeleteFunc(rules, func(rule security.Rule) bool { return gone[rule.EntryID] })
	}) {
		return
	}
	addresses := []string{}
	removed := 0
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		// Only what was checked above goes, so an allow entry somebody adds
		// meanwhile stays
		for _, e := range picked {
			id, _ := routeutil.ParseID(e.ID)
			err := security.DeleteEntry(ctx, tx, id)
			if errors.Is(err, security.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if removed++; len(addresses) < maxAuditAddresses {
				addresses = append(addresses, e.Address)
			}
		}
		if removed == 0 {
			return nil
		}
		details := map[string]any{"count": removed, "addresses": addresses}
		if sel.Source != "" {
			details["source"] = sel.Source
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.addresses_removed", TargetType: "security_address", Details: details})
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	if removed > 0 {
		h.s.Changed(ctx)
	}
	kit.OK(w, r, map[string]int{"removed": removed})
}

// CheckAnswer says what the list does with an address.
type CheckAnswer struct {
	Address string  `json:"address"`
	Action  string  `json:"action"`
	EntryID *string `json:"entry_id"`
	FeedID  *string `json:"feed_id"`
	// Known says the address is spared from automatic blocks while
	// Settings.TrustKnownAddresses is on.
	Known bool `json:"known"`
}

func (h *handlers) checkAddress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address string `json:"address"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	a, ok := security.ParseIP(in.Address)
	if !ok {
		fail(w, r, "check", security.ErrAddress)
		return
	}
	v := h.s.Check(a.String())
	out := CheckAnswer{Address: a.String(), Action: v.Action, Known: h.s.Known(a.String())}
	if out.Action == "" {
		out.Action = "none"
	}
	if v.EntryID != "" {
		out.EntryID = &v.EntryID
	}
	if v.FeedID != "" {
		out.FeedID = &v.FeedID
	}
	kit.OK(w, r, out)
}

// The thresholds.

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, h.s.Settings())
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	set := h.s.Settings()
	if !kit.Bind(w, r, &set) {
		return
	}
	if set.NotifyTo == nil {
		set.NotifyTo = []string{}
	}
	for i := range set.NotifyTo {
		set.NotifyTo[i] = strings.TrimSpace(set.NotifyTo[i])
	}
	ctx := r.Context()
	if err := set.Check(); err != nil {
		fail(w, r, "settings", err)
		return
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error { return h.s.SaveSettings(ctx, tx, authn.Actor(r), set) })
	if err != nil {
		fail(w, r, "settings", err)
		return
	}
	h.s.SettingsChanged(ctx)
	kit.OK(w, r, h.s.Settings())
}

// The events.

func (h *handlers) listEvents(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	items, total, err := security.ListEvents(r.Context(), h.d.Store, security.EventFilter{Kind: q.Get("kind"), Address: q.Get("address")}, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}
