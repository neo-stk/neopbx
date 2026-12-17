// Package meetingsfence keeps LiveKit SIP's RTP ports to this machine in
// the Docker install (#2407). LiveKit SIP opens each call's RTP socket on
// every address; under the host network only a firewall rule keeps other
// machines away from them. The fence is its own container with
// CAP_NET_ADMIN and nothing else. It writes one table, named after its
// instance, with one rule: UDP to those ports that does not come in on
// the loopback interface is dropped. Its only input is the meetings' media
// range, two integers, from which it works out the ports as the server
// does. It keeps the table when it stops, as at an update; the installer
// removes it with dial-in or at the uninstall.
//
// Once the table is in, the fence writes a mark into a folder in memory
// that LiveKit SIP's container and the server share: LiveKit SIP starts
// only after it, also after a reboot, and the server offers dial-in only
// while it is there.
package meetingsfence

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// Mark is the file the fence writes once its table is in.
const Mark = "/run/neopbx-meetings-fence/ready"

// TablePrefix starts the table's name; the instance's name ends it.
const TablePrefix = "neopbx_meetings_"

var instanceName = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// TableName is the table of an instance; ok is false for a name that is
// not 1 to 32 lower-case letters and digits.
func TableName(instance string) (string, bool) {
	if !instanceName.MatchString(instance) {
		return "", false
	}
	return TablePrefix + instance, true
}

// Ports reads the meetings' media range as two integers (empty takes the
// server's defaults, 50000 and 50999) and gives LiveKit SIP's RTP ports
// for it. Anything but digits, a port outside 1024-65535, a start not
// below the end, or RTP ports below 1024 is an error.
func Ports(getenv func(string) string) (start, end int, err error) {
	num := func(key, def string) (int, error) {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			v = def
		}
		if strings.Trim(v, "0123456789") != "" || len(v) > 5 {
			return 0, fmt.Errorf("%s is not a port: %q", key, v)
		}
		n, _ := strconv.Atoi(v)
		if n < 1024 || n > 65535 {
			return 0, fmt.Errorf("%s is %d, not from 1024 to 65535", key, n)
		}
		return n, nil
	}
	rtcStart, err := num("NEOPBX_MEETINGS_RTC_PORT_START", "50000")
	if err != nil {
		return 0, 0, err
	}
	rtcEnd, err := num("NEOPBX_MEETINGS_RTC_PORT_END", "50999")
	if err != nil {
		return 0, 0, err
	}
	if rtcStart >= rtcEnd {
		return 0, 0, fmt.Errorf("NEOPBX_MEETINGS_RTC_PORT_START (%d) is not below NEOPBX_MEETINGS_RTC_PORT_END (%d)", rtcStart, rtcEnd)
	}
	start, end = config.SIPRTPRange(rtcStart, rtcEnd)
	if start < 1024 {
		return 0, 0, fmt.Errorf("LiveKit SIP's RTP ports would be %d-%d, below 1024", start, end)
	}
	return start, end, nil
}

// Rule is the table's one rule, as nft lists it.
func Rule(start, end int) string {
	return fmt.Sprintf(`iifname != "lo" udp dport %d-%d drop`, start, end)
}

// Script replaces the table in one transaction. The name comes from
// TableName and the ports are numbers: nothing else reaches it.
func Script(table string, start, end int) string {
	// "add" before "delete" makes the delete succeed when the table is not
	// there yet; the whole script applies or nothing does
	return fmt.Sprintf("add table inet %[1]s\ndelete table inet %[1]s\n"+
		"table inet %[1]s {\n\tchain input {\n\t\ttype filter hook input priority filter - 10; policy accept;\n\t\t%[2]s\n\t}\n}\n",
		table, Rule(start, end))
}

// Fence writes and checks the table.
type Fence struct {
	Table      string
	Start, End int
	// Mark is the file written once the table is in
	Mark string
	// Run runs nft with the script on its standard input (check only with
	// dry), List lists the table; nil runs the nft on the path
	Run  func(ctx context.Context, script string, dry bool) error
	List func(ctx context.Context, table string) (string, error)
}

func (f *Fence) run(ctx context.Context, script string, dry bool) error {
	if f.Run != nil {
		return f.Run(ctx, script, dry)
	}
	args := []string{"-f", "-"}
	if dry {
		args = []string{"-c", "-f", "-"}
	}
	cmd := exec.CommandContext(ctx, "nft", args...)
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("nft is not installed")
		}
		return fmt.Errorf("nft: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (f *Fence) list(ctx context.Context) (string, error) {
	if f.List != nil {
		return f.List(ctx, f.Table)
	}
	out, err := exec.CommandContext(ctx, "nft", "list", "table", "inet", f.Table).Output()
	return string(out), err
}

// Try checks that nftables takes the table, without writing it.
func (f *Fence) Try(ctx context.Context) error {
	return f.run(ctx, Script(f.Table, f.Start, f.End), true)
}

// Holds reports whether the table is in with its rule.
func (f *Fence) Holds(ctx context.Context) bool {
	out, err := f.list(ctx)
	if err != nil {
		return false
	}
	want := Rule(f.Start, f.End)
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// Keep writes the table unless it holds already, then the mark. When the
// table cannot be written the mark goes, so that nothing waiting for it
// starts.
func (f *Fence) Keep(ctx context.Context) error {
	if !f.Holds(ctx) {
		if err := f.run(ctx, Script(f.Table, f.Start, f.End), false); err != nil {
			f.Unmark()
			return err
		}
	}
	return f.mark()
}

func (f *Fence) mark() error {
	if f.Mark == "" {
		return nil
	}
	if _, err := os.Stat(f.Mark); err == nil {
		return nil
	}
	tmp := filepath.Join(filepath.Dir(f.Mark), "."+filepath.Base(f.Mark)+".tmp")
	if err := os.WriteFile(tmp, []byte(f.Table+"\n"+Rule(f.Start, f.End)+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f.Mark)
}

// Unmark removes the mark.
func (f *Fence) Unmark() {
	if f.Mark != "" {
		_ = os.Remove(f.Mark)
	}
}
