package simulated

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
)

func TestThePhonesFollowTheListAndConnect(t *testing.T) {
	var mu sync.Mutex
	eps := []Endpoint{{Resource: "dev-1", Name: "Desk", Online: true}, {Resource: "dev-2", Name: "Web", Online: false}}
	l := New(func(context.Context) ([]Endpoint, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]Endpoint(nil), eps...), nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = l.Run(ctx) }()

	// The stream starts with a connect, as ARI's client reports it.
	deadline := time.After(10 * time.Second)
	for restored := false; !restored; {
		select {
		case ev := <-l.Events():
			_, restored = ev.(asterisk.ConnectionRestored)
		case <-deadline:
			t.Fatal("no connect")
		}
	}
	state := func(r string) asterisk.EndpointState {
		ep, err := l.Endpoint(ctx, "PJSIP", r)
		if err != nil {
			return ""
		}
		return ep.State
	}
	if state("dev-1") != asterisk.EndpointOnline || state("dev-2") != asterisk.EndpointOffline {
		t.Errorf("dev-1 %s, dev-2 %s", state("dev-1"), state("dev-2"))
	}
	info, err := l.Info(ctx)
	if err != nil || info.Version != "simulated" || info.StartedAt.IsZero() {
		t.Errorf("info %+v %v", info, err)
	}

	// A new trunk comes, dev-1 goes: the next sync reports both.
	mu.Lock()
	eps = []Endpoint{{Resource: "dev-2", Online: false}, {Resource: "trk-3", Name: "Line", Online: true}}
	mu.Unlock()
	got := map[string]asterisk.EndpointState{}
	deadline = time.After(3 * syncEvery)
	for got["trk-3"] != asterisk.EndpointOnline || got["dev-1"] != asterisk.EndpointOffline {
		select {
		case ev := <-l.Events():
			if e, ok := ev.(asterisk.EndpointStateChange); ok {
				got[e.Endpoint.Resource] = e.Endpoint.State
			}
		case <-deadline:
			t.Fatalf("after the change: %v", got)
		}
	}
}
