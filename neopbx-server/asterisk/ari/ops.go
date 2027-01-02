package ari

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

func ch(id asterisk.ChannelID) string { return "channels/" + seg(string(id)) }
func br(id asterisk.BridgeID) string  { return "bridges/" + seg(string(id)) }

type variablesBody struct {
	Variables map[string]string `json:"variables"`
}

// Originate creates the channel in the application (POST
// /channels/create), then dials it (POST /channels/{id}/dial).
//
// When the dial cannot start, the channel is hung up again. The same
// happens when the create request got no answer, because Asterisk may
// have made the channel all the same. That hang-up runs in the background
// with its own deadline (Config.RequestTimeout): Originate returns the
// error at once and never waits longer than ctx allows, so a stuck
// Asterisk cannot hold up the caller (the call engine's loop) beyond its
// command timeout. A channel the hang-up does not reach stays in the
// application until the engine clears it as an orphan.
func (c *Client) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	if req.ID == "" || req.Endpoint == "" {
		return asterisk.Channel{}, asterisk.NewError("originate", asterisk.ErrInvalid, "id and endpoint are required")
	}
	q := url.Values{
		"endpoint":  {req.Endpoint},
		"app":       {c.cfg.App},
		"channelId": {string(req.ID)},
	}
	if len(req.AppArgs) > 0 {
		q.Set("appArgs", strings.Join(req.AppArgs, ","))
	}
	vars := map[string]string{}
	for k, v := range req.Variables {
		vars[k] = v
	}
	if req.CallerID.Number != "" {
		vars["CALLERID(num)"] = req.CallerID.Number
	}
	if req.CallerID.Name != "" {
		vars["CALLERID(name)"] = req.CallerID.Name
	}
	var body any
	if len(vars) > 0 {
		body = variablesBody{Variables: vars}
	}
	if d := req.Dialplan; d != nil {
		// One request: Asterisk dials and, once answered, runs the
		// dialplan on the channel.
		q.Del("app")
		q.Del("appArgs")
		q.Set("context", d.Context)
		q.Set("extension", d.Extension)
		q.Set("priority", fmt.Sprint(max(d.Priority, 1)))
		if req.Timeout > 0 {
			q.Set("timeout", seconds(req.Timeout))
		}
		var w wireChannel
		if err := c.do(ctx, "originate channel", http.MethodPost, "channels", q, body, &w, nil); err != nil {
			if noAnswer(err) {
				c.hangUpLater(req.ID, true)
			}
			return asterisk.Channel{}, err
		}
		return w.model(), nil
	}
	// Registered before the create request: StasisStart can come before
	// its answer.
	entered := c.awaitStart(req.ID)
	defer c.forgetStart(req.ID, entered)
	var w wireChannel
	if err := c.do(ctx, "create channel", http.MethodPost, "channels/create", q, body, &w, nil); err != nil {
		if noAnswer(err) {
			c.hangUpLater(req.ID, true)
		}
		return asterisk.Channel{}, err
	}
	dq := url.Values{}
	if req.Caller != "" {
		dq.Set("caller", string(req.Caller))
	}
	if req.Timeout > 0 {
		dq.Set("timeout", seconds(req.Timeout))
	}
	var err error
	if c.waitStart(ctx, entered) {
		err = c.do(ctx, "dial channel", http.MethodPost, ch(req.ID)+"/dial", dq, nil, nil, nil)
	} else {
		err = c.dialChannel(ctx, req.ID, dq)
	}
	if err != nil {
		c.hangUpLater(req.ID, false)
		return asterisk.Channel{}, err
	}
	return w.model(), nil
}

// awaitStart registers a channel whose StasisStart Originate waits for.
// The returned channel closes when it arrives.
func (c *Client) awaitStart(id asterisk.ChannelID) chan struct{} {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if c.starting == nil {
		c.starting = map[asterisk.ChannelID]chan struct{}{}
	}
	done := make(chan struct{})
	c.starting[id] = done
	return done
}

// forgetStart ends what awaitStart began, unless another one waits by now.
func (c *Client) forgetStart(id asterisk.ChannelID, waited chan struct{}) {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if c.starting[id] == waited {
		delete(c.starting, id)
	}
}

// started is called by the event reader with every StasisStart.
func (c *Client) started(id asterisk.ChannelID) {
	c.startMu.Lock()
	defer c.startMu.Unlock()
	if done, ok := c.starting[id]; ok {
		close(done)
		delete(c.starting, id)
	}
}

// waitStart waits for the StasisStart of a channel made with
// channels/create. Asterisk answers the create request before the channel
// has entered the application, and a dial in that moment fails with 409
// "Channel not in Stasis application" (the call tests saw it on a busy
// machine). It waits while the event connection is up, until ctx ends
// or for Config.RequestTimeout, and reports whether StasisStart came.
func (c *Client) waitStart(ctx context.Context, entered <-chan struct{}) bool {
	select {
	case <-entered:
		return true
	default:
	}
	if !c.eventsUp.Load() {
		return false
	}
	t := c.clock.NewTimer(c.cfg.RequestTimeout)
	defer t.Stop()
	select {
	case <-entered:
		return true
	case <-t.C():
		return false
	case <-ctx.Done():
		return false
	}
}

// dialChannel dials a channel made with channels/create whose StasisStart
// the client did not see: the event connection was down or the event got
// lost. A dial that fails with 409 "Channel not in Stasis application" is
// tried again with a short, growing pause for up to a second, or until ctx
// ends.
func (c *Client) dialChannel(ctx context.Context, id asterisk.ChannelID, q url.Values) error {
	pause := 5 * time.Millisecond
	deadline := c.clock.Now().Add(time.Second)
	for {
		err := c.do(ctx, "dial channel", http.MethodPost, ch(id)+"/dial", q, nil, nil, nil)
		if !errors.Is(err, asterisk.ErrNotInApplication) || !c.clock.Now().Before(deadline) {
			return err
		}
		if !c.sleep(ctx, pause) {
			return err
		}
		pause = min(pause*2, 200*time.Millisecond)
	}
}

// noAnswer reports whether a request failed without an answer from
// Asterisk, so nothing is known about whether it happened.
func noAnswer(err error) bool {
	var aerr *asterisk.Error
	return errors.As(err, &aerr) && aerr.Status == 0 && errors.Is(err, asterisk.ErrUnavailable)
}

// How long hangUpLater looks for a channel Asterisk did not say it made: such a
// request is carried out moments after a busy Asterisk goes on.
const (
	hangUpFirst = 100 * time.Millisecond
	hangUpLast  = 5 * time.Second
	hangUpFor   = time.Minute
)

// hangUpLater hangs up a channel the client made for a request that failed,
// without waiting: it runs in its own goroutine, so the caller's deadline holds.
// It tries until Asterisk took it. unanswered says that Asterisk did not answer
// the request that makes the channel and may still carry it out, so one it does
// not know is looked for again, at once when it enters the application, until
// Asterisk has not known it for hangUpFor (#2964).
func (c *Client) hangUpLater(id asterisk.ChannelID, unanswered bool) {
	entered := c.awaitStart(id)
	go func() {
		defer c.forgetStart(id, entered)
		wait, pause, warned := (<-chan struct{})(entered), hangUpFirst, false
		for unknown := (time.Time{}); ; pause = min(2*pause, hangUpLast) {
			ctx, cancel := context.WithTimeout(context.Background(), c.cfg.RequestTimeout)
			err := c.Hangup(ctx, id, asterisk.CauseFailure)
			cancel()
			now := c.clock.Now()
			switch {
			case err == nil:
				return
			case !errors.Is(err, asterisk.ErrNotFound):
				unknown = time.Time{}
				if !warned {
					warned = true
					c.log.Warn("could not hang up a channel whose dial failed; it is tried again", "channel", id, "err", err)
				}
			case !unanswered:
				return
			case unknown.IsZero():
				unknown = now
			case now.Sub(unknown) >= hangUpFor:
				return
			}
			t := c.clock.NewTimer(pause)
			select {
			case <-wait:
				wait = nil
			case <-t.C():
			case <-c.ended():
				t.Stop()
				return
			}
			t.Stop()
		}
	}()
}

// Channel returns a channel.
func (c *Client) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	var w wireChannel
	if err := c.do(ctx, "get channel", http.MethodGet, ch(id), nil, nil, &w, nil); err != nil {
		return asterisk.Channel{}, err
	}
	return w.model(), nil
}

// Channels returns every channel Asterisk has.
func (c *Client) Channels(ctx context.Context) ([]asterisk.Channel, error) {
	var w []wireChannel
	if err := c.do(ctx, "list channels", http.MethodGet, "channels", nil, nil, &w, nil); err != nil {
		return nil, err
	}
	out := make([]asterisk.Channel, len(w))
	for i := range w {
		out[i] = w[i].model()
	}
	return out, nil
}

func (c *Client) channelCall(ctx context.Context, op, method string, id asterisk.ChannelID, sub string, q url.Values) error {
	return c.do(ctx, op, method, ch(id)+"/"+sub, q, nil, nil, nil)
}

// Answer answers a channel.
func (c *Client) Answer(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "answer channel", http.MethodPost, id, "answer", nil)
}

// Ring sends ringing.
func (c *Client) Ring(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "ring channel", http.MethodPost, id, "ring", nil)
}

// StopRing stops ringing.
func (c *Client) StopRing(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "stop ringing channel", http.MethodDelete, id, "ring", nil)
}

// Progress sends call progress.
func (c *Client) Progress(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "send progress", http.MethodPost, id, "progress", nil)
}

// Hangup hangs a channel up. The cause goes to Asterisk as reason_code,
// the Q.850 number.
func (c *Client) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	q := url.Values{}
	if cause != 0 {
		q.Set("reason_code", strconv.Itoa(int(cause)))
	}
	return c.do(ctx, "hang up channel", http.MethodDelete, ch(id), q, nil, nil, nil)
}

// Hold puts the far end on hold.
func (c *Client) Hold(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "hold channel", http.MethodPost, id, "hold", nil)
}

// Unhold takes the far end off hold.
func (c *Client) Unhold(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "unhold channel", http.MethodDelete, id, "hold", nil)
}

// Mute mutes a channel.
func (c *Client) Mute(ctx context.Context, id asterisk.ChannelID, dir asterisk.Direction) error {
	return c.channelCall(ctx, "mute channel", http.MethodPost, id, "mute", url.Values{"direction": {direction(dir)}})
}

// Unmute unmutes a channel.
func (c *Client) Unmute(ctx context.Context, id asterisk.ChannelID, dir asterisk.Direction) error {
	return c.channelCall(ctx, "unmute channel", http.MethodDelete, id, "mute", url.Values{"direction": {direction(dir)}})
}

func direction(d asterisk.Direction) string {
	if d == "" {
		return string(asterisk.DirectionBoth)
	}
	return string(d)
}

// SendDTMF sends digits.
func (c *Client) SendDTMF(ctx context.Context, id asterisk.ChannelID, dtmf asterisk.DTMF) error {
	q := url.Values{"dtmf": {dtmf.Digits}}
	if dtmf.Duration > 0 {
		q.Set("duration", millis(dtmf.Duration))
	}
	if dtmf.Between > 0 {
		q.Set("between", millis(dtmf.Between))
	}
	return c.channelCall(ctx, "send dtmf", http.MethodPost, id, "dtmf", q)
}

// Variable reads a channel variable.
func (c *Client) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	var w struct {
		Value string `json:"value"`
	}
	if err := c.do(ctx, "get channel variable", http.MethodGet, ch(id)+"/variable", url.Values{"variable": {name}}, nil, &w, nil); err != nil {
		return "", err
	}
	return w.Value, nil
}

// SetVariable sets a channel variable.
func (c *Client) SetVariable(ctx context.Context, id asterisk.ChannelID, name, value string) error {
	// In the body: Asterisk's HTTP server refuses a request line longer
	// than 4 KB, and a value can be longer (the adoption snapshot, #2016).
	body := map[string]string{"variable": name, "value": value}
	return c.do(ctx, "set channel variable", http.MethodPost, ch(id)+"/variable", nil, body, nil, nil)
}

// GlobalVariable reads a global variable (GET /asterisk/variable); ""
// when it is not set.
func (c *Client) GlobalVariable(ctx context.Context, name string) (string, error) {
	var w struct {
		Value string `json:"value"`
	}
	if err := c.do(ctx, "get global variable", http.MethodGet, "asterisk/variable", url.Values{"variable": {name}}, nil, &w, nil); err != nil {
		return "", err
	}
	return w.Value, nil
}

// SetGlobalVariable sets a global variable (POST /asterisk/variable), in
// the body as a channel's; "" removes it (no value at all).
func (c *Client) SetGlobalVariable(ctx context.Context, name, value string) error {
	body := map[string]string{"variable": name}
	if value != "" {
		body["value"] = value
	}
	return c.do(ctx, "set global variable", http.MethodPost, "asterisk/variable", nil, body, nil, nil)
}

// Redirect sends an unanswered channel to another endpoint.
func (c *Client) Redirect(ctx context.Context, id asterisk.ChannelID, endpoint string) error {
	return c.channelCall(ctx, "redirect channel", http.MethodPost, id, "redirect", url.Values{"endpoint": {endpoint}})
}

// Continue sends the channel into the dialplan.
func (c *Client) Continue(ctx context.Context, id asterisk.ChannelID, to asterisk.DialplanTarget) error {
	q := url.Values{}
	if to.Context != "" {
		q.Set("context", to.Context)
	}
	if to.Extension != "" {
		q.Set("extension", to.Extension)
	}
	if to.Priority > 0 {
		q.Set("priority", strconv.Itoa(to.Priority))
	}
	if to.Label != "" {
		q.Set("label", to.Label)
	}
	return c.channelCall(ctx, "continue in dialplan", http.MethodPost, id, "continue", q)
}

// inOrderVar is a value Asterisk reads in the call's own order; only such a
// one will do in its place.
const inOrderVar = "CHANNEL(pjsip,call-id)"

// TransferProgress tells the phone that asked for a transfer how it goes. It
// reads inOrderVar first, within the same ctx; without an answer the phone is
// told nothing.
func (c *Client) TransferProgress(ctx context.Context, id asterisk.ChannelID, state asterisk.TransferState) error {
	if _, err := c.Variable(ctx, id, inOrderVar); err != nil {
		return err
	}
	return c.channelCall(ctx, "transfer progress", http.MethodPost, id, "transfer_progress", url.Values{"states": {string(state)}})
}

// StartMOH plays music on hold to a channel.
func (c *Client) StartMOH(ctx context.Context, id asterisk.ChannelID, class string) error {
	q := url.Values{}
	if class != "" {
		q.Set("mohClass", class)
	}
	return c.channelCall(ctx, "start music on hold", http.MethodPost, id, "moh", q)
}

// StopMOH stops music on hold on a channel.
func (c *Client) StopMOH(ctx context.Context, id asterisk.ChannelID) error {
	return c.channelCall(ctx, "stop music on hold", http.MethodDelete, id, "moh", nil)
}

// CreateBridge makes a bridge with the request's id.
func (c *Client) CreateBridge(ctx context.Context, req asterisk.BridgeRequest) (asterisk.Bridge, error) {
	if req.ID == "" {
		return asterisk.Bridge{}, asterisk.NewError("create bridge", asterisk.ErrInvalid, "id is required")
	}
	typ := string(req.Type)
	if typ == "" {
		typ = string(asterisk.BridgeMixing)
	}
	if req.DTMFEvents {
		typ += ",dtmf_events"
	}
	if req.ProxyMedia {
		typ += ",proxy_media"
	}
	q := url.Values{"type": {typ}}
	if req.Name != "" {
		q.Set("name", req.Name)
	}
	var w wireBridge
	if err := c.do(ctx, "create bridge", http.MethodPost, br(req.ID), q, nil, &w, nil); err != nil {
		return asterisk.Bridge{}, err
	}
	return w.model(), nil
}

// Bridge returns a bridge.
func (c *Client) Bridge(ctx context.Context, id asterisk.BridgeID) (asterisk.Bridge, error) {
	var w wireBridge
	if err := c.do(ctx, "get bridge", http.MethodGet, br(id), nil, nil, &w, nil); err != nil {
		return asterisk.Bridge{}, err
	}
	return w.model(), nil
}

// AddToBridge puts a channel into a bridge. ARI answers 400 when the
// channel does not exist and 422 when it is not in the application.
func (c *Client) AddToBridge(ctx context.Context, id asterisk.BridgeID, channel asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	q := url.Values{"channel": {string(channel)}}
	if opts.Role != "" {
		q.Set("role", opts.Role)
	}
	if opts.Mute {
		q.Set("mute", "true")
	}
	if opts.AbsorbDTMF {
		q.Set("absorbDTMF", "true")
	}
	if opts.KeepNames {
		q.Set("inhibitConnectedLineUpdates", "true")
	}
	return c.do(ctx, "add channel to bridge", http.MethodPost, br(id)+"/addChannel", q, nil, nil, map[int]error{
		http.StatusBadRequest:          asterisk.ErrNotFound,
		http.StatusUnprocessableEntity: asterisk.ErrNotInApplication,
	})
}

// RemoveFromBridge takes a channel out of a bridge. ARI answers 400 when
// the channel does not exist and 422 when it is not in this bridge.
func (c *Client) RemoveFromBridge(ctx context.Context, id asterisk.BridgeID, channel asterisk.ChannelID) error {
	return c.do(ctx, "remove channel from bridge", http.MethodPost, br(id)+"/removeChannel", url.Values{"channel": {string(channel)}}, nil, nil, map[int]error{
		http.StatusBadRequest:          asterisk.ErrNotFound,
		http.StatusUnprocessableEntity: asterisk.ErrInvalidState,
	})
}

// DestroyBridge removes a bridge.
func (c *Client) DestroyBridge(ctx context.Context, id asterisk.BridgeID) error {
	return c.do(ctx, "destroy bridge", http.MethodDelete, br(id), nil, nil, nil, nil)
}

// StartBridgeMOH plays music on hold into a bridge.
func (c *Client) StartBridgeMOH(ctx context.Context, id asterisk.BridgeID, class string) error {
	q := url.Values{}
	if class != "" {
		q.Set("mohClass", class)
	}
	return c.do(ctx, "start bridge music on hold", http.MethodPost, br(id)+"/moh", q, nil, nil, nil)
}

// StopBridgeMOH stops music on hold in a bridge.
func (c *Client) StopBridgeMOH(ctx context.Context, id asterisk.BridgeID) error {
	return c.do(ctx, "stop bridge music on hold", http.MethodDelete, br(id)+"/moh", nil, nil, nil, nil)
}

// Play plays media to a channel or bridge under the request's id.
func (c *Client) Play(ctx context.Context, req asterisk.PlayRequest) error {
	if req.ID == "" || len(req.Media) == 0 || (req.Channel == "") == (req.Bridge == "") {
		return asterisk.NewError("play media", asterisk.ErrInvalid, "id, media and one target are required")
	}
	for _, m := range req.Media {
		if strings.Contains(m, ",") {
			// ARI splits the media parameter at commas.
			return asterisk.NewError("play media", asterisk.ErrInvalid, "a media URI must not contain a comma: "+m)
		}
	}
	q := url.Values{"media": {strings.Join(req.Media, ",")}}
	if req.Language != "" {
		q.Set("lang", req.Language)
	}
	path := ch(req.Channel)
	if req.Bridge != "" {
		path = br(req.Bridge)
	}
	return c.do(ctx, "play media", http.MethodPost, path+"/play/"+seg(string(req.ID)), q, nil, nil, nil)
}

// StopPlayback stops a playback.
//
// Asterisk 24 sends PlaybackStarted before the playback can be stopped:
// play_on_channel in res_stasis_playback.c publishes the state "playing"
// and only then marks the playback controllable, and a stop in between
// fails with 500 "Could not stop playback" (#162). The stop is tried again
// with a short, growing pause for up to a second, or until ctx ends.
func (c *Client) StopPlayback(ctx context.Context, id asterisk.PlaybackID) error {
	pause := 5 * time.Millisecond
	deadline := c.clock.Now().Add(time.Second)
	for {
		err := c.do(ctx, "stop playback", http.MethodDelete, "playbacks/"+seg(string(id)), nil, nil, nil, nil)
		var aerr *asterisk.Error
		if !errors.As(err, &aerr) || aerr.Status != http.StatusInternalServerError || !c.clock.Now().Before(deadline) {
			return err
		}
		if !c.sleep(ctx, pause) {
			return err
		}
		pause = min(pause*2, 200*time.Millisecond)
	}
}

// Record records a channel or bridge.
func (c *Client) Record(ctx context.Context, req asterisk.RecordRequest) error {
	if req.Name == "" || req.Format == "" || (req.Channel == "") == (req.Bridge == "") {
		return asterisk.NewError("record", asterisk.ErrInvalid, "name, format and one target are required")
	}
	q := url.Values{"name": {req.Name}, "format": {req.Format}}
	if req.MaxDuration > 0 {
		q.Set("maxDurationSeconds", seconds(req.MaxDuration))
	}
	if req.MaxSilence > 0 {
		q.Set("maxSilenceSeconds", seconds(req.MaxSilence))
	}
	if req.IfExists != "" {
		q.Set("ifExists", req.IfExists)
	}
	if req.Beep {
		q.Set("beep", "true")
	}
	if req.TerminateOn != "" {
		q.Set("terminateOn", req.TerminateOn)
	}
	path := ch(req.Channel)
	if req.Bridge != "" {
		path = br(req.Bridge)
	}
	return c.do(ctx, "record", http.MethodPost, path+"/record", q, nil, nil, map[int]error{
		http.StatusUnprocessableEntity: asterisk.ErrInvalid,
	})
}

// stopAgain is the pause before a stop Asterisk forgot is asked for again.
const stopAgain = 10 * time.Millisecond

// StopRecording ends a recording and keeps the file. Asterisk answers the stop
// of a recording it has not begun yet with success, calls it canceled and
// records all the same (#2944). So the stop is asked for until the recording is
// over or stops. One that stops is called done at once: its file is closed a
// moment later, when LiveRecording does not find it any more.
func (c *Client) StopRecording(ctx context.Context, name string) error {
	for {
		if err := c.do(ctx, "stop recording", http.MethodPost, "recordings/live/"+seg(name)+"/stop", nil, nil, nil, nil); err != nil && !errors.Is(err, asterisk.ErrConflict) {
			return err
		}
		state, err := c.RecordingState(ctx, name)
		if errors.Is(err, asterisk.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		switch state {
		case asterisk.RecordingStateCanceled, asterisk.RecordingStateQueued, asterisk.RecordingStateRecording, asterisk.RecordingStatePaused:
		default:
			return nil
		}
		select {
		case <-ctx.Done():
			return &asterisk.Error{Op: "stop recording", Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
		case <-time.After(stopAgain):
		}
	}
}

// CancelRecording ends a recording and drops the file.
func (c *Client) CancelRecording(ctx context.Context, name string) error {
	return c.do(ctx, "cancel recording", http.MethodDelete, "recordings/live/"+seg(name), nil, nil, nil, nil)
}

// Snoop makes a snoop channel with the request's id.
func (c *Client) Snoop(ctx context.Context, req asterisk.SnoopRequest) (asterisk.Channel, error) {
	if req.ID == "" || req.Channel == "" {
		return asterisk.Channel{}, asterisk.NewError("snoop channel", asterisk.ErrInvalid, "id and channel are required")
	}
	q := url.Values{"app": {c.cfg.App}, "spy": {snoopDir(req.Spy)}, "whisper": {snoopDir(req.Whisper)}}
	if len(req.AppArgs) > 0 {
		q.Set("appArgs", strings.Join(req.AppArgs, ","))
	}
	var w wireChannel
	if err := c.do(ctx, "snoop channel", http.MethodPost, ch(req.Channel)+"/snoop/"+seg(string(req.ID)), q, nil, &w, nil); err != nil {
		return asterisk.Channel{}, err
	}
	return w.model(), nil
}

func snoopDir(d asterisk.Direction) string {
	if d == "" {
		return string(asterisk.DirectionNone)
	}
	return string(d)
}

// ExternalMedia makes an external media channel with the request's id.
func (c *Client) ExternalMedia(ctx context.Context, req asterisk.ExternalMediaRequest) (asterisk.Channel, error) {
	if req.ID == "" || req.Host == "" || req.Format == "" {
		return asterisk.Channel{}, asterisk.NewError("external media", asterisk.ErrInvalid, "id, host and format are required")
	}
	q := url.Values{"channelId": {string(req.ID)}, "app": {c.cfg.App}, "external_host": {req.Host}, "format": {req.Format}}
	if req.Encapsulation != "" {
		q.Set("encapsulation", req.Encapsulation)
	}
	if req.Transport != "" {
		q.Set("transport", req.Transport)
	}
	if req.Data != "" {
		q.Set("data", req.Data)
	}
	var w wireChannel
	if err := c.do(ctx, "external media", http.MethodPost, "channels/externalMedia", q, nil, &w, nil); err != nil {
		return asterisk.Channel{}, err
	}
	return w.model(), nil
}

func stasisDevice(name string) string { return "deviceStates/" + seg("Stasis:"+name) }

// SetDeviceState sets the device state Stasis:<name>.
func (c *Client) SetDeviceState(ctx context.Context, name string, state asterisk.DeviceState) error {
	return c.do(ctx, "set device state", http.MethodPut, stasisDevice(name), url.Values{"deviceState": {string(state)}}, nil, nil, nil)
}

// DeleteDeviceState removes the device state Stasis:<name>.
func (c *Client) DeleteDeviceState(ctx context.Context, name string) error {
	return c.do(ctx, "delete device state", http.MethodDelete, stasisDevice(name), nil, nil, nil, nil)
}

// SetPresence sets CustomPresence:<name> through the dialplan function
// PRESENCE_STATE, which ARI writes like a global variable. Subtype and
// message go base64 encoded (the "e" option), so they may hold commas.
func (c *Client) SetPresence(ctx context.Context, name string, p asterisk.Presence) error {
	value := string(p.State) + "," + base64.StdEncoding.EncodeToString([]byte(p.Subtype)) + "," +
		base64.StdEncoding.EncodeToString([]byte(p.Message)) + ",e"
	q := url.Values{"variable": {"PRESENCE_STATE(CustomPresence:" + name + ")"}, "value": {value}}
	return c.do(ctx, "set presence", http.MethodPost, "asterisk/variable", q, nil, nil, nil)
}

var _ asterisk.PresenceSetter = (*Client)(nil)

// SendMessage sends a text to a PJSIP endpoint as a SIP MESSAGE.
func (c *Client) SendMessage(ctx context.Context, endpoint, from, body string) error {
	q := url.Values{"from": {from}, "body": {body}}
	return c.do(ctx, "send message", http.MethodPut, "endpoints/PJSIP/"+seg(endpoint)+"/sendMessage", q, nil, nil, nil)
}

var _ asterisk.MessageSender = (*Client)(nil)

// DeviceStates lists the device states Stasis:<name>.
func (c *Client) DeviceStates(ctx context.Context) ([]string, error) {
	var list []struct {
		Name string `json:"name"`
	}
	if err := c.do(ctx, "list device states", http.MethodGet, "deviceStates", nil, nil, &list, nil); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, d := range list {
		if name, ok := strings.CutPrefix(d.Name, "Stasis:"); ok {
			out = append(out, name)
		}
	}
	return out, nil
}

// DeletePresence removes CustomPresence:<name>. ARI has no resource for
// it: Asterisk keeps custom presences in its database, where the dialplan
// function DB_DELETE removes them.
func (c *Client) DeletePresence(ctx context.Context, name string) error {
	q := url.Values{"variable": {"DB_DELETE(CustomPresence/" + name + ")"}, "value": {""}}
	return c.do(ctx, "delete presence", http.MethodPost, "asterisk/variable", q, nil, nil, nil)
}

var _ asterisk.StateLister = (*Client)(nil)

// SetMailbox sets a mailbox's message counts.
func (c *Client) SetMailbox(ctx context.Context, name string, state asterisk.MailboxState) error {
	q := url.Values{"newMessages": {strconv.Itoa(state.New)}, "oldMessages": {strconv.Itoa(state.Old)}}
	return c.do(ctx, "set mailbox", http.MethodPut, "mailboxes/"+seg(name), q, nil, nil, nil)
}

// DeleteMailbox removes a mailbox.
func (c *Client) DeleteMailbox(ctx context.Context, name string) error {
	return c.do(ctx, "delete mailbox", http.MethodDelete, "mailboxes/"+seg(name), nil, nil, nil, nil)
}

// Endpoint returns an endpoint.
func (c *Client) Endpoint(ctx context.Context, tech, resource string) (asterisk.Endpoint, error) {
	var w wireEndpoint
	if err := c.do(ctx, "get endpoint", http.MethodGet, "endpoints/"+seg(tech)+"/"+seg(resource), nil, nil, &w, nil); err != nil {
		return asterisk.Endpoint{}, err
	}
	return w.model(), nil
}

// ReloadModule reloads a module.
func (c *Client) ReloadModule(ctx context.Context, module string) error {
	return c.do(ctx, "reload module", http.MethodPut, "asterisk/modules/"+seg(module), nil, nil, nil, map[int]error{
		http.StatusConflict: asterisk.ErrFailed,
	})
}

// Application lists what the application owns.
func (c *Client) Application(ctx context.Context) (asterisk.Application, error) {
	var w wireApplication
	if err := c.do(ctx, "get application", http.MethodGet, "applications/"+seg(c.cfg.App), nil, nil, &w, nil); err != nil {
		return asterisk.Application{}, err
	}
	app := asterisk.Application{Name: w.Name}
	for _, id := range w.ChannelIDs {
		app.Channels = append(app.Channels, asterisk.ChannelID(id))
	}
	for _, id := range w.BridgeIDs {
		app.Bridges = append(app.Bridges, asterisk.BridgeID(id))
	}
	return app, nil
}

// Info is what Asterisk says about itself.
type Info struct {
	// Version is Asterisk's version, such as "24.0.0".
	Version string
	// BuildUser names who built it, for NeoPBX's own build with its level
	// (pbx.AsteriskBuild).
	BuildUser string
	// StartedAt is when Asterisk started, ReloadedAt when it last
	// reloaded its configuration. Both are UTC.
	StartedAt  time.Time
	ReloadedAt time.Time
}

// Info asks Asterisk for its version and when it started
// (GET /asterisk/info).
func (c *Client) Info(ctx context.Context) (Info, error) {
	var w struct {
		Build struct {
			User string `json:"user"`
		} `json:"build"`
		System struct {
			Version string `json:"version"`
		} `json:"system"`
		Status struct {
			StartupTime    string `json:"startup_time"`
			LastReloadTime string `json:"last_reload_time"`
		} `json:"status"`
	}
	if err := c.do(ctx, "get info", http.MethodGet, "asterisk/info", nil, nil, &w, nil); err != nil {
		return Info{}, err
	}
	return Info{
		Version:    w.System.Version,
		BuildUser:  w.Build.User,
		StartedAt:  parseTime(w.Status.StartupTime),
		ReloadedAt: parseTime(w.Status.LastReloadTime),
	}, nil
}
