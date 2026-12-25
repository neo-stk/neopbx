package fake

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// CreateBridge makes a bridge.
func (f *Fake) CreateBridge(ctx context.Context, req asterisk.BridgeRequest) (asterisk.Bridge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "create bridge"
	if err := f.checkLocked(ctx, op); err != nil {
		return asterisk.Bridge{}, err
	}
	if req.ID == "" {
		return asterisk.Bridge{}, &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "id is required"}
	}
	if _, ok := f.bridges[req.ID]; ok {
		return asterisk.Bridge{}, &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "Bridge with the same bridgeId already exists"}
	}
	if req.Type == "" {
		req.Type = asterisk.BridgeMixing
	}
	f.recordLocked("bridge-create %s %s", req.ID, req.Type)
	b := &bridge{Bridge: asterisk.Bridge{ID: req.ID, Type: req.Type, Name: req.Name}, proxy: req.ProxyMedia}
	f.bridges[req.ID] = b
	return b.snapshot(), f.loseAnswerLocked(ctx, op)
}

// Bridge returns a bridge.
func (f *Fake) Bridge(ctx context.Context, id asterisk.BridgeID) (asterisk.Bridge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := f.bridgeLocked(ctx, "get bridge", id)
	if err != nil {
		return asterisk.Bridge{}, err
	}
	return b.snapshot(), nil
}

func (f *Fake) bridgeLocked(ctx context.Context, op string, id asterisk.BridgeID) (*bridge, error) {
	if err := f.checkLocked(ctx, op); err != nil {
		return nil, err
	}
	b, ok := f.bridges[id]
	if !ok {
		return nil, &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Bridge not found"}
	}
	return b, nil
}

// AddToBridge puts a channel into a bridge, moving it out of the bridge it
// was in.
func (f *Fake) AddToBridge(ctx context.Context, id asterisk.BridgeID, ch asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "add channel to bridge"
	b, err := f.bridgeLocked(ctx, op, id)
	if err != nil {
		return err
	}
	c, ok := f.channels[ch]
	if !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 400, Message: "Channel not found"}
	}
	if !c.inApp {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotInApplication, Status: 422, Message: "Channel not in Stasis application"}
	}
	if opts.KeepNames {
		f.recordLocked("bridge-add-keep-names %s %s", id, ch)
	}
	f.recordLocked("bridge-add %s %s", id, ch)
	if c.bridge == id {
		return nil
	}
	if c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
	c.bridge = id
	c.ringing = false
	c.bridgeMute, c.bridgeDeaf = opts.Mute, opts.AbsorbDTMF
	b.Channels = append(b.Channels, ch)
	f.emitLocked(asterisk.ChannelEnteredBridge{At: f.at(), Bridge: b.snapshot(), Channel: c.Channel})
	return f.loseAnswerLocked(ctx, op)
}

// RemoveFromBridge takes a channel out of a bridge.
func (f *Fake) RemoveFromBridge(ctx context.Context, id asterisk.BridgeID, ch asterisk.ChannelID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "remove channel from bridge"
	if _, err := f.bridgeLocked(ctx, op, id); err != nil {
		return err
	}
	c, ok := f.channels[ch]
	if !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 400, Message: "Channel not found"}
	}
	if c.bridge != id {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalidState, Status: 422, Message: "Channel not in this bridge"}
	}
	f.recordLocked("bridge-remove %s %s", id, ch)
	f.leaveBridgeLocked(c)
	return nil
}

// DropFromBridge takes a channel out of its bridge as Asterisk's console does,
// also while the fake is disconnected: then nobody hears of it.
func (f *Fake) DropFromBridge(ch asterisk.ChannelID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.channels[ch]; ok && c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
}

// DropFromApplication takes a channel out of its bridge and the application;
// nobody hears of it, and no command that needs the application works on it.
func (f *Fake) DropFromApplication(ch asterisk.ChannelID) {
	f.DropFromBridge(ch)
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.channels[ch]; ok {
		c.inApp = false
	}
}

// DestroyBridge removes a bridge; its channels stay in the application.
func (f *Fake) DestroyBridge(ctx context.Context, id asterisk.BridgeID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := f.bridgeLocked(ctx, "destroy bridge", id)
	if err != nil {
		return err
	}
	f.recordLocked("bridge-destroy %s", id)
	for _, ch := range append([]asterisk.ChannelID(nil), b.Channels...) {
		c, ok := f.channels[ch]
		if !ok {
			continue
		}
		if b.Type == asterisk.BridgeHolding && f.holdLeave > 0 {
			f.leaveHoldLaterLocked(c, b)
			continue
		}
		f.leaveBridgeLocked(c)
	}
	for pid, p := range f.playbacks {
		if p.bridge == id {
			f.finishPlaybackLocked(pid, asterisk.PlaybackDone)
		}
	}
	for name, r := range f.recordings {
		if r.bridge == id {
			if f.endsLost {
				f.endRecordingLocked(name, asterisk.RecordingStateDone)
				continue
			}
			f.finishRecordingLocked(name, asterisk.RecordingStateDone)
		}
	}
	delete(f.bridges, id)
	f.emitLocked(asterisk.BridgeDestroyed{At: f.at(), Bridge: b.snapshot()})
	return nil
}

// StartBridgeMOH plays music on hold into a bridge.
func (f *Fake) StartBridgeMOH(ctx context.Context, id asterisk.BridgeID, class string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := f.bridgeLocked(ctx, "start bridge music on hold", id)
	if err != nil {
		return err
	}
	if class == "" {
		class = "default"
	}
	f.recordLocked("bridge-moh %s %s", id, class)
	b.moh = class
	return nil
}

// StopBridgeMOH stops music on hold in a bridge.
func (f *Fake) StopBridgeMOH(ctx context.Context, id asterisk.BridgeID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := f.bridgeLocked(ctx, "stop bridge music on hold", id)
	if err != nil {
		return err
	}
	f.recordLocked("bridge-stop-moh %s", id)
	b.moh = ""
	return nil
}

// leaveHoldLaterLocked takes a channel out of a holding bridge that is
// being destroyed after Options.HoldLeaveDelay, the way Asterisk lets it
// go after the request returned.
func (f *Fake) leaveHoldLaterLocked(c *channel, b *bridge) {
	snap := b.snapshot()
	c.bridge, c.leavingHold = "", true
	f.clock.AfterFunc(f.holdLeave, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		c.leavingHold = false
		for i, id := range snap.Channels {
			if id == c.ID {
				snap.Channels = append(snap.Channels[:i:i], snap.Channels[i+1:]...)
				break
			}
		}
		f.emitLocked(asterisk.ChannelLeftBridge{At: f.at(), Bridge: snap, Channel: c.Channel})
	})
}

// SetHoldLeaveDelay sets Options.HoldLeaveDelay on a fake that runs.
func (f *Fake) SetHoldLeaveDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdLeave = d
}
