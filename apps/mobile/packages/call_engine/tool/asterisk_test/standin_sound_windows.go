package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The app's microphone and speaker on Windows: Windows' own wave functions, which run on every processor.
// The one virtual cable there is gives both (tool/windows_sound_devices.ps1): what anybody plays on it, the
// app too, its input hears.
const oneSoundDevice = true

var (
	winmm                       = windows.NewLazySystemDLL("winmm.dll")
	waveOutGetNumDevs           = winmm.NewProc("waveOutGetNumDevs")
	waveOutGetDevCaps           = winmm.NewProc("waveOutGetDevCapsW")
	waveOutOpen                 = winmm.NewProc("waveOutOpen")
	waveOutPrepareHeader        = winmm.NewProc("waveOutPrepareHeader")
	waveOutWrite                = winmm.NewProc("waveOutWrite")
	waveInGetNumDevs            = winmm.NewProc("waveInGetNumDevs")
	waveInGetDevCaps            = winmm.NewProc("waveInGetDevCapsW")
	waveInOpen                  = winmm.NewProc("waveInOpen")
	waveInPrepareHeader         = winmm.NewProc("waveInPrepareHeader")
	waveInAddBuffer             = winmm.NewProc("waveInAddBuffer")
	waveInStart                 = winmm.NewProc("waveInStart")
	pcm48kMono                  = waveFormat{tag: 1, channels: 1, rate: audioRate, bytesPerSecond: audioRate * 2, align: 2, bits: 16}
	errNoSuchSound              = errors.New("no such sound device")
	waveBuffers                 = 12
	waveHeaderDone       uint32 = 1
)

// waveFormat is WAVEFORMATEX.
type waveFormat struct {
	tag, channels        uint16
	rate, bytesPerSecond uint32
	align, bits, extra   uint16
}

// waveHeader is WAVEHDR.
type waveHeader struct {
	data          *byte
	length        uint32
	recorded      uint32
	user          uintptr
	flags         uint32
	loops         uint32
	next, reserve uintptr
}

// waveCaps is the start of WAVEOUTCAPSW and WAVEINCAPSW, and room for the rest.
type waveCaps struct {
	maker, product uint16
	version        uint32
	name           [32]uint16
	rest           [32]byte
}

// waveDevice is the number of the device whose name begins with name; size is that of its description. Windows cuts names at 31 characters.
func waveDevice(count, caps *windows.LazyProc, size uintptr, name string) (uintptr, error) {
	n, _, _ := count.Call()
	seen := []string{}
	for i := range n {
		var c waveCaps
		if r, _, _ := caps.Call(i, uintptr(unsafe.Pointer(&c)), size); r != 0 {
			seen = append(seen, fmt.Sprintf("device %d does not say its name (%d)", i, r))
			continue
		}
		have := windows.UTF16ToString(c.name[:])
		if strings.HasPrefix(have, name) {
			return i, nil
		}
		seen = append(seen, have)
	}
	return 0, fmt.Errorf("%w: %q, there are %q", errNoSuchSound, name, seen)
}

// waveStream is one open device with its buffers, used in turn.
type waveStream struct {
	handle  uintptr
	headers []*waveHeader
	data    [][]byte
	at      int
	give    *windows.LazyProc
	unread  []byte
}

func openWave(open, prepare, give *windows.LazyProc, device uintptr) (*waveStream, error) {
	s := &waveStream{give: give}
	if r, _, _ := open.Call(uintptr(unsafe.Pointer(&s.handle)), device, uintptr(unsafe.Pointer(&pcm48kMono)), 0, 0, 0); r != 0 {
		return nil, fmt.Errorf("the sound device does not open (%d)", r)
	}
	for range waveBuffers {
		b := make([]byte, blockSamples*2)
		h := &waveHeader{data: &b[0], length: uint32(len(b))}
		if r, _, _ := prepare.Call(s.handle, uintptr(unsafe.Pointer(h)), unsafe.Sizeof(*h)); r != 0 {
			return nil, fmt.Errorf("the sound device takes no buffer (%d)", r)
		}
		s.headers = append(s.headers, h)
		s.data = append(s.data, b)
	}
	return s, nil
}

func (s *waveStream) hand(i int) error {
	if r, _, _ := s.give.Call(s.handle, uintptr(unsafe.Pointer(s.headers[i])), unsafe.Sizeof(waveHeader{})); r != 0 {
		return fmt.Errorf("the sound device takes no sound (%d)", r)
	}
	return nil
}

// done waits until the device is through with the buffer whose turn it is.
func (s *waveStream) done() error {
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(2 * time.Millisecond) {
		if atomic.LoadUint32(&s.headers[s.at].flags)&waveHeaderDone != 0 {
			return nil
		}
	}
	return errors.New("the sound device stands still")
}

type wavePlayer struct {
	s    *waveStream
	used int
}

func (p *wavePlayer) Write(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		if p.used >= len(p.s.headers) {
			if err := p.s.done(); err != nil {
				return n, err
			}
		}
		k := copy(p.s.data[p.s.at], b)
		p.s.headers[p.s.at].length = uint32(k)
		if err := p.s.hand(p.s.at); err != nil {
			return n, err
		}
		p.s.at = (p.s.at + 1) % len(p.s.headers)
		p.used++
		b, n = b[k:], n+k
	}
	return n, nil
}

type waveRecorder struct{ s *waveStream }

func (r *waveRecorder) Read(b []byte) (int, error) {
	s := r.s
	if len(s.unread) == 0 {
		if err := s.done(); err != nil {
			return 0, err
		}
		s.unread = append([]byte(nil), s.data[s.at][:s.headers[s.at].recorded]...)
		if err := s.hand(s.at); err != nil {
			return 0, err
		}
		s.at = (s.at + 1) % len(s.headers)
	}
	n := copy(b, s.unread)
	s.unread = s.unread[n:]
	return n, nil
}

// openSound gives the cable to play into and to listen to: CALL_ENGINE_MIC_DEVICE and
// CALL_ENGINE_SPEAKER_DEVICE are how the names of its two ends begin.
func openSound(context.Context) (io.Writer, io.Reader, error) {
	out, err := waveDevice(waveOutGetNumDevs, waveOutGetDevCaps, 84, os.Getenv("CALL_ENGINE_MIC_DEVICE"))
	if err != nil {
		return nil, nil, fmt.Errorf("microphone: %w", err)
	}
	in, err := waveDevice(waveInGetNumDevs, waveInGetDevCaps, 80, os.Getenv("CALL_ENGINE_SPEAKER_DEVICE"))
	if err != nil {
		return nil, nil, fmt.Errorf("speaker: %w", err)
	}
	play, err := openWave(waveOutOpen, waveOutPrepareHeader, waveOutWrite, out)
	if err != nil {
		return nil, nil, fmt.Errorf("microphone: %w", err)
	}
	record, err := openWave(waveInOpen, waveInPrepareHeader, waveInAddBuffer, in)
	if err != nil {
		return nil, nil, fmt.Errorf("speaker: %w", err)
	}
	for i := range record.headers {
		if err := record.hand(i); err != nil {
			return nil, nil, fmt.Errorf("speaker: %w", err)
		}
	}
	if r, _, _ := waveInStart.Call(record.handle); r != 0 {
		return nil, nil, fmt.Errorf("speaker: it does not record (%d)", r)
	}
	return &wavePlayer{s: play}, &waveRecorder{s: record}, nil
}
