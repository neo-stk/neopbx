package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/winfiles"
)

// windowsCmd does what the desktop app needs Windows' own calls for:
//
//	log-folder DIR FILE...  makes the log's folder and files the account's alone: OK, or a code
//	policy MAX              the administrator's policy file: OK and its bytes in base64, NONE, or REFUSED and a code
//	administrator           exit code 0 when the account is an administrator of this computer
//	drop-entries            takes out the account's links and start at sign-in of the app beside this program (the .msi)
func windowsCmd(name string, args []string) int {
	switch {
	case name == "log-folder" && len(args) > 0:
		if why := winfiles.OwnerOnly(args[0], args[1:]); why != "" {
			fmt.Println(why)
			return 0
		}
		fmt.Println("OK")
		return 0
	case name == "policy" && len(args) == 1:
		most, err := strconv.Atoi(args[0])
		if err != nil || most < 1 {
			usage()
		}
		switch why, b := winfiles.ReadPolicy(most); why {
		case "":
			fmt.Println("OK", base64.StdEncoding.EncodeToString(b))
		case "none":
			fmt.Println("NONE")
		default:
			fmt.Println("REFUSED", why)
		}
		return 0
	case name == "drop-entries" && len(args) == 0:
		self, err := os.Executable()
		if err == nil {
			err = winfiles.DropEntries(filepath.Join(filepath.Dir(self), "neopbx.exe"))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case name == "administrator":
		if winfiles.Administrator() {
			return 0
		}
		return 1
	}
	fmt.Fprintln(os.Stderr, "neopbx-fax-printer: this command is Windows' alone")
	return 2
}
