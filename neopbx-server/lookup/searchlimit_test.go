package lookup

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
)

func TestSearchesAreLimitedByPersonAndProvider(t *testing.T) {
	f, c, nd := newFixture(t), fakecrm.Start(fakecrm.Pia), fakeneodesk.Start("t", fakeneodesk.People...)
	defer c.Close()
	defer nd.Close()
	small := f.crm(c, GrantClientCredentials, func(p *Provider) { p.SearchLimit = 40 })
	f.neoDesk("NeoDesk", nd.URL, "t")
	search := func(person int64) Found {
		t.Helper()
		found, err := f.s.SearchScope(context.Background(), person, access.Scope{IDs: []int64{support}}, "krause", 10)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	for i := range searchesAMinute {
		if got := search(1); len(got.Limited) != 0 || got.Asked != 2 {
			t.Fatalf("search %d: %+v", i, got)
		}
	}
	f.now = f.now.Add(20 * time.Second)
	asked := c.Lookups()
	if got := search(1); got.Asked != 0 || len(got.Limited) != 2 || got.Limited[0].Retry != 40*time.Second || c.Lookups() != asked {
		t.Errorf("one more in the minute: %+v", got)
	}
	if got := search(2); got.Asked != 2 {
		t.Errorf("somebody else: %+v", got)
	}
	// The name of a caller is no search
	if got := f.who(pia); got != "Pia Krause" {
		t.Errorf("a call: %q", got)
	}
	// The next minute goes on until the hour's limit of the one provider
	f.now = f.now.Add(40 * time.Second)
	for i := range 10 {
		if got := search(1); got.Asked != 2 {
			t.Fatalf("search %d of the next minute: %+v", i, got)
		}
	}
	told := 0
	for range 10 {
		got := search(1)
		if got.Asked != 1 || len(got.Limited) != 1 || got.Limited[0].Provider.ID != small.ID || got.Limited[0].Retry != 59*time.Minute {
			t.Fatalf("over the hour's limit: %+v", got)
		}
		if got.Limited[0].Tell {
			told++
		}
	}
	if told != 1 {
		t.Errorf("told %d times", told)
	}
	f.now = f.now.Add(59 * time.Minute)
	if got := search(1); got.Asked != 2 {
		t.Errorf("the next hour: %+v", got)
	}
}
