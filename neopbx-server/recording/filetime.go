package recording

import (
	"os"
	"time"
)

// The file of a mixed recording keeps the time of the call: Asterisk writes
// silence while somebody presses a key (docker/asterisk/recorder-time.patch,
// #2996). An Asterisk from before that writes nothing meanwhile, so its file runs
// behind the clock by the length of each key, and a cut made by the clock would
// leave that much too much in it. There the server takes the keys off the cut. It
// does not know their length in the file to the millisecond, so it takes a little
// more: the file may lack its last moments, and holds nothing from after the cut.
// A stereo recording has a track per person, which no key shortens.

const (
	// shortestKey is what Asterisk makes of a shorter key.
	shortestKey = 100 * time.Millisecond
	// keyMargin is taken off for each key on top of its length: Asterisk drops
	// whole pieces of 20 ms, one of them at each end.
	keyMargin = 40 * time.Millisecond
)

// SetFileTime sets how the service learns that Asterisk's mixed files keep
// their time while keys are pressed. Without it, or while fn does not know, they
// do not.
func (s *Service) SetFileTime(fn func() bool) { s.fileTime.Store(&fn) }

// keyLoss is what a key that was pressed takes out of a mixed file, a little
// more rather than less, 0 when nothing.
func (s *Service) keyLoss(pressed time.Duration) time.Duration {
	if fn := s.fileTime.Load(); fn != nil && *fn != nil && (*fn)() {
		return 0
	}
	return max(pressed, shortestKey) + keyMargin
}

// fileCut says where a recording's file ends.
type fileCut struct {
	// LimitMS is its longest length, 0 for no limit; Lost is left out in it.
	LimitMS int64
	Lost    time.Duration
	// Began and Over are when Asterisk began and ended the one track of a mixed
	// file, zero when nobody knows.
	Began, Over time.Time
}

func (e *ended) cutAt(over time.Time) fileCut {
	return fileCut{LimitMS: e.LimitMS, Lost: e.Lost, Began: e.Began, Over: over}
}

// cutAt is the length a file is cut at, 0 for none. The file of an Asterisk that
// writes nothing while keys are pressed is measured: what it is shorter than the
// time Asterisk recorded, and the server has not heard of, comes off as well, such
// as a key that was still held at the cut or was pressed while no server ran.
// earlier reports that something did.
func (s *Service) cutAt(parts []track, cut fileCut) (limitMS int64, earlier bool) {
	if cut.LimitMS <= 0 || len(parts) != 1 || cut.Began.IsZero() || !cut.Over.After(cut.Began) || s.keyLoss(0) == 0 {
		return cut.LimitMS, false
	}
	f, err := os.Open(parts[0].Path)
	if err != nil {
		return cut.LimitMS, false
	}
	defer f.Close()
	info, err := readWAVHeader(f)
	if err != nil {
		return cut.LimitMS, false
	}
	has := time.Duration(info.DataBytes/int64(2*info.Channels)) * time.Second / time.Duration(info.Rate)
	more := (cut.Over.Sub(cut.Began) - has - cut.Lost).Milliseconds()
	if more <= 0 {
		return cut.LimitMS, false
	}
	return max(1, cut.LimitMS-more), true
}
