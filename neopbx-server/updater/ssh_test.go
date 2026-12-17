package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func sshLine(t *testing.T, comment string) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + " " + comment
}

// Only plain public keys get into the VM: no options that would run a
// command or open a tunnel, no weak keys, at most MaxSSHKeys (#820).
func TestSSHKeysAreOnlyPlainStrongPublicKeys(t *testing.T) {
	a, b := sshLine(t, "anna@laptop"), sshLine(t, "ben")
	lines, keys, err := ParseSSHKeys("# the admins\n\n" + a + "\r\n  " + b + "  \n")
	if err != nil || len(lines) != 2 || lines[0] != a || lines[1] != b {
		t.Fatalf("two keys with a comment line and blank lines: %q %v", lines, err)
	}
	if keys[0].Type != "ssh-ed25519" || !strings.HasPrefix(keys[0].Fingerprint, "SHA256:") || keys[0].Comment != "anna@laptop" {
		t.Errorf("what the console shows of a key: %+v", keys[0])
	}

	short, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	weak, _ := ssh.NewPublicKey(&short.PublicKey)
	refused := map[string]string{
		"a command option":     `command="/bin/sh" ` + a,
		"a from option":        `from="10.0.0.1" ` + a,
		"a tunnel option":      "permitopen=\"localhost:22\" " + a,
		"an RSA key of 1024":   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(weak))),
		"a broken key":         "ssh-ed25519 AAAAnotbase64",
		"a private key":        "-----BEGIN OPENSSH PRIVATE KEY-----",
		"two keys on one line": a + " " + b,
	}
	for what, line := range refused {
		if _, _, err := ParseSSHKeys(line); !errors.Is(err, ErrSSHBadKey) {
			t.Errorf("%s is taken: %v", what, err)
		}
	}
	many := make([]string, MaxSSHKeys+1)
	for i := range many {
		many[i] = sshLine(t, "k")
	}
	if _, _, err := ParseSSHKeys(strings.Join(many, "\n")); !errors.Is(err, ErrSSHBadKey) {
		t.Errorf("%d keys are taken", len(many))
	}
}

// The root unit takes a request once, never through a link, and checks its
// keys again.
func TestTheSSHRequestIsTakenOnceAndCheckedAgain(t *testing.T) {
	dir := t.TempDir()
	key := sshLine(t, "anna")
	if err := WriteSSHRequest(dir, SSHRequest{Enabled: true, Keys: []string{key}, By: "anna"}); err != nil {
		t.Fatal(err)
	}
	if !SSHRequestWaits(dir) {
		t.Fatal("the request does not wait")
	}
	r, err := TakeSSHRequest(dir)
	if err != nil || !r.Enabled || len(r.Keys) != 1 || r.Keys[0] != key || r.By != "anna" {
		t.Fatalf("the request: %+v %v", r, err)
	}
	if _, err := TakeSSHRequest(dir); !errors.Is(err, fs.ErrNotExist) || SSHRequestWaits(dir) {
		t.Errorf("a request is taken twice: %v", err)
	}

	if err := WriteSSHRequest(dir, SSHRequest{Enabled: true, Keys: []string{`command="id" ` + key}}); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeSSHRequest(dir); !errors.Is(err, ErrSSHBadKey) || SSHRequestWaits(dir) {
		t.Errorf("a key with options the server's account wrote is taken: %v", err)
	}

	target := filepath.Join(dir, "elsewhere.json")
	if err := os.WriteFile(target, []byte(`{"enabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(UpdatesDir(dir), sshRequestFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeSSHRequest(dir); err == nil {
		t.Error("a request through a link is taken")
	}
}

type sshRun struct {
	calls []string
	fail  string
	user  bool
}

func (s *sshRun) run(_ context.Context, name string, args ...string) (string, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	s.calls = append(s.calls, cmd)
	if s.fail != "" && strings.HasPrefix(cmd, s.fail) {
		return "", errors.New("failed")
	}
	switch {
	case cmd == "id -u "+SSHUser && !s.user:
		return "", errors.New("no such user")
	case strings.HasPrefix(cmd, "useradd"):
		s.user = true
	}
	return "", nil
}

func (s *sshRun) ran(cmd string) bool {
	for _, c := range s.calls {
		if c == cmd {
			return true
		}
	}
	return false
}

// On makes the account with sudo and its keys in root's folder and starts
// SSH; off stops it and takes all of that away; a failed step leaves SSH
// off.
func TestSSHOnTheVMImageIsSwitchedOnAndOffByRoot(t *testing.T) {
	root := t.TempDir()
	keys := filepath.Join(root, SSHKeysDir, SSHUser)
	sudo := filepath.Join(root, SSHSudoers)
	key := sshLine(t, "anna")
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

	r := &sshRun{}
	a := SSHAccess{Run: r.run, Root: root, Now: func() time.Time { return at }}
	st := a.Apply(t.Context(), SSHRequest{Enabled: true, Keys: []string{key}, By: "anna"})
	if !st.Enabled || st.Error != "" || st.User != SSHUser || len(st.Keys) != 1 || st.By != "anna" || !st.At.Equal(at) {
		t.Fatalf("on: %+v", st)
	}
	for _, want := range []string{"useradd --create-home --user-group --shell /bin/bash " + SSHUser, "chage --expiredate -1 " + SSHUser,
		"visudo -c -q -f " + sudo + ".new", "systemctl enable --now ssh.service"} {
		if !r.ran(want) {
			t.Errorf("on did not run %q: %q", want, r.calls)
		}
	}
	if got, err := os.ReadFile(keys); err != nil || string(got) != key+"\n" {
		t.Errorf("the keys file: %q %v", got, err)
	}
	if got, err := os.ReadFile(sudo); err != nil || string(got) != SSHUser+" ALL=(ALL:ALL) NOPASSWD: ALL\n" {
		t.Errorf("sudo's rule: %q %v", got, err)
	}
	if info, err := os.Stat(sudo); err != nil || info.Mode().Perm() != 0o440 {
		t.Errorf("sudo's rule has mode %v", info.Mode())
	}

	r.calls = nil
	st = a.Apply(t.Context(), SSHRequest{Enabled: false, By: "ben"})
	if st.Enabled || st.Error != "" {
		t.Fatalf("off: %+v", st)
	}
	for _, want := range []string{"systemctl disable --now ssh.service", "chage --expiredate 0 " + SSHUser, "pkill -KILL -u " + SSHUser} {
		if !r.ran(want) {
			t.Errorf("off did not run %q: %q", want, r.calls)
		}
	}
	for _, f := range []string{keys, sudo} {
		if _, err := os.Stat(f); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there after off", f)
		}
	}

	r = &sshRun{fail: "systemctl enable", user: true}
	a.Run = r.run
	st = a.Apply(t.Context(), SSHRequest{Enabled: true, Keys: []string{key}})
	if st.Enabled || !strings.Contains(st.Error, "start SSH") || !r.ran("systemctl disable --now ssh.service") {
		t.Errorf("a failed start does not leave SSH off: %+v %q", st, r.calls)
	}
	if _, err := os.Stat(sudo); !errors.Is(err, fs.ErrNotExist) {
		t.Error("sudo's rule stays after a failed start")
	}

	r = &sshRun{fail: "visudo", user: true}
	a.Run = r.run
	if st := a.Apply(t.Context(), SSHRequest{Enabled: true, Keys: []string{key}}); st.Enabled || r.ran("systemctl enable --now ssh.service") {
		t.Errorf("SSH starts although sudo refuses its rule: %+v", st)
	}
	r = &sshRun{user: true}
	a.Run = r.run
	if st := a.Apply(t.Context(), SSHRequest{Enabled: true}); st.Enabled || r.ran("systemctl enable --now ssh.service") {
		t.Errorf("SSH starts without a key: %+v", st)
	}
}

// The keys file holds the lines the parser wrote, never the text that came
// in, whoever calls Apply (#820).
func TestSSHApplyWritesTheParsedKeysNotTheGivenText(t *testing.T) {
	root := t.TempDir()
	clean := sshLine(t, "anna")
	fields := strings.Fields(clean)
	given := "  " + fields[0] + "\t" + fields[1] + "   an\x01na  "
	r := &sshRun{user: true}
	st := SSHAccess{Run: r.run, Root: root}.Apply(t.Context(), SSHRequest{Enabled: true, Keys: []string{given}})
	if !st.Enabled {
		t.Fatalf("on: %+v", st)
	}
	got, err := os.ReadFile(filepath.Join(root, SSHKeysDir, SSHUser))
	if err != nil || string(got) != clean+"\n" {
		t.Errorf("the keys file holds %q, want %q", got, clean+"\n")
	}
}
