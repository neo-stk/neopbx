package updater

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
)

// SSH on the VM image (docs/vm-image.md, #820). The console writes what
// it wants into DATA_DIR/updates/ssh-request.json, as it does for an
// update; the root unit neopbx-appliance-ssh.service carries it out
// (SSHAccess) and writes DATA_DIR/updates/ssh-state.json, which the
// console shows. The root unit checks the request's keys again: it
// trusts nothing the server's account wrote.
const (
	sshRequestFile = "ssh-request.json"
	sshStateFile   = "ssh-state.json"
	// SSHUser is the one account SSH lets in, with sudo.
	SSHUser = "admin"
	// MaxSSHKeys is how many keys the account may have.
	MaxSSHKeys    = 10
	maxSSHKeyLine = 16 << 10
)

// The key types SSH takes; DSA and RSA below 2048 bits are refused.
var sshKeyTypes = map[string]bool{
	ssh.KeyAlgoED25519: true, ssh.KeyAlgoSKED25519: true, ssh.KeyAlgoRSA: true,
	ssh.KeyAlgoECDSA256: true, ssh.KeyAlgoECDSA384: true, ssh.KeyAlgoECDSA521: true, ssh.KeyAlgoSKECDSA256: true,
}

// ErrSSHBadKey is a key line SSH would not take, or one with options.
var ErrSSHBadKey = errors.New("not an SSH public key")

// SSHRequest is what the console asked for.
type SSHRequest struct {
	Enabled bool `json:"enabled"`
	// Keys are the account's public keys, one authorized_keys line each,
	// as ParseSSHKeys returns them
	Keys []string  `json:"keys,omitempty"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

// SSHKey is a key as the console shows it.
type SSHKey struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment,omitempty"`
}

// SSHState is what the root unit did last.
type SSHState struct {
	Enabled bool      `json:"enabled"`
	User    string    `json:"user,omitempty"`
	Keys    []SSHKey  `json:"keys,omitempty"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
	// Error is why the last request failed, in English for the log; SSH
	// is off then
	Error string `json:"error,omitempty"`
}

// ParseSSHKeys reads public keys, one per line as in authorized_keys;
// empty lines and lines starting with # do not count. A line with options
// (from=, command=), a type SSH refuses or a short RSA key is refused. It
// returns each key as one clean line and what the console shows of it.
func ParseSSHKeys(text string) ([]string, []SSHKey, error) {
	var lines []string
	var keys []SSHKey
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(line) > maxSSHKeyLine {
			return nil, nil, fmt.Errorf("%w: line %d is too long", ErrSSHBadKey, n+1)
		}
		pub, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || len(options) > 0 || len(rest) > 0 || !sshKeyTypes[pub.Type()] {
			return nil, nil, fmt.Errorf("%w: line %d", ErrSSHBadKey, n+1)
		}
		if ck, ok := pub.(ssh.CryptoPublicKey); ok {
			if r, ok := ck.CryptoPublicKey().(*rsa.PublicKey); ok && r.N.BitLen() < 2048 {
				return nil, nil, fmt.Errorf("%w: line %d is an RSA key below 2048 bits", ErrSSHBadKey, n+1)
			}
		}
		for _, word := range strings.Fields(comment) {
			if sshKeyTypes[word] {
				return nil, nil, fmt.Errorf("%w: line %d holds two keys", ErrSSHBadKey, n+1)
			}
		}
		comment = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, comment)
		clean := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
		if comment != "" {
			clean += " " + comment
		}
		lines = append(lines, clean)
		keys = append(keys, SSHKey{Type: pub.Type(), Fingerprint: ssh.FingerprintSHA256(pub), Comment: comment})
	}
	if len(lines) > MaxSSHKeys {
		return nil, nil, fmt.Errorf("%w: more than %d keys", ErrSSHBadKey, MaxSSHKeys)
	}
	return lines, keys, nil
}

// WriteSSHRequest writes a request; a newer one replaces one the root
// unit has not taken yet.
func WriteSSHRequest(dataDir string, r SSHRequest) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), sshRequestFile), r)
}

// SSHRequestWaits reports whether the root unit has a request to take.
func SSHRequestWaits(dataDir string) bool {
	_, err := os.Lstat(filepath.Join(UpdatesDir(dataDir), sshRequestFile))
	return err == nil
}

// TakeSSHRequest reads the request and removes it, so it is taken once
// whatever happens next. Its keys are checked again. fs.ErrNotExist when
// there is none.
func TakeSSHRequest(dataDir string) (SSHRequest, error) {
	var r SSHRequest
	dir, err := openFolder(UpdatesDir(dataDir))
	if err != nil {
		return r, err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, sshRequestFile, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return r, err
	}
	file := os.NewFile(uintptr(fd), sshRequestFile)
	defer file.Close()
	_ = unix.Unlinkat(dir, sshRequestFile, 0)
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return r, errors.New("the SSH request must be a regular file")
	}
	if err := decodeJSON(file, &r); err != nil {
		return r, err
	}
	if !r.Enabled {
		r.Keys = nil
		return r, nil
	}
	lines, _, err := ParseSSHKeys(strings.Join(r.Keys, "\n"))
	if err != nil {
		return r, err
	}
	if len(lines) == 0 {
		return r, fmt.Errorf("%w: no key", ErrSSHBadKey)
	}
	r.Keys = lines
	return r, nil
}

// WriteSSHState records what the root unit did, for the console.
func WriteSSHState(dataDir string, s SSHState) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), sshStateFile), s)
}

// ReadSSHState is what the root unit did last; SSH is off when it never
// ran.
func ReadSSHState(dataDir string) SSHState {
	var s SSHState
	if err := readJSON(filepath.Join(UpdatesDir(dataDir), sshStateFile), &s); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return SSHState{Error: "the state file does not read: " + err.Error()}
	}
	return s
}
