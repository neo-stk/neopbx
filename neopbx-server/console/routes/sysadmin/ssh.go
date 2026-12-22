package sysadmin

import (
	"context"
	"errors"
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
	if h.updates.Status().Kind == updater.KindAppliance {
		h.auditSSHResult(r.Context())
	}
	kit.OK(w, r, h.sshStatus())
}

// switchSSHOn asks the VM image's root unit to switch SSH on with the
// keys given. It hands out root: it takes server.ssh and a browser session
// (no API token, no app sign-in) with a step-up. No request goes out
// without its audit entry.
func (h *handlers) switchSSHOn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keys string `json:"keys"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if h.updates.Status().Kind != updater.KindAppliance {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.ssh_not_here", "ssh_not_here")
		return
	}
	if p := authn.From(r); p != nil && (p.Token != nil || p.App != nil) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.ssh_needs_console", "ssh_needs_console")
		return
	}
	if !authn.Grants(r).HasSystem("server.ssh") {
		routeutil.ForbiddenServer(w, r, "server.ssh")
		return
	}
	lines, keys, err := updater.ParseSSHKeys(in.Keys)
	if errors.Is(err, updater.ErrSSHBadKey) {
		routeutil.Fail(w, r, http.StatusUnprocessableEntity, "api_errors.ssh_bad_key", "ssh_bad_key")
		return
	}
	if err != nil || len(lines) == 0 {
		routeutil.Fail(w, r, http.StatusUnprocessableEntity, "api_errors.ssh_key_needed", "ssh_key_needed")
		return
	}
	fingerprints := []string{}
	for _, k := range keys {
		fingerprints = append(fingerprints, k.Fingerprint)
	}
	h.requestSSH(w, r, updater.SSHRequest{Enabled: true, Keys: lines}, fingerprints)
}

// switchSSHOff asks the root unit to switch SSH off. It takes server.config
// and works for an API token too: it only takes access away.
func (h *handlers) switchSSHOff(w http.ResponseWriter, r *http.Request) {
	if h.updates.Status().Kind != updater.KindAppliance {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.ssh_not_here", "ssh_not_here")
		return
	}
	h.requestSSH(w, r, updater.SSHRequest{}, []string{})
}

func (h *handlers) requestSSH(w http.ResponseWriter, r *http.Request, req updater.SSHRequest, fingerprints []string) {
	req.By, req.At = authn.Actor(r).Name, time.Now().UTC()
	action := "system.ssh_off"
	if req.Enabled {
		action = "system.ssh_on"
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "server",
		Details: map[string]any{"user": updater.SSHUser, "fingerprints": fingerprints}}); err != nil {
		routeutil.Internal(w, r, "ssh audit entry", err)
		return
	}
	if err := updater.WriteSSHRequest(h.d.Config.DataDir, req); err != nil {
		routeutil.Internal(w, r, "ssh request", err)
		return
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool      `json:"success"`
		Data    SSHStatus `json:"data"`
	}{true, h.sshStatus()})
}

// keySSHAudited is the time of the root unit's last result the audit log
// has.
const keySSHAudited = "ssh.audited_at"

// auditSSHResults writes the root unit's results into the audit log as
// they appear: system.ssh_applied with what SSH lets in now, or
// system.ssh_failed with the error. The VM's screen switches SSH off
// through the same root command, so its off is recorded here too.
func (h *handlers) auditSSHResults(ctx context.Context) {
	if h.updates.Status().Kind != updater.KindAppliance {
		return
	}
	for {
		h.auditSSHResult(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func (h *handlers) auditSSHResult(ctx context.Context) {
	st := updater.ReadSSHState(h.d.Config.DataDir)
	if st.At.IsZero() {
		return
	}
	at := st.At.UTC().Format(time.RFC3339Nano)
	if getConfig(ctx, h.d.Store, keySSHAudited) == at {
		return
	}
	fingerprints := []string{}
	for _, k := range st.Keys {
		fingerprints = append(fingerprints, k.Fingerprint)
	}
	entry := auditlog.Entry{Action: "system.ssh_applied", TargetType: "server",
		Details: map[string]any{"enabled": st.Enabled, "user": st.User, "fingerprints": fingerprints, "requested_by": st.By}}
	if st.Error != "" {
		entry.Action = "system.ssh_failed"
		entry.Details["error"] = st.Error
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := auditlog.Write(ctx, tx, auditlog.Actor{Name: "the VM's root unit", Via: auditlog.ViaSystem}, entry); err != nil {
			return err
		}
		return setConfig(ctx, tx, keySSHAudited, at)
	})
	if err != nil {
		log.Printf("WARN: ssh: the root unit's result in the audit log: %v", err)
	}
}
