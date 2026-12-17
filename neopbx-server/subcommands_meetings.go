package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// "meetings live" prints how many meetings are live, for the native
// install: it starts LiveKit again for an update or a new configuration
// only while the answer is 0 (#506).
func init() {
	subcommands["meetings"] = subcommand{
		usage: "meetings live   print how many meetings are live",
		run:   runMeetings,
	}
}

func runMeetings(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "live" {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["meetings"].usage)
		return exitUsage
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := openStore(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM meetings WHERE live_since IS NOT NULL`).Scan(&n); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(stdout, n)
	return exitOK
}
