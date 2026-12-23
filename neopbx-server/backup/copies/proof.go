package copies

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Others may write to a target. So a copy that no row names counts only when
// this server made it (#2926, #2945): its name has a code made with a key from
// the server's secret, or a list the server signed has its size and SHA-256.

// Proof is what a file has to be. A size of 0 is nothing known.
type Proof struct {
	Size int64
	Sum  string
}

// Is reports whether the file is of this size and SHA-256.
func (p Proof) Is(size int64, sum string) bool {
	return p.Size > 0 && p.Size == size && len(p.Sum) == 2*sha256.Size && p.Sum == sum
}

// Mac signs parts with a key of its own purpose from the server's secret.
func Mac(secret, purpose string, parts ...string) string {
	key := hmac.New(sha256.New, []byte(secret))
	key.Write([]byte(purpose))
	mac := hmac.New(sha256.New, key.Sum(nil))
	mac.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

// SignedList is a file in the server's folder on a target that says of copies
// whose name has no code what they are. Each line is a name with its size and
// its SHA-256, or only the name. The first line signs the others.
type SignedList struct {
	File string
	// Sign answers the first line for the sorted others.
	Sign func(lines []string) string
}

// Read reads the list, none when it is not there or not as the server wrote it.
func (l SignedList) Read(ctx context.Context, t target.Target) (map[string]Proof, error) {
	out := map[string]Proof{}
	list, err := t.List(ctx)
	if err != nil || !slices.ContainsFunc(list, func(o target.Object) bool { return o.Name == l.File }) {
		return out, err
	}
	b := capped{max: maxReadBack}
	if err := t.Get(ctx, l.File, &b); err != nil {
		return nil, err
	}
	signature, rest, _ := strings.Cut(b.String(), "\n")
	lines := strings.FieldsFunc(rest, func(r rune) bool { return r == '\n' })
	if !hmac.Equal([]byte(signature), []byte(l.Sign(lines))) {
		logging.Logf("backup", "WARN: the list %s of older copies on a target is not as this server wrote it and does not count", l.File)
		return out, nil
	}
	for _, line := range lines {
		var p Proof
		f := strings.Fields(line)
		if len(f) == 3 {
			if size, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				p = Proof{size, f[2]}
			}
		}
		out[f[0]] = p
	}
	return out, nil
}

// Write replaces the list on the target.
func (l SignedList) Write(ctx context.Context, t target.Target, noted map[string]Proof) error {
	lines := make([]string, 0, len(noted))
	for name, p := range noted {
		if p.Size > 0 && p.Sum != "" {
			name = fmt.Sprintf("%s %d %s", name, p.Size, p.Sum)
		}
		lines = append(lines, name)
	}
	slices.Sort(lines)
	f, err := os.CreateTemp("", "neopbx-copies-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(l.Sign(lines) + "\n" + strings.Join(lines, "\n") + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return t.Put(ctx, l.File, f.Name())
}

// OlderFile is the SignedList of a Kind: its copies from before their name had
// the code. Kind.Names allows it.
const OlderFile = "older-copies.txt"

// codePart is the code in a copy's name, right after the hash.
var codePart = regexp.MustCompile(`-code([0-9a-f]{64})-`)

// withoutCode picks the rows x with a copy whose name has no code. One whose
// name has another box than the row, or none, says nothing of whose it is.
const withoutCode = `x.archived_at IS NOT NULL AND x.archive_target_id IS NOT NULL AND x.archive_name NOT LIKE '%-code%' AND x.archive_name LIKE '%-box' || x.box_id || '-%'`

// own tells the copies this server made from other files in its folder.
type own struct {
	k              Kind
	secret, server string
	noted          map[string]Proof
}

func (k Kind) ownOf(ctx context.Context, a *Targets) (own, error) {
	if a == nil || a.Secret == "" {
		return own{}, errors.New("the server has no secret to sign its copies with")
	}
	server, err := a.server(ctx)
	return own{k: k, secret: a.Secret, server: server}, err
}

// code signs a copy's name, which has the SHA-256 and whose the copy is, with
// the size.
func (o own) code(name string, size int64) string {
	return Mac(o.secret, "neopbx copy name v1", o.k.Dir, o.server, name, strconv.FormatInt(size, 10))
}

func (o own) list() SignedList {
	return SignedList{File: OlderFile, Sign: func(lines []string) string {
		return "signature " + Mac(o.secret, "neopbx older copies v1", o.k.Dir, o.server, strings.Join(lines, "\n"))
	}}
}

// made reports whether this server gave the copy its name and size.
func (o own) made(name string, size int64) bool {
	if at := codePart.FindStringSubmatchIndex(name); at != nil {
		return size > 0 && hmac.Equal([]byte(name[at[2]:at[3]]), []byte(o.code(name[:at[0]]+name[at[1]-1:], size)))
	}
	return size > 0 && o.noted[name].Size == size
}

// is reports whether the copy is one this server made of a file with this size
// and SHA-256.
func (o own) is(name string, size int64, sum string) bool {
	if !o.made(name, size) {
		return false
	}
	if codePart.MatchString(name) {
		in := hashPart.FindStringSubmatch(name)
		return in != nil && in[1] == sum
	}
	return o.noted[name].Is(size, sum)
}

// Name is the name of a copy of the file at path: build makes it with the part
// that has the file's hash and the server's code.
func (k Kind) Name(ctx context.Context, a *Targets, path string, build func(part string) string) (string, error) {
	o, err := k.ownOf(ctx, a)
	if err != nil {
		return "", err
	}
	size, sum, err := Sum(ctx, path)
	if err != nil {
		return "", err
	}
	part := "sha" + sum
	return build(part + "-code" + o.code(build(part), size)), nil
}

var notedMu sync.Mutex

// NoteOlder writes OlderFile on each target with copies from before their name
// had the code, once while the server runs and again when the target points at
// another place. local answers where a row's file is, for a name that has no
// hash either: one whose file is gone stays unknown. Names that are on the list
// stay: a database put back does not know them all.
func (k Kind) NoteOlder(ctx context.Context, db *store.DB, a *Targets, now time.Time, local func(file string) (string, error)) error {
	if a == nil {
		return nil
	}
	targets, err := ids(ctx, db, `SELECT DISTINCT x.archive_target_id FROM `+k.Table+` x WHERE `+withoutCode)
	if err != nil {
		return err
	}
	var failed error
	for _, id := range targets {
		if err := k.noteOlderOn(ctx, db, a, id, now, local); err != nil {
			failed = errors.Join(failed, fmt.Errorf("note the older copies on target %d: %w", id, err))
		}
	}
	return failed
}

type older struct {
	name, file string
	size       int64
}

func (k Kind) noteOlderOn(ctx context.Context, db *store.DB, a *Targets, id int64, now time.Time, local func(file string) (string, error)) error {
	set, _, err := k.place(ctx, a, id)
	if err != nil {
		return err
	}
	notedMu.Lock()
	done := a.noted[id] == set.Place()
	notedMu.Unlock()
	if done {
		return nil
	}
	o, err := k.ownOf(ctx, a)
	if err != nil {
		return err
	}
	have, err := k.olderOn(ctx, db, id)
	if err != nil {
		return err
	}
	t, err := k.Open(ctx, db, a, id, now)
	if err != nil {
		return err
	}
	defer t.Close()
	noted, err := o.list().Read(ctx, t)
	if err != nil {
		return err
	}
	changed, unknown := false, 0
	for _, c := range have {
		if noted[c.name].Size > 0 {
			continue
		}
		p := Proof{Size: c.size}
		if in := hashPart.FindStringSubmatch(c.name); in != nil {
			p.Sum = in[1]
		} else if path, err := local(c.file); err == nil {
			size, sum, err := Sum(ctx, path)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil && size == c.size {
				p.Sum = sum
			}
		}
		if p.Size <= 0 || p.Sum == "" {
			unknown++
			continue
		}
		noted[c.name], changed = p, true
	}
	if changed {
		if err := o.list().Write(ctx, t, noted); err != nil {
			return err
		}
	}
	if unknown > 0 {
		// Their drive may be away: the next run looks again
		logging.Logf("backup", "%d older copies in %s cannot be told from another file, as their own is not on the server; a restore that lost their entries lists them only", unknown, k.Dir)
		return nil
	}
	notedMu.Lock()
	defer notedMu.Unlock()
	if a.noted == nil {
		a.noted = map[int64]string{}
	}
	a.noted[id] = set.Place()
	return nil
}

func (k Kind) olderOn(ctx context.Context, db *store.DB, id int64) ([]older, error) {
	rows, err := db.Query(ctx, `SELECT x.archive_name, x.file, x.`+k.Size+` FROM `+k.Table+` x WHERE x.archive_target_id = ? AND `+withoutCode, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []older
	for rows.Next() {
		var c older
		if err := rows.Scan(&c.name, &c.file, &c.size); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
