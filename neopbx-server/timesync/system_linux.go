package timesync

import (
	"os"
	"syscall"
)

// staUnsync is STA_UNSYNC of adjtimex(2): nothing keeps the clock right.
// The kernel sets it itself once the last correction is too long ago.
const staUnsync = 0x40

// systemClock asks the kernel whether a time service (systemd-timesyncd,
// chrony, ntpd) keeps the clock right. In a container it is the host's word.
func systemClock() (name string, synced bool) {
	var t syscall.Timex
	if _, err := syscall.Adjtimex(&t); err != nil || t.Status&staUnsync != 0 {
		return "", false
	}
	// systemd-timesyncd.service(8) keeps this file once it has set the clock
	if _, err := os.Stat("/run/systemd/timesync/synchronized"); err == nil {
		return "os:systemd-timesyncd", true
	}
	return "os", true
}
