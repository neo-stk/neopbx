package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/sipfirewall"
)

// The firewall helper (decision P154b): the only process that holds
// CAP_NET_ADMIN. The native install runs it as its own unit, Docker as its
// own container, both only where the installer's --sip-firewall is on. It
// answers the server's user alone on a Unix socket, checks every value of
// a request itself and writes nothing but the table named after its
// instance. It keeps the table when it stops or starts again, as at an
// update; the server's "remove", the switch-off and the uninstall remove
// it (decision P154c). The server itself holds no right to the firewall.

func init() {
	subcommands["sip-firewall"] = subcommand{
		usage: "sip-firewall [--socket PATH --instance NAME --peer-uid UID --asterisk-uid UID]   run the firewall helper",
		run:   runSIPFirewall,
	}
}

func runSIPFirewall(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sip-firewall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket := flags.String("socket", "/run/neopbx-sip-firewall/sock", "the Unix socket the server talks to")
	instance := flags.String("instance", "neopbx", "the server's instance: the table is neopbx_sip_<instance>")
	peer := flags.Int("peer-uid", 5061, "the server's user, the only one answered")
	asterisk := flags.Int("asterisk-uid", 5060, "Asterisk's user, whose SIP sockets name the ports")
	procNet := flags.String("proc-net", "/proc/net", "the kernel's socket tables")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return exitUsage
	}
	if _, ok := sipfirewall.TableName(*instance); !ok {
		fmt.Fprintf(stderr, "neopbx-server sip-firewall: the instance %q is not 1 to 32 lower-case letters and digits\n", *instance)
		return exitUsage
	}
	h := &sipfirewall.Helper{Instance: *instance, PeerUID: *peer, AsteriskUID: *asterisk, ProcNet: *procNet}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if code, err := h.Check(ctx); err != nil {
		// Running all the same: the server asks and says why on the
		// Security page
		fmt.Fprintf(stderr, "neopbx-server sip-firewall: cannot keep the table (%s): %v\n", code, err)
	}
	ln, err := listenSocket(*socket)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-firewall: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "neopbx-server sip-firewall: table inet neopbx_sip_%s, socket %s, answering uid %d\n", *instance, *socket, *peer)
	if err := h.Serve(ctx, ln); err != nil {
		fmt.Fprintf(stderr, "neopbx-server sip-firewall: %v\n", err)
		return 1
	}
	return exitOK
}

// listenSocket makes the socket, group-writable: the server's user reaches
// it through the socket's group, and the helper answers that user's
// connections only (SO_PEERCRED).
func listenSocket(path string) (*net.UnixListener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	old := syscall.Umask(0o117)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}
