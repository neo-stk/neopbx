// Package meetingsfence keeps LiveKit SIP's RTP ports to this machine in
// the Docker install (#2407). LiveKit SIP opens each call's RTP socket on
// every address; under the host network only a firewall rule keeps other
// machines away from them. The fence is its own container with
// CAP_NET_ADMIN and nothing else. It writes one table, named after its
// instance, with one rule: UDP to those ports that does not come in on
// the loopback interface is dropped. Its only input is the rtp_port line
// of the sip.yaml the server writes for LiveKit SIP, read as two integers:
// the ports LiveKit SIP itself runs on. It keeps the table when it stops,
// as at an update; the installer removes it with dial-in or at the
// uninstall.
//
// While the table is in, the fence keeps a mark in a folder in memory that
// LiveKit SIP's container and the server share, naming the rule and
// touched every second. A mark that is older than MarkMaxAge, or names
// other ports, counts as no mark: LiveKit SIP starts only behind a fresh
// one for its own ports, also after a reboot, and the server offers
// dial-in only while there is one.
package meetingsfence

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Mark is the file the fence keeps while its table is in.
const Mark = "/run/neopbx-meetings-fence/ready"

// SIPConfig is the sip.yaml the server writes for LiveKit SIP, as the
// fence's container mounts its folder: not under /var/lib/neopbx, which
// is the server's alone (0700) in the image, and which the fence, root
// without DAC capabilities, cannot pass.
const SIPConfig = "/meetings/sip.yaml"

// MarkMaxAge is how old a mark may be before it counts as none: the fence
// touches it every second while it runs.
const MarkMaxAge = 30 * time.Second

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

var rtpPortLine = regexp.MustCompile(`^rtp_port: ([0-9]{4,5})-([0-9]{4,5})$`)

// Ports reads LiveKit SIP's RTP ports from its sip.yaml: the one rtp_port
// line, two ports from 1024 to 65535, the first not above the second.
// Anything else is an error.
func Ports(r io.Reader) (start, end int, err error) {
	found := 0
	sc := bufio.NewScanner(io.LimitReader(r, 1<<16))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \r")
		if !strings.HasPrefix(line, "rtp_port:") {
			continue
		}
		found++
		m := rtpPortLine.FindStringSubmatch(line)
		if m == nil {
			return 0, 0, fmt.Errorf("sip.yaml's rtp_port is not <port>-<port>: %q", line)
		}
		start, _ = strconv.Atoi(m[1])
		end, _ = strconv.Atoi(m[2])
	}
	if err := sc.Err(); err != nil {
		return 0, 0, err
	}
	switch {
	case found == 0:
		return 0, 0, errors.New("sip.yaml has no rtp_port")
	case found > 1:
		return 0, 0, errors.New("sip.yaml has more than one rtp_port")
	case start < 1024 || end > 65535 || start > end:
		return 0, 0, fmt.Errorf("sip.yaml's rtp_port %d-%d is not within 1024-65535", start, end)
	}
	return start, end, nil
}

// PortsOf reads the ports from the file at path.
func PortsOf(path string) (start, end int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	return Ports(f)
}

// Rule is the table's one rule, as nft lists it.
func Rule(start, end int) string {
	return fmt.Sprintf(`iifname != "lo" udp dport %d-%d drop`, start, end)
}

// Listing is the table as nft lists it: one input chain with the rule.
func Listing(table string, start, end int) string {
	return fmt.Sprintf("table inet %s {\n\tchain input {\n\t\ttype filter hook input priority filter - 10; policy accept;\n\t\t%s\n\t}\n}\n",
		table, Rule(start, end))
}

// Script replaces the table in one transaction. The name comes from
// TableName and the ports are numbers: nothing else reaches it.
func Script(table string, start, end int) string {
	// "add" before "delete" makes the delete succeed when the table is not
	// there yet; the whole script applies or nothing does
	return fmt.Sprintf("add table inet %[1]s\ndelete table inet %[1]s\n", table) + Listing(table, start, end)
}

// Marked reports whether the mark at path is fresh at now and names the
// rule for start-end: the fence holds those ports.
func Marked(path string, start, end int, now time.Time) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || now.Sub(fi.ModTime()) > MarkMaxAge {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	want := []byte(Rule(start, end))
	for _, line := range bytes.Split(b, []byte("\n")) {
		if bytes.Equal(bytes.TrimSpace(line), want) {
			return true
		}
	}
	return false
}

// Fence writes and checks the table.
type Fence struct {
	Table string
	// SIPConfig is LiveKit SIP's sip.yaml, the ports' source
	SIPConfig string
	// Mark is the file kept while the table is in
	Mark string
	// Run runs nft with the script on its standard input (check only with
	// dry), List lists the table; nil runs the nft on the path
	Run  func(ctx context.Context, script string, dry bool) error
	List func(ctx context.Context, table string) (string, error)
	// Now is the time the mark is touched with; nil is time.Now
	Now func() time.Time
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

func (f *Fence) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// Try checks that nftables takes such a table, without writing it. The
// ports do not matter for that: it takes the default ones.
func (f *Fence) Try(ctx context.Context) error {
	return f.run(ctx, Script(f.Table, 51000, 51199), true)
}

// Holds reports whether the table is exactly the one the fence writes for
// start-end: a chain or rule added to it, or any other change, counts as
// not holding, so the fence writes it again.
func (f *Fence) Holds(ctx context.Context, start, end int) bool {
	out, err := f.list(ctx)
	if err != nil {
		return false
	}
	return lines(out) == lines(Listing(f.Table, start, end))
}

// lines: the text's lines without the indentation and empty lines
func lines(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Keep reads the ports from sip.yaml, writes the table for them unless
// it holds them already, and then writes or touches the mark. The mark
// goes before the table is written, and stays away when the ports cannot
// be read or the table cannot be written, so that nothing waiting for it
// starts. It returns the ports it fenced.
func (f *Fence) Keep(ctx context.Context) (start, end int, err error) {
	start, end, err = PortsOf(f.SIPConfig)
	if err != nil {
		f.Unmark()
		return 0, 0, err
	}
	if !f.Holds(ctx, start, end) {
		// No mark while the table does not hold the ports
		f.Unmark()
		if err := f.run(ctx, Script(f.Table, start, end), false); err != nil {
			f.Unmark()
			return 0, 0, err
		}
	}
	return start, end, f.mark(start, end)
}

func (f *Fence) mark(start, end int) error {
	if f.Mark == "" {
		return nil
	}
	body := []byte(f.Table + "\n" + Rule(start, end) + "\n")
	if b, err := os.ReadFile(f.Mark); err != nil || !bytes.Equal(b, body) {
		tmp := filepath.Join(filepath.Dir(f.Mark), "."+filepath.Base(f.Mark)+".tmp")
		if err := os.WriteFile(tmp, body, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, f.Mark); err != nil {
			return err
		}
	}
	now := f.now()
	return os.Chtimes(f.Mark, now, now)
}

// Unmark removes the mark.
func (f *Fence) Unmark() {
	if f.Mark != "" {
		_ = os.Remove(f.Mark)
	}
}

// Remove removes the table; a table that is not there is no error.
func (f *Fence) Remove(ctx context.Context) error {
	// "add" first, as in Script: the delete then always finds it
	return f.run(ctx, fmt.Sprintf("add table inet %[1]s\ndelete table inet %[1]s\n", f.Table), false)
}
