//go:build !windows

package faxprinter

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The admin step on Linux and macOS (P93): an account that is not an
// administrator of the computer never joins CUPS's admin group. An
// administrator adds its queue once, through the system's admin prompt,
// which runs this program as root (`neopbx-fax-printer cups-setup`):
//
//   - the account is the one at the prompt (pkexec's PKEXEC_UID, or the
//     owner of macOS's console), never one the arguments name;
//   - its folder must lie in its home and its state file be its own;
//   - the secret comes on standard input (macOS: a file the account wrote
//     in its folder, read once and deleted), never in an argument, and an
//     empty one is refused;
//   - what it reads of the account's it reads from the opened file, which
//     must be a plain file of the account: a link put there between a
//     check and the read would have root read another file (readOwn);
//   - the queue takes jobs from that account only, under a name no other
//     account's queue has.
//
// The step leaves the account's groups alone: who is in CUPS's admin
// group is the administrator's to say.
//
// The queue then stays while the person is signed out: what they print
// waits in CUPS. Taking it out (turning the printer off) asks again.

// RootSetup is the admin step's surroundings, set by the program and by tests.
type RootSetup struct {
	// Requester is the account at the admin prompt.
	Requester func() (*user.User, error)
	// CUPS is cupsd as root.
	CUPS *CUPS
	// Darwin reads the secret from the hand-off file instead of standard input.
	Darwin bool
}

// SecretHandoff is the file through which the app hands macOS's admin step
// the secret: the account's own, 0600, read once and deleted.
const SecretHandoff = "secret.handoff"

// PromptRequester is the account at Linux's admin prompt: pkexec names it.
func PromptRequester() (*user.User, error) {
	uid := os.Getenv("PKEXEC_UID")
	if uid == "" {
		return nil, errors.New("faxprinter: run through pkexec")
	}
	return user.LookupId(uid)
}

// ConsoleRequester is the account at macOS's admin prompt: the one signed
// in at the screen, which owns the console.
func ConsoleRequester() (*user.User, error) {
	fi, err := os.Stat("/dev/console")
	if err != nil {
		return nil, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, errors.New("faxprinter: no owner of the console")
	}
	return user.LookupId(strconv.FormatUint(uint64(st.Uid), 10))
}

// UserGroups lists the names of an account's groups.
func UserGroups(u *user.User) ([]string, error) {
	ids, err := u.GroupIds()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if g, err := user.LookupGroupId(id); err == nil {
			out = append(out, g.Name)
		}
	}
	return out, nil
}

// IsSystemAdmin reports whether an account administers the computer.
func IsSystemAdmin(name string) bool {
	u, err := user.Lookup(name)
	if err != nil {
		return false
	}
	groups, err := UserGroups(u)
	if err != nil {
		return false
	}
	for _, g := range groups {
		if slices.Contains(systemAdminGroups, g) {
			return true
		}
	}
	return false
}

// ownedBy checks that a path is a plain file or folder (no link) of an account.
func ownedBy(path string, u *user.User, wantDir bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || strconv.FormatUint(uint64(st.Uid), 10) != u.Uid || fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() != wantDir {
		return fmt.Errorf("faxprinter: %s is not the account's own", path)
	}
	return nil
}

// maxOwnFile is the most the admin step reads of a file of the account.
const maxOwnFile = 64 << 10

// readOwn reads a plain file of the account. Root opens it without
// following a link and checks the opened file itself, so the account
// cannot swap it for a link to a file it may not read between a check
// and the read; whatever the path leads to by then, only a plain file
// the account owns is read, and that one it can read itself.
func readOwn(path string, u *user.User) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("faxprinter: %s is not the account's own: %w", path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || strconv.FormatUint(uint64(st.Uid), 10) != u.Uid {
		return nil, fmt.Errorf("faxprinter: %s is not the account's own", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxOwnFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxOwnFile {
		return nil, fmt.Errorf("faxprinter: %s is too large", path)
	}
	return b, nil
}

// folder checks that the app's folder lies in the account's home and is its own.
func (rs *RootSetup) folder(dir string, u *user.User) (string, error) {
	home, err := filepath.EvalSymlinks(u.HomeDir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(real, home+string(filepath.Separator)) {
		return "", fmt.Errorf("faxprinter: %s is not in the account's home", dir)
	}
	if err := ownedBy(real, u, true); err != nil {
		return "", err
	}
	if err := ownedBy(filepath.Join(real, "state.json"), u, false); err != nil {
		return "", err
	}
	return real, nil
}

// secret reads the queue's secret: from standard input, or on macOS from
// the hand-off file, which goes at once.
func (rs *RootSetup) secret(dir string, u *user.User, stdin io.Reader) (string, error) {
	var line string
	if rs.Darwin {
		path := filepath.Join(dir, SecretHandoff)
		b, err := readOwn(path, u)
		_ = os.Remove(path)
		if err != nil {
			return "", err
		}
		line = string(b)
	} else {
		r := bufio.NewReader(io.LimitReader(stdin, 256))
		line, _ = r.ReadString('\n')
	}
	secret := strings.TrimSpace(line)
	if !SecretOK(secret) {
		return "", errors.New("faxprinter: no secret for the queue")
	}
	return secret, nil
}

// Add adds the requesting account's queue and prints its name as JSON.
func (rs *RootSetup) Add(dir string, stdin io.Reader, out io.Writer) error {
	u, err := rs.Requester()
	if err != nil {
		return err
	}
	if u.Uid == "0" || !safeName.MatchString(u.Username) {
		return errors.New("faxprinter: not an account the admin step sets up")
	}
	if dir, err = rs.folder(dir, u); err != nil {
		return err
	}
	raw, err := readOwn(filepath.Join(dir, "state.json"), u)
	if err != nil {
		return err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil || st.Port < portLow || st.Port >= portHigh {
		return errors.New("faxprinter: the account's printer has no port yet")
	}
	secret, err := rs.secret(dir, u, stdin)
	if err != nil {
		return err
	}
	r := Registration{User: u.Username, Port: st.Port, Secret: secret, Queue: st.Queue}
	// The state file is the account's: of its name only a fax queue's name counts, so it cannot have the
	// admin step turn another queue of the computer into its own
	if !IsFaxQueueName(r.Queue) || rs.CUPS.Taken(r) {
		r.Queue = rs.CUPS.Pick(r)
	}
	if err := rs.CUPS.Add(r); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]string{"queue": r.Queue})
}

// Remove takes the requesting account's queues out: those that take jobs
// from it alone.
func (rs *RootSetup) Remove() error {
	u, err := rs.Requester()
	if err != nil {
		return err
	}
	return rs.CUPS.Remove(Registration{User: u.Username})
}

// IsFaxQueueName reports whether a name is one the fax printer gives its
// queues: NeoPBX_Fax, or NeoPBX_Fax_ and the account.
func IsFaxQueueName(name string) bool {
	return safeName.MatchString(name) && (name == "NeoPBX_Fax" || strings.HasPrefix(name, "NeoPBX_Fax_"))
}

// rootStep runs the admin step through the system's admin prompt: pkexec
// with the secret on standard input, or macOS's password dialog with the
// secret in the hand-off file. It answers the queue's name.
func (c *CUPS) rootStep(action, secret string) (string, error) {
	if c.Program == "" || c.Dir == "" {
		return "", errors.New("faxprinter: the admin step needs the program and its folder")
	}
	var out, errOut string
	var code int
	if c.Darwin {
		if action == "add" {
			if err := os.WriteFile(filepath.Join(c.Dir, SecretHandoff), []byte(secret+"\n"), 0o600); err != nil {
				return "", err
			}
			defer os.Remove(filepath.Join(c.Dir, SecretHandoff))
		}
		script := fmt.Sprintf("do shell script %s with prompt %s with administrator privileges",
			appleQuote(shellQuote(c.Program)+" cups-setup "+action+" --dir "+shellQuote(c.Dir)), appleQuote(adminPrompt(action)))
		out, errOut, code = run("", 5*time.Minute, "/usr/bin/osascript", "-e", script)
	} else {
		in := ""
		if action == "add" {
			in = secret + "\n"
		}
		out, errOut, code = run(in, 5*time.Minute, "pkexec", c.Program, "cups-setup", action, "--dir", c.Dir)
	}
	if code == 126 || strings.Contains(errOut, "-128") || strings.Contains(strings.ToLower(errOut), "cancel") {
		return "", ErrCancelled
	}
	if code != 0 {
		return "", fmt.Errorf("faxprinter: %s", redact(strings.TrimSpace(errOut), secret))
	}
	var v struct {
		Queue string `json:"queue"`
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(out)), &v)
	return v.Queue, nil
}

// adminPrompt is the one sentence macOS's password dialog shows.
func adminPrompt(action string) string {
	if action == "remove" {
		return "NeoPBX wants to take its fax printer for your account out of this Mac."
	}
	return "NeoPBX wants to add its fax printer for your account to this Mac."
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func appleQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
