package timesync

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// clocks are the time servers of a test by address: their offset, or
// silence.
type clocks map[string]time.Duration

const silent = time.Duration(-1 << 63)

func (c clocks) ask(ctx context.Context, address string) (answer, error) {
	offset, ok := c[address]
	if !ok {
		return answer{}, errors.New("no such host")
	}
	if offset == silent {
		<-ctx.Done()
		return answer{}, ctx.Err()
	}
	return answer{stratum: 2, offset: offset}, nil
}

func noSystemClock() (string, bool) { return "", false }

func TestTheStateFromTheAnswers(t *testing.T) {
	servers := clocks{"right:123": 20 * time.Millisecond, "limit:123": -2 * time.Second, "over:123": 2*time.Second + time.Millisecond,
		"hour:123": time.Hour, "[2001:db8::1]:123": -time.Minute, "silent:123": silent}
	synced := func() (string, bool) { return "os", true }
	for _, tc := range []struct {
		servers []string
		system  func() (string, bool)
		want    Status
		state   string
	}{
		{[]string{"right"}, synced, Status{Synced: true, OffsetMS: 20, NTPServer: "right", Stratum: 2}, StateOK},
		{[]string{"limit"}, synced, Status{Synced: true, OffsetMS: -2000, NTPServer: "limit", Stratum: 2}, StateOK},
		{[]string{"over"}, synced, Status{OffsetMS: 2001, NTPServer: "over", Stratum: 2}, StateWrong},
		{[]string{"hour", "2001:db8::1"}, synced, Status{OffsetMS: -60000, NTPServer: "2001:db8::1", Stratum: 2}, StateWrong},
		{[]string{"hour", "right", "over"}, noSystemClock, Status{Synced: true, OffsetMS: 20, NTPServer: "right", Stratum: 2}, StateOK},
		{[]string{"silent", "hour", "nobody"}, synced, Status{OffsetMS: 3600000, NTPServer: "hour", Stratum: 2}, StateWrong},
		{[]string{"silent", "nobody"}, noSystemClock, Status{}, StateUnknown},
		{[]string{"silent"}, synced, Status{Synced: true, NTPServer: "os"}, StateOK},
		{nil, noSystemClock, Status{}, StateUnknown},
	} {
		synctest.Test(t, func(t *testing.T) {
			var told []Status
			s := NewService(Config{Servers: tc.servers, MaxSkew: 2 * time.Second, OnStatus: func(st Status) { told = append(told, st) }})
			s.ask, s.system = servers.ask, tc.system
			if s.State() != StateUnknown || !s.GetStatus().LastCheckAt.IsZero() {
				t.Errorf("before the first check: %+v", s.GetStatus())
			}
			began := time.Now()
			s.check(t.Context())
			if took := time.Since(began); took > answerWithin {
				t.Errorf("%v: the check took %s", tc.servers, took)
			}
			got := s.GetStatus()
			if !got.LastCheckAt.Equal(time.Now()) || len(told) != 1 || told[0] != got {
				t.Errorf("%v: checked at %s, told %+v", tc.servers, got.LastCheckAt, told)
			}
			got.LastCheckAt = tc.want.LastCheckAt
			tc.want.MaxSkewMS = 2000
			if got != tc.want || s.State() != tc.state {
				t.Errorf("%v: %s %+v, want %s %+v", tc.servers, s.State(), got, tc.state, tc.want)
			}
		})
	}
}

// Every hour, every five minutes while the clock is wrong, at once when the
// settings change, and never again after the end.
func TestWhenTheClockIsChecked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		servers := clocks{"a:123": 0, "b:123": time.Hour}
		var checks []time.Duration
		var last Status
		began := time.Now()
		cfg := Config{Servers: []string{"a"}, MaxSkew: time.Second, OnStatus: func(st Status) {
			checks = append(checks, time.Since(began))
			last = st
		}}
		s := NewService(cfg)
		s.ask, s.system = servers.ask, noSystemClock
		ctx, cancel := context.WithCancel(t.Context())
		go s.Run(ctx)
		at := func(when time.Duration, want ...time.Duration) {
			t.Helper()
			time.Sleep(when - time.Since(began))
			synctest.Wait()
			if len(checks) != len(want) {
				t.Fatalf("after %s: checks at %v, want %v", when, checks, want)
			}
			for i := range want {
				if checks[i] != want[i] {
					t.Fatalf("after %s: checks at %v, want %v", when, checks, want)
				}
			}
		}
		const m = time.Minute
		at(61*m, 0, 60*m)
		s.ApplyConfig(cfg)
		at(70*m, 0, 60*m)
		cfg.Servers = []string{"b"}
		s.ApplyConfig(cfg)
		at(81*m, 0, 60*m, 70*m, 75*m, 80*m)
		if last.State() != StateWrong {
			t.Errorf("with the other server: %+v", last)
		}
		cfg.MaxSkew = 2 * time.Hour
		s.ApplyConfig(cfg)
		at(140*m, 0, 60*m, 70*m, 75*m, 80*m, 81*m)
		if last.State() != StateOK || last.MaxSkewMS != 7200000 {
			t.Errorf("with a larger limit: %+v", last)
		}
		cancel()
		at(300*m, 0, 60*m, 70*m, 75*m, 80*m, 81*m)
	})
}

func TestACheckThatIsOff(t *testing.T) {
	var s *Service
	if s.State() != StateOff || s.GetStatus() != (Status{}) {
		t.Errorf("%s %+v", s.State(), s.GetStatus())
	}
}

func TestSecondsForTexts(t *testing.T) {
	for ms, want := range map[int64]string{-312460: "312.5", 62057: "62.1", 3600000: "3600.0", 949: "0.9", -2049: "2.0"} {
		if got := (Status{OffsetMS: ms}).OffsetSeconds(); got != want {
			t.Errorf("%d ms: %s, want %s", ms, got, want)
		}
	}
}
