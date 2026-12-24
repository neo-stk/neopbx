package recording

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// A stereo recording holds each side by itself, and Asterisk may begin one late,
// or never. The file has silence there, which sounds like a person who said
// nothing, so the recording says which side is missing, from when and until when
// (#2984).

// sideMissing is how long a side has to be missing to be named.
const sideMissing = time.Second

// The sides of a recording, as its From and To.
const (
	SideFrom = "from"
	SideTo   = "to"
)

// MissingSide is a stretch of a recording that lacks one of its sides, from the
// start of the file. ToMS is nil when it is missing to the end.
type MissingSide struct {
	Side   string `json:"side"`
	FromMS int64  `json:"from_ms"`
	ToMS   *int64 `json:"to_ms"`
}

// stretch is an element of the row's pauses. One with a side is no pause, but
// where that side is missing; ToMS is -1 then for the end of the file.
type stretch struct {
	FromMS int64  `json:"from_ms"`
	ToMS   int64  `json:"to_ms"`
	Side   string `json:"side,omitempty"`
}

func storedStretches(pauses []Pause, missing []MissingSide) string {
	out := []stretch{}
	for _, p := range pauses {
		out = append(out, stretch{FromMS: p.FromMS, ToMS: p.ToMS})
	}
	for _, m := range missing {
		x := stretch{FromMS: m.FromMS, ToMS: -1, Side: m.Side}
		if m.ToMS != nil {
			x.ToMS = *m.ToMS
		}
		out = append(out, x)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// stretchesOf reads what storedStretches wrote; both lists are never nil.
func stretchesOf(stored string) (pauses []Pause, missing []MissingSide) {
	var all []stretch
	_ = json.Unmarshal([]byte(stored), &all)
	pauses, missing = []Pause{}, []MissingSide{}
	for _, x := range all {
		if x.Side == "" {
			pauses = append(pauses, Pause{FromMS: x.FromMS, ToMS: x.ToMS})
			continue
		}
		m := MissingSide{Side: x.Side, FromMS: x.FromMS}
		if x.ToMS >= 0 {
			m.ToMS = &x.ToMS
		}
		missing = append(missing, m)
	}
	return pauses, missing
}

// sideOf is the side a track holds by its name, "" for a mixed one.
func sideOf(name string) string {
	track := name[strings.LastIndexByte(name, '-')+1:]
	switch {
	case strings.HasPrefix(track, "1"):
		return SideFrom
	case strings.HasPrefix(track, "2"):
		return SideTo
	}
	return ""
}

// missingSides says where a stereo span that ends now lacks a side. first is
// when its file begins.
func (sp *span) missingSides(first, now time.Time) []MissingSide {
	if !sp.stereo || first.IsZero() {
		return nil
	}
	var out []MissingSide
	for _, t := range sp.tracks {
		side := sideOf(t.name)
		// had is until when the side was recorded, zero when nobody knows
		had := first
		gap := func(to time.Time) {
			if had.IsZero() || to.Sub(had) < sideMissing {
				return
			}
			m := MissingSide{Side: side, FromMS: had.Sub(first).Milliseconds()}
			if to != now {
				ms := to.Sub(first).Milliseconds()
				m.ToMS = &ms
			}
			out = append(out, m)
		}
		for _, p := range append(t.earlier[:len(t.earlier):len(t.earlier)], piece{started: t.started, ended: t.ended}) {
			if !p.started.IsZero() {
				gap(p.started)
				had = p.ended
			}
		}
		if t.started.IsZero() || !t.ended.IsZero() {
			gap(now)
		}
	}
	return out
}

// lostSides notes the sides of a recording whose file Asterisk does not have.
func (s *Service) lostSides(ctx context.Context, id string, lost, all []trackInfo) {
	var stored string
	if err := s.o.Store.QueryRow(ctx, `SELECT pauses FROM recordings WHERE id = ?`, id).Scan(&stored); err != nil {
		return // deleted meanwhile
	}
	pauses, missing := stretchesOf(stored)
	n := len(missing)
	for _, t := range lost {
		side := sideOf(t.Name)
		if side == "" {
			continue
		}
		m := MissingSide{Side: side, FromMS: t.OffsetMS}
		for _, x := range all {
			if sideOf(x.Name) == side && x.OffsetMS > t.OffsetMS && (m.ToMS == nil || x.OffsetMS < *m.ToMS) {
				m.ToMS = &x.OffsetMS
			}
		}
		if !slices.ContainsFunc(missing, func(x MissingSide) bool { return x.Side == m.Side && x.FromMS == m.FromMS }) {
			missing = append(missing, m) // else noted before the server stopped
		}
	}
	if len(missing) == n {
		return
	}
	if _, err := s.o.Store.Exec(ctx, `UPDATE recordings SET pauses = ? WHERE id = ?`, storedStretches(pauses, missing), id); err != nil {
		s.log.Error("could not save which side a recording lacks", "recording", id, "err", err)
	}
}
