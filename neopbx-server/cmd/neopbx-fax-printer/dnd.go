package main

import "fmt"

// dndCmd prints "on" when Windows' notifications or their sounds are off
// for the account (Focus assist, do not disturb), else "off". The Electron
// app runs it for its do not disturb check: Node has no registry API, and
// reg.exe is a program found by a search path (#1900).
func dndCmd() int {
	on, err := windowsDoNotDisturb()
	if err != nil {
		fmt.Println("off")
		return 1
	}
	if on {
		fmt.Println("on")
	} else {
		fmt.Println("off")
	}
	return 0
}

// doNotDisturb is the rule for Windows' two values: either one at 0 is on.
// A value that is not there leaves notifications as they are.
func doNotDisturb(read func(name string) (uint64, bool)) bool {
	for _, name := range []string{"NOC_GLOBAL_SETTING_TOASTS_ENABLED", "NOC_GLOBAL_SETTING_ALLOW_NOTIFICATION_SOUND"} {
		if v, ok := read(name); ok && v == 0 {
			return true
		}
	}
	return false
}
