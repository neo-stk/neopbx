package prompts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/internal/clock"
	"github.com/neo-stk/neopbx/neopbx-server/prompts/pack"
)

// announceDirectory resolves 800 to an announcement and everything else
// through the memory directory.
type announceDirectory struct{ *engine.MemoryDirectory }

const kindAnnounce engine.DestinationKind = "test-announcement"

func (d announceDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if number == "800" {
		return engine.Destination{Kind: kindAnnounce, Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

func TestAnnouncementPlaysPromptsAndEnds(t *testing.T) {
	c := MustLoad()
	dir := t.TempDir()
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, dir, "de"), installPack(t, c, dir, "en")})

	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	clk := clock.NewManual(start)
	ast := fake.New(clk, fake.Options{MediaLength: time.Second})
	directory := engine.NewMemoryDirectory()
	directory.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice"})
	directory.AddDevice(engine.Device{ID: "a1", ExtensionID: "alice", Name: "Alice"})
	a1 := ast.AddPhone("dev-a1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})

	player := Player{Library: lib, Languages: Languages("", "de", "", "en"), Now: clk.Now}
	journal := engine.NewMemoryJournal()
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: announceDirectory{directory}, Journal: journal, Clock: clk,
		NewID: func() string { return "c1" },
		Route: func(call *engine.Call, dest engine.Destination) engine.Application {
			if dest.Kind == kindAnnounce {
				return player.Announce(Say("queue.position", map[string]Value{"position": Number(3)}), Say("general.goodbye", nil))
			}
			return engine.DefaultRoute(30*time.Second)(call, dest)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	settle := func() {
		if err := eng.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a1.Dial("800")
	settle()

	// One playback with the three sounds of the German pack, in order
	var play string
	for _, a := range ast.Actions() {
		if strings.HasPrefix(a, "play ") {
			play = a
		}
	}
	de := lib.Pack("de").Dir
	want := []string{
		"sound:" + de + "/sounds/queue/position-1",
		"sound:" + de + "/sounds/say/number/3",
		"sound:" + de + "/sounds/general/goodbye",
	}
	if !strings.HasSuffix(play, strings.Join(want, ",")) {
		t.Fatalf("played %q, want %v", play, want)
	}
	if a1.Calls() != 1 {
		t.Fatal("the caller is not in the call while it plays")
	}
	// The fake plays each sound for a second: the call ends after three
	for range 3 {
		clk.Advance(time.Second)
		settle()
	}
	for i := 0; i < 10 && a1.Calls() != 0; i++ {
		clk.Advance(100 * time.Millisecond)
		settle()
	}
	if a1.Calls() != 0 {
		t.Fatal("the call did not end after the announcement")
	}
	rec, ok := journal.Get("c1")
	if !ok || rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedBySystem {
		t.Errorf("record %+v", rec)
	}
}

func TestAnnouncementWithoutSoundsEndsTheCall(t *testing.T) {
	lib := NewLibrary(MustLoad()) // no packs at all
	clk := clock.NewManual(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	directory := engine.NewMemoryDirectory()
	directory.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice"})
	directory.AddDevice(engine.Device{ID: "a1", ExtensionID: "alice", Name: "Alice"})
	a1 := ast.AddPhone("dev-a1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	player := Player{Library: lib, Languages: []string{"de"}}
	journal := engine.NewMemoryJournal()
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: announceDirectory{directory}, Journal: journal, Clock: clk,
		NewID: func() string { return "c1" },
		Route: func(call *engine.Call, dest engine.Destination) engine.Application {
			return player.Announce(Say("general.goodbye", nil))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	a1.Dial("800")
	for range 5 {
		clk.Advance(time.Second)
		if err := eng.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if a1.Calls() != 0 {
		t.Error("the call goes on without a sound to play")
	}
	if ast.Did("play ") {
		t.Error("something played")
	}
	if rec, _ := journal.Get("c1"); rec.Outcome != engine.OutcomeFailed {
		t.Errorf("outcome %s", rec.Outcome)
	}
}
