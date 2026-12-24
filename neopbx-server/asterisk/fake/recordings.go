package fake

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// RecordingTone is the tone the fake writes into a recording while it is
// not muted. A muted span is silence, as in Asterisk.
const RecordingTone = 400.0

// recordingRate is the sample rate of the fake's recordings: 8 kHz, as
// Asterisk's "wav" format.
const recordingRate = 8000

var _ asterisk.Recordings = (*Fake)(nil)

// MuteRecording makes a live recording write silence, and a muted one sound
// again, as Asterisk 24 does.
func (f *Fake) MuteRecording(ctx context.Context, name string) error {
	return f.muteRecording(ctx, name, true)
}

// UnmuteRecording ends the silence of a muted recording.
func (f *Fake) UnmuteRecording(ctx context.Context, name string) error {
	return f.muteRecording(ctx, name, false)
}

func (f *Fake) muteRecording(ctx context.Context, name string, mute bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	op := "mute recording"
	if !mute {
		op = "unmute recording"
	}
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	r, ok := f.recordings[name]
	if !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Recording not found"}
	}
	// Asterisk 24 never finds a recording muted already, so each mute turns the
	// silence on or off; it does find one that is not
	now := f.clock.Now()
	if mute || r.askedMute {
		if r.mutedAt.IsZero() {
			r.mutedAt = now
		} else {
			r.muted = append(r.muted, [2]time.Time{r.mutedAt, now})
			r.mutedAt = time.Time{}
		}
	}
	r.askedMute = mute
	if mute {
		f.recordLocked("mute-recording %s", name)
	} else {
		f.recordLocked("unmute-recording %s", name)
	}
	return nil
}

// StoredRecording writes the file of a finished recording.
func (f *Fake) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	f.mu.Lock()
	data, ok := f.stored[name]
	err := f.checkLocked(ctx, "get stored recording")
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return &asterisk.Error{Op: "get stored recording", Kind: asterisk.ErrNotFound, Status: 404, Message: "Recording not found"}
	}
	_, err = w.Write(data)
	return err
}

// StoredRecordings lists the names of the recordings that have a file, also the
// ones that are still written, as Asterisk does.
func (f *Fake) StoredRecordings(ctx context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "list stored recordings"); err != nil {
		return nil, err
	}
	names := slices.AppendSeq(slices.Collect(maps.Keys(f.stored)), maps.Keys(f.recordings))
	slices.Sort(names)
	return slices.Compact(names), nil
}

// DeleteStoredRecording removes the file of a finished recording.
func (f *Fake) DeleteStoredRecording(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "delete stored recording"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	if _, ok := f.stored[name]; !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Recording not found"}
	}
	f.recordLocked("delete-stored-recording %s", name)
	delete(f.stored, name)
	return nil
}

// Store leaves a finished recording of the given length, as from before a
// restart.
func (f *Fake) Store(name string, length time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clock.Now()
	f.stored[name] = recordingFile(now.Add(-length), now, nil)
}

// Stored lists the names of the stored recordings.
func (f *Fake) Stored() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.stored))
	for name := range f.stored {
		out = append(out, name)
	}
	return out
}

// recordingFile is a WAV file (8 kHz, 16 bit, mono) from start to end with
// RecordingTone, silent in the muted spans.
func recordingFile(start, end time.Time, muted [][2]time.Time) []byte {
	n := int(end.Sub(start).Seconds() * recordingRate)
	if n < 0 {
		n = 0
	}
	pcm := make([]int16, n)
	for i := range pcm {
		at := start.Add(time.Duration(i) * time.Second / recordingRate)
		silent := false
		for _, m := range muted {
			if !at.Before(m[0]) && at.Before(m[1]) {
				silent = true
				break
			}
		}
		if !silent {
			pcm[i] = int16(8000 * math.Sin(2*math.Pi*RecordingTone*float64(i)/recordingRate))
		}
	}
	var b bytes.Buffer
	size := uint32(2 * len(pcm))
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, 36+size)
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(recordingRate), uint32(recordingRate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, size)
	_ = binary.Write(&b, binary.LittleEndian, pcm)
	return b.Bytes()
}

// LiveRecording reports whether a recording is still being written.
func (f *Fake) LiveRecording(ctx context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "get live recording"); err != nil {
		return false, err
	}
	_, ok := f.recordings[name]
	return ok || f.queuedLocked(name) >= 0, nil
}

// RecordingState is the state of a recording that runs or is queued
// (QueueRecordings).
func (f *Fake) RecordingState(ctx context.Context, name string) (asterisk.RecordingState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "get live recording"
	if err := f.checkLocked(ctx, op); err != nil {
		return "", err
	}
	f.recordLocked("recording-state %s", name)
	if r, ok := f.recordings[name]; ok {
		return r.State, nil
	}
	if f.queuedLocked(name) >= 0 {
		return asterisk.RecordingStateQueued, nil
	}
	return "", &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Recording not found"}
}

// queuedLocked is where a queued recording is among the late ones, -1 for none.
func (f *Fake) queuedLocked(name string) int {
	if !f.lateQueued {
		return -1
	}
	return slices.IndexFunc(f.lateRecords, func(r asterisk.RecordRequest) bool { return r.Name == name })
}
