package discord

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestNoBotOutlivesTheListItWasTakenFrom changes the bots from two sides at
// once: a bot that is gone from the list asks Discord nothing more.
func TestNoBotOutlivesTheListItWasTakenFrom(t *testing.T) {
	var asking atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asking.Add(1)
		defer asking.Add(-1)
		<-r.Context().Done()
	}))
	defer srv.Close()
	m := NewManager(Options{API: srv.URL, Gateway: "ws://127.0.0.1:1", HTTP: srv.Client()})
	var sides sync.WaitGroup
	for range 8 {
		sides.Go(func() {
			for range 200 {
				m.SetBots([]BotConfig{{ID: 1, Token: "a"}, {ID: 2, Token: "b"}})
				m.SetBots(nil)
			}
		})
	}
	sides.Wait()
	m.Close()
	for deadline := time.Now().Add(5 * time.Second); asking.Load() > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			left := asking.Load()
			srv.CloseClientConnections()
			t.Fatalf("%d bots that were removed still run", left)
		}
	}
}
