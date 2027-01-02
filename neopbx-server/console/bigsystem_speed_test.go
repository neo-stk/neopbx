//go:build bigsystem

package console

import (
	"sort"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// TestBigSystemRouteSpeed measures the list routes on a big system: 3,000
// people with 3,000 extensions and 6,000 devices, 50 queues of 20 agents
// and 5,000 sessions. It takes a while on PostgreSQL, so it is built only
// with the tag bigsystem:
//
//	go test -tags bigsystem -run '^TestBigSystemRouteSpeed$' -v ./console/
//
// The pull requests that change these routes quote what it logs.
func TestBigSystemRouteSpeed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, pres := bigServer(t, db)
		owner := s.setup()
		deptA := parseInt64(t, defaultDepartment(t, owner))
		deptB := parseInt64(t, s.department(owner, "Sales"))
		seedBigSystem(t, db, deptA, deptB, s.clock.Now(), bigSystem{
			People: 3000, DevicesEach: 2, Sessions: 5000, Queues: 50, AgentsEach: 20, Breaks: 100,
		})
		pres.Invalidate()
		routes := []string{
			"/api/people?limit=50",
			"/api/people?limit=500",
			"/api/people?limit=50&offset=2000",
			"/api/people?limit=50&reach=no_device",
			"/api/people?limit=50&q=person%2012",
			"/api/sessions?limit=50",
			"/api/sessions?limit=50&offset=4000",
			"/api/supervisor/live",
			"/api/supervisor/live/people?limit=500",
			"/api/supervisor/live/people?limit=50&q=1001",
			"/api/switchboard",
		}
		for _, path := range routes {
			owner.do("GET", path, nil).want(t, 200, "warm up "+path)
			var times []time.Duration
			size := 0
			for range 5 {
				start := time.Now()
				a := owner.do("GET", path, nil).want(t, 200, path)
				times = append(times, time.Since(start))
				size = len(a.raw)
			}
			sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
			t.Logf("%-40s best %8s  median %8s  %8.1f KB", path, times[0].Round(100*time.Microsecond),
				times[2].Round(100*time.Microsecond), float64(size)/1024)
		}
	})
}
