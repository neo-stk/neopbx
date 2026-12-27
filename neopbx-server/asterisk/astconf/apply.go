package astconf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Reloader asks the running Asterisk to reload one module. The port to
// Asterisk implements it (over ARI: PUT /asterisk/modules/{name}).
type Reloader interface {
	ReloadModule(ctx context.Context, name string) error
}

// ErrReloadHeld is what a Reloader returns for a module whose reload it
// holds back on purpose, such as res_pjsip.so while calls are up (decision
// P154). Apply keeps the module owed, as after a failed reload, but does
// not count it as an error.
var ErrReloadHeld = errors.New("astconf: reload held back")

// owner says what applies a changed file: a module reload, or only a
// restart of Asterisk.
type owner struct {
	module  string
	restart bool
}

// fileOwners maps each file Render writes to the Asterisk module that reads
// it. Core parts of Asterisk ("http", "logger", "cdr", "cel") reload under
// their own names.
var fileOwners = map[string]owner{
	FileAsterisk:       {restart: true},
	FileModules:        {restart: true},
	FileLogger:         {module: "logger"},
	FilePJSIP:          {module: "res_pjsip.so"},
	FilePJSIPTransport: {module: "res_pjsip.so"},
	FilePJSIPDevices:   {module: "res_pjsip.so"},
	FilePJSIPTrunks:    {module: "res_pjsip.so"},
	FileRTP:            {module: "res_rtp_asterisk.so"},
	FileHTTP:           {module: "http"},
	FileARI:            {module: "res_ari.so"},
	FileExtensions:     {module: "pbx_config.so"},
	FileMusicOnHold:    {module: "res_musiconhold.so"},
	FileCDR:            {module: "cdr"},
	FileCEL:            {module: "cel"},
	FileIndications:    {module: "indications"},
	FilePJSIPACL:       {module: "res_pjsip.so"},
	FileManager:        {module: "manager"},
	FileLimits:         {module: ModuleLimits},
	FileNames:          {module: ModuleNames},
}

// The static files change only with a new NeoPBX version, which restarts
// Asterisk anyway.
func init() {
	for name := range staticFiles {
		fileOwners[name] = owner{restart: true}
	}
}

// startOnly lists options in files that reload which Asterisk still reads
// only when it starts, by file and section. A change of one owes a restart
// for its file, besides the reload (#126): Asterisk sorts its endpoint
// identifiers when their modules load, not when res_pjsip reloads.
var startOnly = map[string]map[string][]string{
	FilePJSIP: {"global": {"endpoint_identifier_order"}},
}

// startOnlyCheck lists files whose change a reload takes only in part,
// with the function that says whether a change between the old and the new
// content needs a restart.
var startOnlyCheck = map[string]func(old, data []byte) bool{
	FilePJSIPTransport: transportsNeedRestart,
}

// reloadsOnTransport are the options of a transport a reload changes while
// the transport runs: what it names to whom.
var reloadsOnTransport = []string{"external_media_address", "external_signaling_address", "local_net"}

// transportsNeedRestart reports whether a transport of the old
// pjsip_transports.conf changed in more than reloadsOnTransport, or is gone
// from the new one. A reload of
// res_pjsip.so starts a transport new in the file. It keeps the options of
// one that runs until Asterisk restarts ("not fully reloadable, not
// reloading: protocol, bind, TLS (everything but certificate and private
// key if filename is unchanged), TCP, ToS, or CoS options"), and one gone
// from the file leaves "pjsip show transports" but keeps listening, the
// TLS one with its old certificate. A new certificate under the same file
// name changes pjsip.conf, not this file, and the reload reads it again
// (#2587; TestRealAsteriskMovesTLSDevicesOnceItHasTheListener shows each
// on the Asterisk image).
func transportsNeedRestart(old, data []byte) bool {
	before, after := confSections(old), confSections(data)
	for _, sections := range []map[string]map[string][]string{before, after} {
		for _, opts := range sections {
			for _, o := range reloadsOnTransport {
				delete(opts, o)
			}
		}
	}
	for name, was := range before {
		if now, ok := after[name]; !ok || fmt.Sprint(was) != fmt.Sprint(now) {
			return true
		}
	}
	return false
}

// TransportBind is a transport of pjsip_transports.conf: its protocol and
// the address it binds.
type TransportBind struct{ Protocol, Bind string }

// TransportBinds reads the transports of a pjsip_transports.conf by name.
func TransportBinds(data []byte) map[string]TransportBind {
	out := map[string]TransportBind{}
	for name, opts := range confSections(data) {
		if len(opts["type"]) == 0 || opts["type"][0] != "transport" {
			continue
		}
		var t TransportBind
		if v := opts["protocol"]; len(v) > 0 {
			t.Protocol = v[len(v)-1]
		}
		if v := opts["bind"]; len(v) > 0 {
			t.Bind = v[len(v)-1]
		}
		out[name] = t
	}
	return out
}

// confSections returns each section of a file in Asterisk's configuration
// format with its options' values, in order.
func confSections(data []byte) map[string]map[string][]string {
	out := map[string]map[string][]string{}
	var cur map[string][]string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexByte(line, ';'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if strings.HasPrefix(line, "[") {
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "["), "]")
			cur = out[name]
			if cur == nil {
				cur = map[string][]string{}
				out[name] = cur
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || cur == nil {
			continue
		}
		k = strings.TrimSpace(strings.TrimSuffix(k, ">"))
		cur[k] = append(cur[k], strings.TrimSpace(strings.TrimPrefix(v, ">")))
	}
	return out
}

// startOnlyChanged reports whether an option of startOnly differs between
// the old and the new content of a file, or startOnlyCheck says the change
// needs a restart. A file that did not exist counts as having no options.
func startOnlyChanged(name string, old, data []byte) bool {
	if check, ok := startOnlyCheck[name]; ok && check(old, data) {
		return true
	}
	sections, ok := startOnly[name]
	if !ok {
		return false
	}
	for section, keys := range sections {
		for _, key := range keys {
			if fmt.Sprint(confValues(old, section, key)) != fmt.Sprint(confValues(data, section, key)) {
				return true
			}
		}
	}
	return false
}

// changeNeedsRestart reports whether a file's new content takes effect only
// after a restart of Asterisk. The modules for locations load while it runs
// (LocationModules; package pbx loads them before res_pjsip.so reloads), and
// one a line needs no longer may stay until the next start.
func changeNeedsRestart(name string, old, data []byte) bool {
	if name == FileModules && old != nil && fmt.Sprint(otherModules(old)) == fmt.Sprint(otherModules(data)) {
		return false
	}
	return fileOwners[name].restart || startOnlyChanged(name, old, data)
}

// otherModules are the lines of a modules.conf but those of LocationModules.
func otherModules(data []byte) []string {
	return slices.DeleteFunc(strings.Split(string(data), "\n"), func(l string) bool {
		m, ok := strings.CutPrefix(strings.TrimSpace(l), "load = ")
		return ok && slices.Contains(LocationModules, strings.TrimSuffix(m, ".so"))
	})
}

// confValues returns the values of key in section of a file in Asterisk's
// configuration format, in order.
func confValues(data []byte, section, key string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexByte(line, ';'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if strings.HasPrefix(line, "[") {
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "["), "]")
			in = name == section
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(strings.TrimSuffix(k, ">")) == key {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(v, ">")))
		}
	}
	return out
}

// canOweRestart reports whether a file can be in Pending.RestartFiles: a
// file read only at start, or one with options that are.
func canOweRestart(file string) bool {
	if NeedsRestart(file) {
		return true
	}
	if _, ok := startOnlyCheck[file]; ok {
		return true
	}
	_, ok := startOnly[file]
	return ok
}

// NeedsRestart reports whether Asterisk reads the file only when it
// starts, so that a change to it takes effect only after a restart.
func NeedsRestart(file string) bool {
	o, ok := fileOwners[file]
	return ok && o.restart
}

// reloadOrder is the order modules reload in: logging and the HTTP server
// first, then what calls use, the dialplan last so it never points at an
// endpoint that is not there yet.
var reloadOrder = []string{
	"logger", "cdr", "cel", "indications", "http", "manager", "res_ari.so", "res_rtp_asterisk.so",
	"res_musiconhold.so", ModuleLimits, ModuleNames, "res_pjsip.so", "pbx_config.so",
}

// ReloadOrder returns the modules in the order Apply reloads them in.
// Names Apply does not reload come last, sorted.
func ReloadOrder(modules []string) []string {
	want := map[string]bool{}
	for _, m := range modules {
		want[m] = true
	}
	out := make([]string, 0, len(want))
	for _, m := range reloadOrder {
		if want[m] {
			out = append(out, m)
			delete(want, m)
		}
	}
	rest := make([]string, 0, len(want))
	for m := range want {
		rest = append(rest, m)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// FilePerm is the mode of every file Apply writes. The files hold passwords:
// Asterisk reads them through its group, nobody else may.
const FilePerm fs.FileMode = 0o640

// Change is one file that differs from what is on disk.
type Change struct {
	File string `json:"file"`
	// Kind is "added" for a file that is not on disk yet, else "changed".
	Kind string `json:"kind"`
}

// Result says what Apply changed, or would change in a dry run. It names
// files only, never their content, so it can be logged and shown.
type Result struct {
	Changes []Change `json:"changes"`
	// Reloaded lists the modules reloaded, in order, for files that changed
	// now or reloads an earlier Apply still owed: in a dry run or with a nil
	// Reloader, the ones that would be.
	Reloaded []string `json:"reloaded"`
	// RestartNeeded is true when a file read only when Asterisk starts
	// changed, now or in an earlier Apply, and Asterisk has not started
	// since (see AsteriskStarted). The files are written; the caller
	// restarts Asterisk when it suits.
	RestartNeeded bool `json:"restart_needed"`
	// RestartFiles are the files that need the restart.
	RestartFiles []string `json:"restart_files"`
	// Pending lists the modules whose reload failed or did not run. They
	// stay in PendingFile, and the next Apply reloads them.
	Pending []string `json:"pending"`
	// CustomCreated is true when the custom/ folder was missing and was
	// created with its README.
	CustomCreated bool `json:"custom_created"`
	DryRun        bool `json:"dry_run"`
}

// Options change how Apply works.
type Options struct {
	// DryRun compares and plans but writes and reloads nothing.
	DryRun bool
	Reload []string
}

// fileSystem is the part of the OS Apply uses. Tests swap it to make single
// steps fail.
type fileSystem interface {
	ReadFile(name string) ([]byte, error)
	WriteFileSync(name string, data []byte, perm fs.FileMode) error
	Rename(from, to string) error
	Remove(name string) error
	SyncDir(dir string) error
	Mkdir(name string, perm fs.FileMode) error
	Stat(name string) (fs.FileInfo, error)
	Glob(pattern string) ([]string, error)
}

type osFS struct{}

func (osFS) ReadFile(name string) ([]byte, error)      { return os.ReadFile(name) }
func (osFS) Rename(from, to string) error              { return os.Rename(from, to) }
func (osFS) Remove(name string) error                  { return os.Remove(name) }
func (osFS) Mkdir(name string, perm fs.FileMode) error { return os.Mkdir(name, perm) }
func (osFS) Stat(name string) (fs.FileInfo, error)     { return os.Stat(name) }
func (osFS) Glob(pattern string) ([]string, error)     { return filepath.Glob(pattern) }

// WriteFileSync creates a new file with exactly perm (no umask), writes it
// and flushes it to disk before closing.
func (osFS) WriteFileSync(name string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (osFS) SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// tmpSuffix marks the files Apply writes before it renames them into place.
// Asterisk never reads them: no include names them.
const tmpSuffix = ".neopbx-tmp"

// Apply brings the files in dir to the rendered set and reloads what
// changed.
//
// It compares each file with the one on disk, writes the changed ones next
// to their targets and flushes them, then renames them into place. When a
// write fails nothing has been renamed and the old set stays as it was; when
// a rename fails, the files already replaced get their old content back.
// Only after every file is in place are the modules that read them
// reloaded, each once, in a fixed order. A file read only at start sets
// RestartNeeded instead.
//
// What Apply owes Asterisk survives a failure and a restart of the server:
// before the files are renamed into place, Apply records the reloads and
// the restart it owes in PendingFile next to them, and it removes each
// reload from there only once it succeeded. A later Apply reloads what is
// still owed even when no file changed, and reports a restart owed until
// AsteriskStarted says Asterisk started after the files were written.
//
// With a nil Reloader, as before Asterisk's first start, nothing reloads and
// nothing is owed: Asterisk reads every file when it starts. Reloaded still
// lists what a running Asterisk would reload. When the Reloader is also an
// EndpointLister, Apply checks after reloading res_pjsip.so that Asterisk
// runs exactly the device and trunk endpoints of the files.
//
// Apply refuses to go on when a file in dir/custom/ defines a section with
// a name NeoPBX writes into the same configuration, and names the file.
// It never touches dir/custom/ except to create it, with a README, when it
// is missing. Two Apply calls on one folder must not run at once; the
// server runs them one after the other.
func Apply(ctx context.Context, dir string, files Files, r Reloader, opts Options) (Result, error) {
	return applyWith(ctx, osFS{}, dir, files, r, opts)
}

// Plan reports what Apply would change and reload, without writing or
// reloading. Reloads and a restart an earlier Apply still owes count.
func Plan(dir string, files Files) (Result, error) {
	return applyWith(context.Background(), osFS{}, dir, files, nil, Options{DryRun: true})
}

func applyWith(ctx context.Context, fsys fileSystem, dir string, files Files, r Reloader, opts Options) (Result, error) {
	res := Result{DryRun: opts.DryRun, Changes: []Change{}, Reloaded: []string{}, RestartFiles: []string{}, Pending: []string{}}
	for _, name := range files.Names() {
		if _, ok := fileOwners[name]; !ok {
			return res, fmt.Errorf("astconf: %s is not a file NeoPBX writes", name)
		}
	}
	if fi, err := fsys.Stat(dir); err != nil {
		return res, fmt.Errorf("astconf: configuration folder: %w", err)
	} else if !fi.IsDir() {
		return res, fmt.Errorf("astconf: configuration folder %s is not a folder", dir)
	}

	// Compare with what is on disk.
	type pending struct {
		name    string
		data    []byte
		old     []byte
		existed bool
	}
	var todo []pending
	for _, name := range files.Names() {
		old, err := fsys.ReadFile(filepath.Join(dir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			todo = append(todo, pending{name: name, data: files[name]})
			res.Changes = append(res.Changes, Change{File: name, Kind: "added"})
		case err != nil:
			return res, fmt.Errorf("astconf: read %s: %w", name, err)
		case string(old) != string(files[name]):
			todo = append(todo, pending{name: name, data: files[name], old: old, existed: true})
			res.Changes = append(res.Changes, Change{File: name, Kind: "changed"})
		}
	}

	// What an earlier Apply still owes.
	owed, err := readPending(fsys, dir)
	corrupt := errors.Is(err, errCorruptPending)
	if corrupt {
		owed = owedForCorrupt()
	} else if err != nil {
		return res, err
	}

	// The reload plan: what changed now and what is still owed.
	modules := map[string]bool{}
	restart := map[string]bool{}
	for _, m := range owed.Reload {
		modules[m] = true
	}
	for _, module := range opts.Reload {
		modules[module] = true
	}
	for _, f := range owed.RestartFiles {
		restart[f] = true
	}
	for _, c := range res.Changes {
		if o := fileOwners[c.File]; !o.restart {
			modules[o.module] = true
		}
	}
	for _, p := range todo {
		if changeNeedsRestart(p.name, p.old, p.data) {
			restart[p.name] = true
		}
	}
	for _, m := range reloadOrder {
		if modules[m] {
			res.Reloaded = append(res.Reloaded, m)
		}
	}
	for f := range restart {
		res.RestartFiles = append(res.RestartFiles, f)
	}
	sort.Strings(res.RestartFiles)
	res.RestartNeeded = len(res.RestartFiles) > 0

	customDir := filepath.Join(dir, CustomDir)
	_, err = fsys.Stat(customDir)
	needCustom := errors.Is(err, fs.ErrNotExist)
	if err != nil && !needCustom {
		return res, fmt.Errorf("astconf: %s: %w", CustomDir, err)
	}
	res.CustomCreated = needCustom
	if !needCustom {
		if err := checkCustom(fsys, dir); err != nil {
			return res, err
		}
	}

	if opts.DryRun {
		return res, nil
	}

	// Leftovers of an apply that stopped half way.
	if stale, err := fsys.Glob(filepath.Join(dir, ".*"+tmpSuffix)); err == nil {
		for _, s := range stale {
			_ = fsys.Remove(s)
		}
	}

	if needCustom {
		if err := fsys.Mkdir(customDir, 0o750); err != nil {
			return res, fmt.Errorf("astconf: create %s: %w", CustomDir, err)
		}
		if err := fsys.WriteFileSync(filepath.Join(customDir, "README"), []byte(customReadme), FilePerm); err != nil {
			return res, fmt.Errorf("astconf: write %s/README: %w", CustomDir, err)
		}
	}

	tmpName := func(name string) string { return filepath.Join(dir, "."+name+tmpSuffix) }

	// Write every changed file next to its target. A failure here leaves
	// the old set untouched.
	for i, p := range todo {
		if err := fsys.WriteFileSync(tmpName(p.name), p.data, FilePerm); err != nil {
			for _, q := range todo[:i+1] {
				_ = fsys.Remove(tmpName(q.name))
			}
			return res, fmt.Errorf("astconf: write %s: %w", p.name, err)
		}
	}

	// Record what this Apply owes before any file is in place, so a stop
	// anywhere from here on leaves it on disk. Without a Reloader Asterisk
	// does not run, and its start reads every file. The times of what this
	// Apply writes are unfinished until every file is in place (#127); a
	// restart owed for files written earlier keeps its own time.
	owe := Pending{Reload: append([]string(nil), res.Reloaded...), RestartFiles: append([]string(nil), res.RestartFiles...),
		Held: append([]string(nil), owed.Held...), WrittenAt: owed.WrittenAt, RestartWrittenAt: owed.restartAt()}
	writesRestart := false
	for _, p := range todo {
		writesRestart = writesRestart || changeNeedsRestart(p.name, p.old, p.data)
	}
	// A corrupt list does not say when its files were written: only a
	// start from now on proves Asterisk read them.
	if len(todo) > 0 || corrupt || owe.WrittenAt.IsZero() {
		owe.WrittenAt = unfinished
	}
	if writesRestart || corrupt || owe.RestartWrittenAt.IsZero() {
		owe.RestartWrittenAt = unfinished
	}
	if len(owe.RestartFiles) == 0 {
		owe.RestartWrittenAt = time.Time{}
	}
	if r == nil {
		owe = Pending{}
	}
	oldPending, oldPendingErr := fsys.ReadFile(filepath.Join(dir, PendingFile))
	if corrupt || !samePending(owe, owed) {
		if err := writePending(fsys, dir, owe); err != nil {
			for _, q := range todo {
				_ = fsys.Remove(tmpName(q.name))
			}
			return res, err
		}
	}

	// Rename them into place. On a failure, put back what was replaced,
	// and the record of what was owed before.
	for i, p := range todo {
		if err := fsys.Rename(tmpName(p.name), filepath.Join(dir, p.name)); err != nil {
			var rollbackErrs []error
			for _, q := range todo[:i] {
				target := filepath.Join(dir, q.name)
				if !q.existed {
					if e := fsys.Remove(target); e != nil {
						rollbackErrs = append(rollbackErrs, e)
					}
					continue
				}
				if e := fsys.WriteFileSync(tmpName(q.name), q.old, FilePerm); e != nil {
					rollbackErrs = append(rollbackErrs, e)
					continue
				}
				if e := fsys.Rename(tmpName(q.name), target); e != nil {
					rollbackErrs = append(rollbackErrs, e)
				}
			}
			for _, q := range todo[i:] {
				_ = fsys.Remove(tmpName(q.name))
			}
			if e := restorePending(fsys, dir, oldPending, oldPendingErr); e != nil {
				rollbackErrs = append(rollbackErrs, e)
			}
			_ = fsys.SyncDir(dir)
			err = fmt.Errorf("astconf: replace %s: %w", p.name, err)
			if len(rollbackErrs) > 0 {
				err = fmt.Errorf("%w; putting the old files back failed too: %w", err, errors.Join(rollbackErrs...))
			}
			return res, err
		}
	}
	if len(todo) > 0 {
		if err := fsys.SyncDir(dir); err != nil {
			res.Pending = nonNil(owe.Reload)
			return res, fmt.Errorf("astconf: sync %s: %w", dir, err)
		}
	}
	if r == nil {
		return res, nil
	}
	// Every file is in place: a start of Asterisk from now on reads them.
	if owe.WrittenAt.Equal(unfinished) || owe.RestartWrittenAt.Equal(unfinished) {
		now := time.Now()
		if owe.WrittenAt.Equal(unfinished) {
			owe.WrittenAt = now
		}
		if owe.RestartWrittenAt.Equal(unfinished) {
			owe.RestartWrittenAt = now
		}
		if err := writePending(fsys, dir, owe); err != nil {
			res.Pending = nonNil(owe.Reload)
			return res, err
		}
	}

	// Reload. Every module gets its reload even when one fails, so as much
	// as possible of the new set is live. What fails stays owed.
	var reloadErrs []error
	var left, held []string
	for i, m := range res.Reloaded {
		if err := ctx.Err(); err != nil {
			reloadErrs = append(reloadErrs, err)
			left = append(left, res.Reloaded[i:]...)
			break
		}
		err := r.ReloadModule(ctx, m)
		if errors.Is(err, ErrReloadHeld) {
			left = append(left, m)
			held = append(held, m)
			continue
		}
		if l, ok := r.(EndpointLister); ok && err == nil && m == "res_pjsip.so" {
			err = checkEndpoints(ctx, l, files)
		}
		if err != nil {
			reloadErrs = append(reloadErrs, fmt.Errorf("reload %s: %w", m, err))
			left = append(left, m)
		}
	}
	res.Pending = nonNil(left)
	still := owe
	still.Reload, still.Held = left, held
	if !samePending(still, owe) {
		if err := writePending(fsys, dir, still); err != nil {
			reloadErrs = append(reloadErrs, err)
		}
	}
	if len(reloadErrs) > 0 {
		return res, fmt.Errorf("astconf: files written, %w", errors.Join(reloadErrs...))
	}
	return res, nil
}

// samePending reports whether two records owe the same.
func samePending(a, b Pending) bool {
	return strings.Join(a.Reload, ",") == strings.Join(b.Reload, ",") && strings.Join(a.Held, ",") == strings.Join(b.Held, ",") &&
		strings.Join(a.RestartFiles, ",") == strings.Join(b.RestartFiles, ",") &&
		(a.Empty() || (a.WrittenAt.Equal(b.WrittenAt) && a.restartAt().Equal(b.restartAt())))
}

// restorePending puts the state file back as it was before an Apply that
// failed half way.
func restorePending(fsys fileSystem, dir string, old []byte, readErr error) error {
	target := filepath.Join(dir, PendingFile)
	if errors.Is(readErr, fs.ErrNotExist) {
		if err := fsys.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if readErr != nil {
		return readErr
	}
	cur, err := fsys.ReadFile(target)
	if err == nil && bytes.Equal(cur, old) {
		return nil
	}
	tmp := target + tmpSuffix
	if err := fsys.WriteFileSync(tmp, old, FilePerm); err != nil {
		return err
	}
	return fsys.Rename(tmp, target)
}

// Summary is a one-line description of a result for logs.
func (r Result) Summary() string {
	if len(r.Changes) == 0 && !r.CustomCreated {
		return "no changes"
	}
	parts := make([]string, 0, len(r.Changes))
	for _, c := range r.Changes {
		parts = append(parts, c.File+" "+c.Kind)
	}
	sort.Strings(parts)
	s := strings.Join(parts, ", ")
	if r.CustomCreated {
		if s != "" {
			s += ", "
		}
		s += CustomDir + "/ created"
	}
	if len(r.Reloaded) > 0 {
		s += "; reload " + strings.Join(r.Reloaded, ", ")
	}
	if r.RestartNeeded {
		s += "; restart needed for " + strings.Join(r.RestartFiles, ", ")
	}
	return s
}

const customReadme = `Hand-written additions to NeoPBX's Asterisk configuration
=========================================================

NeoPBX writes every file in the folder above from its settings and
replaces them whenever the settings change. Put changes that must survive
into this folder instead. NeoPBX never writes here, except this README when
the folder is first created.

Files here are included at fixed places:

  modules*.conf       at the end of modules.conf, inside [modules]:
                      load, noload and require lines
  logger*.conf        at the end of logger.conf, inside [logfiles]
  pjsip*.conf         at the end of pjsip.conf: new PJSIP objects
  extensions*.conf    at the end of extensions.conf: new contexts
  musiconhold*.conf   at the end of musiconhold.conf: new classes

Do not use the names NeoPBX writes: in pjsip*.conf "global" and names
that start with dev-, trk- or transport-; in extensions*.conf "general"
and contexts that start with neopbx-. NeoPBX refuses to write its files
while such a section exists here, and says where. The other files take
no additions.

Asterisk reads these files when the module that owns them reloads, for
example "module reload res_pjsip.so" for pjsip*.conf. NeoPBX reloads a
module only when one of its own files changed. A reload of the dialplan
keeps the global variables: one removed from a [globals] section here
stays until Asterisk restarts.
`
