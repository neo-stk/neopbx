package console

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/provisioning"
)

// TestAChangeOfABaseCannotBringBackARemovedHandset (#1119): every change
// of a phone writes the whole phone, its handsets with it, on the copy it
// read. A write on a copy older than the stored phone is refused with 412
// changed_meanwhile, so an edit of the base at the moment a handset is
// removed cannot put the removed login back into the base's file, and
// two handset changes at once cannot lose one.
func TestAChangeOfABaseCannotBringBackARemovedHandset(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		phones := provisioning.NewMemoryStore()
		gate := &heldStore{MemoryStore: phones}
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneStore = gate })
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "mia", sales, "manager")
		for _, d := range []provisioning.Device{
			{ID: "1", DepartmentID: deptID(t, sales), Username: "dev-1", Password: "p1", Extension: "201", Enabled: true, Kind: "desk_phone"},
			{ID: "2", DepartmentID: deptID(t, sales), Username: "dev-2", Password: "p2", Extension: "202", Enabled: true, Kind: "desk_phone"},
			{ID: "3", DepartmentID: deptID(t, sales), Username: "dev-3", Password: "p3", Extension: "203", Enabled: true, Kind: "desk_phone"},
			{ID: "4", DepartmentID: deptID(t, sales), Username: "dev-4", Password: "p4", Extension: "204", Enabled: true, Kind: "desk_phone"},
		} {
			phones.AddDevice(d)
		}
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": "1"}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2")
		ctx := context.Background()
		slots := func() []int {
			ph, err := phones.Phone(ctx, base)
			if err != nil {
				t.Fatal(err)
			}
			var out []int
			for _, h := range ph.Handsets {
				out = append(out, h.Slot)
			}
			return out
		}

		// A write on a copy read before the handset's removal is refused,
		// and the handset stays removed
		stale, err := phones.Phone(ctx, base)
		if err != nil {
			t.Fatal(err)
		}
		owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2")
		stale.TokenGeneration++
		stale.UpdatedAt = time.Now().UTC()
		if err := phones.UpdatePhone(ctx, stale); !errors.Is(err, provisioning.ErrPhoneChanged) {
			t.Fatalf("a write on the copy before the removal: %v", err)
		}
		if got := slots(); slices.Contains(got, 2) {
			t.Fatalf("the removed handset is back: %v", got)
		}

		// The same race through the routes, made certain: the base's edit
		// reads the phone, the handset's removal lands, then the edit
		// writes on its copy
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": "2"}).want(t, 200, "handset 2 again")
		gate.arm()
		edited := make(chan answer)
		go func() { edited <- owner.do("PATCH", "/api/phones/"+base, map[string]any{"device_id": "1"}) }()
		gate.waitHeld()
		mia := s.login("mia", "mia-password", "192.0.2.61")
		mia.stepUp("mia-password")
		mia.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset 2 during the edit")
		gate.release()
		if a := <-edited; a.status != 412 || a.code() != "changed_meanwhile" {
			t.Fatalf("the edit on the copy before the removal: %d %s", a.status, a.raw)
		}
		if got := slots(); slices.Contains(got, 2) {
			t.Fatalf("the edit brought the removed handset back: %v", got)
		}

		// Two handsets set at once: both stay, or the late one is refused
		for round := range 12 {
			for _, slot := range []string{"3", "4"} {
				owner.do("DELETE", "/api/phones/"+base+"/handsets/"+slot, nil)
			}
			var wg sync.WaitGroup
			var three, four answer
			wg.Add(2)
			go func() {
				defer wg.Done()
				three = owner.do("PUT", "/api/phones/"+base+"/handsets/3", map[string]any{"device_id": "3"})
			}()
			go func() {
				defer wg.Done()
				four = mia.do("PUT", "/api/phones/"+base+"/handsets/4", map[string]any{"device_id": "4"})
			}()
			wg.Wait()
			got := slots()
			for slot, a := range map[int]answer{3: three, 4: four} {
				if a.status == 200 && !slices.Contains(got, slot) {
					t.Fatalf("round %d: handset %d answered 200 but is gone: %v", round, slot, got)
				}
				if a.status != 200 && (a.status != 412 || a.code() != "changed_meanwhile") {
					t.Fatalf("round %d: handset %d: %d %s", round, slot, a.status, a.raw)
				}
			}
		}
	})
}

// heldStore holds the first phone read after arm() until release(), with
// the copy already read, so a test can land another change in between.
type heldStore struct {
	*provisioning.MemoryStore
	mu       sync.Mutex
	armed    bool
	held     chan struct{}
	release_ chan struct{}
}

func (h *heldStore) arm() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.armed, h.held, h.release_ = true, make(chan struct{}), make(chan struct{})
}

func (h *heldStore) waitHeld() { <-h.held }

func (h *heldStore) release() { close(h.release_) }

func (h *heldStore) Phone(ctx context.Context, id string) (provisioning.Phone, error) {
	p, err := h.MemoryStore.Phone(ctx, id)
	h.mu.Lock()
	hold := h.armed
	h.armed = false
	h.mu.Unlock()
	if hold {
		close(h.held)
		<-h.release_
	}
	return p, err
}
