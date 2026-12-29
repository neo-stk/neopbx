package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/themes"
)

// Local recovery commands for themes: if a theme package ever makes the
// console unusable, an administrator on the server can reset it straight back
// to the built-in NeoPBX theme. A running server picks up the revision bump
// within seconds.
func init() {
	subcommands["theme"] = subcommand{
		usage:   "theme status | reset [--all] [--reason TEXT]   inspect or reset active themes back to the built-in NeoPBX theme",
		run:     runTheme,
		asOwner: true,
	}
}

func runTheme(args []string, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["theme"].usage)
		return exitUsage
	}
	if len(args) == 0 {
		return usage()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	switch args[0] {
	case "status":
		if len(args) != 1 {
			return usage()
		}
		db, ok := localStore(ctx, stderr)
		if !ok {
			return exitFailed
		}
		defer db.Close()
		activeID, err := themes.ReadActivePackageID(ctx, db)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		if activeID == 0 {
			fmt.Fprintln(stdout, "Active theme: built-in NeoPBX")
		} else if rec, found, err := themes.Get(ctx, db, activeID); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		} else if found {
			fmt.Fprintf(stdout, "Active theme: %s (%s %s, id %d)\n", rec.Name, rec.PackageID, rec.Version, rec.ID)
		} else {
			fmt.Fprintf(stdout, "Active theme id %d (missing; server falls back to built-in)\n", activeID)
		}
		ovs, err := themes.ListDepartmentOverrides(ctx, db)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		if len(ovs) > 0 {
			fmt.Fprintf(stdout, "Department overrides: %d\n", len(ovs))
			for _, o := range ovs {
				fmt.Fprintf(stdout, "  department %d: theme_package_id=%d mode=%s\n", o.DepartmentID, o.ThemePackageID, o.ThemeMode)
			}
		}
		return exitOK
	case "reset":
		fs := flag.NewFlagSet("theme reset", flag.ContinueOnError)
		fs.SetOutput(stderr)
		all := fs.Bool("all", false, "also clear department theme overrides")
		reason := fs.String("reason", "Reset on the server", "reason recorded in the audit log")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
			return usage()
		}
		db, ok := localStore(ctx, stderr)
		if !ok {
			return exitFailed
		}
		defer db.Close()
		err := db.InTx(ctx, func(tx *store.Tx) error {
			if err := themes.ResetAll(ctx, tx, *all, time.Now()); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, localActor(), auditlog.Entry{
				Action:     "settings.theme_reset_local",
				TargetType: "settings",
				TargetID:   "appearance",
				Details:    map[string]any{"all": *all, "reason": strings.TrimSpace(*reason)},
			})
		})
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		if *all {
			fmt.Fprintln(stdout, "Reset server-wide and department themes to built-in NeoPBX.")
		} else {
			fmt.Fprintln(stdout, "Reset server-wide theme to built-in NeoPBX.")
		}
		return exitOK
	default:
		return usage()
	}
}
