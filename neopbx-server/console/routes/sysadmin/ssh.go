package sysadmin

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// SSHStatus is SSH on the VM image (#820) as the console shows it: what
// the root unit did last, and whether a change waits for it.
type SSHStatus struct {
	// Available is false outside the VM image: SSH there is the admin's
	// own business
	Available bool             `json:"available"`
	Enabled   bool             `json:"enabled"`
	User      string           `json:"user"`
	Keys      []updater.SSHKey `json:"keys"`
	// Waiting is a change the root unit has not carried out yet
	Waiting   bool       `json:"waiting"`
	ChangedAt *time.Time `json:"changed_at"`
	ChangedBy string     `json:"changed_by"`
	// Error is why the last change failed (English, as the system said
	// it); SSH is off then
	Error string `json:"error"`
}

func (h *handlers) sshStatus() SSHStatus {
	st := SSHStatus{Keys: []updater.SSHKey{}}
	if h.updates.Status().Kind != updater.KindAppliance {
		return st
	}
	dir := h.d.Config.DataDir
	s := updater.ReadSSHState(dir)
	st.Available, st.Enabled, st.User, st.ChangedBy, st.Error = true, s.Enabled, s.User, s.By, s.Error
	if s.Keys != nil {
		st.Keys = s.Keys
	}
	if !s.At.IsZero() {
		at := s.At
		st.ChangedAt = &at
	}
	st.Waiting = updater.SSHRequestWaits(dir)
	return st
}

func (h *handlers) getSSH(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, h.sshStatus())
}

// saveSSH asks the VM image's root unit to switch SSH on with the keys
// given, or off. Switching it on hands out root: it takes a step-up and is
// audited with the keys' fingerprints.
func (h *handlers) saveSSH(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool  `json:"enabled"`
		Keys    string `json:"keys"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if h.updates.Status().Kind != updater.KindAppliance {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.ssh_not_here", "ssh_not_here")
		return
	}
	if in.Enabled == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.ssh_enabled_missing", "ssh_enabled_missing")
		return
	}
	req := updater.SSHRequest{Enabled: *in.Enabled, By: authn.Actor(r).Name, At: time.Now().UTC()}
	fingerprints := []string{}
	if req.Enabled {
		lines, keys, err := updater.ParseSSHKeys(in.Keys)
		if errors.Is(err, updater.ErrSSHBadKey) {
			routeutil.Fail(w, r, http.StatusUnprocessableEntity, "api_errors.ssh_bad_key", "ssh_bad_key")
			return
		}
		if err != nil || len(lines) == 0 {
			routeutil.Fail(w, r, http.StatusUnprocessableEntity, "api_errors.ssh_key_needed", "ssh_key_needed")
			return
		}
		req.Keys = lines
		for _, k := range keys {
			fingerprints = append(fingerprints, k.Fingerprint)
		}
	}
	if err := updater.WriteSSHRequest(h.d.Config.DataDir, req); err != nil {
		routeutil.Internal(w, r, "ssh request", err)
		return
	}
	action := "system.ssh_off"
	if req.Enabled {
		action = "system.ssh_on"
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "server",
		Details: map[string]any{"user": updater.SSHUser, "fingerprints": fingerprints}}); err != nil {
		log.Printf("WARN: ssh: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool      `json:"success"`
		Data    SSHStatus `json:"data"`
	}{true, h.sshStatus()})
}
