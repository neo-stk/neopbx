package sites

import (
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// portHolder names the program that has a UDP port of this machine, else the user it
// runs as. The server sees the programs of others only as root, and their users by
// name only outside a container.
func portHolder(port int) string { return portHolderIn("/proc", port, !updater.InContainer()) }

func portHolderIn(proc string, port int, users bool) string {
	uid, sockets := "", map[string]bool{}
	for _, file := range []string{"udp", "udp6"} {
		raw, err := os.ReadFile(filepath.Join(proc, "net", file))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			// sl local_address rem_address st tx:rx tr:when retrnsmt uid timeout inode
			f := strings.Fields(line)
			if len(f) < 10 {
				continue
			}
			_, at, _ := strings.Cut(f[1], ":")
			if n, err := strconv.ParseUint(at, 16, 16); err != nil || int(n) != port {
				continue
			}
			uid = f[7]
			sockets["socket:["+f[9]+"]"] = true
		}
	}
	if len(sockets) == 0 {
		return ""
	}
	fds, _ := filepath.Glob(filepath.Join(proc, "[0-9]*", "fd", "*"))
	for _, fd := range fds {
		if to, err := os.Readlink(fd); err == nil && sockets[to] {
			name, _ := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(fd)), "comm"))
			return strings.TrimSpace(string(name))
		}
	}
	if users && uid != "0" {
		if u, err := user.LookupId(uid); err == nil {
			return u.Username
		}
	}
	return ""
}
