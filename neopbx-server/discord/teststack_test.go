package discord

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A server people use never sends its bots' tokens anywhere but Discord,
// and a test stack only to this machine.
func TestTheFakeDiscordIsForTestStacksOnThisMachineOnly(t *testing.T) {
	for _, tc := range []struct {
		value, sink, api, gateway string
		refused                   bool
	}{
		{"", "", "", "", false},
		{"http://127.0.0.1:20001", "/tmp/mail", "http://127.0.0.1:20001/api/v10", "ws://127.0.0.1:20001/gateway", false},
		{"http://127.0.0.1:20001", "", "", "", true},
		{"http://192.0.2.7:20001", "/tmp/mail", "", "", true},
		{"https://discord.example", "/tmp/mail", "", "", true},
		{"http://127.0.0.1:1@discord.example", "/tmp/mail", "", "", true},
	} {
		api, gateway, err := TestAddress(func(string) string { return tc.value }, tc.sink)
		if api != tc.api || gateway != tc.gateway || (err != nil) != tc.refused {
			t.Errorf("%q with sink %q: %q %q %v", tc.value, tc.sink, api, gateway, err)
		}
	}
}

// Whatever the fake answers, a test stack's bots stay on this machine: no
// redirect is followed, no address elsewhere is connected to, by HTTP,
// websocket or UDP. 192.0.2.7 is a documentation address.
func TestATestStacksBotsStayOnThisMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	fake := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer fake.Close()
	if _, err := NewREST(fake.URL, "token", "", LocalClient()).Me(ctx); err == nil || reached {
		t.Errorf("the REST client followed a redirect: %v", err)
	}
	if _, _, err := websocket.Dial(ctx, fake.URL, &websocket.DialOptions{HTTPClient: LocalClient()}); err == nil || reached {
		t.Errorf("the websocket followed a redirect: %v", err)
	}
	refused := func(what string, err error) {
		t.Helper()
		var op *net.OpError
		if err == nil || errors.As(err, &op) && op.Timeout() || ctx.Err() != nil {
			t.Errorf("%s to another machine was not refused: %v", what, err)
		}
	}
	m := NewManager(Options{LocalOnly: true})
	_, err := m.o.HTTP.Get("http://192.0.2.7:9/")
	refused("HTTP", err)

	// A voice server on this machine that names a UDP address elsewhere.
	voice := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		say := func(op int, d any) {
			b, _ := json.Marshal(map[string]any{"op": op, "d": d})
			_ = ws.Write(r.Context(), websocket.MessageText, b)
		}
		say(vopHello, map[string]any{"heartbeat_interval": 60000})
		say(vopReady, map[string]any{"ssrc": 1, "ip": "192.0.2.7", "port": 9, "modes": []string{ModeXChaCha20}})
		_, _, _ = ws.Read(r.Context())
		_, _, _ = ws.Read(r.Context())
	}))
	defer voice.Close()
	start := time.Now()
	p := voiceParams{Endpoint: "ws" + voice.URL[4:], GuildID: "1", ChannelID: "2", UserID: "3", HTTP: m.o.HTTP, LocalOnly: true}
	_, err = dialVoice(ctx, p, slog.New(slog.DiscardHandler), nil)
	refused("voice audio", err)
	// Without the guard the address discovery is sent four times, 1.5 s apart.
	if d := time.Since(start); d > time.Second {
		t.Errorf("the voice audio's address was refused only after %v", d)
	}
}
