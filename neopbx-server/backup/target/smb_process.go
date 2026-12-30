package target

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cloudsoda/go-smb2"
)

// The SMB client runs in a process of its own: this program again, with
// smbArg. A server that sends something the client's library does not expect
// may end that process, and then this target fails and nothing else does. The
// connection is made here, where the target's networks are checked, and handed
// over. Orders and answers go through the process's standard input and output.

// smbArg starts this program as the SMB client.
const smbArg = "backup-target-smb"

// smbConn is the file descriptor of the connection in that process.
const smbConn = 3

// smbProgram is this program's own file, also after an update replaced it.
var smbProgram = "/proc/self/exe"

// MaybeSMB is the SMB client when this process was started as one, and does
// not return then. Main calls it first.
func MaybeSMB() {
	if len(os.Args) == 2 && os.Args[1] == smbArg {
		os.Exit(smbMain(os.Stdin, os.Stdout))
	}
}

// smbOrder is what the process is told: to sign in first, then an operation
// each, with the parts of a file after a put.
type smbOrder struct {
	Op                                     string
	Address, Share, User, Password, Domain string
	Timeout, Limit                         time.Duration
	Name, To                               string
	Data                                   []byte
	Last                                   bool
}

// smbAnswer is the result of an order, or the parts of a file until Last.
type smbAnswer struct {
	Err     string
	Kind    int
	Entries []smbEntryOut
	Data    []byte
	Last    bool
	// Open, after the sign-in: the files can be read on the way
	Open bool
}

type smbEntryOut struct {
	Name string
	Size int64
	At   time.Time
	File bool
}

// The errors whose kind matters here.
var smbKinds = []error{fs.ErrNotExist, fs.ErrPermission, fs.ErrExist, syscall.ENOSPC, errBroken}

// errBroken is a connection that ended in the middle.
var errBroken = errors.New("the connection to the file server broke")

// smbError is an error of the process with its kind.
type smbError struct {
	text string
	kind error
}

func (e *smbError) Error() string { return e.text }
func (e *smbError) Unwrap() error { return e.kind }

func answerOf(err error) smbAnswer {
	if err == nil {
		return smbAnswer{Last: true}
	}
	err = named(err)
	a := smbAnswer{Err: err.Error(), Last: true}
	for i, k := range smbKinds {
		if errors.Is(err, k) {
			a.Kind = i + 1
		}
	}
	return a
}

func (a smbAnswer) err() error {
	if a.Err == "" {
		return nil
	}
	e := &smbError{text: a.Err}
	if a.Kind > 0 && a.Kind <= len(smbKinds) {
		e.kind = smbKinds[a.Kind-1]
	}
	return e
}

// What a full share answers, STATUS_DISK_FULL and STATUS_QUOTA_EXCEEDED.
const (
	smbDiskFull      = 0xC000007F
	smbQuotaExceeded = 0xC0000044
)

// named says in words what an admin can do something about.
func named(err error) error {
	var said *smb2.ResponseError
	var line *smb2.TransportError
	switch {
	case errors.As(err, &said) && (said.Code == smbDiskFull || said.Code == smbQuotaExceeded):
		return fmt.Errorf("the share is full: %w", syscall.ENOSPC)
	case errors.As(err, &line):
		return fmt.Errorf("%w: %w", errBroken, line.Err)
	}
	return err
}

// part is how much of a file goes at a time.
const part = 1 << 20

// smbMain is the process.
func smbMain(stdin io.Reader, stdout io.Writer) int {
	// The first to go when memory runs out, and never the one that does it
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0)
	debug.SetMemoryLimit(256 << 20)
	debug.SetTraceback("none")
	go endWithParent(os.Getppid())
	file := os.NewFile(smbConn, "connection")
	conn, err := net.FileConn(file)
	file.Close()
	if err != nil {
		return 1
	}
	serveSMB(conn, stdin, stdout)
	return 0
}

// endWithParent ends this process when the server that started it is gone, also
// while it waits for a file server. A signal of the system for that goes by the
// thread that started it, which may end before the server does.
func endWithParent(parent int) {
	for os.Getppid() == parent {
		time.Sleep(time.Second)
	}
	os.Exit(1)
}

// smbLimit is how long the process waits for a file server that says nothing.
// The target gives up before (maxSilence).
var smbLimit = maxSilence + time.Minute

// noAnswer begins the process's last words when it gives up on a server.
const noAnswer = "no answer for "

// smbWork is what the process does, for its own limit.
type smbWork struct {
	limit time.Duration
	// busy: it waits for the file server, not for orders or for who takes a file
	busy atomic.Bool
	// heard is when the server last sent something or the work began
	heard atomic.Int64
}

func (w *smbWork) begin() {
	w.heard.Store(time.Now().UnixNano())
	w.busy.Store(true)
}

// over reports whether the server has been silent for too long.
func (w *smbWork) over(now time.Time) bool {
	return w.busy.Load() && now.Sub(time.Unix(0, w.heard.Load())) > w.limit
}

func (w *smbWork) watch() {
	for !w.over(time.Now()) {
		time.Sleep(min(time.Second, w.limit/10))
	}
	fmt.Fprintf(os.Stderr, "%s%s\n", noAnswer, w.limit)
	os.Exit(1)
}

// serveSMB does what it is told until there are no more orders.
func serveSMB(conn net.Conn, stdin io.Reader, stdout io.Writer) {
	defer conn.Close()
	in, out := gob.NewDecoder(stdin), gob.NewEncoder(stdout)
	var first smbOrder
	if in.Decode(&first) != nil {
		return
	}
	at := &smbWork{limit: first.Limit}
	go at.watch()
	at.begin()
	ctx, cancel := context.WithTimeout(context.Background(), first.Timeout)
	r, err := signIn(ctx, heardConn{conn, &at.heard}, first)
	cancel()
	signedIn := answerOf(err)
	if err == nil {
		signedIn.Open = r.open
	}
	if out.Encode(signedIn) != nil || err != nil {
		return
	}
	for {
		var o smbOrder
		at.busy.Store(false)
		if in.Decode(&o) != nil {
			return
		}
		at.begin()
		a := smbAnswer{Last: true}
		switch o.Op {
		case "info":
			var e entry
			if e, err = r.info(o.Name); err == nil {
				a.Entries = outOf([]entry{e})
			}
		case "list":
			var list []entry
			if list, err = r.list(o.Name); err == nil {
				a.Entries = outOf(list)
			}
		case "mkdir":
			err = r.mkdir(o.Name)
		case "rename":
			err = r.rename(o.Name, o.To)
		case "remove":
			err = r.remove(o.Name)
		case "put":
			if err = putParts(r, o.Name, in, out, at); errors.Is(err, errNoOrders) {
				return
			}
		case "get":
			err = r.get(o.Name, partWriter{out, at})
		default:
			err = errors.New("no such order")
		}
		if err != nil {
			a = answerOf(err)
		}
		if out.Encode(a) != nil {
			return
		}
	}
}

func outOf(list []entry) []smbEntryOut {
	out := make([]smbEntryOut, 0, len(list))
	for _, e := range list {
		out = append(out, smbEntryOut{e.name, e.size, e.at, e.file})
	}
	return out
}

var errNoOrders = errors.New("the program that gave the orders is gone")

// putParts writes a file from the parts that follow, and answers each once it
// is taken. One that is not says with Last that no more are wanted.
func putParts(r *smbRemote, name string, in *gob.Decoder, out *gob.Encoder, at *smbWork) error {
	from, to := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := r.put(name, from)
		from.CloseWithError(errors.Join(err, io.ErrClosedPipe))
		done <- err
	}()
	for {
		var p smbOrder
		at.busy.Store(false)
		err := in.Decode(&p)
		at.begin()
		if err != nil {
			_ = to.CloseWithError(errNoOrders)
			return errNoOrders
		}
		if p.Last {
			if p.Op == "stop" {
				_ = to.CloseWithError(errors.New("stopped"))
			} else {
				_ = to.Close()
			}
			return <-done
		}
		_, err = to.Write(p.Data)
		if out.Encode(smbAnswer{Last: err != nil}) != nil {
			return errNoOrders
		}
	}
}

// partWriter sends a file's parts as answers.
type partWriter struct {
	out *gob.Encoder
	at  *smbWork
}

func (w partWriter) Write(p []byte) (int, error) {
	// Whoever takes the file may be slow
	w.at.busy.Store(false)
	defer w.at.begin()
	for at := 0; at < len(p); at += part {
		if err := w.out.Encode(smbAnswer{Data: p[at:min(len(p), at+part)]}); err != nil {
			return at, err
		}
	}
	return len(p), nil
}

// smbProcess is the process as the target sees it: a remote like the others.
type smbProcess struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	conn net.Conn
	in   io.WriteCloser
	enc  *gob.Encoder
	dec  *gob.Decoder
	said *lastWords
	// ended is closed once the process is
	ended chan struct{}
	once  sync.Once
	// open: the files can be read on the way
	open bool
}

func openSMB(ctx context.Context, s Settings, o Options) (Target, error) {
	pol, err := policy(s, o)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(strings.Trim(s.Host, "[]"), strconv.Itoa(s.Port))
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	conn, err := pol.Dialer(o.Timeout).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	p, g, err := startSMB(conn)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(dctx, func() { p.close() })
	defer stop()
	a, err := p.order(smbOrder{Op: "open", Address: addr, Share: s.Share, User: s.User, Password: s.Password, Domain: s.Domain, Timeout: o.Timeout, Limit: smbLimit})
	if err != nil {
		p.close()
		if dctx.Err() != nil {
			err = dctx.Err()
		}
		return nil, err
	}
	p.open = a.Open
	return openRemote(p, g, strings.Trim(strings.ReplaceAll(s.Folder, `\`, "/"), "/")), nil
}

// startSMB starts the process with a connection that is open already.
func startSMB(conn net.Conn) (*smbProcess, *guard, error) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return nil, nil, errors.New("target: not a TCP connection")
	}
	file, err := tcp.File()
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	p := &smbProcess{cmd: exec.Command(smbProgram, smbArg), said: &lastWords{}, ended: make(chan struct{})}
	p.cmd.ExtraFiles = []*os.File{file}
	p.cmd.Stderr = p.said
	// Nothing of the server's environment, where secrets may be, nor its folder
	p.cmd.Env, p.cmd.Dir = []string{}, "/"
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		return nil, nil, err
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start the SMB client: %w", err)
	}
	g := newGuard(closer(p.close))
	p.enc, p.dec = gob.NewEncoder(p.in), gob.NewDecoder(heardReader{out, g})
	return p, g, nil
}

type closer func() error

func (c closer) Close() error { return c() }

// heardReader notes when the process last said something: it does after each
// part of a file.
type heardReader struct {
	io.Reader
	g *guard
}

func (r heardReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.g.heard.Store(time.Now().UnixNano())
	}
	return n, err
}

// lastWords keeps the first line of what the process says as it breaks down.
type lastWords struct {
	mu   sync.Mutex
	line []byte
}

func (w *lastWords) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.line) < 300 && !bytes.Contains(w.line, []byte("\n")) {
		w.line = append(w.line, p[:min(len(p), 300)]...)
	}
	return len(p), nil
}

func (w *lastWords) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	line, _, _ := strings.Cut(string(w.line), "\n")
	return strings.TrimSpace(line)
}

// close ends the process, and with it the connection. A proper goodbye would
// wait for a server that may not answer.
func (p *smbProcess) close() error {
	p.once.Do(func() {
		_ = p.cmd.Process.Kill()
		_ = p.in.Close()
		go func() {
			_ = p.cmd.Wait()
			close(p.ended)
		}()
	})
	return nil
}

// gone is the error of a process that no longer answers.
func (p *smbProcess) gone() error {
	select {
	case <-time.After(200 * time.Millisecond): // for its last words
	case <-p.ended:
	}
	_ = p.close()
	said := p.said.String()
	if strings.HasPrefix(said, noAnswer) {
		return fmt.Errorf("target: the file server gave %s", said)
	}
	if said != "" {
		return fmt.Errorf("target: the file server sent an answer that does not read (%s)", said)
	}
	return errBroken
}

func (p *smbProcess) send(o smbOrder) error {
	if p.enc.Encode(o) != nil {
		return p.gone()
	}
	return nil
}

func (p *smbProcess) answer() (smbAnswer, error) {
	var a smbAnswer
	if p.dec.Decode(&a) != nil {
		return a, p.gone()
	}
	return a, a.err()
}

func (p *smbProcess) order(o smbOrder) (smbAnswer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.send(o); err != nil {
		return smbAnswer{}, err
	}
	return p.answer()
}

func (p *smbProcess) entries(op, name string) ([]entry, error) {
	a, err := p.order(smbOrder{Op: op, Name: name})
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(a.Entries))
	for _, e := range a.Entries {
		out = append(out, entry{e.Name, e.Size, e.At, e.File})
	}
	return out, nil
}

func (p *smbProcess) openLine() bool { return p.open }

func (p *smbProcess) list(dir string) ([]entry, error) { return p.entries("list", dir) }

func (p *smbProcess) info(name string) (entry, error) {
	list, err := p.entries("info", name)
	if err == nil && len(list) != 1 {
		err = errBroken
	}
	if err != nil {
		return entry{}, err
	}
	return list[0], nil
}

func (p *smbProcess) mkdir(name string) error {
	_, err := p.order(smbOrder{Op: "mkdir", Name: name})
	return err
}

func (p *smbProcess) rename(from, to string) error {
	_, err := p.order(smbOrder{Op: "rename", Name: from, To: to})
	return err
}

func (p *smbProcess) remove(name string) error {
	_, err := p.order(smbOrder{Op: "remove", Name: name})
	return err
}

func (p *smbProcess) put(name string, in io.Reader) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.send(smbOrder{Op: "put", Name: name}); err != nil {
		return err
	}
	buf := make([]byte, part)
	for {
		n, err := io.ReadFull(in, buf)
		enough := false
		if n > 0 {
			if err := p.send(smbOrder{Data: buf[:n]}); err != nil {
				return err
			}
			a, err := p.answer()
			if err != nil {
				return err
			}
			enough = a.Last // it says why at the end
		}
		if err == nil && !enough {
			continue
		}
		last := smbOrder{Last: true}
		if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = nil
		} else {
			last.Op = "stop"
		}
		if e := p.send(last); e != nil {
			return errors.Join(err, e)
		}
		_, e := p.answer()
		return errors.Join(err, e)
	}
}

func (p *smbProcess) get(name string, w io.Writer) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.send(smbOrder{Op: "get", Name: name}); err != nil {
		return err
	}
	var failed error
	for {
		a, err := p.answer()
		if err != nil || a.Last {
			return errors.Join(failed, err)
		}
		if failed != nil {
			continue
		}
		if _, failed = w.Write(a.Data); failed != nil {
			// Nobody takes the rest: it may be long, so the process ends
			_ = p.close()
			return failed
		}
	}
}
