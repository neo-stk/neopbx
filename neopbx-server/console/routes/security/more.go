package security

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// Feeds.

func (h *handlers) listFeeds(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 100)
	if !ok {
		return
	}
	items, total, err := security.ListFeeds(r.Context(), h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type feedIn struct {
	Name           *string `json:"name"`
	URL            *string `json:"url"`
	Enabled        *bool   `json:"enabled"`
	RefreshSeconds *int    `json:"refresh_seconds"`
}

func (f feedIn) fields() security.FeedFields {
	return security.FeedFields{Name: f.Name, URL: f.URL, Enabled: f.Enabled, RefreshSeconds: f.RefreshSeconds}
}

func (h *handlers) feedID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.security_feed_not_found", "security_feed_not_found")
}

// FeedAnswer is a feed with what its first fetch did.
type FeedAnswer struct {
	security.Feed
	// Fetch is the result of the fetch this request made, null when it
	// made none.
	Fetch *security.FeedResult `json:"fetch"`
	// FetchError is why that fetch failed, "" when it did not.
	FetchError string `json:"fetch_error"`
}

func (h *handlers) createFeed(w http.ResponseWriter, r *http.Request) {
	var in feedIn
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	var id int64
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = security.CreateFeed(ctx, tx, h.now(), in.fields()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.feed_added", TargetType: "security_feed",
			TargetID: routeutil.IDText(id), Details: map[string]any{"name": deref(in.Name), "url": deref(in.URL)}})
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	h.answerFeed(w, r, id, http.StatusCreated, in.Enabled == nil || *in.Enabled)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// answerFeed fetches the feed when fetch is set (never blocking the
// request's own address) and answers it.
func (h *handlers) answerFeed(w http.ResponseWriter, r *http.Request, id int64, status int, fetch bool) {
	ctx := r.Context()
	out := FeedAnswer{}
	if fetch {
		res, err := h.s.FetchFeed(ctx, id, kit.ClientIP(r))
		if err != nil && errors.Is(err, context.Canceled) {
			return
		}
		out.Fetch = &res
		if err != nil {
			out.FetchError = err.Error()
		}
	}
	f, err := security.GetFeed(ctx, h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	out.Feed = f
	kit.JSON(w, r, status, struct {
		Success bool       `json:"success"`
		Data    FeedAnswer `json:"data"`
	}{true, out})
}

func (h *handlers) updateFeed(w http.ResponseWriter, r *http.Request) {
	id, ok := h.feedID(w, r)
	if !ok {
		return
	}
	var in feedIn
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	changed := []string{}
	for name, set := range map[string]bool{"name": in.Name != nil, "url": in.URL != nil, "enabled": in.Enabled != nil, "refresh_seconds": in.RefreshSeconds != nil} {
		if set {
			changed = append(changed, name)
		}
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.UpdateFeed(ctx, tx, h.now(), id, in.fields()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.feed_changed", TargetType: "security_feed",
			TargetID: routeutil.IDText(id), Details: map[string]any{"changed": changed}})
	})
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	h.s.Changed(ctx)
	// A new address or a feed switched on is fetched at once.
	h.answerFeed(w, r, id, http.StatusOK, in.URL != nil || (in.Enabled != nil && *in.Enabled))
}

func (h *handlers) deleteFeed(w http.ResponseWriter, r *http.Request) {
	id, ok := h.feedID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	old, err := security.GetFeed(ctx, h.d.Store, id)
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.DeleteFeed(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.feed_removed", TargetType: "security_feed",
			TargetID: routeutil.IDText(id), Details: map[string]any{"name": old.Name}})
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.s.Changed(ctx)
	kit.OK(w, r, nil)
}

func (h *handlers) fetchFeed(w http.ResponseWriter, r *http.Request) {
	id, ok := h.feedID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if _, err := security.GetFeed(ctx, h.d.Store, id); err != nil {
		fail(w, r, "fetch", err)
		return
	}
	if err := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "security.feed_fetched", TargetType: "security_feed",
		TargetID: routeutil.IDText(id)}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	h.answerFeed(w, r, id, http.StatusOK, true)
}

// The password rules.

func (h *handlers) getPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := security.LoadPasswordPolicy(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "policy", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) savePolicy(w http.ResponseWriter, r *http.Request) {
	var p security.PasswordPolicy
	if !kit.Bind(w, r, &p) {
		return
	}
	if err := p.Check(); err != nil {
		fail(w, r, "policy", err)
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.SavePasswordPolicy(ctx, tx, h.now(), p); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.password_policy_changed", TargetType: "settings",
			TargetID: "password_policy", Details: map[string]any{"min_length": p.MinLength, "require_mixed_case": p.RequireMixedCase,
				"require_digit": p.RequireDigit, "require_symbol": p.RequireSymbol, "refuse_common": p.RefuseCommon, "refuse_username": p.RefuseUsername}})
	})
	if err != nil {
		fail(w, r, "policy", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) listWeak(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := security.ListWeakPasswords(r.Context(), h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// PasswordAllowed checks a new password of a local account against the
// password rules and answers the first rule it breaks with 400
// password_policy; it reports whether the password may be set. Call it
// after auth.CheckNewPassword.
func PasswordAllowed(w http.ResponseWriter, r *http.Request, q store.Querier, password, username string) bool {
	p, err := security.LoadPasswordPolicy(r.Context(), q)
	if err != nil {
		routeutil.Internal(w, r, "password policy", err)
		return false
	}
	problems := p.Problems(password, username)
	if len(problems) == 0 {
		return true
	}
	msg := kit.T(r, policyKeys[problems[0]], kit.Vars{"count": p.MinLength})
	kit.FailCode(w, r, http.StatusBadRequest, msg, "password_policy")
	return false
}

// policyKeys are the texts of the password rules, by the reason a
// password breaks one.
var policyKeys = map[string]string{
	security.PasswordTooShort:  "api_errors.password_policy_too_short",
	security.PasswordMixedCase: "api_errors.password_policy_mixed_case",
	security.PasswordDigit:     "api_errors.password_policy_digit",
	security.PasswordSymbol:    "api_errors.password_policy_symbol",
	security.PasswordCommon:    "api_errors.password_policy_common",
	security.PasswordUsername:  "api_errors.password_policy_username",
}

// ObservePassword is authn's password hook: it flags an account whose
// password breaks the rules at sign-in, and clears the flag when it
// meets them.
func ObservePassword(db *store.DB) func(ctx context.Context, a authn.Account, password string) {
	return func(ctx context.Context, a authn.Account, password string) {
		p, err := security.LoadPasswordPolicy(ctx, db)
		if err != nil {
			return
		}
		_ = security.FlagPassword(ctx, db, time.Now(), a.ID, a.PasswordHash, p.Problems(password, a.Username))
	}
}

// The limits of outside calls.

// LimitsAnswer is the server's limits, each department's own values, and
// for each department what applies.
type LimitsAnswer struct {
	Server      security.Limits          `json:"server"`
	Departments []DepartmentLimitsAnswer `json:"departments"`
}

// DepartmentLimitsAnswer is one department's own limits and the limits
// that apply to it.
type DepartmentLimitsAnswer struct {
	DepartmentID   string                    `json:"department_id"`
	DepartmentName string                    `json:"department_name"`
	Own            security.DepartmentLimits `json:"own"`
	Effective      security.Limits           `json:"effective"`
}

func (h *handlers) limitsAnswer(ctx context.Context) (LimitsAnswer, error) {
	server, err := security.ServerLimits(ctx, h.d.Store)
	if err != nil {
		return LimitsAnswer{}, err
	}
	own, err := security.ListDepartmentLimits(ctx, h.d.Store)
	if err != nil {
		return LimitsAnswer{}, err
	}
	byID := map[string]security.DepartmentLimits{}
	for _, d := range own {
		byID[d.DepartmentID] = d
	}
	rows, err := h.d.Store.Query(ctx, `SELECT id, name FROM departments ORDER BY lower(name), id`)
	if err != nil {
		return LimitsAnswer{}, err
	}
	defer rows.Close()
	out := LimitsAnswer{Server: server, Departments: []DepartmentLimitsAnswer{}}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return LimitsAnswer{}, err
		}
		key := routeutil.IDText(id)
		d, ok := byID[key]
		if !ok {
			d = security.DepartmentLimits{DepartmentID: key}
		}
		out.Departments = append(out.Departments, DepartmentLimitsAnswer{DepartmentID: key, DepartmentName: name, Own: d, Effective: server.Merge(d)})
	}
	return out, rows.Err()
}

func (h *handlers) getLimits(w http.ResponseWriter, r *http.Request) {
	out, err := h.limitsAnswer(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "limits", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) saveLimits(w http.ResponseWriter, r *http.Request) {
	var l security.Limits
	if !kit.Bind(w, r, &l) {
		return
	}
	if l.AllowedCountries == nil {
		l.AllowedCountries = []string{}
	}
	if err := l.Check(); err != nil {
		fail(w, r, "limits", err)
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.SaveServerLimits(ctx, tx, h.now(), l); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.call_limits_changed", TargetType: "settings",
			TargetID: "call_limits", Details: limitDetails(l)})
	})
	if err != nil {
		fail(w, r, "limits", err)
		return
	}
	h.refreshLimits(ctx)
	h.getLimits(w, r)
}

func limitDetails(l security.Limits) map[string]any {
	return map[string]any{"allowed_countries": l.AllowedCountries, "max_outbound_calls": l.MaxOutboundCalls,
		"max_call_seconds": l.MaxCallSeconds, "max_internal_call_seconds": l.MaxInternalCallSeconds, "daily_national_minutes": l.DailyNationalMinutes,
		"daily_mobile_minutes": l.DailyMobileMinutes, "daily_international_minutes": l.DailyInternationalMinutes}
}

func (h *handlers) refreshLimits(ctx context.Context) {
	if h.limits != nil {
		_ = h.limits.Refresh(ctx)
	}
	if h.d.Calling != nil {
		// The dry runs read the guard through the directory's routing.
		h.d.Calling.Changed()
	}
}

func (h *handlers) saveDepartmentLimits(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.department_not_found", "department_not_found")
	if !ok {
		return
	}
	var in security.DepartmentLimits
	if !kit.Bind(w, r, &in) {
		return
	}
	if err := in.Check(); err != nil {
		fail(w, r, "limits", err)
		return
	}
	ctx := r.Context()
	var n int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE id = ?`, id).Scan(&n); err != nil {
		routeutil.Internal(w, r, "limits", err)
		return
	}
	if n == 0 {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
		return
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := security.SaveDepartmentLimits(ctx, tx, h.now(), id, in); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "security.department_call_limits_changed", TargetType: "department",
			TargetID: routeutil.IDText(id), DepartmentID: id})
	})
	if err != nil {
		fail(w, r, "limits", err)
		return
	}
	h.refreshLimits(ctx)
	h.getLimits(w, r)
}

func (h *handlers) countries(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, security.CountryList())
}
