package updater

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/diskspace"
)

// CopySpareBytes is what the copy of the database leaves free: the new
// version migrates it and the logs go on.
const CopySpareBytes int64 = 256 << 20

// BeforeUpdateDir is where the database from before the last update is
// kept (package dbupdate).
func BeforeUpdateDir(dataDir string) string { return filepath.Join(dataDir, "before-update") }

// keptDeleted reports whether the database from before the last update was
// deleted because its time is over (package dbupdate).
func keptDeleted(dataDir string) bool {
	var i struct {
		Deleted *time.Time `json:"deleted"`
	}
	return readJSON(filepath.Join(BeforeUpdateDir(dataDir), ".version.json"), &i) == nil && i.Deleted != nil
}

// Room is the disk space the copy of a SQLite database needs at an update
// and what is free.
type Room struct{ NeedBytes, FreeBytes int64 }

// Short reports whether the update has no room for the copy.
func (r Room) Short() bool { return r.FreeBytes < r.NeedBytes }

// Err is ErrNoSpace with the numbers when the room is short.
func (r Room) Err() error {
	if !r.Short() {
		return nil
	}
	return fmt.Errorf("%w: the copy of the database needs %d bytes and %d are free", ErrNoSpace, r.NeedBytes, r.FreeBytes)
}

// DatabaseRoom measures the room for a copy of the SQLite database beside
// it, and in the data folder too when that is on another disk. A database
// that does not exist yet needs none.
func DatabaseRoom(db, dataDir string) (Room, error) {
	var size int64
	for _, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(db + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Room{}, err
		}
		size += info.Size()
	}
	if size == 0 {
		return Room{}, nil
	}
	_, free, disk, err := diskspace.Measure(filepath.Dir(db))
	if err != nil {
		return Room{}, err
	}
	room := Room{NeedBytes: size + CopySpareBytes, FreeBytes: free}
	if _, other, otherDisk, err := diskspace.Measure(dataDir); err == nil && otherDisk != disk {
		if kept := (Room{NeedBytes: room.NeedBytes, FreeBytes: other}); kept.Short() {
			return kept, nil
		}
	}
	return room, nil
}
