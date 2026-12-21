package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hajimehoshi/go-mp3"
)

// IsMP3 reports whether data starts like an MP3 file: an ID3 tag or an
// MPEG audio frame header.
func IsMP3(data []byte) bool {
	if len(data) >= 3 && string(data[:3]) == "ID3" {
		return true
	}
	return len(data) >= 2 && data[0] == 0xFF && data[1]&0xE0 == 0xE0
}

// ReadMP3 decodes an MP3 file (MPEG-1 and 2 layer III) to mono. The
// decoder is go-mp3, in plain Go. maxDuration limits how long the audio
// may play; zero means no limit.
func ReadMP3(data []byte, maxDuration time.Duration) (Signal, error) {
	d, err := mp3.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return Signal{}, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	rate := d.SampleRate()
	if rate < 8000 || rate > 48000 {
		return Signal{}, fmt.Errorf("%w: %d Hz", ErrFormat, rate)
	}
	limit := int64(-1)
	if maxDuration > 0 {
		// go-mp3 gives 16-bit stereo: four bytes per sample
		limit = int64(maxDuration/time.Millisecond) * int64(rate) / 1000 * 4
	}
	var out []float64
	if n := d.Length(); n > 0 && (limit < 0 || n <= limit) {
		// The decoder knows the length from the frames: one allocation
		// instead of a slice that grows to twice what it holds
		out = make([]float64, 0, n/4)
	}
	buf := make([]byte, 4*4096)
	total := int64(0)
	for {
		n, err := d.Read(buf)
		total += int64(n)
		if limit >= 0 && total > limit {
			return Signal{}, ErrTooLong
		}
		for i := 0; i+4 <= n; i += 4 {
			l := int16(binary.LittleEndian.Uint16(buf[i:]))
			r := int16(binary.LittleEndian.Uint16(buf[i+2:]))
			out = append(out, (float64(l)+float64(r))/65536)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Signal{}, fmt.Errorf("%w: %v", ErrFormat, err)
		}
	}
	if len(out) == 0 {
		return Signal{}, ErrEmpty
	}
	return Signal{Rate: rate, Samples: out}, nil
}

// Read reads a WAV or an MP3 file, whichever data is.
func Read(data []byte, maxDuration time.Duration) (Signal, error) {
	switch {
	case IsWAV(data):
		return ReadWAV(data, maxDuration)
	case IsMP3(data):
		return ReadMP3(data, maxDuration)
	}
	return Signal{}, ErrFormat
}
