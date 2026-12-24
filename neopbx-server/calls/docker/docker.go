// Package docker is a small client of the Docker Engine API, just what the
// call tests need: networks, containers, file uploads, exec and logs.
//
// It talks to the daemon over its Unix socket with plain HTTP, so the call
// tests need no Docker command line and no SDK, also inside a container
// that has only the socket mounted.
package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// DefaultSocket is where the daemon listens when DOCKER_HOST is not set.
const DefaultSocket = "/var/run/docker.sock"

// Client talks to one Docker daemon.
type Client struct {
	socket string
	http   *http.Client
	// only, when set, are the networks containers may join. mu guards it:
	// tests that run in parallel share a client.
	mu   sync.RWMutex
	only []string
	// made are the containers this client made: another one may share their
	// network (ContainerSpec.ShareNetworkOf).
	made map[string]bool
}

// OnlyNetwork returns a client for the same daemon that refuses to make a
// container on any network but the one named, or with no network (which
// would be Docker's default bridge, with a way out). The call test sandbox
// hands its tests only such a client.
func (c *Client) OnlyNetwork(name string) *Client {
	return &Client{socket: c.socket, http: c.http, only: []string{name}}
}

// AllowNetwork lets a client of OnlyNetwork use one more network. The
// sandbox adds its other internal networks this way.
func (c *Client) AllowNetwork(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.only) > 0 {
		c.only = append(c.only, name)
	}
}

// networks names the networks the client may use, for messages.
func (c *Client) networks() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return strings.Join(c.only, ", ")
}

// allowed reports whether a container may join the network.
func (c *Client) allowed(network string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.only) == 0 {
		return true
	}
	for _, n := range c.only {
		if n == network {
			return true
		}
	}
	return false
}

// SocketPath returns the daemon's Unix socket: DOCKER_HOST when it names
// one ("unix:///path"), else DefaultSocket. Other kinds of DOCKER_HOST are
// an error.
func SocketPath() (string, error) {
	h := os.Getenv("DOCKER_HOST")
	if h == "" {
		return DefaultSocket, nil
	}
	p, ok := strings.CutPrefix(h, "unix://")
	if !ok || p == "" {
		return "", fmt.Errorf("docker: DOCKER_HOST %q is not a unix socket; the call tests need one", h)
	}
	return p, nil
}

// New returns a client for the daemon at the Unix socket path.
func New(socket string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
	}
	return &Client{socket: socket, http: &http.Client{Transport: tr}}
}

// Socket returns the socket path the client uses.
func (c *Client) Socket() string { return c.socket }

// Error is an answer of the daemon with a status of 400 or more.
type Error struct {
	Op      string
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("docker: %s: HTTP %d: %s", e.Op, e.Status, e.Message)
}

// IsNotFound reports whether err is a 404 answer of the daemon.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// request sends one request. A JSON body is marshalled from body unless it
// is an io.Reader, which is sent as it is with contentType.
func (c *Client) request(ctx context.Context, op, method, path string, q url.Values, body any, contentType string) (*http.Response, error) {
	u := "http://docker" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case io.Reader:
		rd = b
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, fmt.Errorf("docker: %s: %w", op, err)
		}
		rd = bytes.NewReader(data)
		contentType = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, fmt.Errorf("docker: %s: %w", op, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker: %s: %w", op, err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var m struct {
			Message string `json:"message"`
		}
		msg := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &m) == nil && m.Message != "" {
			msg = m.Message
		}
		return nil, &Error{Op: op, Status: resp.StatusCode, Message: msg}
	}
	return resp, nil
}

// call sends a request and reads a JSON answer into out (when not nil).
func (c *Client) call(ctx context.Context, op, method, path string, q url.Values, body, out any) error {
	resp, err := c.request(ctx, op, method, path, q, body, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("docker: %s: unreadable answer: %w", op, err)
	}
	return nil
}

// Ping checks that the daemon answers.
func (c *Client) Ping(ctx context.Context) error {
	return c.call(ctx, "ping", http.MethodGet, "/_ping", nil, nil, nil)
}

// ImageExists reports whether the daemon has the image.
func (c *Client) ImageExists(ctx context.Context, image string) (bool, error) {
	err := c.call(ctx, "inspect image", http.MethodGet, "/images/"+url.PathEscape(image)+"/json", nil, nil, nil)
	switch {
	case err == nil:
		return true, nil
	case IsNotFound(err):
		return false, nil
	}
	return false, err
}

// Network is what the call tests need to know of a network.
type Network struct {
	ID       string
	Name     string
	Internal bool
	Labels   map[string]string
	IPAM     struct {
		Config []struct {
			Subnet  string
			Gateway string
		}
	}
}

// CreateNetwork makes a bridge network. An internal network has no route
// out of the host: Docker gives it no gateway to other networks. With an
// empty subnet Docker picks the address range; only a network made with a
// subnet gives containers a fixed address (ContainerSpec.IP).
func (c *Client) CreateNetwork(ctx context.Context, name string, internal bool, subnet string, labels map[string]string) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	body := map[string]any{
		"Name":     name,
		"Driver":   "bridge",
		"Internal": internal,
		"Labels":   labels,
	}
	if subnet != "" {
		body["IPAM"] = map[string]any{"Config": []map[string]string{{"Subnet": subnet}}}
	}
	err := c.call(ctx, "create network", http.MethodPost, "/networks/create", nil, body, &out)
	return out.ID, err
}

// CreateIPv6Network makes an internal bridge network with IPv6 on, in the
// IPv6 range subnet6 (a unique local range), and in the IPv4 range
// subnet4, or one Docker picks when it is empty.
func (c *Client) CreateIPv6Network(ctx context.Context, name, subnet4, subnet6 string, labels map[string]string) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	body := map[string]any{
		"Name":       name,
		"Driver":     "bridge",
		"Internal":   true,
		"EnableIPv6": true,
		"Labels":     labels,
		"IPAM":       map[string]any{"Config": []map[string]string{{"Subnet": subnet6}}},
	}
	if subnet4 != "" {
		body["IPAM"] = map[string]any{"Config": []map[string]string{{"Subnet": subnet4}, {"Subnet": subnet6}}}
	}
	err := c.call(ctx, "create network", http.MethodPost, "/networks/create", nil, body, &out)
	return out.ID, err
}

// InspectNetwork returns a network by name or id.
func (c *Client) InspectNetwork(ctx context.Context, name string) (Network, error) {
	var n Network
	err := c.call(ctx, "inspect network", http.MethodGet, "/networks/"+url.PathEscape(name), nil, nil, &n)
	return n, err
}

// RemoveNetwork removes a network. A network that is gone is no error.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	err := c.call(ctx, "remove network", http.MethodDelete, "/networks/"+url.PathEscape(name), nil, nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// Networks lists the networks that carry a label ("key" or "key=value").
func (c *Client) Networks(ctx context.Context, label string) ([]Network, error) {
	f, _ := json.Marshal(map[string][]string{"label": {label}})
	var out []Network
	err := c.call(ctx, "list networks", http.MethodGet, "/networks", url.Values{"filters": {string(f)}}, nil, &out)
	return out, err
}

// ContainerSpec says how to make a container.
type ContainerSpec struct {
	Name       string
	Image      string
	Entrypoint []string
	Cmd        []string
	Env        []string
	User       string
	WorkingDir string
	Labels     map[string]string
	// Network is the one network the container joins.
	Network string
	// IP is the container's fixed IPv4 address on Network, empty to let
	// Docker choose. The network must have been made with a subnet.
	IP string
	// Binds are "host:container[:ro]" mounts.
	Binds    []string
	GroupAdd []string
	// Tmpfs maps a path to its mount options.
	Tmpfs map[string]string
	// Ulimits are the container's resource limits, such as core.
	Ulimits []Ulimit
	// ShareNetworkOf puts the container into the network namespace of
	// another container this client made, by id, instead of on Network: it
	// has that container's addresses and routes.
	ShareNetworkOf string
	// Hostname is the container's host name, and HostIP the address that
	// name leads to first inside it; empty leaves both to Docker.
	Hostname, HostIP string
	// CapAdd are more kernel capabilities, such as NET_ADMIN, and Devices
	// the host's devices the container gets under the same path.
	CapAdd  []string
	Devices []string
	// DNS are the name servers of the container, empty for Docker's choice.
	DNS []string
}

// Ulimit is one resource limit of a container; -1 is unlimited.
type Ulimit struct {
	Name       string
	Soft, Hard int64
}

// CreateContainer makes a container without starting it and returns its id.
func (c *Client) CreateContainer(ctx context.Context, s ContainerSpec) (string, error) {
	mode := s.Network
	if s.ShareNetworkOf != "" {
		c.mu.RLock()
		made := c.made[s.ShareNetworkOf]
		c.mu.RUnlock()
		if !made {
			return "", fmt.Errorf("docker: container %s in the network of %s refused: this client did not make that container", s.Name, s.ShareNetworkOf)
		}
		mode = "container:" + s.ShareNetworkOf
	} else if !c.allowed(s.Network) {
		return "", fmt.Errorf("docker: container %s on network %q refused: this client makes containers only on %s", s.Name, s.Network, c.networks())
	}
	host := map[string]any{
		"NetworkMode": mode,
		"Binds":       s.Binds,
		"GroupAdd":    s.GroupAdd,
		"Tmpfs":       s.Tmpfs,
		"Init":        true,
	}
	if len(s.Ulimits) > 0 {
		host["Ulimits"] = s.Ulimits
	}
	if len(s.DNS) > 0 {
		host["Dns"] = s.DNS
	}
	if s.Hostname != "" && s.HostIP != "" {
		host["ExtraHosts"] = []string{s.Hostname + ":" + s.HostIP}
	}
	if len(s.CapAdd) > 0 {
		host["CapAdd"] = s.CapAdd
	}
	if len(s.Devices) > 0 {
		devices := []map[string]string{}
		for _, d := range s.Devices {
			devices = append(devices, map[string]string{"PathOnHost": d, "PathInContainer": d, "CgroupPermissions": "rwm"})
		}
		host["Devices"] = devices
	}
	body := map[string]any{
		"Image":      s.Image,
		"Env":        s.Env,
		"User":       s.User,
		"Hostname":   s.Hostname,
		"WorkingDir": s.WorkingDir,
		"Labels":     s.Labels,
		"HostConfig": host,
	}
	if s.ShareNetworkOf == "" {
		endpoint := map[string]any{}
		if s.IP != "" {
			endpoint["IPAMConfig"] = map[string]any{"IPv4Address": s.IP}
		}
		body["NetworkingConfig"] = map[string]any{"EndpointsConfig": map[string]any{s.Network: endpoint}}
	}
	if s.Entrypoint != nil {
		body["Entrypoint"] = s.Entrypoint
	}
	if s.Cmd != nil {
		body["Cmd"] = s.Cmd
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.call(ctx, "create container "+s.Name, http.MethodPost, "/containers/create", url.Values{"name": {s.Name}}, body, &out); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.made == nil {
		c.made = map[string]bool{}
	}
	c.made[out.ID] = true
	return out.ID, nil
}

// ConnectNetwork joins a container, running or only created, to another
// network, with a fixed IPv4 address there unless ip is empty. The client
// must be allowed to use the network.
func (c *Client) ConnectNetwork(ctx context.Context, network, container, ip string) error {
	if !c.allowed(network) {
		return fmt.Errorf("docker: joining network %q refused: this client uses only %s", network, c.networks())
	}
	endpoint := map[string]any{}
	if ip != "" {
		endpoint["IPAMConfig"] = map[string]any{"IPv4Address": ip}
	}
	return c.call(ctx, "connect to network", http.MethodPost, "/networks/"+url.PathEscape(network)+"/connect", nil,
		map[string]any{"Container": container, "EndpointConfig": endpoint}, nil)
}

// PauseContainer freezes every process of a container; UnpauseContainer
// lets them run again. A paused container keeps its sockets but answers
// nothing, as a network path that went away.
func (c *Client) PauseContainer(ctx context.Context, id string) error {
	return c.call(ctx, "pause container", http.MethodPost, "/containers/"+url.PathEscape(id)+"/pause", nil, nil, nil)
}

func (c *Client) UnpauseContainer(ctx context.Context, id string) error {
	return c.call(ctx, "unpause container", http.MethodPost, "/containers/"+url.PathEscape(id)+"/unpause", nil, nil, nil)
}

// StartContainer starts a container.
func (c *Client) StartContainer(ctx context.Context, id string) error {
	return c.call(ctx, "start container", http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil, nil)
}

// Container is what the call tests need to know of a container.
type Container struct {
	ID     string `json:"Id"`
	Name   string
	Labels map[string]string
	State  struct {
		Status   string
		Running  bool
		ExitCode int
		// OOMKilled says the kernel's out-of-memory killer ended it,
		// Error is Docker's own word on why it stopped.
		OOMKilled  bool
		Error      string
		StartedAt  string
		FinishedAt string
	}
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress         string
			GlobalIPv6Address string
		}
	}
}

// InspectContainer returns a container by name or id.
func (c *Client) InspectContainer(ctx context.Context, id string) (Container, error) {
	var out Container
	err := c.call(ctx, "inspect container", http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &out)
	return out, err
}

// IP returns the container's address on a network.
func (c *Client) IP(ctx context.Context, id, network string) (string, error) {
	ct, err := c.InspectContainer(ctx, id)
	if err != nil {
		return "", err
	}
	n, ok := ct.NetworkSettings.Networks[network]
	if !ok || n.IPAddress == "" {
		return "", fmt.Errorf("docker: container %s has no address on %s", id, network)
	}
	return n.IPAddress, nil
}

// IPv6 returns the container's IPv6 address on a network.
func (c *Client) IPv6(ctx context.Context, id, network string) (string, error) {
	ct, err := c.InspectContainer(ctx, id)
	if err != nil {
		return "", err
	}
	n, ok := ct.NetworkSettings.Networks[network]
	if !ok || n.GlobalIPv6Address == "" {
		return "", fmt.Errorf("docker: container %s has no IPv6 address on %s", id, network)
	}
	return n.GlobalIPv6Address, nil
}

// ContainerSummary is one row of Containers.
type ContainerSummary struct {
	ID     string `json:"Id"`
	Names  []string
	Labels map[string]string
	State  string
}

// Containers lists every container, running or not, that carries a label
// ("key" or "key=value").
func (c *Client) Containers(ctx context.Context, label string) ([]ContainerSummary, error) {
	f, _ := json.Marshal(map[string][]string{"label": {label}})
	var out []ContainerSummary
	err := c.call(ctx, "list containers", http.MethodGet, "/containers/json",
		url.Values{"all": {"1"}, "filters": {string(f)}}, nil, &out)
	return out, err
}

// KillContainer sends a signal ("KILL", "TERM", ...) to the container's
// main process.
func (c *Client) KillContainer(ctx context.Context, id, signal string) error {
	return c.call(ctx, "kill container", http.MethodPost, "/containers/"+url.PathEscape(id)+"/kill",
		url.Values{"signal": {signal}}, nil, nil)
}

// RemoveContainer removes a container, running or not, with its anonymous
// volumes. A container that is gone is no error.
func (c *Client) RemoveContainer(ctx context.Context, id string) error {
	err := c.call(ctx, "remove container", http.MethodDelete, "/containers/"+url.PathEscape(id),
		url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// WaitContainer waits until the container stops and returns its exit
// status.
func (c *Client) WaitContainer(ctx context.Context, id string) (int, error) {
	var out struct {
		StatusCode int
		Error      *struct{ Message string }
	}
	if err := c.call(ctx, "wait for container", http.MethodPost, "/containers/"+url.PathEscape(id)+"/wait", nil, nil, &out); err != nil {
		return -1, err
	}
	if out.Error != nil && out.Error.Message != "" {
		return out.StatusCode, fmt.Errorf("docker: wait for container: %s", out.Error.Message)
	}
	return out.StatusCode, nil
}

// Upload unpacks a tar archive into the container below dir. It works on
// containers that are created and not started yet, so their files are in
// place before the first process runs.
func (c *Client) Upload(ctx context.Context, id, dir string, tarball []byte) error {
	resp, err := c.request(ctx, "upload to container", http.MethodPut, "/containers/"+url.PathEscape(id)+"/archive",
		url.Values{"path": {dir}}, bytes.NewReader(tarball), "application/x-tar")
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

// Download returns a tar archive of a path in the container. It works on
// containers that are not started.
func (c *Client) Download(ctx context.Context, id, path string) ([]byte, error) {
	resp, err := c.request(ctx, "download from container", http.MethodGet, "/containers/"+url.PathEscape(id)+"/archive",
		url.Values{"path": {path}}, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// Logs returns the container's output so far: stdout and stderr in the
// order they were written. tail limits it to the last lines; 0 means all.
func (c *Client) Logs(ctx context.Context, id string, tail int) (string, error) {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}}
	if tail > 0 {
		q.Set("tail", fmt.Sprint(tail))
	}
	resp, err := c.request(ctx, "container logs", http.MethodGet, "/containers/"+url.PathEscape(id)+"/logs", q, nil, "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	err = Demux(resp.Body, &out, &out)
	return out.String(), err
}

// FollowLogs copies the container's output to stdout and stderr until the
// container stops or ctx ends. It starts at the container's first line.
func (c *Client) FollowLogs(ctx context.Context, id string, stdout, stderr io.Writer) error {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "follow": {"1"}}
	resp, err := c.request(ctx, "follow container logs", http.MethodGet, "/containers/"+url.PathEscape(id)+"/logs", q, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return Demux(resp.Body, stdout, stderr)
}

// Exec runs a command in a running container and returns its output,
// stdout and stderr together, and its exit status.
func (c *Client) Exec(ctx context.Context, id string, cmd ...string) (string, int, error) {
	var created struct {
		ID string `json:"Id"`
	}
	err := c.call(ctx, "create exec", http.MethodPost, "/containers/"+url.PathEscape(id)+"/exec", nil, map[string]any{
		"Cmd":          cmd,
		"AttachStdout": true,
		"AttachStderr": true,
	}, &created)
	if err != nil {
		return "", -1, err
	}
	resp, err := c.request(ctx, "start exec", http.MethodPost, "/exec/"+url.PathEscape(created.ID)+"/start", nil,
		map[string]any{"Detach": false, "Tty": false}, "")
	if err != nil {
		return "", -1, err
	}
	var out bytes.Buffer
	derr := Demux(resp.Body, &out, &out)
	resp.Body.Close()
	if derr != nil {
		return out.String(), -1, derr
	}
	var info struct {
		Running  bool
		ExitCode int
	}
	if err := c.call(ctx, "inspect exec", http.MethodGet, "/exec/"+url.PathEscape(created.ID)+"/json", nil, nil, &info); err != nil {
		return out.String(), -1, err
	}
	return out.String(), info.ExitCode, nil
}

// Demux splits Docker's multiplexed stream (the output of a container
// without a terminal) into stdout and stderr. Each frame has an eight-byte
// header: the stream (1 stdout, 2 stderr), three zero bytes and the
// payload's length as a big-endian uint32.
func Demux(r io.Reader, stdout, stderr io.Writer) error {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("docker: stream header: %w", err)
		}
		n := int64(binary.BigEndian.Uint32(hdr[4:]))
		var w io.Writer
		switch hdr[0] {
		case 0, 1:
			w = stdout
		case 2:
			w = stderr
		default:
			return fmt.Errorf("docker: stream %d is not stdout or stderr", hdr[0])
		}
		if _, err := io.CopyN(w, r, n); err != nil {
			return fmt.Errorf("docker: stream payload: %w", err)
		}
	}
}
