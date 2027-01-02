package sysadmin

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The saved settings of updates (config: NEOPBX_UPDATE_CHANNEL,
// NEOPBX_UPDATE_CHECK) and the notes of what the event log has heard.
const (
	keyUpdateChannel   = "updates.channel"
	keyUpdateCheck     = "updates.check"
	keyAnnounced       = "updates.announced_version"
	keyResultLoggedAt  = "updates.result_logged_at"
	updateCheckEvery   = 24 * time.Hour
	firstUpdateCheckIn = 5 * time.Minute
	// The update service of an earlier release waits up to two minutes for
	// the new server to answer; a request before that waits for its end
	firstManagerRequestIn = time.Minute
)

// UpdateStatus is GET /api/system/updates.
type UpdateStatus struct {
	Version       string `json:"version"`
	InstallKind   string `json:"install_kind"`
	Channel       string `json:"channel"`
	CheckEnabled  bool   `json:"check_enabled"`
	KeyConfigured bool   `json:"key_configured"`
	// State is idle, downloading, restarting or requested.
	State     string            `json:"state"`
	CheckedAt *httpx.Time       `json:"checked_at"`
	Available *AvailableRelease `json:"available"`
	// CheckError is the code of the last check's failure, "" for none.
	CheckError string `json:"check_error"`
	// CanInstall says whether Install would start: a key, a newer
	// release, a kind the server installs itself, a writable folder.
	CanInstall bool `json:"can_install"`
	// Command is what to run on the machine instead, "" when the page
	// installs by itself.
	Command          string        `json:"command"`
	RequestedVersion string        `json:"requested_version"`
	LastResult       *UpdateResult `json:"last_result"`
	// Progress is the step the VM image's root unit is at, null when it
	// runs nothing (docs/vm-image.md).
	Progress *UpdateProgress `json:"progress"`
	// PreviousVersion is the version Go back puts back on the VM image,
	// "" when there is none.
	PreviousVersion string `json:"previous_version"`
	// CanUpload says the page takes an update file (the VM image).
	CanUpload bool `json:"can_upload"`
	// AudioPortsShort names an audio port range that carries fewer calls
	// at once than the trunks' and bridges' call limits add up to
	// (decision P96, #1815), null otherwise.
	AudioPortsShort *AudioPortsShort `json:"audio_ports_short"`
	// DatabaseCopy says who keeps the database from before an update:
	// server (the new version, at its first start), manager (the Docker
	// install's and the VM image's, a backup) or none (PostgreSQL).
	DatabaseCopy string `json:"database_copy"`
	// SpaceShort is set while the disk has no room for that copy, so an
	// update would stop; null otherwise.
	SpaceShort *SpaceShort `json:"space_short"`
	// DatabaseKeptUntil is when the database kept from before the last
	// update is deleted, null when there is none.
	DatabaseKeptUntil *httpx.Time `json:"database_kept_until"`
}

// SpaceShort is the disk space an update needs and what is free.
type SpaceShort struct {
	NeedBytes int64 `json:"need_bytes"`
	FreeBytes int64 `json:"free_bytes"`
}

// AudioPortsShort is how many calls the audio ports carry at once and what
// the call limits add up to.
type AudioPortsShort struct {
	Calls  int `json:"calls"`
	Limits int `json:"limits"`
}

// UpdateProgress is a running install of the VM image.
type UpdateProgress struct {
	Action    string     `json:"action"`
	Version   string     `json:"version"`
	Step      string     `json:"step"`
	StartedAt httpx.Time `json:"started_at"`
}

// The media types an update file may have.
var updateUploadTypes = []string{"application/x-tar", "application/octet-stream"}

// AvailableRelease is a newer release.
type AvailableRelease struct {
	Version    string     `json:"version"`
	CreatedAt  httpx.Time `json:"created_at"`
	Prerelease bool       `json:"prerelease"`
	PageURL    string     `json:"page_url"`
}

// UpdateResult is the outcome of the last install.
type UpdateResult struct {
	From    string     `json:"from"`
	To      string     `json:"to"`
	Outcome string     `json:"outcome"`
	At      httpx.Time `json:"at"`
	// Reason is what the page says besides the outcome: no_space, with the
	// bytes it needed and those free; incomplete; asterisk_waits; ""
	// otherwise.
	Reason    string `json:"reason"`
	NeedBytes int64  `json:"need_bytes"`
	FreeBytes int64  `json:"free_bytes"`
}

// ReleaseKeys are the keys releases must be signed with; tests trust
// their own key.
var ReleaseKeys = updater.ReleaseKeys

// newUpdater makes the server's updater from its settings.
func newUpdater(d *kit.Deps) *updater.Service {
	c := d.Config
	kind := updater.ResolveKind(c.InstallKind, updater.InContainer)
	return updater.New(updater.Options{
		Database: copiedDatabase(c, kind),
		Source:   updater.Source{Base: c.UpdateSource, Keys: ReleaseKeys()},
		Channel:  c.UpdateChannel,
		Kind:     kind,
		DataDir:  c.DataDir,
		Version:  d.Version,
		Restart:  d.Restart,
	})
}

// copiedDatabase is the SQLite database the new version copies at its first
// start, "" for the kinds whose manager makes a backup and for PostgreSQL.
func copiedDatabase(c *config.Config, kind string) string {
	if c.Database.Postgres || kind != updater.KindNative && kind != updater.KindBinary {
		return ""
	}
	if c.Database.DSN != "" {
		return c.Database.DSN
	}
	return c.DatabasePath
}

func (h *handlers) updateStatus(ctx context.Context, st updater.Status) UpdateStatus {
	out := UpdateStatus{Version: st.Version, InstallKind: st.Kind, Channel: st.Channel, KeyConfigured: st.KeyConfigured,
		State: st.State, CheckEnabled: h.updateCheckOn(ctx), RequestedVersion: st.Requested}
	if !st.CheckedAt.IsZero() {
		at := httpx.TimeOf(st.CheckedAt)
		out.CheckedAt = &at
	}
	if st.CheckErr != nil {
		out.CheckError = updateErrorCode(st.CheckErr)
	}
	if rel := st.Available; rel != nil && rel.Manifest != nil {
		out.Available = &AvailableRelease{Version: rel.Version, CreatedAt: httpx.TimeOf(rel.Manifest.CreatedAt),
			Prerelease: rel.Manifest.Prerelease, PageURL: rel.PageURL}
	}
	if st.Last != nil {
		out.LastResult = &UpdateResult{From: st.Last.From, To: st.Last.To, Outcome: st.Last.Outcome, At: httpx.TimeOf(st.Last.At),
			Reason: st.Last.Reason, NeedBytes: st.Last.NeedBytes, FreeBytes: st.Last.FreeBytes}
	}
	if p := st.Progress; p != nil {
		out.Progress = &UpdateProgress{Action: p.Action, Version: p.Version, Step: p.Step, StartedAt: httpx.TimeOf(p.StartedAt)}
	}
	if carried, ok, err := routeutil.RTPCallsCarried(ctx, h.d); err == nil && ok {
		if limits, err := calling.CallLimitsTotal(ctx, h.d.Store, 0, 0); err == nil && carried < limits {
			out.AudioPortsShort = &AudioPortsShort{Calls: carried, Limits: limits}
		}
	}
	switch {
	case st.Kind == updater.KindAppliance, st.Kind == updater.KindDocker:
		out.DatabaseCopy = "manager"
	case h.d.Config.Database.Postgres:
		out.DatabaseCopy = "none"
	default:
		out.DatabaseCopy = "server"
	}
	if i := (dbupdate.Files{DataDir: h.d.Config.DataDir}).Kept(); i != nil && i.Deleted == nil {
		until := httpx.TimeOf(i.Until())
		out.DatabaseKeptUntil = &until
	}
	if st.Room != nil && st.Room.Short() {
		out.SpaceShort = &SpaceShort{NeedBytes: st.Room.NeedBytes, FreeBytes: st.Room.FreeBytes}
	}
	switch st.Kind {
	case updater.KindAppliance:
		out.PreviousVersion = h.updates.Previous()
		out.CanUpload = st.KeyConfigured && st.State == updater.StateIdle
	case updater.KindDocker:
		if st.DockerHelper {
			out.PreviousVersion = h.updates.Previous()
		} else {
			out.Command = dockerUpdateCommand(out.Available)
		}
	case updater.KindBinary:
		if !st.Writable {
			out.Command = "sudo neopbx-server update install"
		}
	}
	out.CanInstall = st.KeyConfigured && out.Available != nil && st.State == updater.StateIdle && out.Command == "" && out.SpaceShort == nil
	return out
}

// dockerUpdateCommand is how a Docker install takes the release offered:
// the installed manager's update --release, which checks the release's
// files with the release key it holds. Without a release on offer, the
// update that pulls the images compose.yml names again.
func dockerUpdateCommand(rel *AvailableRelease) string {
	if rel == nil || !safeVersion.MatchString(rel.Version) {
		return "sudo /opt/neopbx/neopbx-docker.sh update"
	}
	return "sudo /opt/neopbx/neopbx-docker.sh update --release " + rel.Version
}

// safeVersion is a version that goes into a shell command as it is
var safeVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// updateErrorCode is the API's code of an updater error.
func updateErrorCode(err error) string {
	switch {
	case errors.Is(err, updater.ErrNoKey):
		return "update_no_key"
	case errors.Is(err, updater.ErrBadSignature):
		return "update_bad_signature"
	case errors.Is(err, updater.ErrBadManifest), errors.Is(err, updater.ErrBadBinary):
		return "update_bad_release"
	case errors.Is(err, updater.ErrNoPlatform):
		return "update_no_platform"
	case errors.Is(err, updater.ErrNothingNewer):
		return "update_none"
	case errors.Is(err, updater.ErrByManager):
		return "update_by_manager"
	case errors.Is(err, updater.ErrBusy):
		return "update_busy"
	case errors.Is(err, updater.ErrNotWritable):
		return "update_not_writable"
	case errors.Is(err, updater.ErrRequestExists):
		return "update_requested"
	case errors.Is(err, updater.ErrSource):
		return "update_source_failed"
	case errors.Is(err, updater.ErrNoPrevious):
		return "update_no_previous"
	case errors.Is(err, updater.ErrNoSpace):
		return "update_no_space"
	case errors.Is(err, updater.ErrBadBundle):
		return "update_bad_file"
	}
	return "update_failed"
}

func (h *handlers) updateCheckOn(ctx context.Context) bool {
	if v := getConfig(ctx, h.d.Store, keyUpdateCheck); v != "" {
		return v == "true"
	}
	return h.d.Config.UpdateCheck
}

func (h *handlers) getUpdates(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, h.updateStatus(r.Context(), h.updates.Status()))
}

// checkUpdates looks for a release. The look goes on without the page: one
// it ended would say on the next visit that the look failed.
func (h *handlers) checkUpdates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	st := h.updates.Check(ctx)
	h.announce(ctx, st)
	kit.OK(w, r, h.updateStatus(r.Context(), st))
}

// installUpdate installs the newest release (binary), or asks the root
// unit to (native). It goes on when the page that asked is left or loaded
// again.
func (h *handlers) installUpdate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()
	actor := authn.Actor(r)
	// The audit entry goes first: a binary install ends the process.
	before := h.updates.Status()
	rel, err := h.updates.Install(ctx, actor.Name)
	if err != nil {
		code := updateErrorCode(err)
		status := http.StatusConflict
		if code == "update_source_failed" || code == "update_bad_signature" || code == "update_bad_release" || code == "update_failed" {
			status = http.StatusBadGateway
			log.Printf("WARN: update: %v", err)
		}
		routeutil.Fail(w, r, status, "api_errors."+code, code)
		return
	}
	action := "update.installed"
	if updater.ByRootUnit(before.Kind) || before.DockerHelper {
		action = "update.requested"
	}
	if err := auditlog.Write(context.WithoutCancel(ctx), h.d.Store, actor, auditlog.Entry{Action: action, TargetType: "server",
		Details: map[string]any{"from": h.d.Version, "to": rel.Version, "install_kind": before.Kind}}); err != nil {
		log.Printf("WARN: update: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool         `json:"success"`
		Data    UpdateStatus `json:"data"`
	}{true, h.updateStatus(r.Context(), h.updates.Status())})
}

// cancelUpdate takes back a native install's request that the root unit
// has not taken yet.
func (h *handlers) cancelUpdate(w http.ResponseWriter, r *http.Request) {
	req, err := updater.ReadRequest(h.d.Config.DataDir)
	if err != nil || req.Action == updater.ActionManager {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.update_no_request", "update_no_request")
		return
	}
	if err := updater.CancelRequest(h.d.Config.DataDir); err != nil {
		routeutil.Internal(w, r, "cancel update", err)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "update.request_cancelled", TargetType: "server",
		Details: map[string]any{"to": req.Version}}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, h.updateStatus(r.Context(), h.updates.Status()))
}

// UpdateSettings is GET and PUT /api/settings/updates.
type UpdateSettings struct {
	Channel      string `json:"channel"`
	CheckEnabled bool   `json:"check_enabled"`
}

func (h *handlers) getUpdateSettings(w http.ResponseWriter, r *http.Request) {
	st := h.updates.Status()
	kit.OK(w, r, UpdateSettings{Channel: st.Channel, CheckEnabled: h.updateCheckOn(r.Context())})
}

func (h *handlers) saveUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Channel      *string `json:"channel"`
		CheckEnabled *bool   `json:"check_enabled"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	cur := UpdateSettings{Channel: h.updates.Status().Channel, CheckEnabled: h.updateCheckOn(ctx)}
	next := cur
	if in.Channel != nil {
		next.Channel = *in.Channel
	}
	if in.CheckEnabled != nil {
		next.CheckEnabled = *in.CheckEnabled
	}
	if next.Channel != updater.ChannelStable && next.Channel != updater.ChannelPrerelease {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.update_channel_invalid", "update_channel_invalid")
		return
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := setConfig(ctx, tx, keyUpdateChannel, next.Channel); err != nil {
			return err
		}
		if err := setConfig(ctx, tx, keyUpdateCheck, boolText(next.CheckEnabled)); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.updates_changed", TargetType: "settings",
			Details: map[string]any{"channel": next.Channel, "check_enabled": next.CheckEnabled}})
	})
	if err != nil {
		routeutil.Internal(w, r, "update settings", err)
		return
	}
	h.updates.SetChannel(next.Channel)
	kit.OK(w, r, next)
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// announce writes update.available to the event log once per version.
func (h *handlers) announce(ctx context.Context, st updater.Status) {
	rel := st.Available
	if rel == nil {
		return
	}
	if getConfig(ctx, h.d.Store, keyAnnounced) == rel.Version {
		return
	}
	if err := eventlog.Write(ctx, h.d.Store, eventlog.CodeUpdateAvailable, map[string]string{"version": rel.Version}, time.Now()); err != nil {
		log.Printf("WARN: update: event log: %v", err)
		return
	}
	_ = h.d.Store.SetConfig(ctx, keyAnnounced, rel.Version)
}

// logResult writes the outcome of the last install to the event log once.
func (h *handlers) logResult(ctx context.Context) {
	res := updater.LastResult(h.d.Config.DataDir)
	if res == nil {
		return
	}
	at := res.At.UTC().Format(time.RFC3339Nano)
	if getConfig(ctx, h.d.Store, keyResultLoggedAt) == at {
		return
	}
	code := eventlog.CodeUpdateInstalled
	switch res.Outcome {
	case updater.OutcomeRolledBack:
		code = eventlog.CodeUpdateRolledBack
	case updater.OutcomeFailed:
		code = eventlog.CodeUpdateFailed
	}
	if err := eventlog.Write(ctx, h.d.Store, code, map[string]string{"from": res.From, "to": res.To}, res.At); err != nil {
		log.Printf("WARN: update: event log: %v", err)
		return
	}
	_ = h.d.Store.SetConfig(ctx, keyResultLoggedAt, at)
}

// updateCheckAgain is when a look for a release that failed is repeated.
const updateCheckAgain = time.Hour

// runUpdateChecks logs the last install's outcome and looks for a release
// once a day while the setting is on.
func (h *handlers) runUpdateChecks(ctx context.Context) {
	h.logResult(ctx)
	wait := firstUpdateCheckIn
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = updateCheckEvery
		if !h.updateCheckOn(ctx) {
			continue
		}
		check, cancel := context.WithTimeout(ctx, 2*time.Minute)
		st := h.updates.Check(check)
		cancel()
		if st.CheckErr != nil && ctx.Err() == nil {
			log.Printf("WARN: update: the daily look for a release: %v", st.CheckErr)
			wait = updateCheckAgain
		}
		h.announce(ctx, st)
	}
}

// runManagerRenewal has the update service of a native install put this
// release's neopbx.sh in place of an earlier release's, which an update
// from the console leaves (#2596). It asks soon after the start and again
// each day until the script is this release's.
func (h *handlers) runManagerRenewal(ctx context.Context) {
	wait := firstManagerRequestIn
	for asked := false; ; asked = true {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = updateCheckEvery
		have, err := h.updates.RequestManager()
		switch {
		case err != nil && !errors.Is(err, updater.ErrRequestExists):
			log.Printf("WARN: update: ask for the neopbx.sh of %s: %v", h.d.Version, err)
		case have == "":
			return
		case asked:
			log.Printf("WARN: update: the installed neopbx.sh is still of %s; journalctl -u neopbx-update says why. To replace it by hand, download neopbx.sh of the release %s and run: sudo bash neopbx.sh update --download", have, h.d.Version)
		default:
			log.Printf("The installed neopbx.sh is of %s; the update service replaces it with the one of %s", have, h.d.Version)
		}
	}
}

// goBack asks the VM image's root unit to put the version before the last
// update back, with the database as it was before that update.
func (h *handlers) goBack(w http.ResponseWriter, r *http.Request) {
	actor := authn.Actor(r)
	from, to := h.d.Version, h.updates.Previous()
	if err := h.updates.RequestGoBack(actor.Name); err != nil {
		code := updateErrorCode(err)
		routeutil.Fail(w, r, http.StatusConflict, "api_errors."+code, code)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, actor, auditlog.Entry{Action: "update.go_back_requested", TargetType: "server",
		Details: map[string]any{"from": from, "to": to}}); err != nil {
		log.Printf("WARN: update: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool         `json:"success"`
		Data    UpdateStatus `json:"data"`
	}{true, h.updateStatus(r.Context(), h.updates.Status())})
}

// uploadUpdate takes an update file (the VM image's bundle) for a machine
// without internet access: it checks the file's signature before it keeps
// it, then asks the root unit to install it, which checks it again.
func (h *handlers) uploadUpdate(w http.ResponseWriter, r *http.Request) {
	st := h.updates.Status()
	if st.Kind != updater.KindAppliance {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.update_by_manager", "update_by_manager")
		return
	}
	if st.State != updater.StateIdle {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.update_busy", "update_busy")
		return
	}
	if r.ContentLength > updater.MaxBundleBytes+(1<<20) {
		routeutil.Fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.update_bad_file", "update_bad_file")
		return
	}
	// A large file takes longer than the pipeline's body deadline
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	m, file, err := updater.WriteUpload(h.d.Config.DataDir, r.Body, ReleaseKeys(), runtime.GOARCH)
	if err == nil {
		if c, ok := updater.Compare(m.Version, h.d.Version); ok && c <= 0 {
			_ = os.RemoveAll(updater.UploadDir(h.d.Config.DataDir))
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.update_none", "update_none")
			return
		}
		err = h.updates.RequestFile(authn.Actor(r).Name, m.Version, file)
	}
	if err != nil {
		code := updateErrorCode(err)
		status := http.StatusConflict
		if code == "update_bad_file" || code == "update_bad_signature" {
			status = http.StatusUnprocessableEntity
		}
		if code == "update_failed" {
			log.Printf("WARN: update: upload: %v", err)
		}
		routeutil.Fail(w, r, status, "api_errors."+code, code)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "update.uploaded", TargetType: "server",
		Details: map[string]any{"from": h.d.Version, "to": m.Version}}); err != nil {
		log.Printf("WARN: update: audit entry: %v", err)
	}
	kit.JSON(w, r, http.StatusAccepted, struct {
		Success bool         `json:"success"`
		Data    UpdateStatus `json:"data"`
	}{true, h.updateStatus(r.Context(), h.updates.Status())})
}
