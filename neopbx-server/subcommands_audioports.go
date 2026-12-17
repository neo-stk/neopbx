package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// The audio ports against the call limits (decision P96, #1815): the
// install scripts ask at install, update and status, and "update check"
// and "update status" say it, as Admin Home and the Updates page do.

func init() {
	subcommands["audio-ports"] = subcommand{
		usage: "audio-ports   how many calls the audio port range carries at once, and the trunks' and bridges' call limits (carried=N, limits=M)",
		run:   runAudioPorts,
	}
}

// audioPortsShortfall reads the calls the audio port range in force
// carries and what the enabled trunks' and bridges' call limits add up
// to. It opens the database as it is, without migrating it.
func audioPortsShortfall(ctx context.Context) (carried, limits int, err error) {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return 0, 0, err
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	if saved, err := db.AllConfig(ctx); err == nil {
		if withSaved, err := config.Load(os.Getenv, saved); err == nil {
			cfg = withSaved
		}
	}
	limits, err = calling.CallLimitsTotal(ctx, db, 0, 0)
	if err != nil {
		return 0, 0, err
	}
	return config.RTPCallsCarried(cfg.RTPPortStart, cfg.RTPPortEnd), limits, nil
}

// audioPortsLine is the line "update check" and "update status" print when
// the range carries fewer calls than the limits, "" otherwise or when the
// database does not tell.
func audioPortsLine(ctx context.Context) string {
	carried, limits, err := audioPortsShortfall(ctx)
	if err != nil || carried >= limits {
		return ""
	}
	return fmt.Sprintf("The audio ports carry %d calls at once, fewer than the trunks' and bridges' call limits add up to (%d). "+
		"Make the range larger: the console's Settings, Network, Audio ports.", carried, limits)
}

func runAudioPorts(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["audio-ports"].usage)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	carried, limits, err := audioPortsShortfall(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintf(stdout, "carried=%d\nlimits=%d\n", carried, limits)
	return exitOK
}
