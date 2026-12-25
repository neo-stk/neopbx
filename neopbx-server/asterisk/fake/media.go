package fake

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Play plays media. Each media URI plays for the fake's MediaLength.
func (f *Fake) Play(ctx context.Context, req asterisk.PlayRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "play media"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if req.ID == "" || len(req.Media) == 0 || (req.Channel == "") == (req.Bridge == "") {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "id, media and one target are required"}
	}
	if _, ok := f.playbacks[req.ID]; ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "Playback with given ID already exists"}
	}
	target := ""
	if req.Channel != "" {
		c, err := f.controlLocked(ctx, op, req.Channel)
		if err != nil {
			return err
		}
		target = "channel:" + string(req.Channel)
		if c.leavingHold {
			// Asterisk takes the request and the playback never starts
			f.recordLocked("play %s %s %s lost", req.ID, target, strings.Join(req.Media, ","))
			return nil
		}
	} else {
		if _, err := f.bridgeLocked(ctx, op, req.Bridge); err != nil {
			return err
		}
		target = "bridge:" + string(req.Bridge)
	}
	f.recordLocked("play %s %s %s", req.ID, target, strings.Join(req.Media, ","))
	p := &playback{
		Playback: asterisk.Playback{ID: req.ID, MediaURI: req.Media[0], Target: target, State: asterisk.PlaybackPlaying},
		channel:  req.Channel,
		bridge:   req.Bridge,
	}
	f.playbacks[req.ID] = p
	f.emitLocked(asterisk.PlaybackStarted{At: f.at(), Playback: p.Playback})
	id := req.ID
	length := time.Duration(0)
	for _, m := range req.Media {
		d := time.Duration(0)
		if f.lengthOf != nil {
			d = f.lengthOf(m)
		}
		if d <= 0 {
			d = f.mediaLength
		}
		length += d
	}
	p.timer = f.clock.AfterFunc(length, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.finishPlaybackLocked(id, asterisk.PlaybackDone)
	})
	return nil
}

// StopPlayback stops a playback.
func (f *Fake) StopPlayback(ctx context.Context, id asterisk.PlaybackID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "stop playback"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if _, ok := f.playbacks[id]; !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "The playback cannot be found"}
	}
	f.recordLocked("stop-playback %s", id)
	f.finishPlaybackLocked(id, asterisk.PlaybackDone)
	return nil
}

func (f *Fake) finishPlaybackLocked(id asterisk.PlaybackID, state asterisk.PlaybackState) {
	p, ok := f.playbacks[id]
	if !ok {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	delete(f.playbacks, id)
	p.State = state
	f.emitLocked(asterisk.PlaybackFinished{At: f.at(), Playback: p.Playback})
}

// Record starts a recording. It runs until StopRecording, the channel or
// bridge goes, or MaxDuration passes.
func (f *Fake) Record(ctx context.Context, req asterisk.RecordRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "record"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if f.recordsLate > 0 {
		f.recordsLate--
		f.lateRecords = append(f.lateRecords, req)
		if f.lateQueued {
			return nil
		}
		return &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: context.DeadlineExceeded}
	}
	return f.recordNowLocked(ctx, op, req)
}

// LateRecordings has nobody get an answer to the next n requests to record:
// Asterisk carries them out at BeginLate.
func (f *Fake) LateRecordings(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recordsLate, f.lateQueued = n, false
}

// QueueRecordings has Asterisk answer the next n requests to record at once and
// begin none of them before BeginLate.
func (f *Fake) QueueRecordings(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recordsLate, f.lateQueued = n, true
}

// LoseRecordingStarts has nobody hear that a recording began.
func (f *Fake) LoseRecordingStarts(lost bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startsLost = lost
}

// BeginLate carries out the requests LateRecordings kept, and returns how many
// recordings began: none for a channel or bridge that is gone.
func (f *Fake) BeginLate() (began int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	late := f.lateRecords
	f.lateRecords = nil
	for _, req := range late {
		if f.recordNowLocked(context.Background(), "record", req) == nil {
			began++
		}
	}
	return began
}

func (f *Fake) recordNowLocked(ctx context.Context, op string, req asterisk.RecordRequest) error {
	if req.Name == "" || req.Format == "" || (req.Channel == "") == (req.Bridge == "") {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "name, format and one target are required"}
	}
	if _, ok := f.recordings[req.Name]; ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "A recording with the same name already exists on the system"}
	}
	target := ""
	if req.Channel != "" {
		if _, err := f.controlLocked(ctx, op, req.Channel); err != nil {
			return err
		}
		target = "channel:" + string(req.Channel)
	} else {
		if _, err := f.bridgeLocked(ctx, op, req.Bridge); err != nil {
			return err
		}
		target = "bridge:" + string(req.Bridge)
	}
	beep := ""
	if req.Beep {
		// Asterisk's own beep, which NeoPBX's image lacks (#1021)
		beep = " beep"
	}
	f.recordLocked("record %s %s %s%s", req.Name, target, req.Format, beep)
	r := &recording{
		Recording: asterisk.Recording{Name: req.Name, Format: req.Format, Target: target, State: asterisk.RecordingStateRecording},
		channel:   req.Channel,
		bridge:    req.Bridge,
		started:   f.clock.Now(),
	}
	f.recordings[req.Name] = r
	if r.late = f.startsLate && !f.startsLost; !r.late && !f.startsLost {
		f.emitLocked(asterisk.RecordingStarted{At: f.at(), Recording: r.Recording})
	}
	if req.MaxDuration > 0 {
		name := req.Name
		r.timer = f.clock.AfterFunc(req.MaxDuration, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.finishRecordingLocked(name, asterisk.RecordingStateDone)
		})
	}
	return nil
}

// StopRecording ends a recording and keeps the file.
func (f *Fake) StopRecording(ctx context.Context, name string) error {
	return f.endRecording(ctx, "stop recording", "stop-recording", name, asterisk.RecordingStateDone)
}

// CancelRecording ends a recording and drops the file.
func (f *Fake) CancelRecording(ctx context.Context, name string) error {
	return f.endRecording(ctx, "cancel recording", "cancel-recording", name, asterisk.RecordingStateCanceled)
}

func (f *Fake) endRecording(ctx context.Context, op, action, name string, state asterisk.RecordingState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if i := f.queuedLocked(name); i >= 0 {
		f.recordLocked("%s %s", action, name)
		f.lateRecords = slices.Delete(f.lateRecords, i, i+1)
		return nil
	}
	if _, ok := f.recordings[name]; !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Recording not found"}
	}
	f.recordLocked("%s %s", action, name)
	f.finishRecordingLocked(name, state)
	return nil
}

func (f *Fake) finishRecordingLocked(name string, state asterisk.RecordingState) {
	if r := f.endRecordingLocked(name, state); r != nil {
		if r.late {
			begun := r.Recording
			begun.State = asterisk.RecordingStateRecording
			f.emitLocked(asterisk.RecordingStarted{At: f.at(), Recording: begun})
		}
		f.emitLocked(asterisk.RecordingFinished{At: f.at(), Recording: r.Recording})
	}
}

// LoseRecordingEnds has nobody hear of the end of a recording whose bridge is
// removed while it runs: Asterisk reports it through the bridge.
func (f *Fake) LoseRecordingEnds() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.endsLost = true
}

// DelayRecordingStarts has Asterisk report that a recording began only as it
// ends, as when it is stopped at once.
func (f *Fake) DelayRecordingStarts(late bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startsLate = late
}

// SilenceRecordings has the recordings that end from now on hold silence, as of a
// caller who says nothing (on), or speech again.
func (f *Fake) SilenceRecordings(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.silentRecordings = on
}

// endRecordingLocked ends a recording without an event; nil when there is none.
func (f *Fake) endRecordingLocked(name string, state asterisk.RecordingState) *recording {
	r, ok := f.recordings[name]
	if !ok {
		return nil
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	delete(f.recordings, name)
	r.State = state
	now := f.clock.Now()
	r.Duration = now.Sub(r.started).Truncate(time.Second)
	if state != asterisk.RecordingStateCanceled {
		if !r.mutedAt.IsZero() {
			r.muted = append(r.muted, [2]time.Time{r.mutedAt, now})
		}
		if f.silentRecordings {
			r.muted = [][2]time.Time{{r.started, now}}
		}
		f.stored[name] = recordingFile(r.started, now, r.muted)
	}
	return r
}

// SetDeviceState sets a device state.
func (f *Fake) SetDeviceState(ctx context.Context, name string, state asterisk.DeviceState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "set device state"); err != nil {
		return err
	}
	f.recordLocked("device-state %s %s", name, state)
	f.devices[name] = state
	return nil
}

// DeleteDeviceState removes a device state.
func (f *Fake) DeleteDeviceState(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "delete device state"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if _, ok := f.devices[name]; !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Device name is missing"}
	}
	f.recordLocked("device-state-delete %s", name)
	delete(f.devices, name)
	return nil
}

// SetPresence sets a custom presence.
func (f *Fake) SetPresence(ctx context.Context, name string, p asterisk.Presence) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "set presence"); err != nil {
		return err
	}
	f.recordLocked("presence %s %s", name, p.State)
	f.presence[name] = p
	return nil
}

var _ asterisk.PresenceSetter = (*Fake)(nil)

// SendMessage records a text to an endpoint.
func (f *Fake) SendMessage(ctx context.Context, endpoint, from, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "send message"); err != nil {
		return err
	}
	f.recordLocked("message %s %s %q", endpoint, from, body)
	return nil
}

var _ asterisk.MessageSender = (*Fake)(nil)

// DeviceStates lists the device states.
func (f *Fake) DeviceStates(ctx context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "list device states"); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(f.devices)), nil
}

// DeletePresence removes a custom presence.
func (f *Fake) DeletePresence(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "delete presence"); err != nil {
		return err
	}
	f.recordLocked("presence-delete %s", name)
	delete(f.presence, name)
	return nil
}

var _ asterisk.StateLister = (*Fake)(nil)

// SetMailbox sets a mailbox's message counts.
func (f *Fake) SetMailbox(ctx context.Context, name string, state asterisk.MailboxState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "set mailbox"); err != nil {
		return err
	}
	f.recordLocked("mailbox %s new=%d old=%d", name, state.New, state.Old)
	f.mailboxes[name] = state
	return nil
}

// DeleteMailbox removes a mailbox.
func (f *Fake) DeleteMailbox(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "delete mailbox"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if _, ok := f.mailboxes[name]; !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Mailbox does not exist"}
	}
	f.recordLocked("mailbox-delete %s", name)
	delete(f.mailboxes, name)
	return nil
}

// Endpoint returns a phone's endpoint.
func (f *Fake) Endpoint(ctx context.Context, tech, resource string) (asterisk.Endpoint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "get endpoint"
	if err := f.checkLocked(ctx, op); err != nil {
		return asterisk.Endpoint{}, err
	}
	ph := f.phoneForLocked(tech + "/" + resource)
	if ph == nil {
		return asterisk.Endpoint{}, &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Endpoint not found"}
	}
	return ph.endpointLocked(), nil
}

// coreReloads are the parts of Asterisk's core that reload under their own
// name, as ARI's PUT /asterisk/modules/{name} takes them (checked against
// Asterisk 24.0.0: each answers 204).
var coreReloads = map[string]bool{"logger": true, "http": true, "cdr": true, "cel": true, "indications": true, "manager": true}

// ReloadModule records a module reload.
func (f *Fake) ReloadModule(ctx context.Context, module string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "reload module"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if !strings.HasSuffix(module, ".so") && !coreReloads[module] {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Module could not be found in running modules"}
	}
	f.recordLocked("reload %s", module)
	f.reloads = append(f.reloads, module)
	return nil
}

// ApplicationLists returns how many times the application's channels were
// asked for, connected or not.
func (f *Fake) ApplicationLists() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.appLists
}

// Application lists the channels and bridges the application owns.
func (f *Fake) Application(ctx context.Context) (asterisk.Application, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appLists++
	if err := f.checkLocked(ctx, "get application"); err != nil {
		return asterisk.Application{}, err
	}
	app := asterisk.Application{Name: asterisk.AppName}
	for id, c := range f.channels {
		if c.inApp {
			app.Channels = append(app.Channels, id)
		}
	}
	for id, b := range f.bridges {
		// As Asterisk does: an empty bridge is not the application's
		if len(b.Channels) > 0 {
			app.Bridges = append(app.Bridges, id)
		}
	}
	return app, nil
}
