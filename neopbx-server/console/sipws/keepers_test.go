package sipws

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// keeperAt starts a SIP keeper of version for ast at socket; "" is a
// keeper from before #2319.
func keeperAt(t *testing.T, ast *fakeAsterisk, socket, version string) *sipkeep.Keeper {
	t.Helper()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &sipkeep.Keeper{Upstream: ast.url(), PeerUID: os.Getuid(), Logf: t.Logf, Version: version}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	// Keepers started one after the other differ in their start
	time.Sleep(5 * time.Millisecond)
	return k
}

// twoKeeperRig is a rig whose server sees the keeper sockets of an update
// (#2319): the first at base, the other at base-b, for Ada's device web1
// and Ben's web2.
func twoKeeperRig(t *testing.T) (*rig, string) {
	r, base, _ := twoKeeperRigWithClock(t)
	return r, base
}

// clock is a test clock the proxy reads while sockets run: it only moves
// forward under its lock.
type clock struct {
	mu     sync.Mutex
	offset time.Duration
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.offset)
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

// twoKeeperRigWithClock is twoKeeperRig with the proxy's clock.
func twoKeeperRigWithClock(t *testing.T) (*rig, string, *clock) {
	t.Helper()
	base := filepath.Join(t.TempDir(), "keeper")
	clk := &clock{}
	r := rigWithKeeper(t, base, clk.now)
	r.devices.Add(2, "web2", "202", "Ben Kohl", "pw-2")
	if _, err := r.devices.Issue(context.Background(), 2, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	return r, base, clk
}

// A device whose connection a keeper holds goes back to that keeper, even
// when a newer one runs beside it, so its call and registration stay
// where they are; a device the keepers hold nothing of goes to the newest.
func TestADeviceGoesBackToTheKeeperThatHoldsIt(t *testing.T) {
	r, base := twoKeeperRig(t)
	old := keeperAt(t, r.ast, base, "test")
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	// An update starts the newer keeper; the browser gives its socket up
	// for a new one (4010), so the old keeper keeps the connection
	newer := keeperAt(t, r.ast, base+"-b", "test")
	_ = c.Close(CloseComingBack, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	waitFor(t, func() bool { return old.Held() == 1 })

	c, status = r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("web1 went to the newer keeper: old %d, newer %d", old.Held(), newer.Held())
	}

	c2, status := r.dial("account-2", "web2")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c2, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if newer.Held() != 1 || old.Held() != 1 {
		t.Fatalf("web2 did not go to the newer keeper: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	_ = c2.Close(websocket.StatusNormalClosure, "")
}

// A keeper an update drains takes no new device while a newer keeper
// answers, and takes them while none does: the server never ends up with
// no keeper.
func TestADrainingKeeperTakesNewDevicesOnlyWhileNoNewerOneAnswers(t *testing.T) {
	r, base := twoKeeperRig(t)
	old := keeperAt(t, r.ast, base, "test")
	c, _ := r.dial("account-1", "web1")
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if _, err := sipkeep.Drain(context.Background(), base); err != nil {
		t.Fatal(err)
	}

	// The newer keeper is not there (it did not start): web2 falls back
	c2, status := r.dial("account-2", "web2")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c2, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if old.Held() != 2 {
		t.Fatalf("web2 did not fall back to the draining keeper: it holds %d", old.Held())
	}
	_ = c2.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return old.Held() == 1 })

	// Once the newer keeper runs, web2 goes there
	newer := keeperAt(t, r.ast, base+"-b", "test")
	c2, _ = r.dial("account-2", "web2")
	send(t, c2, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if newer.Held() != 1 || old.Held() != 1 {
		t.Fatalf("web2: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	_ = c2.Close(websocket.StatusNormalClosure, "")
}

// A draining keeper comes last even when it started later than the other
// (an update rolled back to the older slot).
func TestADrainingKeeperComesLastEvenWhenNewer(t *testing.T) {
	r, base := twoKeeperRig(t)
	older := keeperAt(t, r.ast, base, "test")
	newer := keeperAt(t, r.ast, base+"-b", "test")
	c, _ := r.dial("account-1", "web1")
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if newer.Held() != 1 {
		t.Fatalf("web1 did not go to the newest keeper: older %d, newer %d", older.Held(), newer.Held())
	}
	if _, err := sipkeep.Drain(context.Background(), base+"-b"); err != nil {
		t.Fatal(err)
	}
	c2, _ := r.dial("account-2", "web2")
	send(t, c2, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if older.Held() != 1 || newer.Held() != 1 {
		t.Fatalf("web2: older %d, newer %d", older.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	_ = c2.Close(websocket.StatusNormalClosure, "")
}

// legacyKeeperAt is a keeper as releases before #2319 have it: GET /status
// answers only {"held":N}, whatever the query; /attach is a real keeper's
// (review 107).
func legacyKeeperAt(t *testing.T, ast *fakeAsterisk, socket string) *sipkeep.Keeper {
	t.Helper()
	inner := socket + "-inner"
	k := keeperAt(t, ast, inner, "")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	rp := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "keeper"})
	rp.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", inner)
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]int{"held": k.Held()})
	})
	mux.Handle("GET /attach", rp)
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	time.Sleep(5 * time.Millisecond)
	return k
}

// A keeper from before #2319 cannot say which devices it holds. In the
// server's first minute, the reconnects after its restart, it takes every
// socket, so a call it holds is not moved; later, a device this process
// attached to it goes back there (its call is there), and other sockets
// go to the newer keeper, so it empties and an update replaces it.
func TestAKeeperFromBeforeTheSlotsKeepsItsDevicesAndEmpties(t *testing.T) {
	r, base, clk := twoKeeperRigWithClock(t)
	old := legacyKeeperAt(t, r.ast, base)
	newer := keeperAt(t, r.ast, base+"-b", "test")
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("in the first minute: old %d, newer %d", old.Held(), newer.Held())
	}
	clk.advance(2 * time.Minute)

	// web1 gives a stalled socket up for a new one (4010, #2311): it goes
	// back to the keeper that holds its connection
	_ = c.Close(CloseComingBack, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	c, status = r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("web1 came back to the newer keeper; its call stays parked on the old one: old %d, newer %d", old.Held(), newer.Held())
	}

	// A device the old keeper never had goes to the newer one
	c2, status := r.dial("account-2", "web2")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c2, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if old.Held() != 1 || newer.Held() != 1 {
		t.Fatalf("after the first minute: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	_ = c2.Close(websocket.StatusNormalClosure, "")
}

// attachOld attaches web1 in the server's first minute, where a keeper
// from before #2319 takes it; it answers the old and the newer keeper.
func attachOld(t *testing.T) (*rig, *clock, *sipkeep.Keeper, *sipkeep.Keeper, *websocket.Conn) {
	t.Helper()
	r, base, clk := twoKeeperRigWithClock(t)
	old := legacyKeeperAt(t, r.ast, base)
	newer := keeperAt(t, r.ast, base+"-b", "test")
	c := dialWeb1(t, r)
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("in the first minute: old %d, newer %d", old.Held(), newer.Held())
	}
	return r, clk, old, newer, c
}

func dialWeb1(t *testing.T, r *rig) *websocket.Conn {
	t.Helper()
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	return c
}

// The app closes its socket for real (it quits) and starts again after
// the server's first minute: nothing of it is parked on the old keeper,
// so it goes to the newer one and the old keeper empties (review 107).
func TestADeviceThatLeftAnOldKeeperComesBackToTheNewerOne(t *testing.T) {
	r, clk, old, newer, c := attachOld(t)
	clk.advance(2 * time.Minute)
	_ = c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 && old.Held() == 0 })
	c = dialWeb1(t, r)
	if old.Held() != 0 || newer.Held() != 1 {
		t.Fatalf("after a normal close: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// A device whose parked connection on the old keeper ran out (30 s) has
// nothing left there: it goes to the newer keeper (review 107).
func TestADeviceWhoseParkRanOutComesBackToTheNewerOne(t *testing.T) {
	r, clk, _, newer, c := attachOld(t)
	clk.advance(2 * time.Minute)
	_ = c.Close(CloseComingBack, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	clk.advance(sipkeep.ParkFor + time.Second)
	c = dialWeb1(t, r)
	if newer.Held() != 1 {
		t.Fatalf("after the park ran out web1 did not go to the newer keeper: newer %d", newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// The server's restart: in its first minute the device goes back to the
// old keeper, where its connection is parked; a normal close and a new
// socket after that minute go to the newer keeper (review 107).
func TestAfterARestartADeviceStaysOnTheOldKeeperUntilItLeaves(t *testing.T) {
	r, clk, old, newer, c := attachOld(t)
	// The return after the server's restart, within the first minute
	_ = c.Close(CloseComingBack, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	c = dialWeb1(t, r)
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("the return within the first minute: old %d, newer %d", old.Held(), newer.Held())
	}
	clk.advance(2 * time.Minute)
	_ = c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 && old.Held() == 0 })
	c = dialWeb1(t, r)
	if old.Held() != 0 || newer.Held() != 1 {
		t.Fatalf("after a normal close and a new socket: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}
