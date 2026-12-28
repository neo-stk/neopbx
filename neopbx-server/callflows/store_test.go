package callflows

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

const testSecret = "test-only-server-secret-of-some-length"

func want(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v, want %v", err, target)
	}
}

func TestTheStoreKeepsDraftsVersionsAndSecrets(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		var id int64
		if err := in(func(tx *store.Tx) error {
			id, err = s.Create(ctx, tx, Flow{Number: "700", DepartmentID: dept, Name: "Order line"}, NewDocument(), "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		// The number is taken in the number space, by the flow's name.
		e, taken, err := calling.Lookup(ctx, db, "700")
		if err != nil || !taken || e.Kind != Kind {
			t.Fatalf("the number space: %+v %v %v", e, taken, err)
		}
		want(t, in(func(tx *store.Tx) error {
			_, err := s.Create(ctx, tx, Flow{Number: "700", DepartmentID: dept, Name: "Twice"}, NewDocument(), "owner")
			return err
		}), calling.ErrNumberTaken)
		// Nothing is published yet, so the engine has nothing to run.
		if _, err := s.Running(ctx, id); !errors.Is(err, ErrNotPublished) {
			t.Fatalf("running before publishing: %v", err)
		}
		f, _ := Get(ctx, db, id)
		if f.PublishedVersion != 0 || !f.DraftChanged {
			t.Fatalf("a new flow: %+v", f)
		}
		// Publish the draft: version 1, and the draft equals it.
		draft, err := Draft(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		var v int
		if err := in(func(tx *store.Tx) error { v, err = s.Publish(ctx, tx, id, draft, "first", "owner"); return err }); err != nil || v != 1 {
			t.Fatalf("publish: %d %v", v, err)
		}
		s.Invalidate()
		r, err := s.Running(ctx, id)
		if err != nil || r.Program.Start != "start" || r.Flow.PublishedVersion != 1 {
			t.Fatalf("running: %+v %v", r, err)
		}
		if f, _ := Get(ctx, db, id); f.DraftChanged {
			t.Error("the draft counts as changed right after publishing it")
		}
		// A changed draft differs; calls still run version 1.
		draft.Nodes[1].Label = "Welcome"
		if err := in(func(tx *store.Tx) error { _, err := s.SaveDraft(ctx, tx, id, draft, "manager"); return err }); err != nil {
			t.Fatal(err)
		}
		f, _ = Get(ctx, db, id)
		if !f.DraftChanged || f.DraftUpdatedBy != "manager" {
			t.Fatalf("after a save: %+v", f)
		}
		if err := in(func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, id, draft, "", "owner"); return err }); err != nil {
			t.Fatal(err)
		}
		// Roll back: version 1 again as version 3, and the draft keeps its
		// change.
		old, _, err := GetVersion(ctx, db, id, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := in(func(tx *store.Tx) error { v, err = s.Publish(ctx, tx, id, old, "back to 1", "owner"); return err }); err != nil || v != 3 {
			t.Fatalf("rollback: %d %v", v, err)
		}
		versions, total, err := Versions(ctx, db, id, 10, 0, nil)
		if err != nil || total != 3 || versions[0].Version != 3 || versions[0].Note != "back to 1" {
			t.Fatalf("versions: %+v %d %v", versions, total, err)
		}
		s.Invalidate()
		if r, _ := s.Running(ctx, id); r.Program.Nodes["welcome"].Label != "" {
			t.Error("the engine does not run the version rolled back to")
		}
		if f, _ := Get(ctx, db, id); !f.DraftChanged {
			t.Error("the draft lost its change in a rollback")
		}
		// Load version 1 into the draft.
		if err := in(func(tx *store.Tx) error { return s.LoadVersion(ctx, tx, id, 1, "owner") }); err != nil {
			t.Fatal(err)
		}
		if d, _ := Draft(ctx, db, id); d.Nodes[1].Label != "" {
			t.Error("the version did not go into the draft")
		}
		_, _, err = GetVersion(ctx, db, id, 9)
		want(t, err, ErrVersionNotFound)
		// Secrets: sealed in the table, names listed, values only for the
		// engine.
		if err := in(func(tx *store.Tx) error {
			_, _, err := s.SetSecret(ctx, tx, id, "api_key", "s3cret-value", "api.example")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var sealed string
		if err := db.QueryRow(ctx, `SELECT value FROM call_flow_secrets WHERE flow_id = ?`, id).Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(sealed, "s3cret") {
			t.Fatal("the secret is in the table in the clear")
		}
		names, _ := SecretNames(ctx, db, id)
		if len(names) != 1 || names[0] != "api_key" {
			t.Fatalf("names %v", names)
		}
		s.Invalidate()
		if r, _ := s.Running(ctx, id); r.Secrets["api_key"] != "s3cret-value" || r.Hosts["api_key"] != "api.example" {
			t.Errorf("the engine does not get the secret and its host: %v", r.Hosts)
		}
		for _, bad := range []string{"Bad", "", "x y"} {
			want(t, in(func(tx *store.Tx) error { _, _, err := s.SetSecret(ctx, tx, id, bad, "v", "api.example"); return err }), ErrSecretInvalid)
		}
		want(t, in(func(tx *store.Tx) error {
			_, _, err := s.SetSecret(ctx, tx, id, "line", "a\nb", "api.example")
			return err
		}), ErrSecretInvalid)
		for i := 1; i < MaxSecrets; i++ {
			if err := in(func(tx *store.Tx) error {
				_, _, err := s.SetSecret(ctx, tx, id, "k"+strconv.Itoa(i), "v", "api.example")
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		want(t, in(func(tx *store.Tx) error {
			_, _, err := s.SetSecret(ctx, tx, id, "one_more", "v", "api.example")
			return err
		}), ErrTooManySecrets)
		want(t, in(func(tx *store.Tx) error { return s.DeleteSecret(ctx, tx, id, "nothing") }), ErrSecretNotFound)
		// List and search.
		list, total, err := List(ctx, db, access.Scope{All: true}, 10, 0, "order")
		if err != nil || total != 1 || list[0].Number != "700" {
			t.Fatalf("search: %+v %d %v", list, total, err)
		}
		if _, total, _ := List(ctx, db, access.Scope{All: true}, 10, 0, "nothing"); total != 0 {
			t.Error("a search that matches nothing found something")
		}
		// Update moves the number.
		f, _ = Get(ctx, db, id)
		f.Number, f.Name = "701", "Orders"
		if err := in(func(tx *store.Tx) error { return s.Update(ctx, tx, f) }); err != nil {
			t.Fatal(err)
		}
		if _, taken, _ := calling.Lookup(ctx, db, "700"); taken {
			t.Error("the old number is still taken")
		}
		f.Name = "  "
		want(t, in(func(tx *store.Tx) error { return s.Update(ctx, tx, f) }), calling.ErrNameInvalid)
		// Delete frees the number and removes versions and secrets.
		if err := in(func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }); err != nil {
			t.Fatal(err)
		}
		if _, taken, _ := calling.Lookup(ctx, db, "701"); taken {
			t.Error("the number is still taken after the delete")
		}
		var left int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_versions`).Scan(&left)
		if left != 0 {
			t.Errorf("%d versions left", left)
		}
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_secrets`).Scan(&left)
		if left != 0 {
			t.Errorf("%d secrets left", left)
		}
		want(t, in(func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }), ErrNotFound)
	})
}

func TestADestinationToADeletedFlowLetsGo(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	dept, _ := access.DefaultDepartment(ctx, db)
	s, _ := New(db, testSecret)
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		id, err = s.Create(ctx, tx, Flow{Number: "710", DepartmentID: dept, Name: "Night"}, NewDocument(), "owner")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dest := &calling.Destination{Kind: Kind, ID: strconv.FormatInt(id, 10)}
	if err := calling.CheckDestination(ctx, db, dest, dept); err != nil {
		t.Fatalf("a flow is no destination: %v", err)
	}
	var trunk int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		trunk, err = calls.CreateTrunk(ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp",
			Enabled: true, Inbound: true, Outbound: true, DefaultDestination: dest,
			Settings: calling.GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai"}}, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }); err != nil {
		t.Fatal(err)
	}
	tr, err := calling.GetTrunk(ctx, db, trunk)
	if err != nil || tr.DefaultDestination != nil {
		t.Fatalf("the trunk still points at the deleted flow: %+v %v", tr.DefaultDestination, err)
	}
}

// In multi-company mode a published flow stays inside its company (#585):
// a flow whose published version transfers to a record of its company
// does not move to another one, and neither does the record it transfers
// to. Once the published version lets go, both move.
func TestAPublishedFlowKeepsItsTransfersInsideItsCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		main, _ := access.DefaultDepartment(ctx, db)
		var sales, router, night int64
		if err := in(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(ctx, tx, main)
			d.NumberRangeStart, d.NumberRangeEnd = "600", "699"
			if err := access.UpdateDepartment(ctx, tx, d); err != nil {
				return err
			}
			if sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "700", NumberRangeEnd: "799"}); err != nil {
				return err
			}
			if night, err = s.Create(ctx, tx, Flow{Number: "601", DepartmentID: main, Name: "Night"}, NewDocument(), "owner"); err != nil {
				return err
			}
			if router, err = s.Create(ctx, tx, Flow{Number: "600", DepartmentID: main, Name: "Router"}, NewDocument(), "owner"); err != nil {
				return err
			}
			return access.SetMultiCompany(ctx, tx, true)
		}); err != nil {
			t.Fatal(err)
		}
		toNight := newFlow().node("start", TypeStart, StartConfig{}).
			node("go", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: Kind, ID: strconv.FormatInt(night, 10)}}).
			edge("start", "next", "go").Document
		publish := func(d Document) {
			t.Helper()
			if err := in(func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, router, d, "", "owner"); return err }); err != nil {
				t.Fatal(err)
			}
		}
		move := func(id int64, number string) error {
			return in(func(tx *store.Tx) error {
				f, err := Get(ctx, tx, id)
				if err != nil {
					return err
				}
				f.Number, f.DepartmentID = number, sales
				return s.Update(ctx, tx, f)
			})
		}
		publish(toNight)
		want(t, move(router, "700"), calling.ErrUsedByAnotherCompany)
		want(t, move(night, "701"), calling.ErrUsedByAnotherCompany)
		// The published version lets go of Night: both move.
		publish(NewDocument())
		if err := move(night, "701"); err != nil {
			t.Fatalf("moving Night: %v", err)
		}
		if err := move(router, "700"); err != nil {
			t.Fatalf("moving the router: %v", err)
		}
	})
}

// A flow, or any destination, that a published flow points at is not
// deleted (#592): not while another flow's published version transfers to
// it or runs it as a sub-flow. Once that version lets go, the delete goes
// through; drafts do not hold it.
func TestADestinationAPublishedFlowNamesIsNotDeleted(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		main, _ := access.DefaultDepartment(ctx, db)
		var check, router int64
		if err := in(func(tx *store.Tx) error {
			if check, err = s.Create(ctx, tx, Flow{Number: "711", DepartmentID: main, Name: "Customer check"}, NewDocument(), "owner"); err != nil {
				return err
			}
			router, err = s.Create(ctx, tx, Flow{Number: "712", DepartmentID: main, Name: "Router"}, NewDocument(), "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		id := strconv.FormatInt(check, 10)
		for name, doc := range map[string]Document{
			"transfer": newFlow().node("start", TypeStart, StartConfig{}).
				node("go", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: Kind, ID: id}}).
				edge("start", "next", "go").Document,
			"sub-flow": newFlow().node("start", TypeStart, StartConfig{}).node("run", TypeSubFlow, SubFlowConfig{FlowID: id}).
				node("bye", TypeDisconnect, bye()).edge("start", "next", "run").edge("run", "done", "bye").edge("run", "error", "bye").Document,
		} {
			t.Run(name, func(t *testing.T) {
				if err := in(func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, router, doc, "", "owner"); return err }); err != nil {
					t.Fatal(err)
				}
				del := func() error { return in(func(tx *store.Tx) error { return s.Delete(ctx, tx, check) }) }
				want(t, del(), calling.ErrDestinationInUse)
				if err := in(func(tx *store.Tx) error {
					if _, err := s.Publish(ctx, tx, router, NewDocument(), "", "owner"); err != nil {
						return err
					}
					// A draft naming it does not hold it
					_, err := s.SaveDraft(ctx, tx, router, doc, "owner")
					return err
				}); err != nil {
					t.Fatal(err)
				}
				if err := in(func(tx *store.Tx) error {
					// Roll back: only see that the delete would go through
					if err := s.Delete(ctx, tx, check); err != nil {
						return err
					}
					return errors.New("rollback")
				}); err == nil || err.Error() != "rollback" {
					t.Fatalf("deleting after the published version let go: %v", err)
				}
			})
		}
	})
}

// A draft whose lookup asks the server's lookup providers runs on a call
// that tries it, as the published version would (#954 with #953).
func TestADraftThatAsksTheLookupProvidersRuns(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		d := newFlow().variable("name", "string", "").node("start", TypeStart, StartConfig{}).
			node("who", TypeLookup, LookupConfig{Provider: ProvidersName, NameVariable: "name"}).
			node("bye", TypeDisconnect, bye()).
			edge("start", "next", "who").edge("who", "found", "bye").edge("who", "not_found", "bye").Document
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			id, err = s.Create(ctx, tx, Flow{Number: "700", DepartmentID: dept, Name: "Known callers"}, d, "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		run, err := s.DraftRunning(ctx, id)
		if err != nil || run.Program == nil || run.Program.Start != "start" {
			t.Fatalf("the draft does not run: %+v %v", run, err)
		}
	})
}

// A step placed by hand is kept as it is, one at its own place writes no
// member, and a step that only stands elsewhere is nothing to publish.
func TestAStepPlacedByHand(t *testing.T) {
	plain := NewDocument()
	if strings.Contains(string(plain.JSON()), "offset") {
		t.Fatalf("a document without a placed step: %s", plain.JSON())
	}
	placed := NewDocument()
	placed.Nodes[1].Offset = &Offset{X: -120, Y: 40}
	placed.Nodes[2].Offset = &Offset{}
	back, err := ParseDocument(placed.JSON())
	if err != nil || back.Nodes[1].Offset == nil || *back.Nodes[1].Offset != (Offset{X: -120, Y: 40}) || back.Nodes[2].Offset != nil {
		t.Fatalf("read back: %+v %v", back.Nodes, err)
	}
	if !sameForCalls(plain.JSON(), placed.JSON()) {
		t.Fatal("a step that stands elsewhere counts as a change to publish")
	}
	placed.Nodes[1].Label = "Hello"
	if sameForCalls(plain.JSON(), placed.JSON()) {
		t.Fatal("a renamed step counts as no change")
	}
	placed.Nodes[1].Offset.Y = MaxOffset + 1
	_, err = ParseDocument(placed.JSON())
	want(t, err, ErrDocumentInvalid)
}
