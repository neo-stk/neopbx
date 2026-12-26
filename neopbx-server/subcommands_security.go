package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// The local commands of the attack protection (docs/security.md): the
// way back in for an admin whose address was blocked, also by the
// automatic protection or a feed. A running server reads the change
// within 15 seconds and writes it into Asterisk's ACL.

func init() {
	subcommands["security"] = subcommand{
		usage:   "security list | show ADDRESS | unblock ADDRESS [--reason TEXT]   the address list: list it, check an address, unblock one",
		run:     runSecurity,
		asOwner: true,
	}
}

func runSecurity(args []string, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["security"].usage)
		return exitUsage
	}
	if len(args) == 0 {
		return usage()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return usage()
		}
		db, ok := localStore(ctx, stderr)
		if !ok {
			return exitFailed
		}
		defer db.Close()
		list, total, err := security.ListEntries(ctx, db, time.Now(), security.Filter{}, 10000, 0)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		if total == 0 {
			fmt.Fprintln(stdout, "The address list is empty.")
			return exitOK
		}
		for _, e := range list {
			until := "never"
			if e.ExpiresAt != nil {
				until = e.ExpiresAt.UTC().Format(time.RFC3339)
			}
			fmt.Fprintf(stdout, "%-6s %-5s %-40s %-17s until %s\n", e.ID, e.Action, e.Address, e.Source, until)
		}
		return exitOK
	case "show":
		if len(args) != 2 {
			return usage()
		}
		a, ok := security.ParseIP(args[1])
		if !ok {
			fmt.Fprintf(stderr, "neopbx-server: %q is not an address\n", args[1])
			return exitUsage
		}
		db, ok := localStore(ctx, stderr)
		if !ok {
			return exitFailed
		}
		defer db.Close()
		s := security.New(security.Options{DB: db})
		if err := s.Load(ctx); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		switch v := s.Check(a.String()); {
		case v.Blocked() && v.FeedID != "":
			fmt.Fprintf(stdout, "%s is blocked by feed %s.\n", a, v.FeedID)
		case v.Blocked():
			fmt.Fprintf(stdout, "%s is blocked by entry %s.\n", a, v.EntryID)
		case v.Action == security.ActionAllow:
			fmt.Fprintf(stdout, "%s is allowed by entry %s.\n", a, v.EntryID)
		default:
			fmt.Fprintf(stdout, "No entry holds %s.\n", a)
		}
		return exitOK
	case "unblock":
		fs := flag.NewFlagSet("security unblock", flag.ContinueOnError)
		fs.SetOutput(stderr)
		reason := fs.String("reason", "Unblocked on the server", "why, for the allow entry")
		if len(args) < 2 {
			return usage()
		}
		addr := args[1]
		if err := fs.Parse(args[2:]); err != nil || fs.NArg() > 0 {
			return usage()
		}
		a, ok := security.ParseIP(addr)
		if !ok {
			fmt.Fprintf(stderr, "neopbx-server: %q is not an address\n", addr)
			return exitUsage
		}
		db, ok := localStore(ctx, stderr)
		if !ok {
			return exitFailed
		}
		defer db.Close()
		deleted, err := security.LocalUnblock(ctx, db, time.Now(), localActor(), a.String(), strings.TrimSpace(*reason))
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		var names []string
		for _, e := range deleted {
			names = append(names, e.Address)
		}
		if len(names) > 0 {
			fmt.Fprintf(stdout, "Removed the blocks of %s.\n", strings.Join(names, ", "))
		}
		fmt.Fprintf(stdout, "%s is allowed now; the server and Asterisk follow within 15 seconds.\n", a)
		return exitOK
	}
	return usage()
}
