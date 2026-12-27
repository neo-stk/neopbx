// Package sandbox runs tests that need a real Asterisk on an isolated
// Docker network.
//
// A test package hands its TestMain to Main. Main makes an internal Docker
// network (one with no route out of the host), starts the package's own
// test binary in a container on it and passes the output and the exit
// status through. Inside, the tests start Asterisk containers on the same
// network with Asterisk, and their virtual phones bind to the test
// container's address. So phones, the call engine and every Asterisk talk
// to each other directly, and none of them can send a packet anywhere else:
// no real provider and no real emergency service can ever be reached.
//
// Running the tests inside the network also makes them independent of the
// host's firewall, which may drop what a container sends to the host, and
// needs no published ports, so packages and tests run in parallel.
package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
)

// The variables the sandbox reads. They are test tools, not settings of
// the server.
const (
	// EnvImage names the Asterisk image. The default is DefaultImage;
	// docker/asterisk/get.sh makes it.
	EnvImage = "NEOPBX_ASTERISK_IMAGE"
	// envInside is set in the test container: "<network>/<run id>".
	envInside = "NEOPBX_SANDBOX"
	// envRunFolders names the host's folder with the run folder of every
	// Asterisk (runFolders).
	envRunFolders = "NEOPBX_SANDBOX_RUN_FOLDERS"
)

// DefaultImage is the Asterisk image the tests use when EnvImage is unset.
const DefaultImage = "neopbx-asterisk:dev"

// LabelRun marks every container and network of one run with its id, so
// the run can remove what it left behind.
const LabelRun = "io.neopbx.sandbox.run"

// Prefix starts the name of everything the sandbox makes.
const Prefix = "neopbx-calls-"

// binPath is where the test binary is mounted in its container.
const binPath = "/neopbx-sandbox/test"

// runFolders is where the test container has the run folder of every
// Asterisk, by the container's name, with its control socket. The path is
// short: a socket's may have 107 bytes.
const runFolders = "/neopbx-sandbox/run"

// Main runs the package's tests inside the sandbox and returns the exit
// status for os.Exit:
//
//	func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }
//
// Outside the sandbox it makes the network, runs the test binary in a
// container on it with the same arguments, and removes everything again.
// Inside it runs the tests.
func Main(m *testing.M) int { return MainWith(m, Options{}) }

// Options change what the test container gets.
type Options struct {
	// ReadOnly are more folders the test container sees under the same
	// path, read-only, given relative to the package folder or absolute:
	// the web app's build for the browser call tests.
	ReadOnly []string
}

// MainWith is Main with options.
func MainWith(m *testing.M, o Options) int {
	if role := os.Getenv(envRole); role != "" {
		return runRole(role)
	}
	if os.Getenv(envInside) != "" {
		return m.Run()
	}
	code, err := runInside(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox:", err)
		return 1
	}
	return code
}

// Inside reports whether the process runs in the sandbox's test container.
func Inside() bool { return os.Getenv(envInside) != "" }

// Image returns the name of the Asterisk image the tests use.
func Image() string {
	if v := os.Getenv(EnvImage); v != "" {
		return v
	}
	return DefaultImage
}

func newRunID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// runInside makes the network, runs the test binary in a container on it
// and returns its exit status.
func runInside(o Options) (int, error) {
	socket, err := docker.SocketPath()
	if err != nil {
		return 0, err
	}
	dc := docker.New(socket)
	ctx := context.Background()
	if err := dc.Ping(ctx); err != nil {
		return 0, fmt.Errorf("the tests need Docker: %w", err)
	}
	image := Image()
	ok, err := dc.ImageExists(ctx, image)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("no image %s; make it with docker/asterisk/get.sh or set %s", image, EnvImage)
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	var sockGID string
	if fi, err := os.Stat(socket); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			sockGID = fmt.Sprint(st.Gid)
		}
	}

	run := newRunID()
	network := Prefix + run
	runs, err := os.MkdirTemp("", network+"-")
	if err != nil {
		return 0, fmt.Errorf("the folder for Asterisk's control sockets: %w", err)
	}
	// After removeRun: no container uses it any more
	defer os.RemoveAll(runs)
	labels := map[string]string{LabelRun: run}
	if err := createNetwork(ctx, dc, network, labels); err != nil {
		return 0, err
	}
	defer removeRun(dc, run, network)
	// Check what Docker made: a network with a route out would break the
	// promise of this package.
	n, err := dc.InspectNetwork(ctx, network)
	if err != nil {
		return 0, err
	}
	if !n.Internal {
		return 0, fmt.Errorf("network %s is not internal", network)
	}

	// The cores of a crashed Asterisk (Report) outlive the container: the
	// test container writes them to a folder of the host
	cores := CoreDir()
	if err := os.MkdirAll(cores, 0o755); err != nil {
		return 0, fmt.Errorf("the folder for Asterisk's cores: %w", err)
	}
	env := []string{envInside + "=" + network + "/" + run, EnvImage + "=" + image, envCores + "=" + cores, envBinary + "=" + exe,
		envRunFolders + "=" + runs}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == envInside || name == EnvImage || name == envCores || name == envBinary || name == envRunFolders || name == "DOCKER_HOST" {
			continue
		}
		if strings.HasPrefix(name, "NEOPBX_") || passEnv[name] {
			env = append(env, kv)
		}
	}
	binds := []string{
		exe + ":" + binPath + ":ro",
		cwd + ":" + cwd + ":ro",
		socket + ":" + docker.DefaultSocket,
		runs + ":" + runFolders,
	}
	for _, dir := range o.ReadOnly {
		abs := dir
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(cwd, dir)
		}
		abs = filepath.Clean(abs)
		if _, err := os.Stat(abs); err != nil {
			return 0, fmt.Errorf("a folder for the test container: %w", err)
		}
		binds = append(binds, abs+":"+abs+":ro")
	}
	// Folders the test binary writes to (profiles, coverage) must exist
	// inside with the same path.
	for _, dir := range append(writableDirs(os.Args[1:]), cores) {
		binds = append(binds, dir+":"+dir)
	}
	spec := docker.ContainerSpec{
		Name:       Prefix + run + "-tests",
		Image:      image,
		Entrypoint: []string{binPath},
		Cmd:        testArgs(os.Args[1:]),
		Env:        env,
		User:       fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		WorkingDir: cwd,
		Labels:     labels,
		Network:    network,
		Binds:      binds,
		Tmpfs:      map[string]string{"/tmp": "rw,exec,size=512m"},
		// Asterisk's group, for its control socket, as the server has it
		GroupAdd: []string{fmt.Sprint(AsteriskUser)},
	}
	if sockGID != "" {
		spec.GroupAdd = append(spec.GroupAdd, sockGID)
	}
	id, err := dc.CreateContainer(ctx, spec)
	if err != nil {
		return 0, err
	}

	// An interrupt stops the tests in the container; the deferred removal
	// cleans up after them.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	go func() {
		for s := range sigs {
			name := "INT"
			if s == syscall.SIGTERM {
				name = "TERM"
			}
			_ = dc.KillContainer(context.Background(), id, name)
		}
	}()

	if err := dc.StartContainer(ctx, id); err != nil {
		return 0, err
	}
	logsDone := make(chan error, 1)
	go func() { logsDone <- dc.FollowLogs(ctx, id, os.Stdout, os.Stderr) }()
	code, err := dc.WaitContainer(ctx, id)
	if err != nil {
		return 0, err
	}
	select {
	case <-logsDone:
	case <-time.After(10 * time.Second):
	}
	return code, nil
}

// createNetwork makes the run's internal network with the address range
// named in the request, because Docker gives a container a fixed address
// (AsteriskSpec.IP) only on such a network. Docker picks a free range for
// a first network, which is removed and made again with that range. When
// another network took the range in between, it tries again.
func createNetwork(ctx context.Context, dc *docker.Client, name string, labels map[string]string) error {
	var err error
	for range 5 {
		if _, err = dc.CreateNetwork(ctx, name, true, "", labels); err != nil {
			return err
		}
		n, ierr := dc.InspectNetwork(ctx, name)
		if rerr := dc.RemoveNetwork(ctx, name); rerr != nil {
			return rerr
		}
		if ierr != nil {
			return ierr
		}
		if len(n.IPAM.Config) == 0 || n.IPAM.Config[0].Subnet == "" {
			return fmt.Errorf("network %s has no subnet", name)
		}
		if _, err = dc.CreateNetwork(ctx, name, true, n.IPAM.Config[0].Subnet, labels); err == nil {
			return nil
		}
	}
	return err
}

// passEnv are the variables the test binary gets too: the Go runtime's,
// and which CI event runs it.
var passEnv = map[string]bool{
	"GOTRACEBACK": true, "GORACE": true, "GODEBUG": true, "GOMAXPROCS": true,
	"GOMEMLIMIT": true, "GOGC": true, "GOCOVERDIR": true, "TZ": true,
	// Which CI event runs the tests: a pull request's run takes fewer of the
	// slowest comparisons than the nightly run (calls/callflows_try_test.go)
	"GITHUB_EVENT_NAME": true,
}

// testArgs are the arguments for the test binary in the container. Go's
// log for its test cache (-test.testlogfile) lies in a folder the container
// does not have, and a run against a real Asterisk is never cached.
func testArgs(args []string) []string {
	return slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-test.testlogfile=") })
}

// writableDirs returns the folders that flags of the test binary name for
// output.
func writableDirs(args []string) []string {
	var dirs []string
	for _, a := range args {
		for _, flag := range []string{"-test.outputdir=", "-test.gocoverdir="} {
			if v, ok := strings.CutPrefix(a, flag); ok && filepath.IsAbs(v) {
				dirs = append(dirs, v)
			}
		}
	}
	if v := os.Getenv("GOCOVERDIR"); filepath.IsAbs(v) {
		dirs = append(dirs, v)
	}
	return dirs
}

// removeRun removes every container and the network of a run.
func removeRun(dc *docker.Client, run, network string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := dc.Containers(ctx, LabelRun+"="+run)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox: list containers:", err)
	}
	var wg sync.WaitGroup
	for _, c := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := dc.RemoveContainer(ctx, c.ID); err != nil {
				fmt.Fprintln(os.Stderr, "sandbox:", err)
			}
		}()
	}
	wg.Wait()
	if err := dc.RemoveNetwork(ctx, network); err != nil {
		fmt.Fprintln(os.Stderr, "sandbox:", err)
	}
	// The run's other networks (Sandbox.ExtraNetwork)
	others, err := dc.Networks(ctx, LabelRun+"="+run)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox: list networks:", err)
	}
	for _, n := range others {
		if err := dc.RemoveNetwork(ctx, n.Name); err != nil {
			fmt.Fprintln(os.Stderr, "sandbox:", err)
		}
	}
}

// Sandbox is the network the tests run in, seen from inside.
type Sandbox struct {
	// Docker is the daemon that runs the network.
	Docker *docker.Client
	// Network is the name of the internal network.
	Network string
	// Run is the run's id; every container of the run carries it.
	Run string
	// IP is the test process's own address on the network. Phones bind
	// to it.
	IP string
	// Image is the Asterisk image.
	Image string

	// home is the sandbox On was called on, nil for the run's own.
	home *Sandbox

	mu      sync.Mutex
	seq     int
	fixed   int
	modules []string
}

// On returns the sandbox as seen from another of the run's networks
// (ExtraNetwork): containers started with it are on that network. ip is the
// test process's own address there.
func (s *Sandbox) On(network, ip string) *Sandbox {
	// The first two fixed addresses are the test process's and the server's
	return &Sandbox{Docker: s.Docker, Network: network, Run: s.Run, IP: ip, Image: s.Image, home: s, fixed: 2}
}

var (
	current     *Sandbox
	currentErr  error
	currentOnce sync.Once
)

// Current returns the sandbox the process runs in, or an error when it
// runs outside one (the package's TestMain does not call Main).
func Current() (*Sandbox, error) {
	currentOnce.Do(func() { current, currentErr = load() })
	return current, currentErr
}

// Get returns the sandbox or fails the test.
func Get(t testing.TB) *Sandbox {
	t.Helper()
	s, err := Current()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Outside returns the sandbox of a program that runs outside the tests,
// next to a server of the test stack, as the phone app's call harness does
// (apps/mobile/packages/call_engine/tool/asterisk_test). The internal
// network must exist already (docker network create --internal), so its
// containers have no route out; Outside refuses a network that has one.
// The program is not on the network itself and reaches its containers
// from the host. Containers started here carry run in LabelRun; the
// program removes them.
func Outside(ctx context.Context, network, run string) (*Sandbox, error) {
	if network == "" || run == "" {
		return nil, errors.New("sandbox: Outside needs a network and a run name")
	}
	socket, err := docker.SocketPath()
	if err != nil {
		return nil, err
	}
	dc := docker.New(socket).OnlyNetwork(network)
	n, err := dc.InspectNetwork(ctx, network)
	if err != nil {
		return nil, fmt.Errorf("sandbox: network %s: %w", network, err)
	}
	if !n.Internal {
		return nil, fmt.Errorf("sandbox: network %s has a route out; make it with docker network create --internal", network)
	}
	return &Sandbox{Docker: dc, Network: network, Run: run, Image: Image()}, nil
}

func load() (*Sandbox, error) {
	v := os.Getenv(envInside)
	network, run, ok := strings.Cut(v, "/")
	if !ok || network == "" || run == "" {
		return nil, errors.New("sandbox: the tests do not run in the sandbox; call sandbox.Main from TestMain")
	}
	socket, err := docker.SocketPath()
	if err != nil {
		return nil, err
	}
	ip, err := ownIP()
	if err != nil {
		return nil, err
	}
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return nil, err
	}
	if err := CheckNoDefaultRoute(string(routes)); err != nil {
		return nil, fmt.Errorf("the test process: %w", err)
	}
	// Without IPv6 in the container the file does not exist.
	if routes6, err := os.ReadFile("/proc/net/ipv6_route"); err == nil {
		if err := CheckNoDefaultRoute6(string(routes6)); err != nil {
			return nil, fmt.Errorf("the test process: %w", err)
		}
	}
	dc := docker.New(socket).OnlyNetwork(network)
	return &Sandbox{Docker: dc, Network: network, Run: run, IP: ip, Image: Image()}, nil
}

// ownIP returns the first IPv4 address that is not a loopback address.
func ownIP() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
			return n.IP.String(), nil
		}
	}
	return "", errors.New("sandbox: no address on the network")
}

// Name returns a new container name for a role ("pbx", "carrier"), unique
// in the run.
func (s *Sandbox) Name(role string) string {
	if s.home != nil {
		return s.home.Name(role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("%s%s-%s-%d", Prefix, s.Run, role, s.seq)
}

// Self is the name of the test process's own container.
func (s *Sandbox) Self() string { return Prefix + s.Run + "-tests" }

// ExtraNetwork makes another internal network of the run, for a test
// that needs a second segment: a browser that reaches Asterisk only
// through a TURN relay standing in both. Like the run's network it has no
// route out; the run removes it at the end. The sandbox's Docker client
// may use it from then on. It returns the network's name and its range.
func (s *Sandbox) ExtraNetwork(ctx context.Context, role string) (string, string, error) {
	name := s.Name(role)
	if err := createNetwork(ctx, s.Docker, name, map[string]string{LabelRun: s.Run}); err != nil {
		return "", "", err
	}
	n, err := s.Docker.InspectNetwork(ctx, name)
	if err != nil {
		return "", "", err
	}
	if !n.Internal {
		_ = s.Docker.RemoveNetwork(ctx, name)
		return "", "", fmt.Errorf("sandbox: network %s is not internal", name)
	}
	if len(n.IPAM.Config) == 0 || n.IPAM.Config[0].Subnet == "" {
		return "", "", fmt.Errorf("sandbox: network %s has no subnet", name)
	}
	s.Docker.AllowNetwork(name)
	return name, n.IPAM.Config[0].Subnet, nil
}

// PublicNetwork is ExtraNetwork with public addresses, for the outside world
// of a server behind a NAT: the range is one of the blocks for measurements
// between networks (198.18.0.0/15, RFC 2544), which no machine has and which
// code that tells public from private addresses takes as public. It too has
// no route out.
func (s *Sandbox) PublicNetwork(ctx context.Context) (string, string, error) {
	name := s.Name("public")
	var err error
	for range 20 {
		b := make([]byte, 2)
		if _, err = rand.Read(b); err != nil {
			return "", "", err
		}
		subnet := fmt.Sprintf("198.%d.%d.0/24", 18+b[0]%2, b[1])
		if _, err = s.Docker.CreateNetwork(ctx, name, true, subnet, map[string]string{LabelRun: s.Run}); err != nil {
			continue // another run has the range
		}
		n, ierr := s.Docker.InspectNetwork(ctx, name)
		if ierr != nil {
			return "", "", ierr
		}
		if !n.Internal {
			_ = s.Docker.RemoveNetwork(ctx, name)
			return "", "", fmt.Errorf("sandbox: network %s is not internal", name)
		}
		s.Docker.AllowNetwork(name)
		return name, subnet, nil
	}
	return "", "", err
}

// IPv6Network makes an internal network of the run with IPv6 on, for a
// container that needs a global IPv6 address of its own, as a hosted
// server has: Asterisk then sees an IPv6 host address. Like the run's
// network it has no route out, and the run removes it at the end. It
// returns the network's name and its IPv4 range, for fixed addresses
// there (FixedIP).
func (s *Sandbox) IPv6Network(ctx context.Context, role string) (string, string, error) {
	name := s.Name(role)
	labels := map[string]string{LabelRun: s.Run}
	var err error
	for range 5 {
		b := make([]byte, 5)
		if _, err = rand.Read(b); err != nil {
			return "", "", err
		}
		subnet6 := fmt.Sprintf("fd%02x:%02x%02x:%02x%02x::/64", b[0], b[1], b[2], b[3], b[4])
		// Docker picks the IPv4 range; made again with it, the network
		// gives fixed IPv4 addresses (createNetwork)
		if _, err = s.Docker.CreateIPv6Network(ctx, name, "", subnet6, labels); err != nil {
			continue
		}
		n, ierr := s.Docker.InspectNetwork(ctx, name)
		if rerr := s.Docker.RemoveNetwork(ctx, name); rerr != nil {
			return "", "", rerr
		}
		if ierr != nil {
			return "", "", ierr
		}
		subnet4 := ""
		for _, c := range n.IPAM.Config {
			if !strings.Contains(c.Subnet, ":") {
				subnet4 = c.Subnet
			}
		}
		if subnet4 == "" {
			return "", "", fmt.Errorf("sandbox: network %s has no IPv4 range", name)
		}
		if _, err = s.Docker.CreateIPv6Network(ctx, name, subnet4, subnet6, labels); err != nil {
			continue
		}
		n, err = s.Docker.InspectNetwork(ctx, name)
		if err != nil {
			return "", "", err
		}
		if !n.Internal {
			_ = s.Docker.RemoveNetwork(ctx, name)
			return "", "", fmt.Errorf("sandbox: network %s is not internal", name)
		}
		s.Docker.AllowNetwork(name)
		return name, subnet4, nil
	}
	return "", "", err
}

// FixedIP returns the n-th address from the top of a range, as NewIP does
// on the run's network, for a container on another network of the run.
func FixedIP(cidr string, n int) (string, error) { return fixedIP(cidr, n) }

// Subnet returns the network's address range in CIDR form.
func (s *Sandbox) Subnet(ctx context.Context) (string, error) {
	n, err := s.Docker.InspectNetwork(ctx, s.Network)
	if err != nil {
		return "", err
	}
	if len(n.IPAM.Config) == 0 || n.IPAM.Config[0].Subnet == "" {
		return "", fmt.Errorf("sandbox: network %s has no subnet", s.Network)
	}
	return n.IPAM.Config[0].Subnet, nil
}

// NewIP returns an unused address on the network for a container that
// needs it before it starts (AsteriskSpec.IP), such as an Asterisk whose
// configuration names its own address. The addresses count down from the
// top of the range; Docker hands out the others from the bottom.
func (s *Sandbox) NewIP(ctx context.Context) (string, error) {
	cidr, err := s.Subnet(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.fixed++
	n := s.fixed
	s.mu.Unlock()
	return fixedIP(cidr, n)
}

// fixedIP returns the n-th address (from 1) below the broadcast address
// of an IPv4 range, from its upper half only.
func fixedIP(cidr string, n int) (string, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() > 24 {
		return "", fmt.Errorf("sandbox: the network's range is %q, want IPv4 /24 or wider", cidr)
	}
	host := uint32(1)<<(32-prefix.Bits()) - 1
	if n < 1 || uint32(n) > host/2 {
		return "", fmt.Errorf("sandbox: no fixed address left in %s", cidr)
	}
	a := prefix.Masked().Addr().As4()
	v := binary.BigEndian.Uint32(a[:]) | host // the broadcast address
	binary.BigEndian.PutUint32(a[:], v-uint32(n))
	return netip.AddrFrom4(a).String(), nil
}

// ModuleList returns the Asterisk modules of the image, read from its
// share/neopbx/modules.txt.
func (s *Sandbox) ModuleList(ctx context.Context) ([]string, error) {
	if s.home != nil {
		return s.home.ModuleList(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modules != nil {
		return s.modules, nil
	}
	id, err := s.Docker.CreateContainer(ctx, docker.ContainerSpec{
		Name: s.nameLocked("modules"), Image: s.Image, Network: s.Network,
		Labels: map[string]string{LabelRun: s.Run},
	})
	if err != nil {
		return nil, err
	}
	defer s.Docker.RemoveContainer(context.Background(), id)
	data, err := s.Docker.Download(ctx, id, ModulesFile)
	if err != nil {
		return nil, err
	}
	files, err := docker.Untar(data)
	if err != nil {
		return nil, err
	}
	text, ok := files[filepath.Base(ModulesFile)]
	if !ok {
		return nil, fmt.Errorf("sandbox: no %s in the image", ModulesFile)
	}
	var mods []string
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		mods = append(mods, line)
	}
	s.modules = mods
	return mods, nil
}

func (s *Sandbox) nameLocked(role string) string {
	s.seq++
	return fmt.Sprintf("%s%s-%s-%d", Prefix, s.Run, role, s.seq)
}

// ModulesFile is the module list inside the image.
const ModulesFile = "/opt/neopbx/asterisk/share/neopbx/modules.txt"
