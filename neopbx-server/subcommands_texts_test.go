package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/serversettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The VM image's console screen takes its texts from the language files,
// in the default language the owner chose, and in English where the
// console cannot draw that language (#842).
func TestTheTextsCommandPrintsTheConsoleScreensTextsInTheOwnersLanguage(t *testing.T) {
	data := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", data)
	t.Setenv("NEOPBX_DEFAULT_LANGUAGE", "")
	onlyLanguages(t, "en", "de", "fr", "ja")
	texts := func(args ...string) map[string]string {
		t.Helper()
		var out, errOut strings.Builder
		if code := runTexts(args, &out, &errOut); code != exitOK {
			t.Fatalf("texts %q: %d %s", args, code, errOut.String())
		}
		got := map[string]string{}
		for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
			key, text, ok := strings.Cut(line, "\t")
			if !ok {
				t.Fatalf("a line without a tab: %q", line)
			}
			got[key] = text
		}
		return got
	}

	en := texts("appliance.console")
	if en["running"] != "running" || en["status"] != "Server: {server}    Asterisk: {asterisk}" {
		t.Errorf("before the server's first start the texts are not English with their placeholders: %q", en)
	}
	if !strings.Contains(en["password_done"], `{user}:\n\n    {password}`) || strings.Contains(en["password_done"], "\n") {
		t.Errorf("a line break is not written as \\n: %q", en["password_done"])
	}
	if _, ok := en["menu_network"]; !ok || len(en) < 40 {
		t.Errorf("not every text under the prefix: %d", len(en))
	}
	if de := texts("--lang", "de", "appliance.console"); de["running"] != "läuft" {
		t.Errorf("--lang de: %q", de["running"])
	}
	if ja := texts("--lang", "ja", "--within", "de,en", "appliance.console"); ja["running"] != "running" {
		t.Errorf("a language outside --within is not English: %q", ja["running"])
	}
	if xx := texts("--lang", "xx", "appliance.console"); xx["running"] != "running" {
		t.Errorf("an unknown language is not English: %q", xx["running"])
	}

	t.Setenv("NEOPBX_DEFAULT_LANGUAGE", "fr")
	if fr := texts("appliance.console"); fr["running"] != "en marche" {
		t.Errorf("without a database the environment's default language is not taken: %q", fr["running"])
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	startFromMigrated(t)
	db, err := store.Open(t.Context(), cfg.Database, cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetConfig(t.Context(), serversettings.KeyDefaultLanguage, "de"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if de := texts("appliance.console"); de["running"] != "läuft" {
		t.Errorf("the language saved in Settings › General is not taken: %q", de["running"])
	}
	if de := texts("--within", "fr,en", "appliance.console"); de["running"] != "running" {
		t.Errorf("a saved language outside --within is not English: %q", de["running"])
	}

	// It never makes a database: the first start of the server does
	empty := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", empty)
	texts("appliance.console")
	if _, err := os.Stat(filepath.Join(empty, "neopbx.db")); err == nil {
		t.Error("the texts command made a database")
	}
}
