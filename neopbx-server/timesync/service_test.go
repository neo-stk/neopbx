package timesync

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

func TestApplyConfigUpdatesServers(t *testing.T) {
	svc := NewService(Config{
		Servers: []string{"pool.ntp.org"},
		MaxSkew: 2 * time.Second,
	})
	svc.ApplyConfig(Config{
		Servers:    []string{"10.0.0.1", "ntp.example.com"},
		MaxSkew:    3 * time.Second,
		TrustOSNTP: true,
	})

	svc.mu.RLock()
	defer svc.mu.RUnlock()
	if len(svc.cfg.Servers) != 2 || svc.cfg.Servers[0] != "10.0.0.1" {
		t.Fatalf("servers = %#v", svc.cfg.Servers)
	}
	if svc.cfg.MaxSkew != 3*time.Second {
		t.Fatalf("max skew = %v", svc.cfg.MaxSkew)
	}
	if !svc.cfg.TrustOSNTP {
		t.Fatal("expected TrustOSNTP=true")
	}
}

func TestCheckNowTrustOSWhenNTPFails(t *testing.T) {
	old := osClockSyncedReader
	defer func() { osClockSyncedReader = old }()
	synced := true
	osClockSyncedReader = func() *bool { return &synced }

	svc := NewService(Config{
		Servers:      []string{"127.0.0.1:9"},
		QueryTimeout: 100 * time.Millisecond,
		MaxSkew:      2 * time.Second,
		TrustOSNTP:   true,
	})
	st := svc.CheckNow()
	if !st.Synced {
		t.Fatalf("expected synced via OS fallback, got %+v", st)
	}
	if st.NTPServer != "os:systemd-timesyncd" {
		t.Fatalf("ntp_server = %q", st.NTPServer)
	}
	if st.LastError != "" {
		t.Fatalf("last_error = %q", st.LastError)
	}
}

func TestCheckNowNoTrustOSWhenNTPFails(t *testing.T) {
	old := osClockSyncedReader
	defer func() { osClockSyncedReader = old }()
	synced := true
	osClockSyncedReader = func() *bool { return &synced }

	svc := NewService(Config{
		Servers:      []string{"127.0.0.1:9"},
		QueryTimeout: 100 * time.Millisecond,
		MaxSkew:      2 * time.Second,
		TrustOSNTP:   false,
	})
	st := svc.CheckNow()
	if st.Synced {
		t.Fatal("expected unsynced when TrustOSNTP=false")
	}
	if st.LastError == "" {
		t.Fatal("expected last_error")
	}
}

func TestCheckNowHandsTheStatusOn(t *testing.T) {
	old := osClockSyncedReader
	defer func() { osClockSyncedReader = old }()
	osClockSyncedReader = func() *bool { return nil }

	var got []Status
	svc := NewService(Config{
		Servers:      []string{"127.0.0.1:9"},
		QueryTimeout: 100 * time.Millisecond,
		OnStatus:     func(st Status) { got = append(got, st) },
	})
	st := svc.CheckNow()
	if len(got) != 1 || got[0].LastError != st.LastError || got[0].LastCheckAt != st.LastCheckAt {
		t.Fatalf("OnStatus got %+v, want the one status %+v", got, st)
	}
}

func TestAClockThatIsWrongIsTellableFromOneNobodyChecked(t *testing.T) {
	now := httpx.TimeOf(time.Now())
	for _, c := range []struct {
		st            Status
		state, offset string
	}{
		{Status{}, StateUnknown, "0"},
		{Status{LastCheckAt: now, LastError: "no answer"}, StateUnknown, "0"},
		{Status{LastCheckAt: now, NTPServer: "ntp.example", Synced: true, OffsetMS: 40}, StateOK, "0"},
		{Status{LastCheckAt: now, NTPServer: "ntp.example", OffsetMS: -90460}, StateWrong, "90.5"},
	} {
		if got := c.st.State(); got != c.state {
			t.Errorf("%+v is %q, want %q", c.st, got, c.state)
		}
		if got := c.st.OffsetSeconds(); got != c.offset {
			t.Errorf("%+v is off by %q s, want %q", c.st, got, c.offset)
		}
	}
	if (*Service)(nil).State() != StateOff {
		t.Error("a server without the check must say off")
	}
	// A wrong clock is looked at again soon, so the warning goes soon after
	// somebody set it right
	s := NewService(Config{Interval: time.Hour})
	s.setStatus(Status{LastCheckAt: now, NTPServer: "ntp.example", OffsetMS: 9000})
	if s.pause() != recheckWrong {
		t.Errorf("the next check of a wrong clock comes in %s", s.pause())
	}
}
