// Package callrecords is the API of the call record output
// (docs/call-records.md, package cdr): its settings and how it does, a
// test of the target, and sending dropped records again. The output takes
// every department's calls off the server, so all of it needs
// server.config, a permission only a role of the server has, and every
// change a step-up from a browser session. An API token has no step-up to
// give, so it changes neither the address the records go to nor makes the
// files go sooner.
package callrecords

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/cdr"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the routes and the job that writes the records.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Store == nil || d.CallRecords == nil {
		return
	}
	h := &handlers{d: d, a: a}
	config := d.RequirePermission("server.config")
	d.Router.Get("/api/settings/call-records", h.get, config)
	d.Router.Patch("/api/settings/call-records", h.save, config, a.StepUpForSessions)
	d.Router.Post("/api/settings/call-records/test", h.test, config, a.StepUpForSessions)
	d.Router.Post("/api/settings/call-records/resend", h.resend, config, a.StepUpForSessions)
	if d.Jobs != nil {
		d.Job("call record output", d.CallRecords.Run)
	}
}

type answer struct {
	cdr.Settings
	// AvailableFields are the fields a record may hold; Folder is where the
	// files are on the server.
	AvailableFields []string   `json:"available_fields"`
	Folder          string     `json:"folder"`
	Status          cdr.Status `json:"status"`
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, err := cdr.Load(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "call record settings", err)
		return
	}
	st, err := h.d.CallRecords.Status(ctx)
	if err != nil {
		routeutil.Internal(w, r, "call record status", err)
		return
	}
	kit.OK(w, r, answer{Settings: s, AvailableFields: cdr.FieldNames(), Folder: h.d.CallRecords.Dir(), Status: st})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) { h.answer(w, r) }

// change is what a save or a test sends; a member left out keeps its
// saved value.
type change struct {
	Enabled       *bool    `json:"enabled"`
	Mode          *string  `json:"mode"`
	Format        *string  `json:"format"`
	Fields        []string `json:"fields"`
	DepartmentID  *string  `json:"department_id"`
	FileName      *string  `json:"file_name"`
	MaxFileMB     *int     `json:"max_file_mb"`
	MaxTotalMB    *int     `json:"max_total_mb"`
	KeepDays      *int     `json:"keep_days"`
	Host          *string  `json:"host"`
	Port          *int     `json:"port"`
	TLS           *bool    `json:"tls"`
	CACertificate *string  `json:"ca_certificate"`
	AllowPlain    *bool    `json:"allow_plain"`
}

func set[T any](to *T, v *T) {
	if v != nil {
		*to = *v
	}
}

// changed reads the request over the saved settings and checks them, or
// answers why not. before are the saved ones.
func (h *handlers) changed(w http.ResponseWriter, r *http.Request) (s, before cdr.Settings, ok bool) {
	var in change
	if !kit.Bind(w, r, &in) {
		return s, before, false
	}
	s, err := cdr.Load(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "call record settings", err)
		return s, before, false
	}
	before = s
	set(&s.Enabled, in.Enabled)
	set(&s.Mode, in.Mode)
	set(&s.Format, in.Format)
	if in.Fields != nil {
		s.Fields = in.Fields
	}
	set(&s.DepartmentID, in.DepartmentID)
	set(&s.FileName, in.FileName)
	set(&s.MaxFileMB, in.MaxFileMB)
	set(&s.MaxTotalMB, in.MaxTotalMB)
	set(&s.KeepDays, in.KeepDays)
	set(&s.Host, in.Host)
	set(&s.Port, in.Port)
	set(&s.TLS, in.TLS)
	set(&s.CACertificate, in.CACertificate)
	set(&s.AllowPlain, in.AllowPlain)
	err = s.Check()
	if err == nil && s.DepartmentID != "" {
		id, ok := routeutil.ParseID(s.DepartmentID)
		if ok {
			_, ok, err = access.GetDepartment(r.Context(), h.d.Store, id)
		}
		if err == nil && !ok {
			err = &cdr.FieldError{Field: "department_id"}
		}
	}
	if errors.Is(err, cdr.ErrAddress) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.call_records_address_refused", "call_records_address_refused")
		return s, before, false
	}
	var fe *cdr.FieldError
	if errors.As(err, &fe) {
		if fe.Field == "allow_plain" {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.call_records_plain_refused", "call_records_plain_refused")
			return s, before, false
		}
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.call_records_setting_invalid", kit.Vars{"field": fe.Field}), "call_records_setting_invalid")
		return s, before, false
	}
	if err != nil {
		routeutil.Internal(w, r, "call record settings", err)
		return s, before, false
	}
	if p := authn.From(r); p != nil && p.Token != nil && !s.SameTarget(before) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.call_records_target_token", "call_records_target_token")
		return s, before, false
	}
	return s, before, true
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request) {
	keeping := h.a.Keeping()
	defer keeping.Done()
	s, before, ok := h.changed(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	sooner, err := h.goSooner(ctx, before, s)
	if err != nil {
		routeutil.Internal(w, r, "save call record settings", err)
		return
	}
	keep := []authn.Keep{{Name: "keep_days", Before: before.KeepDays, After: s.KeepDays, Less: sooner},
		{Name: "max_total_mb", Before: before.MaxTotalMB, After: s.MaxTotalMB, Less: s.MaxTotalMB < before.MaxTotalMB}}
	if !keeping.MayKeepLess(w, r, "call_records_keep_token", keep...) {
		return
	}
	details := map[string]any{"enabled": s.Enabled, "mode": s.Mode, "format": s.Format, "fields": s.Fields, "department_id": s.DepartmentID,
		"file_name": s.FileName, "max_file_mb": s.MaxFileMB, "max_total_mb": s.MaxTotalMB, "keep_days": s.KeepDays, "host": s.Host, "port": s.Port, "tls": s.TLS,
		"own_ca_certificate": s.CACertificate != "", "allow_plain": s.AllowPlain}
	authn.KeepAudit(details, keep...)
	action := "call_records.settings_updated"
	if !s.SameTarget(before) {
		// Records leave to another address from now on: an entry of its own
		// kind, to find and to filter by
		action = "call_records.target_changed"
		details["previous_mode"], details["previous_host"], details["previous_port"] = before.Mode, before.Host, before.Port
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := cdr.Save(ctx, tx, s, time.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "settings", TargetID: "call_records", Details: details})
	})
	if err != nil {
		routeutil.Internal(w, r, "save call record settings", err)
		return
	}
	h.answer(w, r)
}

// goSooner reports whether files are deleted under the new settings that
// stayed under the ones before: records that a billing program has not
// fetched are gone for good once the journal has deleted their calls.
func (h *handlers) goSooner(ctx context.Context, before, s cdr.Settings) (bool, error) {
	if s.KeepDays == before.KeepDays {
		return false, nil
	}
	journal, err := calling.RetentionDays(ctx, h.d.Store)
	if errors.Is(err, calling.ErrRetentionSetting) {
		journal, err = 0, nil // the journal deletes nothing then
	}
	if err != nil {
		return false, err
	}
	days := func(keep int) int {
		if keep == 0 {
			keep = journal
		}
		if keep == 0 {
			return math.MaxInt
		}
		return keep
	}
	return days(s.KeepDays) < days(before.KeepDays), nil
}

// test opens the target of the settings sent, over the saved ones, and
// closes it again: no record goes out and nothing is saved.
func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	s, _, ok := h.changed(w, r)
	if !ok {
		return
	}
	code := h.d.CallRecords.Test(r.Context(), s)
	kit.OK(w, r, struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}{code == "", code})
}

// resend puts the dropped records back into the queue.
func (h *handlers) resend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		n, err := cdr.Resend(ctx, tx)
		if err != nil || n == 0 {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "call_records.resent", TargetType: "settings", TargetID: "call_records",
			Details: map[string]any{"count": n}})
	})
	if err != nil {
		routeutil.Internal(w, r, "send call records again", err)
		return
	}
	h.answer(w, r)
}
