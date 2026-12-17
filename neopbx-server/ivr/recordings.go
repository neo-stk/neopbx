package ivr

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Recordings keeps the greetings admins upload, as files Asterisk plays:
// 16-bit mono WAV at 8 kHz, one per menu and language, in a folder
// Asterisk reads at the same path (the spool folder, shared between the
// two containers).
type Recordings struct {
	Dir string
}

// The limits of an upload.
const (
	MaxUploadBytes = 50 << 20
	MaxLength      = 10 * time.Minute
)

// name is the file's name without the extension: ivr-<menu>-<language>,
// "default" for the greeting of every language.
func name(menu int64, language string) string {
	if language == "" {
		language = "default"
	}
	return "ivr-" + strconv.FormatInt(menu, 10) + "-" + language
}

// Media is what Asterisk plays for a recording: its path without the
// extension.
func (r *Recordings) Media(menu int64, language string) string {
	return "sound:" + filepath.Join(r.Dir, name(menu, language))
}

// Path is the recording's file.
func (r *Recordings) Path(menu int64, language string) string {
	return filepath.Join(r.Dir, name(menu, language)+".wav")
}

// Save converts an uploaded WAV file and keeps it, replacing the
// recording there was (Stage, then Commit).
func (r *Recordings) Save(menu int64, language string, upload []byte) error {
	st, err := r.Stage(menu, language, upload)
	if err != nil {
		return err
	}
	if err := st.Commit(); err != nil {
		st.Discard()
		return err
	}
	return nil
}

// Staged is a converted upload waiting next to the recording it replaces,
// under a temporary name: Commit puts it in place, Discard removes it and
// leaves the recording there was. So a change that fails after the upload
// (its database write) keeps the greeting the menu had (#385), and
// Asterisk never plays half a file.
type Staged struct {
	tmp, path string
}

// Stage converts an uploaded WAV file and writes it under a temporary
// name in the recordings' folder.
func (r *Recordings) Stage(menu int64, language string, upload []byte) (*Staged, error) {
	if len(upload) > MaxUploadBytes {
		return nil, ErrAudioTooLarge
	}
	out, err := Convert(upload)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(r.Dir, 0o750); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(r.Dir, ".upload-*")
	if err != nil {
		return nil, err
	}
	st := &Staged{tmp: tmp.Name(), path: r.Path(menu, language)}
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		st.Discard()
		return nil, err
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		st.Discard()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		st.Discard()
		return nil, err
	}
	return st, nil
}

// Commit puts the staged file in place of the recording.
func (s *Staged) Commit() error { return os.Rename(s.tmp, s.path) }

// Discard removes the staged file; the recording stays as it was.
func (s *Staged) Discard() { _ = os.Remove(s.tmp) }

// Read returns a recording's file.
func (r *Recordings) Read(menu int64, language string) ([]byte, error) {
	b, err := os.ReadFile(r.Path(menu, language))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrRecordingMissing
	}
	return b, err
}

// Remove deletes a recording; a missing one is no error.
func (r *Recordings) Remove(menu int64, language string) error {
	err := os.Remove(r.Path(menu, language))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RemoveAll deletes every recording of a menu.
func (r *Recordings) RemoveAll(menu int64) error {
	files, err := filepath.Glob(filepath.Join(r.Dir, "ivr-"+strconv.FormatInt(menu, 10)+"-*.wav"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Convert reads a WAV file of 8- or 16-bit PCM, mono or stereo, at 8 to
// 48 kHz, and writes it as 16-bit mono PCM at 8 kHz, the form Asterisk
// plays without converting. Other files are refused with ErrAudioInvalid.
func Convert(in []byte) ([]byte, error) {
	if len(in) < 12 || string(in[0:4]) != "RIFF" || string(in[8:12]) != "WAVE" {
		return nil, ErrAudioInvalid
	}
	var (
		format, channels, bits uint16
		rate                   uint32
		data                   []byte
		haveFmt                bool
	)
	for p := 12; p+8 <= len(in); {
		id := string(in[p : p+4])
		size := int(binary.LittleEndian.Uint32(in[p+4 : p+8]))
		body := p + 8
		if size < 0 || body+size > len(in) {
			if id == "data" {
				size = len(in) - body // a file cut short still plays
			} else {
				return nil, ErrAudioInvalid
			}
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, ErrAudioInvalid
			}
			f := in[body : body+size]
			format = binary.LittleEndian.Uint16(f[0:2])
			channels = binary.LittleEndian.Uint16(f[2:4])
			rate = binary.LittleEndian.Uint32(f[4:8])
			bits = binary.LittleEndian.Uint16(f[14:16])
			if format == 0xFFFE && size >= 26 {
				format = binary.LittleEndian.Uint16(f[24:26]) // the sub format of WAVE_FORMAT_EXTENSIBLE
			}
			haveFmt = true
		case "data":
			data = in[body : body+size]
		}
		p = body + size + size%2
	}
	if !haveFmt || data == nil || format != 1 || channels < 1 || channels > 2 || (bits != 8 && bits != 16) ||
		rate < 8000 || rate > 48000 {
		return nil, ErrAudioInvalid
	}
	width := int(bits/8) * int(channels)
	frames := len(data) / width
	if frames == 0 {
		return nil, ErrAudioInvalid
	}
	if time.Duration(frames)*time.Second/time.Duration(rate) > MaxLength {
		return nil, ErrAudioTooLarge
	}
	sample := func(i int) float64 {
		var sum float64
		for c := 0; c < int(channels); c++ {
			off := i*width + c*int(bits/8)
			if bits == 8 {
				sum += float64(int(data[off])-128) * 256
			} else {
				sum += float64(int16(binary.LittleEndian.Uint16(data[off:])))
			}
		}
		return sum / float64(channels)
	}
	// Each output sample is the mean of the input samples it covers, a
	// simple low-pass that keeps speech clear at 8 kHz.
	const outRate = 8000
	n := int(int64(frames) * outRate / int64(rate))
	var buf bytes.Buffer
	buf.Grow(44 + 2*n)
	writeHeader(&buf, n)
	step := float64(rate) / outRate
	for i := 0; i < n; i++ {
		from := int(float64(i) * step)
		to := int(float64(i+1) * step)
		if to <= from {
			to = from + 1
		}
		if to > frames {
			to = frames
		}
		var sum float64
		for j := from; j < to; j++ {
			sum += sample(j)
		}
		v := sum / float64(to-from)
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		_ = binary.Write(&buf, binary.LittleEndian, int16(v))
	}
	return buf.Bytes(), nil
}

func writeHeader(b *bytes.Buffer, samples int) {
	put := func(v any) { _ = binary.Write(b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	put(uint32(36 + 2*samples))
	b.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(1))
	put(uint32(8000))
	put(uint32(16000))
	put(uint16(2))
	put(uint16(16))
	b.WriteString("data")
	put(uint32(2 * samples))
}

// Length is how long a converted recording plays.
func Length(wav []byte) time.Duration {
	if len(wav) < 44 {
		return 0
	}
	return time.Duration(len(wav)-44) * time.Second / 16000
}
