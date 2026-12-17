package sysadmin

import (
	"log"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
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
	ClockSynced     bool       `json:"clock_synced"`
	JournalBytes    int64      `json:"journal_bytes"`
	Error           string     `json:"error"`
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
	}
	s := &OSStatusView{At: st.At, LastRun: st.LastRun, RestartNeeded: st.RestartNeeded, ClockSynced: st.ClockSynced,
		JournalBytes: st.JournalBytes, Error: st.Error, Packages: []string{}, RestartPackages: []string{}}
	if st.RestartPackages != nil {
		s.RestartPackages = st.RestartPackages
	}
	for _, p := range st.Waiting {
		s.Updates++
		s.Packages = append(s.Packages, p.Name)
		if !p.Security {
			continue
		}
		s.SecurityUpdates++
		if since := p.Since; s.SecuritySince == nil || since.Before(*s.SecuritySince) {
			s.SecuritySince = &since
		}
	}
	v.Status = s
	return v
}

func (h *handlers) getOS(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, h.osView())
}

// saveOS asks the VM image's root unit for another update window, or to
// let the VM restart in it or not.
func (h *handlers) saveOS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WindowStart *int  `json:"window_start"`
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
		Details: map[string]any{"window_start": next.WindowStart, "restart": next.Restart}}); err != nil {
		log.Printf("WARN: update window: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool   `json:"success"`
		Data    OSView `json:"data"`
	}{true, h.osView()})
}
