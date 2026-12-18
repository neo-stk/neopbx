package backup

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// A target is refused for deletion while the schedule or a registered
// user needs it, each with its own error, and deleted once it is free
// (#2296). The users of the server (chat archive, recordings archive,
// standby) are tested on a running console in package console.
func TestATargetInUseIsNotDeleted(t *testing.T) {
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), &notes{})
	key := "test.archive_target_id"
	// The registry is global: the test runs before the parallel ones,
	// puts it back after, and its user answers only for this install.
	was := targetUsers
	t.Cleanup(func() { targetUsers = was })
	setting := SettingNamesTarget(key)
	RegisterTargetUser(TargetUser{Code: "test_archive", Uses: func(ctx context.Context, q store.Querier, id int64) (bool, error) {
		if q != in.env.Store {
			return false, nil
		}
		return setting(ctx, q, id)
	}})

	tg, err := s.CreateTarget(ctx, "NAS", true, target.Settings{Kind: target.KindFolder, Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSchedule(ctx, Schedule{Frequency: Daily, Time: "02:30", KeepCount: 2, TargetIDs: []int64{tg.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	in.setConfig(key, strconv.FormatInt(tg.ID, 10))
	if err := s.DeleteTarget(ctx, signinproof.ForTest(), tg.ID); !errors.Is(err, ErrTargetInUse) {
		t.Fatalf("a target the schedule copies to: %v", err)
	}
	if _, err := s.SetSchedule(ctx, Schedule{Frequency: Daily, Time: "02:30", KeepCount: 2}, nil); err != nil {
		t.Fatal(err)
	}
	var used *TargetUsedError
	if err := s.DeleteTarget(ctx, signinproof.ForTest(), tg.ID); !errors.As(err, &used) || used.Code != "test_archive" {
		t.Fatalf("a target the archive writes to: %v", err)
	}
	in.setConfig(key, strconv.FormatInt(tg.ID+1, 10))
	if err := s.DeleteTarget(ctx, signinproof.ForTest(), tg.ID); err != nil {
		t.Fatalf("a free target: %v", err)
	}
	if _, err := s.Target(ctx, tg.ID); !errors.Is(err, ErrTargetNotFound) {
		t.Fatalf("the deleted target is still there: %v", err)
	}
}
