package found

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The kinds of file.
const (
	KindVoicemail = "voicemail"
	KindGreeting  = "greeting"
	KindFax       = "fax"
	KindRecording = "recording"
	KindPrompt    = "prompt"
	KindChatFile  = "chat_file"
	// KindMeetingRecording, KindMusic and KindMenuGreeting are never deleted for lacking an
	// entry, also later.
	KindMeetingRecording = "meeting_recording"
	KindMusic            = "music"
	KindMenuGreeting     = "menu_greeting"
)

// Item is a file without an entry: on the server, as a copy on a backup
// target, or both.
type Item struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// File is the file in the media folder, else the copy's name.
	File      string     `json:"file"`
	SizeBytes int64      `json:"size_bytes"`
	MadeAt    httpx.Time `json:"made_at"`
	OnServer  bool       `json:"on_server"`
	// TargetID and Target name the target with its copy, "" for none.
	TargetID string `json:"target_id"`
	Target   string `json:"target"`
	// Into names the mailbox or the fax box it belongs to, "" for none.
	Into     string `json:"into"`
	CanAdopt bool   `json:"can_adopt"`
	// Reason is why it cannot be taken back, "" for one that can.
	Reason string `json:"reason"`

	// Copy is the copy's name, Box the box's id, for the source.
	Copy string `json:"-"`
	Box  int64  `json:"-"`
	// Made: this server made the copy, as far as its name and its size say.
	Made bool `json:"-"`
}

// The reasons of an item that cannot be taken back.
const (
	// ReasonNoOwner: nothing says whose it is, or whose it was is gone.
	ReasonNoOwner = "no_owner"
	// ReasonUnproven: nothing shows that this server made the copy.
	ReasonUnproven = "unproven"
)

// Copied reports the id of the target with the item's copy.
func (it Item) Copied() (int64, bool) {
	id, err := strconv.ParseInt(it.TargetID, 10, 64)
	return id, err == nil && it.Copy != ""
}

// AddCopy notes a copy on a target and reports whether it did: the first one
// this server made counts, else the first one.
func (it *Item) AddCopy(t TargetRef, name string, size int64, made bool) bool {
	if it.Copy != "" && (it.Made || !made) {
		return false
	}
	it.TargetID, it.Target, it.Copy, it.Made = strconv.FormatInt(t.ID, 10), t.Name, name, made
	if !it.OnServer {
		it.File, it.SizeBytes = name, size
	}
	return true
}

// TargetRef is a backup target to look on.
type TargetRef struct {
	ID   int64
	Name string
}

// NotLooked is a place that could not be looked at, "" for the server.
type NotLooked struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

// Source is a feature with files.
type Source interface {
	// Kinds are the kinds of its items.
	Kinds() []string
	// Find lists its files without an entry. It changes nothing.
	Find(ctx context.Context, g Gap, targets []TargetRef) ([]Item, []NotLooked, error)
	// Adopt makes the entry of an item.
	Adopt(ctx context.Context, g Gap, it Item) error
	// Remove deletes the item's file and its copy; one that has an entry by
	// now is ErrGone.
	Remove(ctx context.Context, it Item) error
}

// The refusals of an item. Each code has the text api_errors.<code>.
var (
	ErrGone = &Problem{"found_file_gone"}
	// ErrHasEntry is ErrGone for one that stays in the list, as it can
	// still be taken back.
	ErrHasEntry   = &Problem{"found_file_gone"}
	ErrUnreadable = &Problem{"found_file_unreadable"}
	ErrNoOwner    = &Problem{"found_file_no_owner"}
	// ErrChanged: the copy is not the file the server archived.
	ErrChanged = &Problem{"found_file_changed"}
)

// Problem is a refusal with its code.
type Problem struct{ Code string }

func (p *Problem) Error() string { return "found: " + p.Code }

// Code is the code of an item's error.
func Code(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return "found_file_failed"
}

// Every is how often the server looks.
const Every = time.Hour

// MinAge is how old a file is before it counts: one that is written now has
// its entry in a moment.
const MinAge = time.Hour

// Result is what the last look found.
type Result struct {
	Gap *Gap
	// LookedAt is zero before the first look.
	LookedAt  time.Time
	Items     []Item
	NotLooked []NotLooked
}

// Options of a Service.
type Options struct {
	DB      *store.DB
	Targets func(ctx context.Context) ([]TargetRef, error)
	Sources []Source
	Now     func() time.Time
}

// Service finds the files and does with them what an admin says.
type Service struct {
	o Options
	// work is held by a look and by a change, mu for the result
	work sync.Mutex
	mu   sync.Mutex
	last Result
}

// New makes a Service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Run looks soon after the start and then every hour.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTimer(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.Scan(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("backup", "WARN: looking for files without an entry: %v", err)
		}
		t.Reset(Every)
	}
}

// Scan looks for files without an entry, while a restore may have left some.
func (s *Service) Scan(ctx context.Context) error {
	s.work.Lock()
	defer s.work.Unlock()
	return s.scan(ctx)
}

func (s *Service) scan(ctx context.Context) error {
	g, there, err := Current(ctx, s.o.DB)
	if err != nil {
		return err
	}
	if !there {
		s.set(Result{})
		return nil
	}
	targets, err := s.o.Targets(ctx)
	if err != nil {
		return err
	}
	out := Result{Gap: &g, LookedAt: s.o.Now()}
	for _, src := range s.o.Sources {
		items, not, err := src.Find(ctx, g, targets)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			logging.Logf("backup", "WARN: looking for files without an entry (%s): %v", src.Kinds()[0], err)
			not = append(not, NotLooked{Kind: src.Kinds()[0]})
		}
		for i := range items {
			if !g.Ours(items[i]) {
				items[i].CanAdopt, items[i].Into, items[i].Reason = false, "", ""
			}
			if !items[i].CanAdopt && items[i].Reason == "" {
				items[i].Reason = ReasonNoOwner
			}
		}
		out.Items, out.NotLooked = append(out.Items, items...), append(out.NotLooked, not...)
	}
	slices.SortStableFunc(out.Items, func(a, b Item) int { return b.MadeAt.Compare(a.MadeAt.Time) })
	if len(out.Items) == 0 && len(out.NotLooked) == 0 && !g.Holds(s.o.Now()) {
		// Nothing is left of the restore
		s.set(Result{})
		return s.o.DB.DeleteConfig(ctx, gapKey)
	}
	s.set(out)
	return nil
}

func (s *Service) set(r Result) {
	s.mu.Lock()
	s.last = r
	s.mu.Unlock()
}

// Last is what the last look found, without what was taken in or removed
// since.
func (s *Service) Last() Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.last
	r.Items = slices.Clone(r.Items)
	return r
}

// Failure is an item that stayed as it was, and why.
type Failure struct {
	ID  string
	Err error
}

// Adopt makes entries for the items with these ids.
func (s *Service) Adopt(ctx context.Context, ids []string, actor auditlog.Actor) (done int, failed []Failure, err error) {
	return s.each(ctx, ids, actor, "backup.files_adopted", func(it Item) string { return it.Into }, func(src Source, g Gap, it Item) error {
		if it.Reason == ReasonUnproven {
			return ErrChanged
		}
		if !it.CanAdopt {
			return ErrNoOwner
		}
		return src.Adopt(ctx, g, it)
	})
}

// Remove deletes the items with these ids for good. The audit log names them
// before the first one goes.
func (s *Service) Remove(ctx context.Context, ids []string, actor auditlog.Actor) (done int, failed []Failure, err error) {
	return s.each(ctx, ids, actor, "backup.files_removed", func(it Item) string { return it.Target }, func(src Source, _ Gap, it Item) error { return src.Remove(ctx, it) })
}

// each does it with the items with these ids, after the audit entry with
// each file and its place: the box it goes to, or the target with its copy.
func (s *Service) each(ctx context.Context, ids []string, actor auditlog.Actor, action string, place func(Item) string, do func(Source, Gap, Item) error) (int, []Failure, error) {
	s.work.Lock()
	defer s.work.Unlock()
	g, there, err := Current(ctx, s.o.DB)
	if err != nil {
		return 0, nil, err
	}
	have := map[string]Item{}
	for _, it := range s.Last().Items {
		have[it.ID] = it
	}
	var list []Item
	var failed []Failure
	var files []string
	for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
		it, ok := have[id]
		if !ok || !there {
			failed = append(failed, Failure{id, ErrGone})
			continue
		}
		file := it.File
		if to := place(it); to != "" {
			file += " (" + to + ")"
		}
		list, files = append(list, it), append(files, file)
	}
	if len(list) == 0 {
		return 0, failed, nil
	}
	if err := auditlog.Write(ctx, s.o.DB, actor, auditlog.Entry{Action: action, TargetType: "backup",
		Details: map[string]any{"count": len(list), "files": files}}); err != nil {
		return 0, nil, err
	}
	done := map[string]bool{}
	for _, it := range list {
		i := slices.IndexFunc(s.o.Sources, func(src Source) bool { return slices.Contains(src.Kinds(), it.Kind) })
		err := do(s.o.Sources[i], g, it)
		if err == nil || errors.Is(err, ErrGone) {
			done[it.ID] = true
		}
		if err != nil {
			logging.Logf("backup", "WARN: a file without an entry stays as it is (%s): %v", it.File, err)
			failed = append(failed, Failure{it.ID, err})
		}
	}
	s.mu.Lock()
	n := len(s.last.Items)
	s.last.Items = slices.DeleteFunc(slices.Clone(s.last.Items), func(it Item) bool { return done[it.ID] })
	n -= len(s.last.Items)
	s.mu.Unlock()
	for _, f := range failed {
		if done[f.ID] {
			n--
		}
	}
	return n, failed, nil
}
