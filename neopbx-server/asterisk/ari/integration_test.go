//go:build asterisk

// Integration tests against a real Asterisk. Run them with
//
//	go test -tags asterisk ./asterisk/ari/
//
// which starts NeoPBX's Asterisk image in the sandbox (see TestMain), or
// against an Asterisk of your own with
//
//	NEOPBX_TEST_ARI_URL=http://127.0.0.1:8088/ari \
//	NEOPBX_TEST_ARI_USER=neopbx NEOPBX_TEST_ARI_PASSWORD=... \
//	go test -tags asterisk ./asterisk/ari/
//
// They need nothing but an ARI user and the modules of NeoPBX's Asterisk
// build: no dialplan and no phones. Calls are played with external media
// channels, which enter the application without SIP.
package ari

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

func realClient(t *testing.T) *Client {
	t.Helper()
	return realClientFor(t, uniq(t, asterisk.AppName))
}

func realClientFor(t *testing.T, app string) *Client {
	t.Helper()
	u := os.Getenv("NEOPBX_TEST_ARI_URL")
	if u == "" {
		t.Fatal("NEOPBX_TEST_ARI_URL is not set; TestMain sets it")
	}
	c, err := New(Config{
		App:        app,
		URL:        u,
		Username:   os.Getenv("NEOPBX_TEST_ARI_USER"),
		Password:   os.Getenv("NEOPBX_TEST_ARI_PASSWORD"),
		Logger:     slog.New(slog.NewTextHandler(testLog{t}, nil)),
		MinBackoff: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, c, "ConnectionRestored", func(ev asterisk.Event) bool { return ev.Kind() == "ConnectionRestored" })
	return c
}

type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) { l.t.Log(string(p)); return len(p), nil }

// waitFor reads events until match accepts one, and returns the events
// read, the match last.
func waitFor(t *testing.T, c *Client, what string, match func(asterisk.Event) bool) []asterisk.Event {
	t.Helper()
	var seen []asterisk.Event
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			seen = append(seen, ev)
			if match(ev) {
				return seen
			}
		case <-deadline:
			t.Fatalf("no %s within 10s; saw %s", what, kinds(seen))
			return nil
		}
	}
}

func kinds(evs []asterisk.Event) []string {
	var out []string
	for _, ev := range evs {
		out = append(out, ev.Kind())
	}
	return out
}

func uniq(t *testing.T, prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

func externalChannel(t *testing.T, c *Client) asterisk.ChannelID {
	t.Helper()
	id := asterisk.ChannelID(uniq(t, "it"))
	ch, err := c.ExternalMedia(t.Context(), asterisk.ExternalMediaRequest{ID: id, Host: "127.0.0.1:40000", Format: "ulaw"})
	if err != nil {
		t.Fatalf("external media: %v", err)
	}
	if ch.ID != id {
		t.Fatalf("external media channel has id %q, want %q", ch.ID, id)
	}
	waitFor(t, c, "StasisStart", func(ev asterisk.Event) bool {
		s, ok := ev.(asterisk.StasisStart)
		return ok && s.Channel.ID == id
	})
	t.Cleanup(func() { c.Hangup(context.Background(), id, asterisk.CauseNormal) })
	return id
}

// Asterisk answers a handshake whose client is gone and gives it the
// application: the client is back at once. A second client that stays keeps
// the application (#2520).
func TestRealReplacedClientTellsAGoneClientFromALiveOne(t *testing.T) {
	c := realClient(t)
	kind := func(k string) func(asterisk.Event) bool {
		return func(ev asterisk.Event) bool { return ev.Kind() == k }
	}
	for range 5 {
		conn, err := net.Dial("tcp", c.base.Host)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "GET /ari/events?app=%[1]s,%[1]s-holder HTTP/1.1\r\nHost: asterisk\r\nAuthorization: %[2]s\r\n"+
			"Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %[3]s\r\n\r\n",
			c.cfg.App, basicAuth(c.cfg.Username, c.cfg.Password), base64.StdEncoding.EncodeToString(make([]byte, 16)))
		conn.Close()
		waitFor(t, c, "ApplicationReplaced", kind("ApplicationReplaced"))
		waitFor(t, c, "ConnectionRestored", kind("ConnectionRestored")) // within 10 s, not MaxBackoff
	}
	externalChannel(t, c) // events arrive

	second := realClientFor(t, c.cfg.App)
	waitFor(t, c, "ApplicationReplaced", kind("ApplicationReplaced"))
	waitFor(t, c, "ConnectionLost", kind("ConnectionLost"))
	select {
	case ev := <-c.Events():
		t.Fatalf("%s: took the application from a live client", ev.Kind())
	case <-time.After(5 * time.Second):
	}
	externalChannel(t, second)
}

func TestRealApplicationIsRegistered(t *testing.T) {
	c := realClientFor(t, "")
	app, err := c.Application(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if app.Name != asterisk.AppName {
		t.Errorf("application %q", app.Name)
	}
}

func TestRealMissingObjectsAreNotFound(t *testing.T) {
	c := realClient(t)
	ctx := t.Context()
	if _, err := c.Channel(ctx, "neopbx-none"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("channel: %v", err)
	}
	if err := c.Hangup(ctx, "neopbx-none", asterisk.CauseNormal); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("hangup: %v", err)
	}
	if _, err := c.Bridge(ctx, "neopbx-none"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("bridge: %v", err)
	}
	if err := c.DestroyBridge(ctx, "neopbx-none"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("destroy bridge: %v", err)
	}
	if _, err := c.Endpoint(ctx, "PJSIP", "dev-none"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("endpoint: %v", err)
	}
	if err := c.StopPlayback(ctx, "neopbx-none"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("stop playback: %v", err)
	}
}

func TestRealOriginateToAnUnknownEndpointFails(t *testing.T) {
	c := realClient(t)
	_, err := c.Originate(t.Context(), asterisk.OriginateRequest{ID: asterisk.ChannelID(uniq(t, "it")), Endpoint: "PJSIP/dev-none"})
	if err == nil {
		t.Fatal("originate to an unknown endpoint worked")
	}
	if !errors.Is(err, asterisk.ErrFailed) && !errors.Is(err, asterisk.ErrInvalid) {
		t.Errorf("error %v, want failed or invalid", err)
	}
}

func TestRealChannelInBridgesAndHangupOrder(t *testing.T) {
	c := realClient(t)
	ctx := t.Context()
	id := externalChannel(t, c)

	got, err := c.Channel(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.Name == "" || got.CreatedAt.IsZero() || got.CreatedAt.Location() != time.UTC {
		t.Errorf("channel %+v", got)
	}

	if err := c.SetVariable(ctx, id, "NEOPBX_CALL", "c1"); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Variable(ctx, id, "NEOPBX_CALL"); err != nil || v != "c1" {
		t.Errorf("variable %q, %v", v, err)
	}

	b1, b2 := asterisk.BridgeID(uniq(t, "itb1")), asterisk.BridgeID(uniq(t, "itb2"))
	for _, b := range []asterisk.BridgeID{b1, b2} {
		br, err := c.CreateBridge(ctx, asterisk.BridgeRequest{ID: b, Type: asterisk.BridgeMixing, Name: "it"})
		if err != nil {
			t.Fatal(err)
		}
		if br.ID != b || br.Type != asterisk.BridgeMixing {
			t.Errorf("bridge %+v", br)
		}
		t.Cleanup(func() { c.DestroyBridge(context.Background(), b) })
	}
	if _, err := c.CreateBridge(ctx, asterisk.BridgeRequest{ID: b1}); !errors.Is(err, asterisk.ErrConflict) {
		t.Errorf("second bridge with the same id: %v", err)
	}

	if err := c.AddToBridge(ctx, b1, id, asterisk.BridgeOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "ChannelEnteredBridge b1", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.ChannelEnteredBridge)
		return ok && e.Bridge.ID == b1 && e.Channel.ID == id
	})
	// A channel is in one bridge at most: adding it to b2 moves it.
	if err := c.AddToBridge(ctx, b2, id, asterisk.BridgeOptions{}); err != nil {
		t.Fatal(err)
	}
	evs := waitFor(t, c, "ChannelEnteredBridge b2", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.ChannelEnteredBridge)
		return ok && e.Bridge.ID == b2
	})
	left := false
	for _, ev := range evs {
		if e, ok := ev.(asterisk.ChannelLeftBridge); ok && e.Bridge.ID == b1 {
			left = true
		}
	}
	if !left {
		t.Errorf("no ChannelLeftBridge from b1 before entering b2: %v", kinds(evs))
	}
	if br, _ := c.Bridge(ctx, b1); len(br.Channels) != 0 {
		t.Errorf("b1 still has %v", br.Channels)
	}

	if err := c.Hangup(ctx, id, asterisk.CauseAnsweredElsewhere); err != nil {
		t.Fatal(err)
	}
	evs = waitFor(t, c, "ChannelDestroyed", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.ChannelDestroyed)
		return ok && e.Channel.ID == id
	})
	var order []string
	for _, ev := range evs {
		if _, ok := ev.(asterisk.ChannelVarset); ok {
			continue // Asterisk sets STASISSTATUS on the way out
		}
		if ch, ok := asterisk.ChannelOf(ev); ok && ch.ID == id {
			order = append(order, ev.Kind())
		}
	}
	want := []string{"ChannelHangupRequest", "ChannelLeftBridge", "StasisEnd", "ChannelDestroyed"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Errorf("hangup events %v, want %v", order, want)
	}
	if d := evs[len(evs)-1].(asterisk.ChannelDestroyed); d.Cause != asterisk.CauseAnsweredElsewhere {
		t.Errorf("destroyed with cause %d (%s), want 26", d.Cause, d.CauseText)
	}
	if _, err := c.Channel(ctx, id); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("destroyed channel: %v", err)
	}

	if err := c.DestroyBridge(ctx, b2); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "BridgeDestroyed", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.BridgeDestroyed)
		return ok && e.Bridge.ID == b2
	})
}

func TestRealPlaybackEvents(t *testing.T) {
	c := realClient(t)
	id := externalChannel(t, c)
	pb := asterisk.PlaybackID(uniq(t, "itp"))
	if err := c.Play(t.Context(), asterisk.PlayRequest{ID: pb, Channel: id, Media: []string{"tone:425"}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "PlaybackStarted", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.PlaybackStarted)
		return ok && e.Playback.ID == pb && e.Playback.Target == "channel:"+string(id)
	})
	if err := c.StopPlayback(t.Context(), pb); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "PlaybackFinished", func(ev asterisk.Event) bool {
		e, ok := ev.(asterisk.PlaybackFinished)
		return ok && e.Playback.ID == pb && e.Playback.State == asterisk.PlaybackDone
	})
}

func TestRealCommandsOnAChannel(t *testing.T) {
	c := realClient(t)
	ctx := t.Context()
	id := externalChannel(t, c)
	for name, err := range map[string]error{
		"mute":   c.Mute(ctx, id, asterisk.DirectionIn),
		"unmute": c.Unmute(ctx, id, asterisk.DirectionIn),
		"hold":   c.Hold(ctx, id),
		"unhold": c.Unhold(ctx, id),
		"dtmf":   c.SendDTMF(ctx, id, asterisk.DTMF{Digits: "1"}),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := c.SendDTMF(ctx, id, asterisk.DTMF{}); !errors.Is(err, asterisk.ErrInvalid) {
		t.Errorf("dtmf without digits: %v", err)
	}
}

func TestRealDeviceStates(t *testing.T) {
	c := realClient(t)
	ctx := t.Context()
	name := uniq(t, "it-dev")
	if err := c.SetDeviceState(ctx, name, asterisk.DeviceInUse); err != nil {
		t.Fatal(err)
	}
	if err := c.SetPresence(ctx, name, asterisk.Presence{State: asterisk.PresenceDND}); err != nil {
		t.Fatal(err)
	}
	if names, err := c.DeviceStates(ctx); err != nil || !slices.Contains(names, name) {
		t.Fatalf("the device states are %v, %v", names, err)
	}
	if err := c.DeletePresence(ctx, name); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDeviceState(ctx, name); err != nil {
		t.Fatal(err)
	}
	if names, err := c.DeviceStates(ctx); err != nil || slices.Contains(names, name) {
		t.Errorf("after the delete the device states are %v, %v", names, err)
	}
}
