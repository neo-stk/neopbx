//go:build !windows

package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// cupsSetupCmd is the admin step (faxprinter.RootSetup): run as root by the
// system's admin prompt, it adds or removes the queue of the account at the
// prompt.
func cupsSetupCmd(args []string) int {
	if len(args) < 1 || (args[0] != "add" && args[0] != "remove") {
		usage()
	}
	fs := flag.NewFlagSet("cups-setup", flag.ExitOnError)
	dir := fs.String("dir", "", "the account's printer folder")
	_ = fs.Parse(args[1:])
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "cups-setup runs as root, from the admin prompt")
		return 2
	}
	darwin := runtime.GOOS == "darwin"
	rs := &faxprinter.RootSetup{
		Requester: faxprinter.PromptRequester,
		CUPS:      &faxprinter.CUPS{Socket: faxprinter.FindCUPSSocket(), Darwin: darwin, AuthUser: "root"},
		Darwin:    darwin,
	}
	if darwin {
		rs.Requester = faxprinter.ConsoleRequester
	}
	var err error
	if args[0] == "add" {
		if *dir == "" {
			usage()
		}
		err = rs.Add(*dir, os.Stdin, os.Stdout)
	} else {
		err = rs.Remove()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
