package sysadmin

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// OSView is the VM image's own system as the console shows it (#818): the
// update window's settings, and what the root timer saw last.
type OSView struct {
	// Available is false outside the VM image: there the admin runs the
	// system's updates
	Available bool               `json:"available"`
	Settings  updater.OSSettings `json:"settings"`
	// Waiting is a change of the settings the root unit has not carried
	// out yet
	Waiting bool          `json:"waiting"`
	Status  *OSStatusView `json:"status"`
}

// OSStatusView is the root timer's last reading.
type OSStatusView struct {
	At time.Time `json:"at"`
	// Updates and SecurityUpdates count the waiting updates; the security
	// ones install in the window
	Updates         int `json:"updates"`
	SecurityUpdates int `json:"security_updates"`
	// SecuritySince is when the oldest waiting security update was first
	// seen, nil when none waits
	SecuritySince   *time.Time `json:"security_since"`
	Packages        []string   `json:"packages"`
	LastRun         *time.Time `json:"last_run"`
	RestartNeeded   bool       `json:"restart_needed"`
	RestartPackages []string   `json:"restart_packages"`
	// RestartSince is since when the restart waits; RestartHold is why the
	// window last passed without it (#2184), nil when it never held one
	RestartSince *time.Time             `json:"restart_since"`
	RestartHold  *updater.OSRestartHold `json:"restart_hold"`
	// LastRestart is the restart unit's last restart, nil for none
	LastRestart  *updater.OSRestart `json:"last_restart"`
	ClockSynced  bool               `json:"clock_synced"`
	JournalBytes int64              `json:"journal_bytes"`
	Error        string             `json:"error"`
}

func (h *handlers) osView() OSView {
	v := OSView{Settings: updater.DefaultOSSettings}
	if h.updates.Status().Kind != updater.KindAppliance {
		return v
	}
	dir := h.d.Config.DataDir
	v.Available, v.Waiting = true, updater.OSRequestWaits(dir)
	st := updater.ReadOSStatus(dir)
	if st == nil {
		return v
	}
	if !st.At.IsZero() {
		v.Settings = st.Settings
		if v.Settings.WindowHours == 0 {
			v.Settings.WindowHours = updater.DefaultOSSettings.WindowHours
		}
	}
	s := &OSStatusView{At: st.At, LastRun: st.LastRun, RestartNeeded: st.RestartNeeded, ClockSynced: st.ClockSynced,
		JournalBytes: st.JournalBytes, Error: st.Error, Packages: []string{}, RestartPackages: []string{},
		Updates: st.Updates, SecurityUpdates: st.SecurityUpdates, SecuritySince: st.SecuritySince,
		RestartSince: st.RestartSince, RestartHold: st.RestartHold, LastRestart: st.LastRestart}
	if st.RestartPackages != nil {
		s.RestartPackages = st.RestartPackages
	}
	for _, p := range st.Waiting {
		s.Packages = append(s.Packages, p.Name)
	}
	v.Status = s
	return v
}

func (h *handlers) getOS(w http.ResponseWriter, r *http.Request) {
	if h.updates.Status().Kind == updater.KindAppliance {
		h.auditOSRestart(r.Context())
	}
	kit.OK(w, r, h.osView())
}

// saveOS asks the VM image's root unit for another update window, or to
// let the VM restart in it or not.
func (h *handlers) saveOS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WindowStart *int  `json:"window_start"`
		WindowHours *int  `json:"window_hours"`
		Restart     *bool `json:"restart"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if h.updates.Status().Kind != updater.KindAppliance {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.os_not_here", "os_not_here")
		return
	}
	next := h.osView().Settings
	if in.WindowStart != nil {
		next.WindowStart = *in.WindowStart
	}
	if in.WindowHours != nil {
		next.WindowHours = *in.WindowHours
	}
	if in.Restart != nil {
		next.Restart = *in.Restart
	}
	if next.Check() != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.os_window_invalid", "os_window_invalid")
		return
	}
	req := updater.OSRequest{OSSettings: next, By: authn.Actor(r).Name, At: time.Now().UTC()}
	if err := updater.WriteOSRequest(h.d.Config.DataDir, req); err != nil {
		routeutil.Internal(w, r, "os request", err)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "system.update_window_changed", TargetType: "server",
		Details: map[string]any{"window_start": next.WindowStart, "window_hours": next.WindowHours, "restart": next.Restart}}); err != nil {
		log.Printf("WARN: update window: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool   `json:"success"`
		Data    OSView `json:"data"`
	}{true, h.osView()})
}

// keyOSRestartAudited is the time of the restart unit's last restart the
// audit log has.
const keyOSRestartAudited = "os.restart_audited_at"

// auditOSRestarts writes each restart the VM image's restart unit made for
// an update into the audit log once the server is back and the root timer
// has recorded it (#2184): system.restarted_for_updates, with the packages
// that needed it, since when, and since when it waited for calls.
func (h *handlers) auditOSRestarts(ctx context.Context) {
	if h.updates.Status().Kind != updater.KindAppliance {
		return
	}
	for {
		h.auditOSRestart(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func (h *handlers) auditOSRestart(ctx context.Context) {
	st := updater.ReadOSStatus(h.d.Config.DataDir)
	if st == nil || st.LastRestart == nil || st.LastRestart.At.IsZero() {
		return
	}
	last := st.LastRestart
	at := last.At.UTC().Format(time.RFC3339Nano)
	if getConfig(ctx, h.d.Store, keyOSRestartAudited) == at {
		return
	}
	waited := 0
	if last.HeldSince != nil && last.At.After(*last.HeldSince) {
		waited = int(last.At.Sub(*last.HeldSince).Seconds())
	}
	entry := auditlog.Entry{Action: "system.restarted_for_updates", TargetType: "server", Details: map[string]any{
		"restarted_at": last.At.UTC(), "packages": last.Packages, "needed_since": last.NeededSince,
		"waited_since": last.HeldSince, "waited_seconds": waited}}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := auditlog.Write(ctx, tx, auditlog.Actor{Name: "the VM's root unit", Via: auditlog.ViaSystem}, entry); err != nil {
			return err
		}
		return setConfig(ctx, tx, keyOSRestartAudited, at)
	})
	if err != nil {
		log.Printf("WARN: the restart for updates in the audit log: %v", err)
	}
}
