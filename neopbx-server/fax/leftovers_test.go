package fax

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Sending a fax again is refused at once when its sender could not send
// it at the next try (#1530): the sender without an extension is told
// fax_no_extension, anyone else fax_sender_left, and nothing is queued.
func TestARetryIsRefusedWhenItsSenderCannotSend(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		rita := f.account("rita", "rita@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		f.ensure()
		own := f.personBox(jana)
		x, err := f.submit(jana, own, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		nothing := func(tx *store.Tx) error { return nil }
		if x, err = f.s.Cancel(f.ctx, x, nothing); err != nil || x.Status != StatusCancelled {
			t.Fatalf("cancel %+v %v", x, err)
		}
		f.giveExtension(ext, 0)
		if _, err := f.s.Retry(f.ctx, x, jana, nothing); !errors.Is(err, ErrNoExtension) {
			t.Errorf("jana without an extension sends again: %v", err)
		}
		if _, err := f.s.Retry(f.ctx, x, rita, nothing); !errors.Is(err, ErrSenderLeft) {
			t.Errorf("someone else sends jana's fax again: %v", err)
		}
		if got, _ := GetFax(f.ctx, db, x.ID); got.Status != StatusCancelled {
			t.Fatalf("the refused fax is %s", got.Status)
		}
		f.giveExtension(ext, jana)
		if got, err := f.s.Retry(f.ctx, x, jana, nothing); err != nil || got.Status != StatusQueued {
			t.Fatalf("jana with her extension again: %+v %v", got, err)
		}
	})
}

// Cancelling a fax whose call runs writes one audit entry and hangs up
// once however often the request is repeated while the call ends, a
// cancel that read the fax as queued just before the queue started it
// stops it instead of answering fax_not_cancellable, and one that read it
// as running but comes after its end writes nothing (#1518).
func TestCancellingAFaxIsAuditedOnceAndWinsTheRace(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		queued, _ := GetFax(f.ctx, db, x.ID)
		snd := &cancelSender{f: f, hold: make(chan struct{})}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		running, _ := GetFax(f.ctx, db, x.ID)
		if running.Status != StatusSending {
			t.Fatalf("not started: %s", running.Status)
		}
		var mu sync.Mutex
		audited := 0
		audit := func(tx *store.Tx) error { mu.Lock(); audited++; mu.Unlock(); return nil }
		type answer struct {
			f   Fax
			err error
		}
		answers := make(chan answer, 3)
		cancel := func(x Fax) { got, err := f.s.Cancel(f.ctx, x, audit); answers <- answer{got, err} }
		go cancel(running)
		for deadline := time.Now().Add(10 * time.Second); len(snd.hungUp()) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the call was not hung up")
			}
		}
		// While the call ends, the request comes again, and one still
		// holds the fax as queued: the queue started it since.
		go cancel(running)
		go cancel(queued)
		time.Sleep(2 * time.Second)
		close(snd.hold)
		for range 3 {
			a := <-answers
			if a.err != nil || a.f.Status != StatusCancelled {
				t.Errorf("a cancel answered %+v %v", a.f.Status, a.err)
			}
		}
		snd.workers.Wait()
		if _, err := f.s.Cancel(f.ctx, running, audit); !errors.Is(err, ErrNotCancellable) {
			t.Errorf("a cancel after the end answered %v", err)
		}
		if audited != 1 {
			t.Errorf("%d audit entries for one cancelled fax", audited)
		}
		if n := len(snd.hungUp()); n != 1 {
			t.Errorf("the call was hung up %d times", n)
		}
	})
}

// Forward domains are compared in one form (#1541): a domain listed or
// typed in either form of an internationalised name matches, in any case
// and with a trailing dot; the list keeps the readable form, and an entry
// that is no domain, or the same domain twice, is named.
func TestForwardDomainsMatchInEitherForm(t *testing.T) {
	list := ForwardDomainsOf([]string{" Bücher.Example. ", "@fernhill.example", ""})
	if want := []string{"bücher.example", "fernhill.example"}; !slices.Equal(list, want) {
		t.Fatalf("list %q, want %q", list, want)
	}
	if bad := BadForwardDomain(list); bad != "" {
		t.Fatalf("a good list was refused at %q", bad)
	}
	for _, c := range []struct {
		list    []string
		address string
		want    bool
	}{
		{[]string{"xn--bcher-kva.example"}, "anna@bücher.example", true},
		{[]string{"bücher.example"}, "anna@xn--bcher-kva.example", true},
		{[]string{"bücher.example"}, "anna@BÜCHER.example", true},
		{[]string{"bücher.example"}, "anna@bucher.example", false},
		{[]string{"fernhill.example"}, "anna@fernhill.example.", true},
		{[]string{"fernhill.example"}, "anna@mail.fernhill.example", false},
	} {
		set := DefaultSettings()
		set.Forward, set.ForwardDomainList = ForwardDomains, c.list
		if err := set.Check(); err != nil {
			t.Errorf("%q: %v", c.list, err)
		}
		if got := set.ForwardAllowed(c.address); got != c.want {
			t.Errorf("%q to %s: %v, want %v", c.list, c.address, got, c.want)
		}
	}
	for _, c := range [][]string{
		{"*.fernhill.example"},
		{"fernhill"},
		{"bücher.example", "xn--bcher-kva.example"},
		{"fern hill.example"},
	} {
		if bad := BadForwardDomain(ForwardDomainsOf(c)); bad == "" {
			t.Errorf("%q was taken", c)
		}
	}
}

// The list of boxes has one order on both databases, whatever their
// collation (#1515): department boxes, then shared boxes, then people's
// own, each by name without case and accents (#1556), then by id. A
// name in a script without such folding sorts after the Latin ones.
func TestTheBoxListHasOneOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		for _, b := range []Box{
			{DepartmentID: f.sales, Name: "zeta shared", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Alpha shared", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Ärzte", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Éditions", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Straße", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Strasse", Kind: KindShared},
			{DepartmentID: f.sales, Name: "Склад", Kind: KindShared},
			{DepartmentID: f.sales, Name: "zeta Shared", Kind: KindShared},
			{DepartmentID: f.sales, Name: "beta", Kind: KindDepartment},
		} {
			f.box(b)
		}
		for _, name := range []string{"ole", "Anna", "berta"} {
			acc := f.account(name, name+"@fernhill.example", f.main)
			f.extension(map[string]string{"ole": "201", "Anna": "202", "berta": "203"}[name], f.main, acc)
		}
		f.ensure()
		list, total, err := ListBoxes(f.ctx, db, BoxFilter{Scope: access.Scope{All: true}, EditScope: access.Scope{All: true}}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, b := range list {
			names = append(names, b.Name)
		}
		// Sales has a department box already, so the server made none.
		want := []string{"beta", "Main", "Alpha shared", "Ärzte", "Éditions", "Strasse", "Straße", "zeta Shared", "zeta shared", "Склад", "Anna", "berta", "ole"}
		if !slices.Equal(names, want) || total != len(want) {
			t.Fatalf("order %q (%d), want %q", names, total, want)
		}
		// Pages follow the same order.
		page, _, _ := ListBoxes(f.ctx, db, BoxFilter{Scope: access.Scope{All: true}, EditScope: access.Scope{All: true}}, 3, 3)
		if len(page) != 3 || page[0].Name != "Ärzte" || page[2].Name != "Strasse" {
			t.Fatalf("page %+v", page)
		}
	})
}

// A range of new numbers listens as single numbers do, written in a few
// statements with one audit entry per box (#1495): the range's numbers to
// a person into their own box, those of a range without a destination
// into the department's.
func TestARangeOfNewNumbersListensInFewStatements(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		WatchNumbers(f.calls)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		var trunk int64
		f.tx(func(tx *store.Tx) error {
			var err error
			trunk, err = f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
				Settings: calling.GenericSettings{Mode: "address", Host: "198.51.100.7"}}, "")
			return err
		})
		toJana := &calling.Destination{Kind: calling.KindExtension, ID: idText(ext)}
		var statements atomic.Int64
		restore := db.SetQueryHook(func(ctx context.Context, q string) {
			if strings.Contains(q, "fax_detection") {
				statements.Add(1)
			}
		})
		f.tx(func(tx *store.Tx) error {
			if _, err := f.calls.CreateDIDs(f.ctx, tx, []string{"+493023125100", "+493023125101", "+493023125102"}, calling.DID{TrunkID: trunk, DepartmentID: f.main, Destination: toJana}); err != nil {
				return err
			}
			numbers, err := calling.DIDRange("+493023125200", "+493023125449")
			if err != nil {
				return err
			}
			_, err = f.calls.CreateDIDs(f.ctx, tx, numbers, calling.DID{TrunkID: trunk, DepartmentID: f.main})
			return err
		})
		restore()
		if n := statements.Load(); n > 4 {
			t.Errorf("%d statements on fax_detection for 253 numbers", n)
		}
		janas := f.personBox(jana)
		if n := f.count(`SELECT COUNT(*) FROM fax_detection WHERE box_id = ? AND follows = 1`, janas.ID); n != 3 {
			t.Errorf("%d of jana's numbers listen into her box", n)
		}
		dept, err := departmentBox(f.ctx, db, f.main)
		if err != nil {
			t.Fatal(err)
		}
		if n := f.count(`SELECT COUNT(*) FROM fax_detection WHERE box_id = ? AND follows = 1`, dept.ID); n != 250 {
			t.Errorf("%d numbers of the range listen into the department's box", n)
		}
		if n := f.audits("fax_detection.set"); n != 2 {
			t.Errorf("%d audit entries for two boxes", n)
		}
	})
}

// A forward goes to the domain in the form it was checked in (#1541): a
// list with faß.example lets anna@faß.example through, and the mail goes
// to xn--fa-hia.example, not to a form a mail server could read as
// fass.example.
func TestAForwardGoesToTheDomainItWasCheckedFor(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		set := DefaultSettings()
		set.Forward, set.ForwardDomainList = ForwardDomains, ForwardDomainsOf([]string{"faß.example"})
		if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		in := ForwardInput{Fax: x, AccountID: jana, By: "Jana Becker", To: []string{"anna@fass.example"}, Language: "en"}
		if _, _, err := f.s.Forward(f.ctx, in); !errors.Is(err, ErrForwardDomain) {
			t.Fatalf("a forward to fass.example: %v", err)
		}
		in.To = []string{"anna@faß.example"}
		if _, _, err := f.s.Forward(f.ctx, in); err != nil {
			t.Fatal(err)
		}
		var to []string
		for _, m := range f.sinkMails() {
			if m.Kind == "fax_forwarded" {
				to = append(to, m.To)
			}
		}
		if !slices.Equal(to, []string{"anna@xn--fa-hia.example"}) {
			t.Fatalf("mailed to %q", to)
		}
	})
}
