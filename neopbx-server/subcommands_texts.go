package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
)

func init() {
	subcommands["texts"] = subcommand{
		usage: "texts [--lang CODE] [--within CODE,...] PREFIX   the texts under PREFIX of the language files, one KEY<TAB>TEXT per line, in the server's default language unless --lang names one",
		run:   runTexts,
	}
}

// runTexts prints the texts of the language files under a prefix, for
// what the server does not show itself: the VM image's console screen
// (docs/vm-image.md). Without --lang it is the default language the
// owner chose (Settings › General, else NEOPBX_DEFAULT_LANGUAGE); a
// language outside --within, which the caller cannot show, is English.
// Each line is the key without the prefix, a tab and the text, a line
// break in it written as \n; placeholders ({name}) stay for the caller.
func runTexts(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("texts", flag.ContinueOnError)
	flags.SetOutput(stderr)
	lang := flags.String("lang", "", "the language; empty is the server's default language")
	within := flags.String("within", "", "the languages the caller can show, separated by commas; empty is every one")
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["texts"].usage)
		return exitUsage
	}
	prefix := strings.TrimSuffix(flags.Arg(0), ".") + "."
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	if *lang == "" {
		*lang = savedDefaultLanguage(cfg, stderr)
	}
	if *within != "" && !slices.Contains(strings.Split(*within, ","), *lang) {
		*lang = i18n.Fallback
	}
	files, err := static.Files(cfg.StaticDir)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	if err := bundle.Load(); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: language files: %v\n", err)
		return exitFailed
	}
	if !bundle.Has(*lang) {
		*lang = i18n.Fallback
	}
	text := strings.NewReplacer("\n", `\n`, "\t", " ", "\r", "")
	for _, key := range bundle.Keys(i18n.Fallback) {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			fmt.Fprintf(stdout, "%s\t%s\n", rest, text.Replace(bundle.T(*lang, key, nil)))
		}
	}
	return exitOK
}

// savedDefaultLanguage is the default language with what Settings ›
// General saved over the environment's. It never makes or migrates a
// database: before the server's first start, or when the database does
// not open, it is the environment's.
func savedDefaultLanguage(cfg *config.Config, stderr io.Writer) string {
	if !cfg.Database.Postgres {
		file := cfg.Database.DSN
		if file == "" {
			file = cfg.DatabasePath
		}
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			return cfg.DefaultLanguage
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := openStore(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the saved settings: %v\n", err)
		return cfg.DefaultLanguage
	}
	defer db.Close()
	saved, err := db.AllConfig(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the saved settings: %v\n", err)
		return cfg.DefaultLanguage
	}
	next, err := config.Load(os.Getenv, saved)
	if err != nil {
		return cfg.DefaultLanguage
	}
	return next.DefaultLanguage
}
