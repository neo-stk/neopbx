package copies

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The name of a copy has the SHA-256 of the file, so that the server can tell
// a copy it reads back from another file (#2903): sha<64 hex digits>, before
// the last part.
var hashPart = regexp.MustCompile(`-sha([0-9a-f]{64})-`)

// HashPart is that part of a copy's name for the file at path.
func HashPart(ctx context.Context, path string) (string, error) {
	_, sum, err := Sum(ctx, path)
	return "sha" + sum, err
}

// maxReadBack is the largest copy read into memory: a voicemail message of an
// hour has 58 MB.
const maxReadBack = 128 << 20

// readBackTime ends a read from a target that is slow, and reading lets only
// two run at once: a person waits for the file, and each is in memory whole.
const readBackTime = 2 * time.Minute

var reading = make(chan struct{}, 2)

// ReadBack reads the copy of the row id for one whose file is gone from the
// server. The copy has to be the file: mine says that its name is one of the
// row's owner, and it has the row's size and the hash in its name. It is
// os.ErrNotExist when there is no such copy.
//
// Unlike Open it also reads from a target that lacks other copies: reading
// takes nothing away.
func (k Kind) ReadBack(ctx context.Context, db *store.DB, a *Targets, id, size int64, mine func(name string) bool) ([]byte, error) {
	var targetID sql.NullInt64
	var name string
	err := db.QueryRow(ctx, `SELECT archive_target_id, archive_name FROM `+k.Table+` WHERE id = ? AND archived_at IS NOT NULL`, id).Scan(&targetID, &name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	sum := hashPart.FindStringSubmatch(name)
	if err != nil || !targetID.Valid || sum == nil || !mine(name) || size <= 0 || size > maxReadBack {
		return nil, os.ErrNotExist
	}
	ctx, cancel := context.WithTimeout(ctx, readBackTime)
	defer cancel()
	select {
	case reading <- struct{}{}:
		defer func() { <-reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	set, sub, err := k.place(ctx, a, targetID.Int64)
	if err != nil {
		return nil, err
	}
	t, err := target.OpenFiles(ctx, set, a.Options, sub, k.Names)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	b := capped{max: size}
	if err := t.Get(ctx, name, &b); err != nil {
		return nil, err
	}
	if have := sha256.Sum256(b.Bytes()); int64(b.Len()) != size || hex.EncodeToString(have[:]) != sum[1] {
		return nil, fmt.Errorf("the copy %s is not the file it was made of: %w", name, os.ErrNotExist)
	}
	return b.Bytes(), nil
}

// capped refuses more bytes than the file has.
type capped struct {
	bytes.Buffer
	max int64
}

func (c *capped) Write(p []byte) (int, error) {
	if int64(c.Len()+len(p)) > c.max {
		return 0, fmt.Errorf("the copy has more bytes than the file: %w", os.ErrNotExist)
	}
	return c.Buffer.Write(p)
}
