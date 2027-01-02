// Command neopbx-sbc is the remote site gateway of NeoPBX (docs/sbc.md).
// It runs on a small Linux machine in an office, carries the SIP and audio
// of the office's phones to the server through one outbound connection,
// passes their provisioning requests through, and answers SIP plug and
// play on the LAN.
//
//	neopbx-sbc pair --server https://pbx.example.com --code KQ7M-2XJD-...
//	neopbx-sbc run
//	neopbx-sbc status
//	neopbx-sbc version
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/internal/productversion"
	"github.com/neo-stk/neopbx/neopbx-server/sbc/gateway"
)

const usage = `neopbx-sbc: the remote site gateway of NeoPBX

Commands:
  pair --server URL --code CODE [--pin sha256:HEX]   pair with a site made in the console
  run                                                 run the gateway (the systemd unit does)
  status                                              show the running gateway's state
  version                                             print the version

Flags of every command, also as variables:
  --state-dir DIR    SBC_STATE_DIR       the folder of state.json (default /var/lib/neopbx-sbc)
  --lan ADDRESS      SBC_LAN_ADDRESS     the LAN address phones use (default: found from the route to the server)
  --status ADDRESS   SBC_STATUS_ADDRESS  status and metrics (default 127.0.0.1:5098, "off" for none)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet("neopbx-sbc "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	stateDir := fs.String("state-dir", env("SBC_STATE_DIR", "/var/lib/neopbx-sbc"), "the folder of state.json")
	lan := fs.String("lan", env("SBC_LAN_ADDRESS", ""), "the LAN address phones use")
	status := fs.String("status", env("SBC_STATUS_ADDRESS", "127.0.0.1:5098"), "status and metrics address, off for none")
	server := fs.String("server", "", "the server's address (pair)")
	code := fs.String("code", "", "the pairing code from the console (pair)")
	pin := fs.String("pin", "", "the pin of the server's certificate (pair)")
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintln(stdout, "neopbx-sbc", productversion.Product())
		return 0
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	switch cmd {
	case "pair":
		if *server == "" || *code == "" {
			fmt.Fprintln(stderr, "neopbx-sbc pair needs --server and --code, as the console shows them")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		st, err := gateway.Pair(ctx, gateway.PairOptions{Server: *server, Code: *code, Pin: *pin, Version: productversion.Product()})
		if err != nil {
			fmt.Fprintln(stderr, "neopbx-sbc:", err)
			return 1
		}
		if err := gateway.SaveState(*stateDir, st); err != nil {
			fmt.Fprintln(stderr, "neopbx-sbc:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Paired with %s as the gateway of %q. Start it with: systemctl restart neopbx-sbc\n", st.Server, st.SiteName)
		return 0
	case "run":
		g := &gateway.Gateway{Dir: *stateDir, Version: productversion.Product(), Log: gateway.NewLogger()}
		if *lan != "" {
			a, err := netip.ParseAddr(*lan)
			if err != nil {
				fmt.Fprintln(stderr, "neopbx-sbc: --lan:", err)
				return 2
			}
			g.LAN = a
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if *status != "off" {
			ln, err := net.Listen("tcp", *status)
			if err != nil {
				fmt.Fprintln(stderr, "neopbx-sbc: status:", err)
				return 1
			}
			srv := &http.Server{Handler: g.StatusHandler(), ReadHeaderTimeout: 5 * time.Second}
			go srv.Serve(ln)
			defer srv.Close()
		}
		if err := g.Run(ctx); err != nil {
			fmt.Fprintln(stderr, "neopbx-sbc:", err)
			if errors.Is(err, gateway.ErrNotPaired) {
				return 3
			}
			return 1
		}
		return 0
	case "status":
		if *status == "off" {
			fmt.Fprintln(stderr, "neopbx-sbc: the status address is off")
			return 1
		}
		c := &http.Client{Timeout: 5 * time.Second}
		resp, err := c.Get("http://" + *status + "/status")
		if err != nil {
			fmt.Fprintln(stderr, "neopbx-sbc: the gateway does not answer:", err)
			return 1
		}
		defer resp.Body.Close()
		var s gateway.Status
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			fmt.Fprintln(stderr, "neopbx-sbc:", err)
			return 1
		}
		state := "down"
		if s.Connected {
			state = "up over " + s.Transport + " since " + s.ConnectedSince
		}
		fmt.Fprintf(stdout, "site: %s\nserver: %s\ntunnel: %s\nLAN address: %s\nround trip: %d ms\nphones: %d\nmedia sessions: %d\n"+
			"packets to the server: %d\npackets to the phones: %d\nreconnects: %d\n",
			s.Site, s.Server, state, s.LANAddress, s.Stats.RTTMs, s.Stats.Phones, s.Stats.MediaSessions,
			s.Stats.PacketsOut, s.Stats.PacketsIn, s.Reconnects)
		if s.LastError != "" {
			fmt.Fprintf(stdout, "last error: %s\n", s.LastError)
		}
		return 0
	}
	fmt.Fprintf(stderr, "neopbx-sbc: no command %q\n\n%s", cmd, usage)
	return 2
}
