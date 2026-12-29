package failover

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The witness is the backup target both servers use. While an automatic
// takeover is on, the active server leaves a sign of life there every minute,
// and a standby that gets no answer from it looks there before it takes over:
// signs that go on say that only the way between the two is broken. A standby
// that cannot read the target cannot tell, and stays one.

const (
	// signEvery is how often an active server leaves a sign of life, and
	// lookForStandby how often it looks whether a standby wants them: once an
	// hour as long as none ever did, as most servers have none.
	signEvery      = time.Minute
	lookForStandby = 5 * time.Minute
	lookForFirst   = time.Hour
	// askEvery is how often a standby renews its note, and asksFor how long one
	// counts: a standby that is gone wants no signs any more.
	askEvery = time.Hour
	asksFor  = 48 * time.Hour
	// silentFor is how long the signs have to be missing at least: two may get
	// lost on the way.
	silentFor = 3 * time.Minute
	// settleIn is how long the witness may take to begin before Admin home
	// says that it does not work, and quietFor how long the signs may be away
	// while the active server answers.
	settleIn = 80 * time.Minute
	quietFor = 45 * time.Minute
	// keepEvery is how often the count of the signs is saved.
	keepEvery = 10 * time.Minute
)

// askedKey is the server_config key of a server that a standby asked for signs
// of life once.
const askedKey = "failover.asked"

// WitnessKey is the server_config key of the key a standby checks the signs of
// life with, sealed.
const WitnessKey = "failover.witness"

// What a standby knows from the witness.
const (
	// WitnessOff: the witness, or the automatic takeover, is off.
	WitnessOff = "off"
	// WitnessNone: no sign of life of the active server ever came, so the
	// standby decides without them.
	WitnessNone = "none"
	// WitnessAlive: the last sign is recent.
	WitnessAlive = "alive"
	// WitnessSilent: the target answers, and no new sign came for a while.
	WitnessSilent = "silent"
	// WitnessAway: signs came before, and now they cannot be read.
	WitnessAway = "away"
)

// Witness is what a standby keeps of the signs of life.
type Witness struct {
	// Count is the newest sign's, 0 for none ever, and SeenAt when it came, by
	// this server's clock.
	Count  int64     `json:"count,omitempty"`
	SeenAt time.Time `json:"seen_at,omitzero"`
	// Error is why the last look could not read the newest sign, OtherKey that
	// another key signed it.
	Error    string `json:"error,omitempty"`
	OtherKey bool   `json:"other_key,omitempty"`
	// AskedAt is when this standby last left its note, AskError why it could
	// not; Since when it began to.
	AskedAt  time.Time `json:"asked_at,omitzero"`
	AskError string    `json:"ask_error,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	// Waits is WitnessAlive or WitnessAway while the witness keeps an automatic
	// takeover back.
	Waits string `json:"waits,omitempty"`

	keptAt time.Time
}

// silence is how long the signs have to be missing for a takeover: as long as
// the failed checks take, and silentFor at least.
func silence(set Settings) time.Duration {
	return max(silentFor, time.Duration(set.FailuresToTakeOver*set.ProbeSeconds)*time.Second)
}

// Now says what the signs of life tell at the time now.
func (w Witness) Now(set Settings, now time.Time) string {
	switch {
	case !set.AutoTakeOver || !set.UsesWitness():
		return WitnessOff
	case w.Count == 0:
		return WitnessNone
	case w.Error != "":
		return WitnessAway
	case now.Sub(w.SeenAt) < silence(set):
		return WitnessAlive
	}
	return WitnessSilent
}

// The errors that keep an automatic takeover back.
var (
	errStillAlive = errors.New("not taken over, as the active server is alive: it does not answer the health check here, but goes on leaving signs of life on the backup target. Look at the network between the two servers. If it does not serve its phones all the same, take over by hand")
	errCannotTell = errors.New("not taken over, as this standby cannot tell whether the active server is gone: it does not answer the health check, and its signs of life on the backup target cannot be read either. This server may be the one that is cut off. If the active server is gone, take over by hand")
)

// aliveNow reports whether a sign came since the active server first did not
// answer. Before that it may be the last one of a server that just died.
func (w Witness) aliveNow(failingSince time.Time) bool { return w.SeenAt.After(failingSince) }

// keepsBack is the error of an automatic takeover the witness keeps back, nil
// for none.
func keepsBack(state string) error {
	switch state {
	case WitnessAlive:
		return errStillAlive
	case WitnessAway:
		return errCannotTell
	}
	return nil
}

// witnessOf is what WitnessKey holds: the active server the key is of.
type witnessOf struct {
	Server string `json:"server"`
	Key    string `json:"key"`
}

// learn keeps the key of the server that made a checked backup.
func (s *Service) learn(ctx context.Context, staged *backup.Staged) error {
	key := staged.StandbyKey()
	if s.o.Seal == nil || key == nil || staged.Manifest.ServerID == "" {
		return nil
	}
	raw, err := json.Marshal(witnessOf{staged.Manifest.ServerID, base64.StdEncoding.EncodeToString(key)})
	if err != nil {
		return err
	}
	sealed, err := s.o.Seal(string(raw))
	if err != nil {
		return err
	}
	return setConfig(ctx, s.o.DB, WitnessKey, sealed, s.o.Now())
}

// activeKey is the id and the key of the server that made the checked backup,
// "" while they are not known.
func (s *Service) activeKey(ctx context.Context, backupID string) (server string, key []byte, err error) {
	if backupID == "" || s.o.Open == nil {
		return "", nil, nil
	}
	sealed, ok, err := s.o.DB.GetConfig(ctx, WitnessKey)
	if err != nil || !ok || sealed == "" {
		return "", nil, err
	}
	raw, err := s.o.Open(sealed)
	if err != nil {
		return "", nil, fmt.Errorf("the key of the signs of life does not open: %w", err)
	}
	var of witnessOf
	if err := json.Unmarshal([]byte(raw), &of); err != nil {
		return "", nil, err
	}
	info, err := backup.Get(s.o.Config.BackupDir, backupID)
	if err != nil || info.Manifest.ServerID != of.Server {
		return "", nil, nil
	}
	key, err = base64.StdEncoding.DecodeString(of.Key)
	return of.Server, key, err
}

// lookAtWitness renews the standby's note on the target and reads the active
// server's sign of life.
func (s *Service) lookAtWitness(ctx context.Context, set Settings) {
	if !set.AutoTakeOver || !set.UsesWitness() {
		return
	}
	var was Witness
	backupID, drops := "", 0
	if err := s.with(ctx, func(_ Settings, st *State) error {
		if st.Witness.Since.IsZero() {
			st.Witness.Since = s.o.Now()
		}
		was, backupID, drops = st.Witness, st.BackupID, s.drops
		return nil
	}); err != nil {
		return
	}
	now, me := s.o.Now(), backup.ServerID(s.o.Config.DataDir)
	is := was
	server, key, err := s.activeKey(ctx, backupID)
	switch {
	case err != nil:
		is.Error, is.AskError = err.Error(), err.Error()
	case (server == "" || me == "") && was.Count > 0:
		is.Error = "the key of the active server's signs of life comes with its next backup"
	case server == "" || me == "":
	default:
		s.askAndRead(ctx, set, server, me, key, now, &is)
	}
	is.Error, is.AskError = cleantext.Cut(is.Error, 500), cleantext.Cut(is.AskError, 500)
	save := is.OtherKey != was.OtherKey || (is.Error == "") != (was.Error == "") || (is.AskError == "") != (was.AskError == "") || (is.Count > 0) != (was.Count > 0) ||
		now.Sub(is.keptAt) >= keepEvery
	if save {
		is.keptAt = now
	}
	if err := s.with(ctx, func(_ Settings, st *State) error {
		if s.drops != drops {
			return errOtherSource
		}
		is.Waits = st.Witness.Waits
		st.Witness = is
		return nil
	}); err == nil && save {
		s.keep(ctx)
	}
}

func (s *Service) askAndRead(ctx context.Context, set Settings, server, me string, key []byte, now time.Time, w *Witness) {
	ctx, cancel := context.WithTimeout(ctx, noteTime)
	defer cancel()
	ts, err := s.o.Target(ctx, set.TargetID)
	var t target.Files
	if err == nil {
		t, err = notes(ctx, ts, s.o.TargetOptions)
	}
	if err != nil {
		w.Error = err.Error()
		return
	}
	defer t.Close()
	n, err := readNote(ctx, t, key, noteAlive, server)
	switch {
	case err == nil:
		w.OtherKey = false
		// One that was there before says nothing, whoever put it back
		if n.Count > w.Count {
			w.Count, w.SeenAt = n.Count, now
		}
		w.Error = ""
	case errors.Is(err, errOtherKey):
		w.OtherKey = true
		w.Error = "another key signed the signs of life there, as after a restore of another backup on the active server. Make a backup there by hand with a copy to this target: it brings the key"
	case errors.Is(err, errNoNote) && w.Count == 0:
		w.Error = ""
	case errors.Is(err, errNoNote):
		// Taken away, or a folder where the drive is not mounted
		w.Error = "the active server's sign of life is gone from the target"
	default:
		w.Error = err.Error()
	}
	if every := askEvery; now.Sub(w.AskedAt) >= every || w.AskError != "" {
		// After the read: a key that may not write still reads
		if err := leaveNote(ctx, t, key, note{Kind: noteStandby, From: me, To: server, Count: now.UnixMilli()}); err != nil {
			w.AskError = err.Error()
		} else {
			w.AskedAt, w.AskError = now, ""
		}
	}
}

// signs is what an active server knows of a place it leaves signs of life at.
type signs struct {
	lookedAt time.Time
	// ever says that a standby asked at this place since the start.
	wanted, ever bool
	count        int64
	failed       bool
}

// giveSigns leaves a sign of life on each target of the backup schedule where a
// standby of this server wants it. The server's own health check would answer:
// the database did just now.
func (s *Service) giveSigns(ctx context.Context) {
	if s.o.CopiesTo == nil {
		return
	}
	key, me := backup.StandbyKey(s.env()), backup.ServerID(s.o.Config.DataDir)
	if key == nil || me == "" {
		return
	}
	to, err := s.o.CopiesTo(ctx)
	if err != nil {
		return
	}
	_, asked, err := s.o.DB.GetConfig(ctx, askedKey)
	if err != nil {
		return
	}
	places := map[string]*signs{}
	done := make(chan struct{})
	for _, ts := range to {
		if places[ts.Place()] != nil {
			continue
		}
		at := s.places[ts.Place()]
		if at == nil {
			at = &signs{}
		}
		places[ts.Place()] = at
		// One target that does not answer keeps no sign from another
		go func() {
			defer func() { done <- struct{}{} }()
			err := s.giveSign(ctx, ts, key, me, at, asked)
			// A key that may only write is no fault of a server without a standby
			if err != nil && asked && !at.failed && ctx.Err() == nil {
				logging.Logf("failover", "WARN: leave a sign of life for the standby server on %s: %v", ts.Place(), err)
			}
			at.failed = err != nil
		}()
	}
	for range places {
		<-done
	}
	s.places = places
}

func (s *Service) giveSign(ctx context.Context, ts target.Settings, key []byte, me string, at *signs, asked bool) error {
	now := s.o.Now()
	every := lookForFirst
	if asked || at.ever {
		every = lookForStandby
	}
	look := now.Sub(at.lookedAt) >= every
	if !look && !at.wanted {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, noteTime)
	defer cancel()
	t, err := notes(ctx, ts, s.o.TargetOptions)
	if err != nil {
		return err
	}
	defer t.Close()
	if look {
		// Also after a look that fails: the next one is due as late
		at.lookedAt = now
		asks, err := notesFor(ctx, t, key, noteStandby, me)
		if err != nil {
			return err
		}
		at.wanted = false
		for _, n := range asks {
			at.wanted = at.wanted || now.Sub(time.UnixMilli(n.Count)).Abs() < asksFor
		}
		if at.ever = at.ever || at.wanted; at.wanted && !asked {
			if err := setConfig(ctx, s.o.DB, askedKey, "1", now); err != nil {
				return err
			}
		}
	}
	if !at.wanted {
		return nil
	}
	if at.count == 0 {
		// Goes on from its own last one, should the clock have been set back
		if last, err := readNote(ctx, t, key, noteAlive, me); err == nil {
			at.count = last.Count
		}
	}
	at.count = max(now.UnixMilli(), at.count+1)
	return leaveNote(ctx, t, key, note{Kind: noteAlive, From: me, Count: at.count})
}

// The reasons a WitnessHint has.
const (
	// HintSuggest: the automatic takeover is on from before there was a witness,
	// and nobody decided about it.
	HintSuggest = "suggest"
	// HintNotWorking: the witness is on, and no signs of life come although the
	// active server answers.
	HintNotWorking = "not_working"
	// HintAlive and HintAway: it keeps a takeover back.
	HintAlive = "alive"
	HintAway  = "away"
)

// WitnessHint is what Admin home says of a standby's witness: a reason, "" for
// nothing, and an error that goes with it.
func WitnessHint(ctx context.Context, db *store.DB, now time.Time) (reason, why string, err error) {
	set, err := Read(ctx, db)
	if err != nil || set.Role != RoleStandby || !set.AutoTakeOver {
		return "", "", err
	}
	if set.Witness == nil {
		return HintSuggest, "", nil
	}
	if !*set.Witness {
		return "", "", nil
	}
	st, err := LastSync(ctx, db)
	if err != nil {
		return "", "", err
	}
	w := st.Witness
	switch {
	case w.Waits == WitnessAlive:
		return HintAlive, "", nil
	case w.Waits == WitnessAway:
		return HintAway, w.Error, nil
	case w.OtherKey:
		return HintNotWorking, w.Error, nil
	case w.Since.IsZero() || now.Sub(w.Since) < settleIn:
		return "", "", nil
	case w.AskError != "":
		return HintNotWorking, w.AskError, nil
	case w.Count == 0, now.Sub(w.SeenAt) >= quietFor:
		return HintNotWorking, w.Error, nil
	}
	return "", "", nil
}
