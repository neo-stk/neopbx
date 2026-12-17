package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/meetingsfence"
)

// The meetings fence (#2407): in the Docker install, its own container
// with CAP_NET_ADMIN alone, which keeps LiveKit SIP's RTP ports to this
// machine (package meetingsfence).

func init() {
	subcommands["meetings-fence"] = subcommand{
		usage: "meetings-fence [--instance NAME --mark PATH] [--try | --check]   keep LiveKit SIP's RTP ports to this machine",
		run:   runMeetingsFence,
	}
}

func runMeetingsFence(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("meetings-fence", flag.ContinueOnError)
	flags.SetOutput(stderr)
	instance := flags.String("instance", "neopbx", "the server's instance: the table is neopbx_meetings_<instance>")
	mark := flags.String("mark", meetingsfence.Mark, "the file written once the table is in")
	try := flags.Bool("try", false, "check that nftables takes the table, without writing it")
	check := flags.Bool("check", false, "exit 0 when the table is in with its rule and the mark is written")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || (*try && *check) {
		return exitUsage
	}
	table, ok := meetingsfence.TableName(*instance)
	if !ok {
		fmt.Fprintf(stderr, "neopbx-server meetings-fence: the instance %q is not 1 to 32 lower-case letters and digits\n", *instance)
		return exitUsage
	}
	start, end, err := meetingsfence.Ports(os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server meetings-fence: %v\n", err)
		return 1
	}
	f := &meetingsfence.Fence{Table: table, Start: start, End: end, Mark: *mark}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	switch {
	case *try:
		if err := f.Try(ctx); err != nil {
			fmt.Fprintf(stderr, "neopbx-server meetings-fence: nftables does not take the table: %v\n", err)
			return 1
		}
		return exitOK
	case *check:
		if _, err := os.Stat(*mark); err != nil || !f.Holds(ctx) {
			return 1
		}
		return exitOK
	}
	// A mark left from before goes until the table is checked again
	f.Unmark()
	fmt.Fprintf(stdout, "neopbx-server meetings-fence: table inet %s drops UDP to %d-%d that does not come in on the loopback\n", table, start, end)
	// Each change is logged once: the first answer too
	last := "-"
	for {
		msg := ""
		if err := f.Keep(ctx); err != nil {
			msg = fmt.Sprintf("neopbx-server meetings-fence: cannot write the table, so LiveKit SIP does not start and dial-in is refused: %v", err)
		}
		if msg != last {
			if msg == "" {
				fmt.Fprintf(stdout, "neopbx-server meetings-fence: the table is in\n")
			} else {
				fmt.Fprintln(stderr, msg)
			}
			last = msg
		}
		select {
		case <-ctx.Done():
			// The table stays: LiveKit SIP may run on while this restarts
			return exitOK
		case <-time.After(10 * time.Second):
		}
	}
}
