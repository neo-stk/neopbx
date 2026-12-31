package supervisor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// hookBodies is a webhook receiver that keeps the bodies it got.
type hookBodies struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
}

func newHookBodies(t *testing.T) *hookBodies {
	h := &hookBodies{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.bodies = append(h.bodies, string(b))
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hookBodies) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.bodies)
}

// A listen-in, a whisper and a barge that start are each a
// supervision.started event, from the audit entry the session writes, for
// the webhooks of the call's department that carry the type; a change of
// mode, the end and a refusal are none (#611).
func TestAListenInThatStartedIsAWebhookEvent(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		main, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC)
		var support, clara int64
		err = db.InTx(ctx, func(tx *store.Tx) error {
			if support, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Support"}); err != nil {
				return err
			}
			clara, err = tx.Insert(ctx, `INSERT INTO accounts (username, email, status, created_at, updated_at) VALUES ('clara', '', 'active', ?, ?)`,
				store.TimeValue(now), store.TimeValue(now))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		ext := func(number, name string) string {
			t.Helper()
			var id int64
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				id, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: number, Name: name, DepartmentID: main, Enabled: true,
					OutboundCalls: calling.OutboundAll})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return strconv.FormatInt(id, 10)
		}
		sup, agent := ext("200", "Clara Fernhill"), ext("301", "Ben Schulz")
		// The supervisor's extension is Clara's
		if _, err := db.Exec(ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, clara, sup); err != nil {
			t.Fatal(err)
		}

		sealer, err := auth.NewSealerFor(strings.Repeat("s", 64), "neopbx webhook secrets")
		if err != nil {
			t.Fatal(err)
		}
		hooks := webhooks.New(webhooks.Options{DB: db, Sealer: sealer})
		hook := func(events []string, dept int64) *hookBodies {
			t.Helper()
			recv := newHookBodies(t)
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				_, _, err := hooks.Create(ctx, tx, &access.Grants{Owner: true}, webhooks.Input{Name: "Listen-ins", URL: recv.URL, Events: events,
					DepartmentID: dept, AllowedNetworks: []string{"127.0.0.0/8"}, Enabled: true})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return recv
		}
		mine, everyDept, otherDept, otherType := hook([]string{webhooks.TypeSupervisionStarted}, main),
			hook([]string{webhooks.TypeSupervisionStarted}, 0), hook([]string{webhooks.TypeSupervisionStarted}, support),
			hook([]string{webhooks.TypeCallRecord}, main)
		hooks.Changed()
		hooks.FollowAudit(ctx) // the feed starts here

		s := New(db, nil, nil)
		dept := strconv.FormatInt(main, 10)
		session := func(mode monitor.Mode) monitor.Session {
			return monitor.Session{CallID: "m-" + string(mode), SupervisorExtensionID: sup, Mode: mode, TargetCallID: "c1",
				TargetExtensionID: agent, DepartmentID: dept, Source: monitor.SourceAPI}
		}
		for i, mode := range monitor.Modes {
			s.record(monitor.Change{Kind: "started", Session: session(mode), At: now.Add(time.Duration(i) * time.Second)})
		}
		s.record(monitor.Change{Kind: "mode_changed", Session: session(monitor.Barge), From: monitor.Listen, At: now})
		s.record(monitor.Change{Kind: "ended", Session: session(monitor.Listen), At: now})
		s.record(monitor.Change{Kind: "refused", Session: session(monitor.Whisper), Reason: monitor.ReasonNotAllowed, At: now})
		if err := s.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		hooks.FollowAudit(ctx)
		hooks.Step(ctx, nil, nil)

		want := []string{"call_id", "mode", "supervisor", "target_call_id", "party", "source", "started_at"}
		for name, recv := range map[string]*hookBodies{"its department's": mine, "every department's": everyDept} {
			bodies := recv.got()
			if len(bodies) != 3 {
				t.Fatalf("%s webhook got %d events, want 3: %v", name, len(bodies), bodies)
			}
			for i, body := range bodies {
				var p struct {
					Event struct {
						Type         string          `json:"type"`
						DepartmentID string          `json:"department_id"`
						Data         json.RawMessage `json:"data"`
					} `json:"event"`
				}
				if err := json.Unmarshal([]byte(body), &p); err != nil {
					t.Fatal(err)
				}
				var members map[string]any
				_ = json.Unmarshal(p.Event.Data, &members)
				var keys []string
				for k := range members {
					keys = append(keys, k)
				}
				if slices.Sort(keys); !slices.Equal(keys, slices.Sorted(slices.Values(want))) {
					t.Errorf("%s: members %v, want %v", name, keys, want)
				}
				var got webhooks.SupervisionStarted
				_ = json.Unmarshal(p.Event.Data, &got)
				mode := monitor.Modes[i]
				wantData := webhooks.SupervisionStarted{CallID: "m-" + string(mode), Mode: string(mode), TargetCallID: "c1",
					Supervisor: webhooks.SupervisionAccount{SupervisionParty: webhooks.SupervisionParty{ExtensionID: sup, Number: "200",
						Name: "Clara Fernhill"}, AccountID: strconv.FormatInt(clara, 10), Username: "clara"},
					Party:  webhooks.SupervisionParty{ExtensionID: agent, Number: "301", Name: "Ben Schulz"},
					Source: monitor.SourceAPI, StartedAt: webhooks.TimeOf(now.Add(time.Duration(i) * time.Second))}
				if p.Event.Type != webhooks.TypeSupervisionStarted || p.Event.DepartmentID != dept || got != wantData {
					t.Errorf("%s event %d: %s %s %+v, want %+v", name, i, p.Event.Type, p.Event.DepartmentID, got, wantData)
				}
			}
		}
		if n := len(otherDept.got()); n != 0 {
			t.Errorf("another department's webhook got %d", n)
		}
		if n := len(otherType.got()); n != 0 {
			t.Errorf("a webhook without the type got %d", n)
		}
	})
}
