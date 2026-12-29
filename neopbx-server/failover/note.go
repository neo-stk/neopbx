package failover

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// An active server and its standby leave each other notes in the folder standby/
// of the backup target they share. A note names servers by their random ids
// (backup.ServerID) and holds nothing else about them. Whoever writes to the
// target can take a note away or put an old one back, but not write one: it is
// signed with a key from the active server's secret (backup.StandbyKey), and
// both sides go by its count.

const (
	notesDir = "standby"
	// noteStandby is what a standby leaves while it wants signs of life of the
	// server To: <standby's id>.standby.
	noteStandby = "standby"
	// noteAlive is an active server's sign of life: <its id>.alive.
	noteAlive = "alive"

	noteVersion = 1
	// maxNote is more than any note has.
	maxNote = 4 << 10
	// noteTime is how long one look at the target may take.
	noteTime = 20 * time.Second
)

var noteNames = regexp.MustCompile(`^[0-9a-f]{32}\.(standby|alive)$`)

// note is one file.
type note struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	// From is the server that wrote it, To the one it is for, "" for any.
	From string `json:"from"`
	To   string `json:"to,omitempty"`
	// Count goes up with each note of a server. It is the time in milliseconds,
	// but for a clock that was set back.
	Count     int64  `json:"count"`
	Signature string `json:"signature"`
}

func (n note) name() string { return n.From + "." + n.Kind }

func (n note) sign(key []byte) string {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "neopbx note\n%d\n%q\n%q\n%q\n%d\n", n.Version, n.Kind, n.From, n.To, n.Count)
	return hex.EncodeToString(mac.Sum(nil))
}

// errNoNote: the target has no such note, or one that does not count. errOtherKey
// is one that another key signed.
var (
	errNoNote   = errors.New("the note is not there")
	errOtherKey = fmt.Errorf("%w: another key signed it", errNoNote)
)

// notes opens the folder of the notes on a target. ctx ends whatever the target
// leaves without an answer.
func notes(ctx context.Context, s target.Settings, o target.Options) (target.Files, error) {
	t, err := target.OpenFiles(ctx, s, o, notesDir, noteNames)
	if err == nil {
		context.AfterFunc(ctx, func() { _ = t.Close() })
	}
	return t, err
}

// readNote reads a note that key signed under the name it has. Anything else is
// errNoNote; another error is the target's.
func readNote(ctx context.Context, t target.Files, key []byte, kind, from string) (note, error) {
	name := note{Kind: kind, From: from}.name()
	// A storage does not tell a missing object from a right the key lacks
	if _, there, err := t.Has(ctx, name); err != nil {
		return note{}, err
	} else if !there {
		return note{}, errNoNote
	}
	var b bytes.Buffer
	if err := t.Get(ctx, name, &upTo{w: &b, left: maxNote, limit: maxNote}); errors.Is(err, fs.ErrNotExist) || errors.Is(err, errTooLarge) {
		return note{}, errNoNote
	} else if err != nil {
		return note{}, err
	}
	var n note
	if json.Unmarshal(b.Bytes(), &n) != nil || n.Version != noteVersion || n.Kind != kind || n.From != from {
		return note{}, errNoNote
	}
	if !hmac.Equal([]byte(n.sign(key)), []byte(n.Signature)) {
		return note{}, errOtherKey
	}
	return n, nil
}

// leaveNote signs a note and puts it on the target.
func leaveNote(ctx context.Context, t target.Files, key []byte, n note) error {
	n.Version = noteVersion
	n.Signature = n.sign(key)
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "neopbx-note-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(raw, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return t.Put(ctx, n.name(), f.Name())
}

// notesFor are the newest notes of a kind that name the server to, by who wrote
// them.
func notesFor(ctx context.Context, t target.Files, key []byte, kind, to string) ([]note, error) {
	list, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []note
	for _, o := range list {
		from, ok := strings.CutSuffix(o.Name, "."+kind)
		if !ok || from == to || len(out) == 16 {
			continue
		}
		n, err := readNote(ctx, t, key, kind, from)
		if errors.Is(err, errNoNote) || err == nil && n.To != to {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}
