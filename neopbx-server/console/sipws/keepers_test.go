package sipws

import (
	"context"
	"net"
	"os"
	"path/filepath"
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
	t.Helper()
	base := filepath.Join(t.TempDir(), "keeper")
	r := rigWithKeeper(t, base)
	r.devices.Add(2, "web2", "202", "Ben Kohl", "pw-2")
	if _, err := r.devices.Issue(context.Background(), 2, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	return r, base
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

// A keeper from before #2319 names no version and cannot say which devices
// it holds. In the server's first minute, the reconnects after its restart,
// it takes every socket, so a call it holds is not moved to the newer
// keeper; later sockets go to the newer keeper, so it empties and an
// update replaces it.
func TestAKeeperFromBeforeTheSlotsTakesTheSocketsOfTheFirstMinute(t *testing.T) {
	r, base := twoKeeperRig(t)
	old := keeperAt(t, r.ast, base, "")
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
	r.proxy.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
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
