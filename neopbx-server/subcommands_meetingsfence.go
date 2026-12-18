package main

import (
	"context"
	"flag"
	"fmt"
	"io"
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
		usage: "meetings-fence [--instance NAME --mark PATH --sip-config PATH] [--try | --check | --remove]   keep LiveKit SIP's RTP ports to this machine",
		run:   runMeetingsFence,
	}
}

func runMeetingsFence(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("meetings-fence", flag.ContinueOnError)
	flags.SetOutput(stderr)
	instance := flags.String("instance", "neopbx", "the server's instance: the table is neopbx_meetings_<instance>")
	mark := flags.String("mark", meetingsfence.Mark, "the file kept while the table is in")
	sipConfig := flags.String("sip-config", meetingsfence.SIPConfig, "LiveKit SIP's sip.yaml, whose rtp_port names the ports")
	try := flags.Bool("try", false, "check that nftables takes the table, without writing it")
	check := flags.Bool("check", false, "exit 0 while the table holds sip.yaml's ports and the mark is fresh")
	remove := flags.Bool("remove", false, "remove the table and the mark")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return exitUsage
	}
	modes := 0
	for _, on := range []bool{*try, *check, *remove} {
		if on {
			modes++
		}
	}
	if modes > 1 {
		return exitUsage
	}
	table, ok := meetingsfence.TableName(*instance)
	if !ok {
		fmt.Fprintf(stderr, "neopbx-server meetings-fence: the instance %q is not 1 to 32 lower-case letters and digits\n", *instance)
		return exitUsage
	}
	f := &meetingsfence.Fence{Table: table, SIPConfig: *sipConfig, Mark: *mark}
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
		start, end, err := meetingsfence.PortsOf(*sipConfig)
		if err != nil || !f.Holds(ctx, start, end) || !meetingsfence.Marked(*mark, start, end, time.Now()) {
			return 1
		}
		return exitOK
	case *remove:
		f.Unmark()
		if err := f.Remove(ctx); err != nil {
			fmt.Fprintf(stderr, "neopbx-server meetings-fence: %v\n", err)
			return 1
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "neopbx-server meetings-fence: table inet %s drops UDP to the RTP ports in %s that does not come in on the loopback\n", table, *sipConfig)
	// Each change is logged once: the first answer too
	last := "-"
	for {
		msg := ""
		start, end, err := f.Keep(ctx)
		if err != nil {
			msg = fmt.Sprintf("neopbx-server meetings-fence: cannot keep the table, so LiveKit SIP does not start and dial-in is refused: %v", err)
		} else {
			msg = fmt.Sprintf("neopbx-server meetings-fence: the table is in for UDP %d-%d", start, end)
		}
		if msg != last {
			if err != nil {
				fmt.Fprintln(stderr, msg)
			} else {
				fmt.Fprintln(stdout, msg)
			}
			last = msg
		}
		select {
		case <-ctx.Done():
			// The table stays: LiveKit SIP may run on while this restarts
			return exitOK
		case <-time.After(time.Second):
		}
	}
}
