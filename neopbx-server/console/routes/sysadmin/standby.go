package sysadmin

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
)

// Standby is GET /api/system/standby: the settings and what the standby
// knows.
type Standby struct {
	Role               string `json:"role"`
	ActiveURL          string `json:"active_url"`
	TargetID           string `json:"target_id"`
	SyncMinutes        int    `json:"sync_minutes"`
	ProbeSeconds       int    `json:"probe_seconds"`
	FailuresToTakeOver int    `json:"failures_to_take_over"`
	AutoTakeOver       bool   `json:"auto_take_over"`
	// Witness says whether an automatic takeover looks for the active server's
	// signs of life on the backup target first.
	Witness bool `json:"witness"`
	// WitnessDecided is false for an automatic takeover from before there was a
	// witness, until somebody turns it on or leaves it off.
	WitnessDecided bool   `json:"witness_decided"`
	Hook           string `json:"hook"`
	PassphraseSet  bool   `json:"passphrase_set"`
	// Running says whether this start runs as a standby (without
	// Asterisk); a role saved since applies at the next start.
	Running bool         `json:"running"`
	State   StandbyState `json:"state"`
	// OtherActive is another server that took over from this one, null for none.
	OtherActive *OtherActive `json:"other_active"`
}

// OtherActive is another server that says it is the active one in this one's
// place.
type OtherActive struct {
	// State is "stepped_back", when this server signed its lines out,
	// "no_lines", when the other one does not say any more that it has them (Since
	// is when it last did), or "both_active".
	State string     `json:"state"`
	Since httpx.Time `json:"since"`
	// ActiveURL and TargetID are what this server would have as its standby: its
	// own address, which moved, and the target its schedule copies to.
	ActiveURL string `json:"active_url"`
	TargetID  string `json:"target_id"`
}

func (h *handlers) otherActive(ctx context.Context) (*OtherActive, error) {
	state, since := h.d.Pair.Other()
	if state == "" {
		return nil, nil
	}
	out := &OtherActive{State: state, Since: httpx.TimeOf(since)}
	if h.d.Config != nil {
		out.ActiveURL = h.d.Config.PublicURL
	}
	sch, err := h.schedule(ctx)
	if len(sch.TargetIDs) > 0 {
		out.TargetID = routeutil.IDText(sch.TargetIDs[0])
	}
	return out, err
}

// schedule is the backup schedule.
func (h *handlers) schedule(ctx context.Context) (backup.Schedule, error) {
	return h.backups().Schedule(ctx)
}

func (h *handlers) schedulePassphrase(ctx context.Context) (string, error) {
	return h.backups().SchedulePassphrase(ctx)
}

func (h *handlers) backups() *backup.Service {
	return backup.NewService(backup.Options{Env: backup.Env{Config: h.d.Config, Store: h.d.Store}, Sealer: h.sealer()})
}

// goOn answers POST /api/system/standby/go-on: a person says that this server
// is the active one, and the other one steps back.
func (h *handlers) goOn(w http.ResponseWriter, r *http.Request) {
	err := h.d.Pair.GoOn(r.Context())
	if errors.Is(err, failover.ErrNoOther) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.standby_no_other", "standby_no_other")
		return
	}
	if err != nil {
		h.standbyFail(w, r, err)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "standby.goes_on", TargetType: "server"}); err != nil {
		log.Printf("WARN: standby: audit entry: %v", err)
	}
	h.getStandby(w, r)
}

// StandbyState is what the standby knows now.
type StandbyState struct {
	BackupID        string      `json:"backup_id"`
	BackupCreatedAt *httpx.Time `json:"backup_created_at"`
	BackupVersion   string      `json:"backup_version"`
	SyncedAt        *httpx.Time `json:"synced_at"`
	SyncError       string      `json:"sync_error"`
	Active          string      `json:"active"`
	Failures        int         `json:"failures"`
	ProbedAt        *httpx.Time `json:"probed_at"`
	TookOverAt      *httpx.Time `json:"took_over_at"`
	// WitnessState is what the signs of life tell: "off", "none" (none ever came),
	// "alive", "silent" (none for a while) or "away" (the target does not say).
	WitnessState  string      `json:"witness_state"`
	WitnessSeenAt *httpx.Time `json:"witness_seen_at"`
	WitnessError  string      `json:"witness_error"`
}

func newStandby(d *kit.Deps, a *authn.Service) *failover.Service {
	sealer := a.Sealer()
	backups := backup.NewService(backup.Options{Env: backup.Env{Config: d.Config, Store: d.Store, Version: d.Version}, Sealer: sealer})
	return failover.New(context.Background(), failover.Options{Config: d.Config, DB: d.Store, Version: d.Version,
		Target: func(ctx context.Context, id int64) (target.Settings, error) {
			row, err := backups.Target(ctx, id)
			return row.Settings, err
		},
		Passphrase: func(ctx context.Context) (string, error) {
			sealed, ok, err := d.Store.GetConfig(ctx, failover.PassphraseKey)
			if err != nil || !ok || sealed == "" {
				return "", err
			}
			return sealer.Open(sealed)
		},
		Seal: sealer.Seal, Open: sealer.Open,
		Restart: d.Restart})
}

func (h *handlers) standbyAnswer(ctx context.Context) (Standby, error) {
	s, err := failover.Read(ctx, h.d.Store)
	if err != nil {
		return Standby{}, err
	}
	out := Standby{Role: s.Role, ActiveURL: s.ActiveURL, SyncMinutes: s.SyncMinutes, ProbeSeconds: s.ProbeSeconds,
		FailuresToTakeOver: s.FailuresToTakeOver, AutoTakeOver: s.AutoTakeOver, Witness: s.UsesWitness(), WitnessDecided: s.Witness != nil || !s.AutoTakeOver, Hook: s.Hook, Running: h.standbyRunning}
	if s.TargetID > 0 {
		out.TargetID = routeutil.IDText(s.TargetID)
	}
	if v, ok, err := h.d.Store.GetConfig(ctx, failover.PassphraseKey); err == nil && ok && v != "" {
		out.PassphraseSet = true
	}
	st, err := h.standby.Current(ctx)
	if err != nil {
		return Standby{}, err
	}
	out.State = StandbyState{BackupID: st.BackupID, BackupVersion: st.BackupVersion, SyncError: st.SyncError, Active: st.Active,
		Failures: st.Failures, BackupCreatedAt: routeutil.TimeOrNil(st.BackupCreatedAt), SyncedAt: routeutil.TimeOrNil(st.SyncedAt),
		ProbedAt: routeutil.TimeOrNil(st.ProbedAt), TookOverAt: routeutil.TimeOrNil(st.TookOverAt),
		WitnessState: st.Witness.Now(s, time.Now()), WitnessSeenAt: routeutil.TimeOrNil(st.Witness.SeenAt), WitnessError: st.Witness.Error}
	if out.State.WitnessError == "" {
		out.State.WitnessError = st.Witness.AskError
	}
	if out.OtherActive, err = h.otherActive(ctx); err != nil {
		return Standby{}, err
	}
	return out, nil
}

func (h *handlers) getStandby(w http.ResponseWriter, r *http.Request) {
	a, err := h.standbyAnswer(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "standby", err)
		return
	}
	kit.OK(w, r, a)
}

func (h *handlers) saveStandby(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role               *string `json:"role"`
		ActiveURL          *string `json:"active_url"`
		TargetID           *string `json:"target_id"`
		SyncMinutes        *int    `json:"sync_minutes"`
		ProbeSeconds       *int    `json:"probe_seconds"`
		FailuresToTakeOver *int    `json:"failures_to_take_over"`
		AutoTakeOver       *bool   `json:"auto_take_over"`
		Witness            *bool   `json:"witness"`
		Hook               *string `json:"hook"`
		Passphrase         *string `json:"passphrase"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	s, err := failover.Read(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "standby", err)
		return
	}
	set := func(p *string, to *string) {
		if p != nil {
			*to = *p
		}
	}
	set(in.Role, &s.Role)
	set(in.ActiveURL, &s.ActiveURL)
	set(in.Hook, &s.Hook)
	if in.TargetID != nil {
		id, ok := routeutil.ParseID(*in.TargetID)
		if !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.standby_target_id_invalid", "standby_target_id_invalid")
			return
		}
		s.TargetID = id
	}
	for _, f := range []struct {
		p  *int
		to *int
	}{{in.SyncMinutes, &s.SyncMinutes}, {in.ProbeSeconds, &s.ProbeSeconds}, {in.FailuresToTakeOver, &s.FailuresToTakeOver}} {
		if f.p != nil {
			*f.to = *f.p
		}
	}
	if in.AutoTakeOver != nil {
		s.AutoTakeOver = *in.AutoTakeOver
	}
	if in.Witness != nil {
		s.Witness = in.Witness
	}
	if err := s.Check(); err != nil {
		var bad *failover.ErrSettings
		field := "role"
		if errors.As(err, &bad) {
			field = bad.Field
		}
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.standby_"+field+"_invalid", "standby_"+field+"_invalid")
		return
	}
	if s.Role == failover.RoleStandby {
		_, err := h.standbyTargets(ctx, s.TargetID)
		if err != nil && !errors.Is(err, backup.ErrTargetNotFound) {
			routeutil.Internal(w, r, "standby target", err)
			return
		}
		if err != nil {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.standby_target_id_invalid", "standby_target_id_invalid")
			return
		}
	}
	var sealed *string
	if state, _ := h.d.Pair.Other(); state != "" && in.Passphrase == nil && s.Role == failover.RoleStandby {
		// The other server has this one's schedule, and with it its passphrase
		v, ok, err := h.d.Store.GetConfig(ctx, failover.PassphraseKey)
		if err == nil && (!ok || v == "") {
			var pass string
			if pass, err = h.schedulePassphrase(ctx); pass != "" {
				in.Passphrase = &pass
			}
		}
		if err != nil {
			routeutil.Internal(w, r, "standby", err)
			return
		}
	}
	if in.Passphrase != nil {
		v := ""
		if *in.Passphrase != "" {
			if v, err = h.sealer().Seal(*in.Passphrase); err != nil {
				routeutil.Internal(w, r, "standby", err)
				return
			}
		}
		sealed = &v
	}
	err = h.standby.Change(ctx, s, func(tx *store.Tx) error {
		if sealed != nil {
			if err := setConfig(ctx, tx, failover.PassphraseKey, *sealed); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "standby.changed", TargetType: "settings",
			Details: map[string]any{"role": s.Role, "active_url": s.ActiveURL, "auto_take_over": s.AutoTakeOver, "witness": s.UsesWitness(),
				"passphrase_changed": sealed != nil}})
	})
	if errors.Is(err, failover.ErrBusy) {
		h.standbyFail(w, r, err)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "standby", err)
		return
	}
	h.getStandby(w, r)
}

// standbyTargets checks that a backup target of this server exists.
func (h *handlers) standbyTargets(ctx context.Context, id int64) (bool, error) {
	var n int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM backup_targets WHERE id = ?`, id).Scan(&n); err != nil {
		return false, err
	}
	if n == 0 {
		return false, backup.ErrTargetNotFound
	}
	return true, nil
}

// standbyCode is the code a sync or a takeover is refused with.
func standbyCode(err error) string {
	switch {
	case errors.Is(err, failover.ErrNotStandby):
		return "standby_not_standby"
	case errors.Is(err, failover.ErrNoBackup):
		return "standby_no_backup"
	case errors.Is(err, failover.ErrBusy):
		return "standby_busy"
	case errors.Is(err, failover.ErrNoneFound):
		return "standby_none_found"
	}
	return "standby_failed"
}

func (h *handlers) standbyFail(w http.ResponseWriter, r *http.Request, err error) {
	code := standbyCode(err)
	if code == "standby_failed" {
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.standby_failed", kit.Vars{"error": err.Error()}), code)
		return
	}
	routeutil.Fail(w, r, http.StatusConflict, "api_errors."+code, code)
}

func (h *handlers) syncStandby(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	err := h.standby.Sync(ctx)
	// With a checked backup the answer is the state, whose sync_error names the
	// file that was left out
	if left := (*failover.LeftOutError)(nil); err != nil && !errors.As(err, &left) {
		h.standbyFail(w, r, err)
		return
	}
	h.getStandby(w, r)
}

func (h *handlers) takeOver(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, _ := h.standby.Current(ctx)
	// A takeover that goes through restores the active server's backup
	// at the restart, which replaces this database: the restore carries
	// the takeover, and the start writes its entry into the restored
	// database. A refused one is written here, with its code.
	if err := h.standby.TakeOver(ctx, "manual", authn.Actor(r)); err != nil {
		if aErr := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "standby.take_over", TargetType: "server",
			Details: map[string]any{"backup_id": st.BackupID, "outcome": "refused", "error": standbyCode(err)}}); aErr != nil {
			log.Printf("WARN: standby: audit entry of the refused takeover: %v", aErr)
		}
		h.standbyFail(w, r, err)
		return
	}
	a, err := h.standbyAnswer(ctx)
	if err != nil {
		routeutil.Internal(w, r, "standby", err)
		return
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool    `json:"success"`
		Data    Standby `json:"data"`
	}{true, a})
}
