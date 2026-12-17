package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// The SIP keeper (#2016, package sipkeep) holds the web callers'
// connections to Asterisk's WebSocket transport while the server restarts
// or updates. It runs as its own unit or container under the server's user
// and answers that user alone on its Unix socket. An update replaces it only
// while "sip-keeper status" says it holds no connection.

func init() {
	subcommands["sip-keeper"] = subcommand{
		usage: "sip-keeper [--socket PATH --peer-uid UID --upstream URL --when-drained exit|idle] | sip-keeper status [--socket PATH] [--json] | sip-keeper drain [--socket PATH]   run the SIP keeper, say how many connections it holds, or let it end once it holds none",
		run:   runSIPKeeper,
	}
}

func runSIPKeeper(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "status" {
		return sipKeeperStatus(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "drain" {
		return sipKeeperDrain(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("sip-keeper", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket := flags.String("socket", sipkeep.DefaultSocket, "the Unix socket the server attaches to")
	peer := flags.Int("peer-uid", os.Getuid(), "the server's user, the only one answered")
	upstream := flags.String("upstream", "", "Asterisk's WebSocket transport; empty is the address of NEOPBX_ASTERISK_ARI_URL with path /ws")
	whenDrained := flags.String("when-drained", "exit", "what a keeper an update drained does once it holds nothing: exit, or idle without its socket until it is stopped (a container that restarts by itself)")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || (*whenDrained != "exit" && *whenDrained != "idle") {
		return exitUsage
	}
	if *upstream == "" {
		cfg, err := config.Load(os.Getenv, nil)
		if err != nil {
			fmt.Fprintf(stderr, "neopbx-server sip-keeper: %v\n", err)
			return 1
		}
		if cfg.ARIHost == "" {
			fmt.Fprintln(stderr, "neopbx-server sip-keeper: NEOPBX_ASTERISK_ARI_URL names no host; give --upstream")
			return exitUsage
		}
		*upstream = "ws://" + net.JoinHostPort(cfg.ARIHost, strconv.Itoa(cfg.ARIPort)) + "/ws"
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	// A container restarted after its keeper drained (review 107): the
	// mark beside the socket says so, and it stays idle without its socket
	// until the update recreates it, which removes the mark
	if *whenDrained == "idle" {
		if drainedBefore(*socket) {
			fmt.Fprintln(stdout, "neopbx-server sip-keeper: drained before this start; idle without a socket until the next update replaces this keeper")
			<-ctx.Done()
			return exitOK
		}
	}
	ln, err := listenKeeperSocket(*socket)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-keeper: %v\n", err)
		return 1
	}
	k := &sipkeep.Keeper{Upstream: *upstream, PeerUID: *peer, Logf: log.New(stderr, "[sip-keeper] ", log.LstdFlags).Printf,
		Version: productversion.Product()}
	fmt.Fprintf(stdout, "neopbx-server sip-keeper: socket %s, answering uid %d, Asterisk at %s\n", *socket, *peer, *upstream)
	if err := k.Serve(ctx, ln); err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-keeper: %v\n", err)
		return 1
	}
	// Serve ended without a signal: an update drained the keeper (#2319). In
	// a container that restarts by itself, an exit would bring it back as a
	// fresh keeper of the old image, so it waits without its socket until
	// the next update replaces it.
	if ctx.Err() == nil && *whenDrained == "idle" {
		if err := markDrained(*socket); err != nil {
			fmt.Fprintf(stderr, "neopbx-server sip-keeper: %v\n", err)
		}
		fmt.Fprintln(stdout, "neopbx-server sip-keeper: drained; idle without a socket until the next update replaces this keeper")
		<-ctx.Done()
	}
	return exitOK
}

// drainedMark is the file beside a keeper's socket that says it drained
// (--when-drained idle): a restarted container stays idle (review 107).
// The update that gives the slot a new image removes it.
const drainedMark = ".drained"

// drainedBefore reports whether the keeper at socket drained before.
func drainedBefore(socket string) bool {
	_, err := os.Stat(socket + drainedMark)
	return err == nil
}

// markDrained leaves the mark that the keeper at socket drained.
func markDrained(socket string) error {
	return os.WriteFile(socket+drainedMark, []byte(productversion.Product()+"\n"), 0o600)
}

// sipKeeperStatus prints how many connections the keeper holds: an update
// replaces the keeper only at 0.
func sipKeeperStatus(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sip-keeper status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket := flags.String("socket", sipkeep.DefaultSocket, "the keeper's Unix socket")
	asJSON := flags.Bool("json", false, "print the keeper's state as JSON: held, version, started, draining")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := sipkeep.StatusOf(ctx, *socket)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-keeper status: %v\n", err)
		return 1
	}
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(st)
		return exitOK
	}
	fmt.Fprintln(stdout, st.Held)
	return exitOK
}

// sipKeeperDrain asks the keeper to end once it holds no connection: an
// update started a newer keeper beside it (#2319). It prints how many it
// holds now.
func sipKeeperDrain(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sip-keeper drain", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket := flags.String("socket", sipkeep.DefaultSocket, "the keeper's Unix socket")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := sipkeep.Drain(ctx, *socket)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-keeper drain: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, st.Held)
	return exitOK
}

// listenKeeperSocket makes the keeper's socket, readable and writable by
// its user only: the keeper runs as the server's user. A keeper that
// answers there already keeps it: a second one must not take the socket
// and leave the first's calls unreachable. Only a dead socket file goes.
func listenKeeperSocket(path string) (*net.UnixListener, error) {
	if sipkeep.Answering(path) {
		return nil, fmt.Errorf("a SIP keeper answers at %s already; stop it first, or give this one another --socket", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	old := syscall.Umask(0o177)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	return ln, nil
}
