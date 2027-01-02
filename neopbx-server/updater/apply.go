package updater

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Apply is an install from the command line: "neopbx-server update
// install", run by the account that owns the binary (root on a native
// install, where the root unit runs it for a request of the console).
type Apply struct {
	Source  Source
	DataDir string
	// Database is the SQLite database the new version copies before it
	// changes it, "" when it copies none.
	Database string
	// Binary is the installed server binary.
	Binary string
	// Version is the version of Binary.
	Version string
	// Restart starts the server again after the swap; nil when nothing
	// supervises it here (then the marker does the rollback at the next
	// starts).
	Restart func(ctx context.Context) error
	// Running answers the version the server answers with, "" while it
	// does not answer.
	Running func(ctx context.Context) string
	// Wait is how long the new version has to answer; zero is two minutes
	// and the time to copy Database.
	Wait   time.Duration
	Now    func() time.Time
	GOOS   string
	GOARCH string
	Logf   func(string, ...any)
}

// rollBackTime is how long the old version may take to start when the time of
// the install is over.
const rollBackTime = 3 * time.Minute

// Run installs version (newest of channel when ""). With Restart it waits
// for the server to answer as the new version and puts the old binary
// back when it does not; without, it leaves the pending marker so the
// server's own starts decide.
func (a Apply) Run(ctx context.Context, channel, version string) (Result, error) {
	now := a.Now
	if now == nil {
		now = time.Now
	}
	logf := a.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if len(a.Source.Keys) == 0 {
		return Result{}, ErrNoKey
	}
	var rel *Release
	var err error
	if version == "" {
		rel, err = a.Source.Newest(ctx, channel, a.Version)
		if err == nil && rel == nil {
			err = ErrNothingNewer
		}
	} else {
		rel, err = a.Source.Exact(ctx, version)
	}
	// What stops the update before it changes anything; the page says it
	failed := func(to string, err error) (Result, error) {
		res := Result{From: a.Version, To: to, Outcome: OutcomeFailed, At: now().UTC(), Error: err.Error(), Reason: reasonOf(err)}
		_ = WriteResult(a.DataDir, res)
		return res, err
	}
	if err != nil {
		if version == "" {
			return Result{}, err
		}
		return failed(version, err)
	}
	if c, ok := Compare(rel.Version, a.Version); ok && c <= 0 {
		return Result{}, fmt.Errorf("%w: %s, running %s", ErrNotNewer, rel.Version, a.Version)
	}
	// The new version would stop at its first start without room for the
	// copy, and the server would be away until the old one is back
	var copyTime time.Duration
	if a.Database != "" {
		room, err := DatabaseRoom(a.Database, a.DataDir)
		if err == nil && room.NeedBytes > 0 {
			// A slow disk copies and migrates 10 MB a second
			copyTime = min(time.Duration((room.NeedBytes-CopySpareBytes)/(10<<20))*time.Second, 8*time.Minute)
		}
		if err == nil && room.Short() {
			res := Result{From: a.Version, To: rel.Version, Outcome: OutcomeFailed, At: now().UTC(), Error: room.Err().Error(),
				Reason: ReasonNoSpace, NeedBytes: room.NeedBytes, FreeBytes: room.FreeBytes}
			_ = WriteResult(a.DataDir, res)
			return res, room.Err()
		}
	}
	p, err := PathsOf(a.Binary)
	if err != nil {
		return Result{}, err
	}
	logf("Downloading %s and checking it", rel.Version)
	// The download goes into a new folder beside the binary, which only
	// this account can write. On a native install this runs as root, and the
	// data folder belongs to the server's account, which must not be able
	// to swap the file between its check and the swap.
	stage, err := os.MkdirTemp(filepath.Dir(p.Binary), "."+Product+".update-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(stage)
	staged, err := a.Source.Download(ctx, rel, stage, a.GOOS, a.GOARCH)
	if err != nil {
		return failed(rel.Version, err)
	}
	res := Result{From: a.Version, To: rel.Version, At: now().UTC()}
	prev, err := Swap(p, staged)
	if err != nil {
		res.Outcome, res.Error = OutcomeFailed, err.Error()
		_ = WriteResult(a.DataDir, res)
		return res, err
	}
	if a.Restart == nil {
		if err := WriteMarker(p, Marker{From: a.Version, To: rel.Version, PrevSHA256: prev, DataDir: a.DataDir, At: now().UTC()}); err != nil {
			_ = RollBack(p, prev)
			return res, err
		}
		logf("Installed %s; the previous binary is %s. Start the server to finish.", rel.Version, p.Prev)
		res.Outcome = OutcomeInstalled
		return res, nil
	}
	logf("Restarting the server")
	if err := a.Restart(ctx); err != nil {
		logf("WARN: restart: %v", err)
	}
	wait := a.Wait
	if wait <= 0 {
		wait = 2*time.Minute + copyTime
	}
	running := func(ctx context.Context) bool {
		if a.Running == nil || a.Running(ctx) != rel.Version {
			return false
		}
		res.Outcome, res.At = OutcomeInstalled, now().UTC()
		_ = WriteResult(a.DataDir, res)
		p.Settled()
		logf("The server runs %s", rel.Version)
		return true
	}
	started := now()
	for deadline := started.Add(wait); ctx.Err() == nil && now().Before(deadline); {
		if running(ctx) {
			return res, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if ctx.Err() != nil {
		// The time for the whole install is over before the new version's own.
		// A binary that never answered must not stay, so going back has a time
		// of its own, which fits into the update unit's
		wait = now().Sub(started).Round(time.Second)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), rollBackTime)
		defer cancel()
		if running(ctx) {
			return res, nil
		}
	}
	logf("ERROR: %s did not answer in %s; putting %s back", rel.Version, wait, a.Version)
	res.Outcome, res.At, res.Error = OutcomeRolledBack, now().UTC(), "the new version did not answer in "+wait.String()
	if err := RollBack(p, prev); err != nil {
		res.Outcome, res.Error = OutcomeFailed, res.Error+"; the previous binary could not be put back: "+err.Error()
		_ = WriteResult(a.DataDir, res)
		return res, err
	}
	_ = a.Restart(ctx)
	_ = WriteResult(a.DataDir, res)
	return res, fmt.Errorf("%s did not start; %s is back", rel.Version, a.Version)
}
