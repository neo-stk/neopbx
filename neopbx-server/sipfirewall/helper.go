package sipfirewall

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The messages, one JSON object a line each way.
const (
	OpHello   = "hello"   // is the helper there, for this instance, and may it change the firewall
	OpApply   = "apply"   // replace the table with these networks and ports
	OpRemove  = "remove"  // remove the table
	OpPresent = "present" // is the table there
)

// Request is a message to the helper.
type Request struct {
	Op       string   `json:"op"`
	Instance string   `json:"instance"`
	Networks []string `json:"networks,omitempty"`
	Ports    []Port   `json:"ports,omitempty"`
}

// Response is the helper's answer. Code says why it failed.
type Response struct {
	OK      bool   `json:"ok"`
	Present bool   `json:"present,omitempty"`
	Code    string `json:"code,omitempty"`
	Error   string `json:"error,omitempty"`
	// Left are the networks of an apply the helper left out: those that
	// hold loopback, the unspecified address or one of the host's own
	// addresses. The others went in.
	Left []string `json:"left,omitempty"`
}

// The codes of a failed request.
const (
	CodeRefused      = "refused"       // the message names something the helper does not do
	CodeNoNFT        = "no_nft"        // nft is not installed where the helper runs
	CodeNoPermission = "no_permission" // the helper may not change the firewall
	CodeFailed       = "failed"        // nft refused the table
)

// Limits of a message.
const (
	MaxNetworks = 100_000
	maxMessage  = 8 << 20
)

// Helper keeps one instance's table. It runs with CAP_NET_ADMIN and serves
// only the server's user.
type Helper struct {
	// Instance names the only table the helper writes (TableName).
	Instance string
	// PeerUID is the only user whose connections it answers.
	PeerUID int
	// AsteriskUID owns the SIP sockets: a port in a message must have one
	// listening with its protocol.
	AsteriskUID int
	// ProcNet is the folder of the kernel's socket tables, /proc/net.
	ProcNet string
	// LocalAddrs are the host's own addresses, which no network in the
	// table may hold; nil reads the host's interfaces.
	LocalAddrs func() ([]netip.Addr, error)
	// Run runs nft with the script on its standard input, List lists the
	// inet tables; nil runs the nft on the path.
	Run  func(ctx context.Context, script string) error
	List func(ctx context.Context) ([]byte, error)
}

func (h *Helper) table() string {
	name, _ := TableName(h.Instance)
	return name
}

func (h *Helper) run(ctx context.Context, script string) error {
	if h.Run != nil {
		return h.Run(ctx, script)
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("nft: %w: %s", err, msg)
	}
	return nil
}

func (h *Helper) present(ctx context.Context) (bool, error) {
	var out []byte
	var err error
	if h.List != nil {
		out, err = h.List(ctx)
	} else {
		out, err = exec.CommandContext(ctx, "nft", "list", "tables", "inet").Output()
	}
	if err != nil {
		return false, fmt.Errorf("nft list tables: %w", err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.TrimSpace(line) == "table inet "+h.table() {
			return true, nil
		}
	}
	return false, nil
}

// Check reports whether the helper can keep its table: nft is there and an
// empty table goes in, which needs CAP_NET_ADMIN. It answers the code.
func (h *Helper) Check(ctx context.Context) (code string, err error) {
	if _, ok := TableName(h.Instance); !ok {
		return CodeRefused, fmt.Errorf("the instance %q is not 1 to 32 lower-case letters and digits", h.Instance)
	}
	if h.Run == nil {
		if _, err := exec.LookPath("nft"); err != nil {
			return CodeNoNFT, err
		}
	}
	if err := h.run(ctx, Script(h.table(), nil, nil)); err != nil {
		if strings.Contains(err.Error(), "Operation not permitted") || strings.Contains(err.Error(), "Permission denied") {
			return CodeNoPermission, err
		}
		return CodeFailed, err
	}
	return "", nil
}

func refused(format string, args ...any) Response {
	return Response{Code: CodeRefused, Error: fmt.Sprintf(format, args...)}
}

// Handle answers one request.
func (h *Helper) Handle(ctx context.Context, req Request) Response {
	if req.Instance != h.Instance {
		return refused("this helper keeps the table of %q, not %q", h.Instance, req.Instance)
	}
	switch req.Op {
	case OpHello:
		if code, err := h.Check(ctx); err != nil {
			return Response{Code: code, Error: err.Error()}
		}
		return Response{OK: true}
	case OpPresent:
		ok, err := h.present(ctx)
		if err != nil {
			return Response{Code: CodeFailed, Error: err.Error()}
		}
		return Response{OK: true, Present: ok}
	case OpRemove:
		if err := h.run(ctx, Script(h.table(), nil, nil)); err != nil {
			return Response{Code: CodeFailed, Error: err.Error()}
		}
		return Response{OK: true}
	case OpApply:
		networks, left, resp := h.networks(req.Networks)
		if !resp.OK {
			return resp
		}
		ports, resp := h.ports(req.Ports)
		if !resp.OK {
			return resp
		}
		if err := h.run(ctx, Script(h.table(), networks, ports)); err != nil {
			return Response{Code: CodeFailed, Error: err.Error()}
		}
		return Response{OK: true, Left: left}
	}
	return refused("unknown request %q", req.Op)
}

// networks reads the message's networks. A network that is not one, or
// that holds loopback, the unspecified address or one of the host's own
// addresses is left out alone, and named in left.
func (h *Helper) networks(in []string) (out []netip.Prefix, left []string, resp Response) {
	if len(in) > MaxNetworks {
		return nil, nil, refused("%d networks, at most %d", len(in), MaxNetworks)
	}
	local := h.LocalAddrs
	if local == nil {
		local = HostAddrs
	}
	own, err := local()
	if err != nil {
		return nil, nil, Response{Code: CodeFailed, Error: "the host's addresses: " + err.Error()}
	}
	out = make([]netip.Prefix, 0, len(in))
next:
	for _, s := range in {
		p, err := netip.ParsePrefix(s)
		if err != nil || p.Addr().Zone() != "" {
			return nil, nil, refused("%q is no network", s)
		}
		if p.Addr().Is4In6() {
			return nil, nil, refused("%q is an IPv4 network written as IPv6", s)
		}
		p = p.Masked()
		if NeverBlocked(p) {
			left = append(left, p.String())
			continue
		}
		for _, a := range own {
			if p.Contains(a) {
				left = append(left, p.String())
				continue next
			}
		}
		out = append(out, p)
	}
	return out, left, Response{OK: true}
}

// ports reads the message's ports. Each must be one Asterisk listens on
// with its protocol: the helper drops nothing to any other service.
func (h *Helper) ports(in []Port) ([]Port, Response) {
	listening, err := h.listening()
	if err != nil {
		return nil, Response{Code: CodeFailed, Error: err.Error()}
	}
	for _, p := range in {
		if !p.Valid() {
			return nil, refused("%q is no SIP port", p.String())
		}
		if !listening[p] {
			return nil, refused("Asterisk does not listen on %s", p)
		}
	}
	return in, Response{OK: true}
}

// listening are the ports Asterisk's user has a socket on: UDP sockets
// bound, TCP sockets listening.
func (h *Helper) listening() (map[Port]bool, error) {
	out := map[Port]bool{}
	for _, f := range []struct{ file, proto, state string }{
		{"udp", "udp", "07"}, {"udp6", "udp", "07"}, {"tcp", "tcp", "0A"}, {"tcp6", "tcp", "0A"},
	} {
		raw, err := os.ReadFile(filepath.Join(h.ProcNet, f.file))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if i == 0 || len(fields) < 8 || fields[3] != f.state {
				continue
			}
			_, portHex, ok := strings.Cut(fields[1], ":")
			port, err := strconv.ParseUint(portHex, 16, 16)
			uid, uerr := strconv.Atoi(fields[7])
			if !ok || err != nil || uerr != nil || uid != h.AsteriskUID {
				continue
			}
			out[Port{Proto: f.proto, Port: int(port)}] = true
		}
	}
	return out, nil
}

// HostAddrs are the addresses of the host's network interfaces, which the
// helper never blocks.
func HostAddrs() ([]netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out, nil
}

// Serve answers on the listener until ctx ends, then removes the table: a
// helper that stops leaves no block in the firewall.
func (h *Helper) Serve(ctx context.Context, ln *net.UnixListener) error {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				clear, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				return h.run(clear, Script(h.table(), nil, nil))
			}
			return err
		}
		go h.conn(ctx, c)
	}
}

// conn answers one connection: one request, one answer, from the server's
// user only.
func (h *Helper) conn(ctx context.Context, c *net.UnixConn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
	uid, err := peerUID(c)
	if err != nil || uid != h.PeerUID {
		_ = json.NewEncoder(c).Encode(refused("only the server's user may use this socket"))
		return
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), maxMessage)
	var req Request
	resp := refused("the message is not one request of at most %d bytes", maxMessage)
	if sc.Scan() {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		// One request a line: anything after it refuses the line
		if dec.Decode(&req) == nil && !dec.More() {
			resp = h.Handle(ctx, req)
		}
	}
	_ = json.NewEncoder(c).Encode(resp)
}

func peerUID(c *net.UnixConn) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return -1, err
	}
	uid := -1
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if err != nil {
			cerr = err
			return
		}
		uid = int(cred.Uid)
	}); err != nil {
		return -1, err
	}
	return uid, cerr
}

// Client is the server's side of the socket.
type Client struct {
	Socket   string
	Instance string
}

// Error is a request the helper turned down, with its code.
type Error struct {
	Code, Message string
}

func (e *Error) Error() string { return e.Message }

func (c Client) do(ctx context.Context, req Request) (Response, error) {
	req.Instance = c.Instance
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	}
	// The helper may refuse and close before it reads the request: its
	// answer still says why, so it counts over a failed write
	werr := json.NewEncoder(conn).Encode(req)
	var resp Response
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil {
		if werr != nil {
			return Response{}, werr
		}
		return Response{}, fmt.Errorf("the firewall helper's answer: %w", err)
	}
	if !resp.OK {
		return resp, &Error{Code: resp.Code, Message: resp.Error}
	}
	return resp, nil
}

// Hello asks whether the helper is there and may keep the table.
func (c Client) Hello(ctx context.Context) error {
	_, err := c.do(ctx, Request{Op: OpHello})
	return err
}

// Apply replaces the table. It answers the networks the helper left out:
// those that hold loopback, the unspecified address or one of the host's
// own addresses.
func (c Client) Apply(ctx context.Context, networks []netip.Prefix, ports []Port) ([]netip.Prefix, error) {
	ns := make([]string, len(networks))
	for i, n := range networks {
		ns[i] = n.String()
	}
	resp, err := c.do(ctx, Request{Op: OpApply, Networks: ns, Ports: ports})
	if err != nil {
		return nil, err
	}
	var left []netip.Prefix
	for _, s := range resp.Left {
		if p, err := netip.ParsePrefix(s); err == nil {
			left = append(left, p)
		}
	}
	return left, nil
}

// Clear removes the table.
func (c Client) Clear(ctx context.Context) error {
	_, err := c.do(ctx, Request{Op: OpRemove})
	return err
}

// Present reports whether the table is there.
func (c Client) Present(ctx context.Context) (bool, error) {
	resp, err := c.do(ctx, Request{Op: OpPresent})
	return resp.Present, err
}
