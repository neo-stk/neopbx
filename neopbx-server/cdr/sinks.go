package cdr

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// The reasons a target does not take records, for the console's texts and
// Admin home.
const (
	ErrFolder  = "folder_failed"  // the folder or file cannot be written
	ErrConnect = "connect_failed" // nothing answers at the address
	ErrTLS     = "tls_failed"     // the certificate or the handshake is refused
	ErrPlain   = "plain_refused"  // the address is another machine, without TLS
	// ErrRefused: a cloud's metadata service, a link-local or a multicast
	// address, where no records go.
	ErrRefused = "address_refused"
	ErrWrite   = "write_failed" // the connection broke or stalled
)

// targetError is a target that did not take a record. Neither it nor the
// log names a phone number or a record.
type targetError struct {
	code string
	err  error
}

func (e *targetError) Error() string { return "cdr: " + e.code + ": " + e.err.Error() }
func (e *targetError) Unwrap() error { return e.err }

// sink takes records. It is used by one goroutine.
type sink interface {
	write(ctx context.Context, c calling.Call, line []byte) error
	close()
}

func openSink(ctx context.Context, dir string, s Settings) (sink, error) {
	if s.Mode == ModeSocket {
		return dial(ctx, s)
	}
	f, err := openFolder(dir, s)
	if err != nil {
		return nil, &targetError{ErrFolder, err}
	}
	return f, nil
}

// maxFiles is the most files the folder holds, so a file per call cannot
// use up the disk's file entries either.
const maxFiles = 100_000

// folder writes files into the server's own folder for call records.
// Every access goes through an os.Root, so neither a name nor a link
// somebody put there leads out of the folder.
type folder struct {
	root *os.Root
	s    Settings
	// maxFile and maxTotal in bytes.
	maxFile, maxTotal int64
	// current is the open file of ModeFile, size what it holds.
	current *os.File
	size    int64
	// first and last are when the calls in current started.
	first, last time.Time
	// total and count are what the folder holds as far as is known; prune
	// counts again before it deletes, since programs that fetch the files
	// remove them too.
	total int64
	count int
	now   func() time.Time
}

func openFolder(dir string, s Settings) (*folder, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f := &folder{root: root, s: s, maxFile: int64(s.MaxFileMB) << 20, maxTotal: int64(s.MaxTotalMB) << 20, now: time.Now}
	if _, err := f.list(); err != nil {
		root.Close()
		return nil, err
	}
	return f, nil
}

func (f *folder) ext() string {
	if f.s.Format == FormatJSON {
		return ".jsonl"
	}
	return ".csv"
}

// list reads the record files, oldest first, and counts them.
func (f *folder) list() ([]fs.FileInfo, error) {
	d, err := f.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var out []fs.FileInfo
	f.total, f.count = 0, 0
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if !e.Type().IsRegular() || (ext != ".csv" && ext != ".jsonl" && ext != ".part") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // fetched and removed meanwhile
		}
		f.total += info.Size()
		f.count++
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ModTime().Equal(out[j].ModTime()) {
			return out[i].ModTime().Before(out[j].ModTime())
		}
		return out[i].Name() < out[j].Name()
	})
	return out, nil
}

// maxSpan is the longest time between the starts of two calls in one file.
// Files go by age as a whole (expireFiles), so it is also the longest an
// old record waits for a newer one beside it.
const maxSpan = 24 * time.Hour

var (
	reOwnFile     = regexp.MustCompile(`^([0-9]{8}-[0-9]{6})-`)
	reRotatedFile = regexp.MustCompile(`-([0-9]{8}-[0-9]{6})(-[0-9]+)?$`)
)

// youngest is when the last call in a file started, or a later time: a
// finished file has it in its name, one that is still written to, or was
// left behind under an old name, was last changed after it.
func youngest(info fs.FileInfo) time.Time {
	base := strings.TrimSuffix(info.Name(), filepath.Ext(info.Name()))
	var at time.Time
	for _, re := range []*regexp.Regexp{reOwnFile, reRotatedFile} {
		if m := re.FindStringSubmatch(base); m != nil {
			// The name has whole seconds
			if t, err := time.Parse(stampLayout, m[1]); err == nil && t.Add(time.Second).After(at) {
				at = t.Add(time.Second)
			}
		}
	}
	if at.IsZero() {
		return info.ModTime()
	}
	return at
}

// expireFiles deletes the files whose calls all started before the given
// time. A file with one that did not stays as it is: a program that
// fetches the files would take a rewritten one for new and bill its calls
// again. open is the file still written to, "" for none: finishBefore
// knows its calls, and its modification time may have been set from
// outside.
func expireFiles(dir string, before time.Time, open string) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := (&folder{root: root}).list()
	if err != nil {
		return err
	}
	var failed error
	for _, info := range files {
		if info.Name() != open && youngest(info).Before(before) {
			if err := root.Remove(info.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = err
			}
		}
	}
	return failed
}

// prune makes room for n more bytes: the oldest files go until the rest
// fits. The file being written stays.
func (f *folder) prune(n int64) error {
	if f.total+n <= f.maxTotal && f.count < maxFiles {
		return nil
	}
	files, err := f.list()
	if err != nil {
		return err
	}
	for _, info := range files {
		if f.total+n <= f.maxTotal && f.count < maxFiles {
			return nil
		}
		if f.current != nil && info.Name() == f.name() {
			continue
		}
		if err := f.root.Remove(info.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		f.total -= info.Size()
		f.count--
	}
	return nil
}

func (f *folder) name() string { return f.s.FileName + f.ext() }

func (f *folder) write(_ context.Context, c calling.Call, line []byte) error {
	var err error
	if f.s.Mode == ModeFilePerCall {
		err = f.writeOwn(c, line)
	} else {
		err = f.append(c, line)
	}
	if err != nil {
		return &targetError{ErrFolder, err}
	}
	return nil
}

// writeOwn writes a call's own file under a name with the ending .part
// first, so a program that fetches the files never sees half a one.
func (f *folder) writeOwn(c calling.Call, line []byte) error {
	body := append(header(f.s), line...)
	if err := f.prune(int64(len(body))); err != nil {
		return err
	}
	name := fileStamp(c.StartedAt.Time) + "-" + safeID(c.ID)
	if err := f.root.WriteFile(name+".part", body, 0o640); err != nil {
		_ = f.root.Remove(name + ".part")
		return err
	}
	if err := f.root.Rename(name+".part", name+f.ext()); err != nil {
		return err
	}
	f.total += int64(len(body))
	f.count++
	return nil
}

// safeID is a call's id as part of a file name.
func safeID(id string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id)
}

// append adds a call's line to the file, which is finished first when the
// line does not fit any more or its call is a day from another in it.
func (f *folder) append(c calling.Call, line []byte) error {
	f.checkFile()
	if f.current == nil {
		if err := f.openFile(); err != nil {
			return err
		}
	}
	start := c.StartedAt.Time
	if start.IsZero() {
		start = f.now()
	}
	if f.size > 0 && (f.size+int64(len(line)) > f.maxFile || start.Sub(f.first) > maxSpan || f.last.Sub(start) > maxSpan) {
		f.closeFile()
		if err := f.finish(f.last); err != nil {
			return err
		}
		if err := f.openFile(); err != nil {
			return err
		}
	}
	if f.size == 0 {
		line = append(header(f.s), line...)
	}
	if err := f.prune(int64(len(line))); err != nil {
		return err
	}
	n, err := f.current.Write(line)
	if err != nil {
		// Half a line would spoil the next one
		_ = f.current.Truncate(f.size)
		f.closeFile()
		return err
	}
	if f.size == 0 || start.Before(f.first) {
		f.first = start
	}
	if f.size == 0 || start.After(f.last) {
		f.last = start
	}
	f.size += int64(n)
	f.total += int64(n)
	return nil
}

// checkFile lets go of a file that was moved or deleted from outside: the
// next record begins a new one.
func (f *folder) checkFile() {
	if f.current == nil {
		return
	}
	if info, err := f.root.Stat(f.name()); err != nil || info.Size() != f.size {
		f.closeFile()
	}
}

// finishBefore finishes the file when its calls all started before the
// given time.
func (f *folder) finishBefore(before time.Time) error {
	f.checkFile()
	if f.current == nil || f.size == 0 || !f.last.Before(before) {
		return nil
	}
	f.closeFile()
	return f.finish(f.last)
}

// finish renames the file to its final name, with the time its last call
// started.
func (f *folder) finish(last time.Time) error {
	stamp := f.s.FileName + "-" + fileStamp(last)
	name := stamp + f.ext()
	for i := 2; ; i++ {
		if _, err := f.root.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = stamp + "-" + strconv.Itoa(i) + f.ext()
	}
	return f.root.Rename(f.name(), name)
}

// openFile opens the file for the next record. One from before (a server
// start, other settings) is finished first: which calls it holds is not
// known any more, and its first line may name other fields.
func (f *folder) openFile() error {
	if info, err := f.root.Lstat(f.name()); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		if err := f.finish(info.ModTime()); err != nil {
			return err
		}
	}
	file, err := f.root.OpenFile(f.name(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return errors.New("the file is no regular file")
	}
	if info.Size() == 0 {
		f.count++
	}
	f.current, f.size = file, info.Size()
	return nil
}

func (f *folder) closeFile() {
	if f.current != nil {
		f.current.Close()
		f.current = nil
	}
}

func (f *folder) close() {
	f.closeFile()
	f.root.Close()
}

// How long the socket waits for the connection and for a record to go out.
const (
	dialTimeout  = 5 * time.Second
	writeTimeout = 10 * time.Second
)

// socket sends each record as a line over one connection, which stays
// open. What the other side sends is thrown away; that it closed the
// connection is noticed before the next record.
type socket struct {
	conn net.Conn
	gone atomic.Bool
}

// reach is where records may go: a billing program often is in the office or on
// this server.
var reach = ssrfguard.Policy{Allowed: ssrfguard.OwnNetworks()}

// resolver replaces the system's in tests.
var resolver *net.Resolver

func dial(ctx context.Context, s Settings) (*socket, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	// The dialer checks each address a name leads to, with each connection
	d := reach.Dialer(dialTimeout)
	d.Resolver = resolver
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if errors.Is(err, ssrfguard.ErrBlocked) {
		return nil, &targetError{ErrRefused, err}
	}
	if err != nil {
		return nil, &targetError{ErrConnect, err}
	}
	if s.TLS {
		cfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
		if s.CACertificate != "" {
			cfg.RootCAs = x509.NewCertPool()
			cfg.RootCAs.AppendCertsFromPEM([]byte(s.CACertificate))
		}
		t := tls.Client(conn, cfg)
		if err := t.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, &targetError{ErrTLS, err}
		}
		conn = t
	} else if a, ok := conn.RemoteAddr().(*net.TCPAddr); !s.AllowPlain && (!ok || !a.IP.IsLoopback()) {
		// "localhost" may name another machine in a hosts file
		conn.Close()
		return nil, &targetError{ErrPlain, errors.New("the address is not this server")}
	}
	k := &socket{conn: conn}
	go func() {
		_, _ = io.Copy(io.Discard, conn)
		k.gone.Store(true)
	}()
	return k, nil
}

func (k *socket) write(_ context.Context, _ calling.Call, line []byte) error {
	if k.gone.Load() {
		return &targetError{ErrWrite, errors.New("the other side closed the connection")}
	}
	_ = k.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := k.conn.Write(line); err != nil {
		return &targetError{ErrWrite, err}
	}
	return nil
}

func (k *socket) close() { k.conn.Close() }
