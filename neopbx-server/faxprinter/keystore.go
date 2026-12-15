package faxprinter

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// KeyStore keeps the secret of the printer's address on the account's side
// (P93, P94): in the system's key store where there is one, else in a file
// of the account's only. The program reads it itself, at sign-in too, so
// it can run before the app. The secret goes to the store's tools on standard
// input, never in an argument, and into no log.
type KeyStore struct {
	// Dir is the printer's folder, for the file when there is no key store.
	Dir string
	// Account names the secret in the store.
	Account string
	// Darwin uses macOS's Keychain (security); otherwise the Secret Service
	// (secret-tool) when it is there.
	Darwin bool
	// LookPath finds a tool (exec.LookPath; tests set their own).
	LookPath func(string) (string, error)
}

const keyService = "org.neopbx.fax-printer"

func (k *KeyStore) file() string { return filepath.Join(k.Dir, "secret") }

func (k *KeyStore) tool() string {
	look := k.LookPath
	if look == nil {
		look = exec.LookPath
	}
	name := "secret-tool"
	if k.Darwin {
		name = "security"
	}
	p, err := look(name)
	if err != nil {
		return ""
	}
	return p
}

// Load reads the secret; "" when there is none.
func (k *KeyStore) Load() string {
	if tool := k.tool(); tool != "" {
		if value := k.readStore(tool); value != "" {
			return value
		}
	}
	b, err := os.ReadFile(k.file())
	if s := strings.TrimSpace(string(b)); err == nil && SecretOK(s) {
		return s
	}
	return ""
}

func (k *KeyStore) readStore(tool string) string {
	var out string
	var code int
	if k.Darwin {
		out, _, code = run("", 30*time.Second, tool, "find-generic-password", "-s", keyService, "-a", k.Account, "-w")
	} else {
		out, _, code = run("", 30*time.Second, tool, "lookup", "service", keyService, "account", k.Account)
	}
	if value := strings.TrimSpace(out); code == 0 && SecretOK(value) {
		return value
	}
	return ""
}

// Save keeps a secret, replacing the one before.
func (k *KeyStore) Save(secret string) error {
	if !SecretOK(secret) {
		return errors.New("faxprinter: not a secret")
	}
	if t := k.tool(); t != "" {
		var code int
		var errOut string
		if k.Darwin {
			// security's own command line, read from standard input: the secret is in no argument
			_, errOut, code = run(fmt.Sprintf("add-generic-password -U -s %s -a %s -l %s -w %s\n", keyService, quoteSecurity(k.Account), quoteSecurity("NeoPBX Fax"), secret),
				30*time.Second, t, "-i")
		} else {
			_, errOut, code = run(secret, 30*time.Second, t, "store", "--label=NeoPBX Fax", "service", keyService, "account", k.Account)
		}
		if code != 0 || strings.Contains(strings.ToLower(errOut), "error") || k.readStore(t) != secret {
			return errors.New("faxprinter: the key store did not save the queue")
		}
		return k.removeFile()
	}
	// No key store (a computer without a Secret Service, as many servers and CI): a file of the account's only
	return WriteOwnFile(k.file(), []byte(secret+"\n"))
}

func (k *KeyStore) removeFile() error {
	err := os.Remove(k.file())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (k *KeyStore) Delete() error {
	if t := k.tool(); t != "" {
		var code int
		if k.Darwin {
			_, _, code = run("", 30*time.Second, t, "delete-generic-password", "-s", keyService, "-a", k.Account)
			if code == 44 {
				code = 0
			}
		} else {
			var diagnostic string
			_, diagnostic, code = run("", 30*time.Second, t, "clear", "service", keyService, "account", k.Account)
			if code == 1 && diagnostic == "" {
				value, message, result := run("", 30*time.Second, t, "lookup", "service", keyService, "account", k.Account)
				if result == 1 && value == "" && message == "" {
					code = 0
				}
			}
		}
		if code != 0 {
			return errors.New("faxprinter: the key store did not remove the queue")
		}
	}
	return k.removeFile()
}

// quoteSecurity quotes a word for security -i's command line.
func quoteSecurity(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
