// Command neopbx-sip-firewall keeps the firewall table of blocked SIP
// addresses for one NeoPBX server (sipfirewall, decision P154b). It is the
// only part that holds CAP_NET_ADMIN: the native install runs it as its
// own unit, Docker as its own container, both only where the installer's
// --sip-firewall is on. It answers the server's user alone on a Unix
// socket, checks every value of a request itself and writes nothing but
// the table named after its instance. When it stops it removes the table.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/sipfirewall"
)

func main() {
	socket := flag.String("socket", "/run/neopbx-sip-firewall/sock", "the Unix socket the server talks to")
	instance := flag.String("instance", "neopbx", "the server's instance: the table is neopbx_sip_<instance>")
	peer := flag.Int("peer-uid", 5061, "the server's user, the only one answered")
	asterisk := flag.Int("asterisk-uid", 5060, "Asterisk's user, whose SIP sockets name the ports")
	procNet := flag.String("proc-net", "/proc/net", "the kernel's socket tables")
	flag.Parse()
	log.SetFlags(0)
	if err := run(*socket, *instance, *peer, *asterisk, *procNet); err != nil {
		log.Fatalf("neopbx-sip-firewall: %v", err)
	}
}

func run(socket, instance string, peer, asterisk int, procNet string) error {
	h := &sipfirewall.Helper{Instance: instance, PeerUID: peer, AsteriskUID: asterisk, ProcNet: procNet}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if code, err := h.Check(ctx); err != nil {
		// Running all the same: the server asks and says why on the
		// Security page
		log.Printf("neopbx-sip-firewall: cannot keep the table (%s): %v", code, err)
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	old := syscall.Umask(0o117)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		return err
	}
	// The server's user reaches it through the socket's group; the helper
	// answers that user's connections only (SO_PEERCRED)
	if err := os.Chmod(socket, 0o660); err != nil {
		return err
	}
	fmt.Printf("neopbx-sip-firewall: table inet neopbx_sip_%s, socket %s, answering uid %d\n", instance, socket, peer)
	return h.Serve(ctx, ln)
}
