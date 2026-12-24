package console

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Forwarding a fax by mail follows the fax settings (decision P109): any
// address, only addresses of listed domains, or off. Who may change them
// is who may change the fax settings (server.config, a session with a
// fresh step-up), not a department's manager. The limits answer tells
// pages where a fax may go, and the two limits are settings.
func TestFaxForwardingFollowsTheSetting(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		w := newFaxWorld(t, s)
		configureMail(t, w.owner, fake)
		forward := "/api/faxes/" + w.salesFax + "/forward"

		limits := w.tina.do("GET", "/api/fax/limits", nil).want(t, 200, "limits").data()
		if limits["forward"] != "any" || fmt.Sprint(limits["forward_domains"]) != "[]" || limits["forward_addresses"] != float64(5) {
			t.Fatalf("limits by default %v", limits)
		}
		set := w.owner.do("GET", "/api/fax/settings", nil).want(t, 200, "settings").data()
		if set["forward"] != "any" || set["forwards_per_hour"] != float64(20) || set["forward_addresses"] != float64(5) {
			t.Fatalf("settings by default %v", set)
		}

		// A manager of Sales may not change it; the owner only after a step-up
		s.addUser(w.owner, "mia", w.sales, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.221")
		if a := mia.do("PATCH", "/api/fax/settings", map[string]any{"forward": "off"}); a.status != 403 {
			t.Errorf("a manager of Sales turns forwarding off: %d %s", a.status, a.raw)
		}
		fresh := s.login("olivia", ownerPassword, "192.0.2.222")
		if a := fresh.do("PATCH", "/api/fax/settings", map[string]any{"forward": "off"}); a.status != 403 {
			t.Errorf("the owner without a step-up: %d %s", a.status, a.raw)
		}

		// Off: the route refuses and the limits say so
		w.owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "off"}).want(t, 200, "forwarding off")
		if got := w.tina.do("GET", "/api/fax/limits", nil).want(t, 200, "limits").data(); got["forward"] != "off" {
			t.Errorf("limits while off %v", got)
		}
		if a := w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example"}}); a.status != 403 || a.code() != "fax_forward_off" {
			t.Errorf("a forward while off: %d %s", a.status, a.raw)
		}

		// Only listed domains: a list is needed, it is kept in lower case
		if a := w.owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "domains"}); a.status != 422 {
			t.Errorf("domains without a domain: %d %s", a.status, a.raw)
		}
		if a := w.owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "domains", "forward_domains": []string{"not a domain"}}); a.status != 422 {
			t.Errorf("a list with no domain: %d %s", a.status, a.raw)
		}
		got := w.owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "domains", "forward_domains": []string{"Supplies.Example", " fernhill.example"}}).
			want(t, 200, "listed domains").data()
		if fmt.Sprint(got["forward_domains"]) != "[supplies.example fernhill.example]" {
			t.Errorf("domains kept as %v", got["forward_domains"])
		}
		if got := w.tina.do("GET", "/api/fax/limits", nil).want(t, 200, "limits").data(); got["forward"] != "domains" || fmt.Sprint(got["forward_domains"]) != "[supplies.example fernhill.example]" {
			t.Errorf("limits with domains %v", got)
		}
		a := w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example", "anna@example.com"}})
		if a.status != 422 || a.code() != "fax_forward_domain" || !strings.Contains(string(a.raw), "supplies.example, fernhill.example") {
			t.Errorf("a forward outside the domains: %d %s", a.status, a.raw)
		}
		w.tina.do("POST", forward, map[string]any{"to": []string{"ORDERS@supplies.example"}}).want(t, 200, "a forward to a listed domain")

		// The limits are settings: one address per forward, two forwards an hour
		w.owner.do("PATCH", "/api/fax/settings", map[string]any{"forward_addresses": 1, "forwards_per_hour": 2}).want(t, 200, "limits")
		if a := w.tina.do("POST", forward, map[string]any{"to": []string{"a@supplies.example", "b@supplies.example"}}); a.status != 422 || a.code() != "fax_forward_invalid" || !strings.Contains(string(a.raw), "at most 1.") {
			t.Errorf("two addresses with a limit of one: %d %s", a.status, a.raw)
		}
		w.tina.do("POST", forward, map[string]any{"to": []string{"a@supplies.example"}}).want(t, 200, "the second forward of the hour")
		if a := w.tina.do("POST", forward, map[string]any{"to": []string{"a@supplies.example"}}); a.status != 429 || a.code() != "fax_forward_limited" || a.header.Get("Retry-After") == "" ||
			!strings.Contains(string(a.raw), "forwards per hour (2)") {
			t.Errorf("the third forward of the hour, refused with the limit of the settings (#1538): %d %s", a.status, a.raw)
		}
		// Vera has her own count
		w.vera.do("POST", forward, map[string]any{"to": []string{"vera@fernhill.example"}}).want(t, 200, "vera's first forward")

		var changed string
		_ = db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'fax_settings.updated' ORDER BY id DESC LIMIT 1`).Scan(&changed)
		if !strings.Contains(changed, "forward_addresses") || !strings.Contains(changed, "forwards_per_hour") {
			t.Errorf("the audit entry names %s", changed)
		}
	})
}

// Each account draws one page at a time (#1478), so one person who opens
// many pages at once cannot keep another person's page waiting behind
// them: the other one takes the server's second turn at once.
func TestFaxPagesAreSharedFairly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		// Tina's pages stay unfinished until vera has hers, 1728 wide
		veraHasHers := make(chan struct{})
		w.drawer.before = func(width int) {
			if width != 1728 {
				<-veraHasHers
			}
		}
		var wg sync.WaitGroup
		// Tina asks for 8 pictures at once, none from the cache
		pics := [][2]int{}
		for _, width := range []int{160, 320, 640, 1200} {
			pics = append(pics, [2]int{1, width}, [2]int{2, width})
		}
		for _, p := range pics {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.tina.do("GET", fmt.Sprintf("/api/faxes/%s/pages/%d?width=%d", w.salesFax, p[0], p[1]), nil)
			}()
		}
		for end := time.Now().Add(10 * time.Second); w.drawer.now.Load() == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		}
		time.Sleep(50 * time.Millisecond) // until her other requests wait too
		w.vera.deadline = 20 * time.Second
		got := w.vera.do("GET", fmt.Sprintf("/api/faxes/%s/pages/1?width=1728", w.salesFax), nil)
		close(veraHasHers)
		wg.Wait()
		got.want(t, 200, "vera's page, while tina's first is still being drawn")
		if most := w.drawer.most.Load(); most != 2 {
			t.Errorf("%d pages drawn at once, want 2", most)
		}
		if !slices.Contains([]int32{9}, w.drawer.drawn.Load()) {
			t.Errorf("%d pages drawn, want 9", w.drawer.drawn.Load())
		}
	})
}

// The turn is the account's, not the token's (#1478): a person's session
// and two of their API tokens asking at once still draw one page at a
// time, so more tokens give no larger share of the server.
func TestFaxPagesAreSharedPerAccountNotPerToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		one := w.token(t, w.vera, "192.0.2.231", map[string]any{"name": "one", "full": true})
		two := w.token(t, w.vera, "192.0.2.232", map[string]any{"name": "two", "full": true})
		w.drawer.hold = 200 * time.Millisecond
		var wg sync.WaitGroup
		for i, c := range []*client{w.vera, one, two} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c.do("GET", fmt.Sprintf("/api/faxes/%s/pages/1?width=%d", w.salesFax, []int{160, 320, 640}[i]), nil).want(t, 200, "vera's page")
			}()
		}
		wg.Wait()
		if most := w.drawer.most.Load(); most != 1 {
			t.Errorf("%d of vera's pages drawn at once, want 1", most)
		}
		if got := w.drawer.drawn.Load(); got != 3 {
			t.Errorf("%d pages drawn, want 3", got)
		}
	})
}
