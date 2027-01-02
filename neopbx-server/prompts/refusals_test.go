package prompts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// A device that dials a number no rule takes hears, in its department's
// language, that the call could not be connected (#276).
func TestARefusedCallPlaysItsPromptInTheDepartmentsLanguage(t *testing.T) {
	c := MustLoad()
	dir := t.TempDir()
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, dir, "de"), installPack(t, c, dir, "en")})
	for _, key := range []string{engine.PromptNoRoute, engine.PromptBarred, engine.PromptUnknown, engine.PromptEmergencyNoRoute} {
		if !c.Has(key, "de") || !c.Has(key, "en") {
			t.Fatalf("the catalogue has no prompt %s", key)
		}
	}
	clk := clock.NewManual(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{MediaLength: time.Second})
	directory := engine.NewMemoryDirectory()
	directory.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "7"})
	directory.AddDevice(engine.Device{ID: "a1", ExtensionID: "alice", Name: "Alice"})
	a1 := ast.AddPhone("dev-a1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	journal := engine.NewMemoryJournal()
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: directory, Journal: journal, Clock: clk,
		NewID:   func() string { return "c1" },
		Routing: engine.StaticRouting{R: &engine.Routing{Plan: plan}},
		Announcements: Refusals{Library: lib, ServerLanguage: func() string { return "en" },
			DepartmentLanguage: func(id int64) string {
				if id == 7 {
					return "de"
				}
				return ""
			}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	a1.Dial("03023125999")
	if err := eng.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	want := "sound:" + lib.Pack("de").Dir + "/sounds/error/call_failed"
	if !strings.Contains(strings.Join(ast.Actions(), "\n"), want) {
		t.Fatalf("did not play %s: %v", want, ast.Actions())
	}
	for i := 0; i < 30 && a1.Calls() != 0; i++ {
		clk.Advance(time.Second)
		if err := eng.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if rec, _ := journal.Get("c1"); a1.Calls() != 0 || rec.Outcome != engine.OutcomeNoRoute {
		t.Fatalf("calls %d, outcome %s", a1.Calls(), rec.Outcome)
	}
}
