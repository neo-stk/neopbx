package sandbox

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
)

// AsteriskBin is the Asterisk binary in the image.
const AsteriskBin = "/opt/neopbx/asterisk/sbin/asterisk"

// ConfigDir is where Asterisk reads its configuration in the image.
const ConfigDir = "/etc/asterisk"

// LogDir is where Asterisk writes its log files in the image.
const LogDir = "/var/log/asterisk"

// Upload is a set of files for one folder that exists in the image.
type Upload struct {
	// Dir is an absolute folder that exists in the image, such as
	// /etc/asterisk or /var/lib. The files may name subfolders; they are
	// made, and Dir itself keeps its owner and mode.
	Dir string
	// Files maps a path relative to Dir to the content.
	Files map[string][]byte
	// UID and GID own the files and the folders the upload makes; zero
	// is root.
	UID, GID int
}

// AsteriskUser is the uid and gid Asterisk runs as in the image.
const AsteriskUser = 5060

// AsteriskSpec says how to start an Asterisk container.
type AsteriskSpec struct {
	OmitFailureLogs bool
	// Role names the container ("pbx", "carrier").
	Role string
	// Uploads are in place before Asterisk starts. One of them must hold
	// /etc/asterisk/asterisk.conf.
	Uploads []Upload
	// LogFiles are files below LogDir that a failed test prints, last
	// lines first.
	LogFiles []string
	// IP is the container's address, from Sandbox.NewIP, for a
	// configuration that names it. Empty lets Docker choose.
	IP string
	// AlsoOn are more networks of the run the container joins before
	// Asterisk starts (Sandbox.IPv6Network), each with a fixed IPv4
	// address or none, so Asterisk sees their addresses as its own from
	// the start.
	AlsoOn map[string]string
	// HostIP is the address the machine's own name leads to; empty leaves it
	// to Docker, which takes one of its networks.
	HostIP string
	// DNS are the container's name servers (Sandbox.ServeNames); empty
	// leaves Docker's, which know the run's containers only.
	DNS []string
	// Host is the machine Asterisk runs on when it has a network of its
	// own (Sandbox.NATHost); nil gives the container its own address.
	Host *NATHost
}

// Asterisk is an Asterisk container on the sandbox network.
type Asterisk struct {
	s        *Sandbox
	ID       string
	Name     string
	Role     string
	IP       string
	logFiles []string
}

// StartAsterisk starts an Asterisk container, waits until it has loaded
// every module and checks that it has no route out of the network. It
// removes the container when the test ends, and prints its output and log
// files first when the test failed.
func StartAsterisk(t testing.TB, spec AsteriskSpec) *Asterisk {
	t.Helper()
	s := Get(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a, err := s.StartAsterisk(ctx, spec)
	if a != nil {
		t.Cleanup(func() {
			if t.Failed() && !spec.OmitFailureLogs {
				t.Logf("%s", a.Report(context.Background()))
			}
			_ = a.Remove(context.Background())
		})
	}
	if err != nil {
		if spec.OmitFailureLogs {
			t.Fatalf("could not start Asterisk (%s)", spec.Role)
		}
		t.Fatalf("start Asterisk (%s): %v", spec.Role, err)
	}
	return a
}

// StartAsterisk starts an Asterisk container; see the function of the same
// name. On error the container is returned too when it exists, so its
// report can be read; the caller removes it.
func (s *Sandbox) StartAsterisk(ctx context.Context, spec AsteriskSpec) (*Asterisk, error) {
	if spec.Role == "" {
		spec.Role = "asterisk"
	}
	name := s.Name(spec.Role)
	hostname := ""
	if spec.HostIP != "" {
		hostname = spec.Role
	}
	shares := ""
	if spec.Host != nil {
		shares = spec.Host.id
	}
	binds, err := s.runFolder(name)
	if err != nil {
		return nil, err
	}
	id, err := s.Docker.CreateContainer(ctx, docker.ContainerSpec{
		ShareNetworkOf: shares,
		Hostname:       hostname,
		HostIP:         spec.HostIP,
		DNS:            spec.DNS,

		Name:  name,
		Image: s.Image,
		// -g: Asterisk keeps the core limit open and stays dumpable, so a
		// crash leaves a core where the kernel's core_pattern says
		// (Report, CoreDir).
		Cmd:     []string{"-g"},
		Env:     []string{"TZ=UTC"},
		Labels:  map[string]string{LabelRun: s.Run, "io.neopbx.sandbox.role": spec.Role},
		Network: s.Network,
		IP:      spec.IP,
		Ulimits: []docker.Ulimit{{Name: "core", Soft: -1, Hard: -1}},
		Binds:   binds,
	})
	if err != nil {
		return nil, err
	}
	a := &Asterisk{s: s, ID: id, Name: name, Role: spec.Role, logFiles: spec.LogFiles}
	for n, ip := range spec.AlsoOn {
		if err := s.Docker.ConnectNetwork(ctx, n, id, ip); err != nil {
			return a, err
		}
	}
	for _, u := range spec.Uploads {
		if err := a.Put(ctx, u); err != nil {
			return a, err
		}
	}
	if err := s.Docker.StartContainer(ctx, id); err != nil {
		return a, err
	}
	if err := a.waitBooted(ctx); err != nil {
		return a, err
	}
	if spec.Host != nil {
		a.IP = spec.Host.IP
	} else if a.IP, err = s.Docker.IP(ctx, id, s.Network); err != nil {
		return a, err
	}
	routes, _, err := s.Docker.Exec(ctx, id, "cat", "/proc/net/route")
	if err != nil {
		return a, err
	}
	if err := CheckNoDefaultRoute(routes); err != nil {
		return a, fmt.Errorf("%s: %w", name, err)
	}
	// The file is missing when the container has no IPv6.
	routes6, code, err := s.Docker.Exec(ctx, id, "sh", "-c", "cat /proc/net/ipv6_route 2>/dev/null || true")
	if err != nil {
		return a, err
	}
	if code != 0 {
		return a, fmt.Errorf("%s: could not read the IPv6 routes (exit status %d)", name, code)
	}
	if err := CheckNoDefaultRoute6(routes6); err != nil {
		return a, fmt.Errorf("%s: %w", name, err)
	}
	return a, nil
}

// runFolder makes the folder an Asterisk has as /run/asterisk and returns its
// mount, none outside the test container (Outside).
func (s *Sandbox) runFolder(name string) ([]string, error) {
	host := os.Getenv(envRunFolders)
	if host == "" {
		return nil, nil
	}
	dir := filepath.Join(runFolders, name)
	if err := os.Mkdir(dir, 0o770); err != nil {
		return nil, err
	}
	if err := os.Chown(dir, -1, AsteriskUser); err != nil {
		return nil, err
	}
	// Whatever the umask is
	if err := os.Chmod(dir, 0o770); err != nil {
		return nil, err
	}
	return []string{filepath.Join(host, name) + ":/run/asterisk"}, nil
}

// ControlSocket is Asterisk's control socket as a test reaches it
// (pbx.Control).
func (a *Asterisk) ControlSocket() string {
	return filepath.Join(runFolders, a.Name, "asterisk.ctl")
}

// IPv6 is the container's IPv6 address on another network of the run
// (Sandbox.IPv6Network).
func (a *Asterisk) IPv6(ctx context.Context, network string) (string, error) {
	return a.s.Docker.IPv6(ctx, a.ID, network)
}

// waitBooted waits until Asterisk says it is fully booted.
func (a *Asterisk) waitBooted(ctx context.Context) error {
	var last string
	for {
		out, code, err := a.s.Docker.Exec(ctx, a.ID, AsteriskBin, "-rx", "core waitfullybooted")
		if err == nil && code == 0 && strings.Contains(out, "fully booted") {
			return nil
		}
		if err != nil {
			last = err.Error()
		} else {
			last = strings.TrimSpace(out)
		}
		ct, ierr := a.s.Docker.InspectContainer(ctx, a.ID)
		if ierr == nil && !ct.State.Running {
			return fmt.Errorf("%s stopped with status %d before it booted", a.Name, ct.State.ExitCode)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s did not boot: %v (last answer: %s)", a.Name, ctx.Err(), last)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Put writes files into the container, also while it runs.
func (a *Asterisk) Put(ctx context.Context, u Upload) error {
	if !path.IsAbs(u.Dir) {
		return fmt.Errorf("sandbox: upload folder %q is not absolute", u.Dir)
	}
	names := make([]string, 0, len(u.Files))
	for n := range u.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	files := make([]docker.File, 0, len(names))
	for _, n := range names {
		files = append(files, docker.File{Path: n, Data: u.Files[n], UID: u.UID, GID: u.GID})
	}
	tarball, err := docker.Tar(files)
	if err != nil {
		return err
	}
	return a.s.Docker.Upload(ctx, a.ID, u.Dir, tarball)
}

// CLI runs a command on Asterisk's remote console and returns its output.
func (a *Asterisk) CLI(ctx context.Context, command string) (string, error) {
	out, code, err := a.s.Docker.Exec(ctx, a.ID, AsteriskBin, "-rx", command)
	if err != nil {
		return out, err
	}
	if code != 0 {
		return out, fmt.Errorf("asterisk -rx %q: status %d: %s", command, code, strings.TrimSpace(out))
	}
	return out, nil
}

// Exec runs a command in the container and returns its output and status.
func (a *Asterisk) Exec(ctx context.Context, cmd ...string) (string, int, error) {
	return a.s.Docker.Exec(ctx, a.ID, cmd...)
}

// ReadFile returns a file of the container.
func (a *Asterisk) ReadFile(ctx context.Context, name string) (string, error) {
	out, code, err := a.s.Docker.Exec(ctx, a.ID, "cat", name)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("cat %s: %s", name, strings.TrimSpace(out))
	}
	return out, nil
}

// ReadBinary returns a file of the container byte for byte, such as the
// pages of a fax.
func ReadBinary(ctx context.Context, a *Asterisk, name string) ([]byte, error) {
	out, code, err := a.s.Docker.Exec(ctx, a.ID, "base64", "-w0", name)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("base64 %s: %s", name, strings.TrimSpace(out))
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(out))
}

// Output returns the container's output: what Asterisk logs to its
// console.
func (a *Asterisk) Output(ctx context.Context) (string, error) {
	return a.s.Docker.Logs(ctx, a.ID, 0)
}

// Problems returns the WARNING and ERROR lines Asterisk wrote to its
// console so far.
func (a *Asterisk) Problems(ctx context.Context) ([]string, error) {
	out, err := a.Output(ctx)
	if err != nil {
		return nil, err
	}
	return ProblemLines(out), nil
}

// ProblemLines returns the WARNING and ERROR lines of an Asterisk log,
// without the ones in startupRaces.
func ProblemLines(log string) []string {
	var out []string
	for _, l := range strings.Split(log, "\n") {
		if (strings.Contains(l, "WARNING[") || strings.Contains(l, "ERROR[")) && !startupRace(l) {
			out = append(out, l)
		}
	}
	return out
}

// startupRaces are warnings Asterisk logs by chance while it starts, not
// because of its configuration. pjproject warns when a SIP module (such as
// mod-invite) registers while the endpoint already handles a message, which
// happens when a trunk's first OPTIONS or REGISTER goes out before every
// module has loaded. On a busy machine that is about one start in ten with
// trunks.
var startupRaces = []string{
	`registered during operation. Enable PJSIP_SAFE_MODULE`,
}

func startupRace(line string) bool {
	for _, s := range startupRaces {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

// Report is what a failed test prints about the container: whether it
// still runs and, when it stopped, why (Docker's state, and a core it left,
// saved to CoreDir), then the warnings and errors, the console output and
// the log files, each cut to its last lines. The files come from the
// stopped container too.
func (a *Asterisk) Report(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var b strings.Builder
	out, err := a.Output(ctx)
	fmt.Fprintf(&b, "Asterisk %s (%s, %s)\n", a.Role, a.Name, a.IP)
	if os.Getenv(envCoreOnFailure) != "" {
		if running, _ := a.State(ctx); running {
			if err := a.TakeCore(ctx); err != nil {
				fmt.Fprintf(&b, "--- core of the running Asterisk: %v\n", err)
			}
		}
	}
	running := true
	if ct, ierr := a.s.Docker.InspectContainer(ctx, a.ID); ierr != nil {
		fmt.Fprintf(&b, "--- container: %v\n", ierr)
	} else {
		running = ct.State.Running
		fmt.Fprintf(&b, "--- container: %s\n", describeState(ct))
		if !running {
			b.WriteString(a.cores(ctx, ct.State.ExitCode))
		}
	}
	if p := ProblemLines(out); len(p) > 0 {
		fmt.Fprintf(&b, "--- warnings and errors\n%s\n", strings.Join(p, "\n"))
	}
	if err != nil {
		fmt.Fprintf(&b, "--- output: %v\n", err)
	} else {
		fmt.Fprintf(&b, "--- output\n%s\n", lastLines(out, 200))
	}
	for _, f := range a.logFiles {
		read := a.ReadFile
		if !running {
			read = a.readStopped
		}
		text, err := read(ctx, path.Join(LogDir, f))
		if err != nil {
			fmt.Fprintf(&b, "--- %s: %v\n", f, err)
			continue
		}
		fmt.Fprintf(&b, "--- %s\n%s\n", f, lastLines(text, 400))
	}
	return b.String()
}

// CallState is what a running Asterisk holds now, for a failing test to
// print before its phones hang up, so a failure about what a phone hears
// names the source: every channel with its application, bridge and
// generator, every bridge with its members, and the engine's adoption
// snapshots (NPBX_ADOPT_*).
func (a *Asterisk) CallState(ctx context.Context) string {
	var b strings.Builder
	cli := func(title, command string, max int) string {
		out, err := a.CLI(ctx, command)
		if err != nil {
			fmt.Fprintf(&b, "--- %s: %v\n", title, err)
			return ""
		}
		fmt.Fprintf(&b, "--- %s\n%s\n", title, lastLines(out, max))
		return out
	}
	concise := cli("channels", "core show channels concise", 100)
	for _, line := range strings.Split(concise, "\n") {
		if name, _, ok := strings.Cut(line, "!"); ok && name != "" {
			cli("channel "+name, "core show channel "+name, 80)
		}
	}
	bridges := cli("bridges", "bridge show all", 50)
	for _, line := range strings.Split(bridges, "\n") {
		fields := strings.Fields(line)
		// Rows start with the bridge's id; the header starts with "Bridge-ID"
		if len(fields) > 0 && fields[0] != "Bridge-ID" && !strings.HasPrefix(fields[0], "=") {
			cli("bridge "+fields[0], "bridge show "+fields[0], 40)
		}
	}
	if out, err := a.CLI(ctx, "dialplan show globals"); err == nil {
		var adopt []string
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "NPBX_ADOPT") {
				adopt = append(adopt, line)
			}
		}
		fmt.Fprintf(&b, "--- adoption snapshots\n%s\n", strings.Join(adopt, "\n"))
	}
	return b.String()
}

// State says in one line whether the container runs, or how and when it
// stopped (describeState).
func (a *Asterisk) State(ctx context.Context) (running bool, line string) {
	ct, err := a.s.Docker.InspectContainer(ctx, a.ID)
	if err != nil {
		return false, err.Error()
	}
	return ct.State.Running, describeState(ct)
}

// describeState says in one line how the container is: running, or how and
// when it stopped. docker-init runs Asterisk, so a signal shows as 128 plus
// its number.
func describeState(ct docker.Container) string {
	st := ct.State
	if st.Running {
		return "running since " + st.StartedAt
	}
	line := fmt.Sprintf("%s, exit code %d", st.Status, st.ExitCode)
	if sig := signalName(st.ExitCode); sig != "" {
		line += " (" + sig + ")"
	}
	if st.OOMKilled {
		line += ", killed by the out-of-memory killer"
	}
	if st.Error != "" {
		line += ", Docker: " + st.Error
	}
	return line + fmt.Sprintf(", started %s, stopped %s", st.StartedAt, st.FinishedAt)
}

// signalName names the signal of an exit code above 128.
func signalName(code int) string {
	names := map[int]string{4: "SIGILL", 6: "SIGABRT", 7: "SIGBUS", 8: "SIGFPE", 9: "SIGKILL", 11: "SIGSEGV", 15: "SIGTERM"}
	if code <= 128 {
		return ""
	}
	if n, ok := names[code-128]; ok {
		return n
	}
	return fmt.Sprintf("signal %d", code-128)
}

// readStopped reads a file of a container that no longer runs, through
// Docker's archive, which needs no process in it.
func (a *Asterisk) readStopped(ctx context.Context, name string) (string, error) {
	tarball, err := a.s.Docker.Download(ctx, a.ID, name)
	if err != nil {
		return "", err
	}
	files, err := docker.Untar(tarball)
	if err != nil {
		return "", err
	}
	if text, ok := files[path.Base(name)]; ok {
		return string(text), nil
	}
	return "", fmt.Errorf("%s is not in the container", name)
}

// envCores names the folder for the cores of a crashed Asterisk.
const envCores = "NEOPBX_CALLS_CORES"

// envCoreOnFailure, when set, has a failed test's report take a core of
// an Asterisk that still runs (TakeCore), to see where it hangs.
const envCoreOnFailure = "NEOPBX_CALLS_CORE_ON_FAILURE"

// TakeCore ends Asterisk with SIGABRT, so it leaves a core of the state it
// is in (it runs with -g), and waits until the container has stopped.
// docker-init forwards no SIGABRT, so it goes to Asterisk's own process.
func (a *Asterisk) TakeCore(ctx context.Context) error {
	out, code, err := a.s.Docker.Exec(ctx, a.ID, "sh", "-c",
		`for d in /proc/[0-9]*; do [ "$(cat $d/comm 2>/dev/null)" = asterisk.bin ] && kill -ABRT "${d#/proc/}" && echo sent; done; true`)
	if err != nil {
		return err
	}
	if code != 0 || !strings.Contains(out, "sent") {
		return fmt.Errorf("no Asterisk process to send SIGABRT to: %s", strings.TrimSpace(out))
	}
	wctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	_, err = a.s.Docker.WaitContainer(wctx, a.ID)
	return err
}

// CoreDir is where Report saves the cores of a crashed Asterisk:
// NEOPBX_CALLS_CORES when it is absolute, else neopbx-calls-cores in the
// temporary folder. The test container gets it from the host, so a core
// outlives the run.
// .github/test-stack/backtrace.sh prints their backtraces.
func CoreDir() string {
	if d := os.Getenv(envCores); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(os.TempDir(), "neopbx-calls-cores")
}

// coreFolders are where a core of the container can be: the folder of an
// absolute core_pattern such as /tmp/core.%e.%p.%t, and
// Asterisk's run folder, where a bare "core" pattern puts it.
var coreFolders = []string{"/tmp", "/var/run/asterisk", "/var/lib/asterisk"}

// cores saves the cores a stopped container left to CoreDir and says
// where they are, or why there is none.
func (a *Asterisk) cores(ctx context.Context, exitCode int) string {
	var b strings.Builder
	var found []string
	seen := 0
	for _, dir := range coreFolders {
		tarball, err := a.s.Docker.Download(ctx, a.ID, dir)
		if err != nil {
			continue
		}
		files, err := docker.Untar(tarball)
		if err != nil {
			continue
		}
		for name, data := range files {
			if !strings.HasPrefix(path.Base(name), "core") || len(data) == 0 {
				continue
			}
			seen++
			if err := os.MkdirAll(CoreDir(), 0o755); err != nil {
				fmt.Fprintf(&b, "--- core %s: %v\n", name, err)
				continue
			}
			out := filepath.Join(CoreDir(), a.Name+"-"+path.Base(name))
			if err := os.WriteFile(out, data, 0o644); err != nil {
				fmt.Fprintf(&b, "--- core %s: %v\n", name, err)
				continue
			}
			found = append(found, fmt.Sprintf("%s (%d bytes, from %s)", out, len(data), path.Join(dir, path.Base(name))))
		}
	}
	sort.Strings(found)
	switch {
	case len(found) > 0:
		fmt.Fprintf(&b, "--- cores, for .github/test-stack/backtrace.sh %s %s:\n%s\n", a.s.Image, CoreDir(), strings.Join(found, "\n"))
	case seen == 0 && signalName(exitCode) != "" && exitCode != 128+9 && exitCode != 128+15:
		pattern, _ := os.ReadFile("/proc/sys/kernel/core_pattern")
		fmt.Fprintf(&b, "--- no core in the container: the kernel's core_pattern is %q; "+
			"an absolute one such as /tmp/core.%%e.%%p.%%t puts it where this report looks "+
			"(sudo sysctl -w kernel.core_pattern=/tmp/core.%%e.%%p.%%t)\n", strings.TrimSpace(string(pattern)))
	}
	return b.String()
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return fmt.Sprintf("(%d lines before)\n%s", len(lines)-n, strings.Join(lines[len(lines)-n:], "\n"))
}

// Stop stops Asterisk the hard way: the container gets SIGKILL and keeps
// its address until it is removed.
func (a *Asterisk) Stop(ctx context.Context) error {
	return a.s.Docker.KillContainer(ctx, a.ID, "KILL")
}

// Restart stops Asterisk the hard way and starts it again with the files
// and the database it has, and waits until it has booted.
func (a *Asterisk) Restart(ctx context.Context) error {
	if err := a.Stop(ctx); err != nil {
		return err
	}
	if _, err := a.s.Docker.WaitContainer(ctx, a.ID); err != nil {
		return err
	}
	if err := a.s.Docker.StartContainer(ctx, a.ID); err != nil {
		return err
	}
	return a.waitBooted(ctx)
}

// Remove removes the container.
func (a *Asterisk) Remove(ctx context.Context) error {
	return a.s.Docker.RemoveContainer(ctx, a.ID)
}

// CheckNoDefaultRoute6 reads /proc/net/ipv6_route and fails when it holds
// a default route (destination ::/0) that is not a reject route. The
// kernel keeps an unreachable ::/0 on lo (flag RTF_REJECT, 0x0200) on every
// system; that one sends nothing. An empty table passes.
func CheckNoDefaultRoute6(routes string) error {
	for _, l := range strings.Split(strings.TrimSpace(routes), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 10 || len(f[0]) != 32 {
			return fmt.Errorf("sandbox: unreadable IPv6 route %q", l)
		}
		if f[0] != strings.Repeat("0", 32) || f[1] != "00" {
			continue
		}
		flags, err := strconv.ParseUint(f[8], 16, 32)
		if err != nil {
			return fmt.Errorf("sandbox: unreadable IPv6 route %q", l)
		}
		if flags&0x0200 != 0 {
			continue
		}
		return fmt.Errorf("sandbox: the container has an IPv6 default route through %s", f[9])
	}
	return nil
}

// CheckNoDefaultRoute reads /proc/net/route and fails when it holds a
// default route (destination 0.0.0.0 with mask 0.0.0.0): a container on
// the sandbox network must have no way out of it.
func CheckNoDefaultRoute(routes string) error {
	lines := strings.Split(strings.TrimSpace(routes), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "Iface") {
		return errors.New("sandbox: unreadable routing table")
	}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) < 8 {
			return fmt.Errorf("sandbox: unreadable route %q", l)
		}
		if f[1] == "00000000" && f[7] == "00000000" {
			return fmt.Errorf("sandbox: the container has a default route through %s", f[0])
		}
	}
	return nil
}
