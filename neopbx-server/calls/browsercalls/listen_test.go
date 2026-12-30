//go:build browsercalls

package browsercalls

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// listener keeps what a phone hears from "listen" to "heard", every 20 ms
// block of it. The phone itself keeps only the last five seconds.
type listener struct {
	call   *phonefarm.Call
	start  time.Time
	stop   chan struct{}
	done   chan struct{}
	blocks []phonefarm.Block
	rate   int
	before phonefarm.RTPStats
}

func (c *control) listen(id string, call *phonefarm.Call) {
	l := &listener{call: call, start: time.Now(), before: call.Stats(), stop: make(chan struct{}), done: make(chan struct{})}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listening[id] = l
	go func() {
		defer close(l.done)
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-l.stop:
				l.take()
				return
			case <-t.C:
				l.take()
			}
		}
	}()
}

func (l *listener) take() {
	last := l.start
	if n := len(l.blocks); n > 0 {
		last = l.blocks[n-1].At
	}
	got, rate := l.call.Received()
	for _, b := range got {
		if b.At.After(last) {
			l.blocks = append(l.blocks, b)
		}
	}
	if rate > 0 {
		l.rate = rate
	}
}

// heard is what a phone heard while it was listened to.
type heard struct {
	Seconds float64 `json:"seconds"`
	// Tone is the share of the time with the tone asked about.
	Tone float64 `json:"tone"`
	// Longest is the longest time without it, in ms, and Gaps are all from
	// 200 ms.
	Longest int64 `json:"longest"`
	Gaps    []gap `json:"gaps"`
	// Start is when it began, in milliseconds since the epoch, to compare it
	// with what the browser and Asterisk counted. Lost are the packets missing
	// from the numbers Asterisk gave them.
	Start int64 `json:"start"`
	Lost  int   `json:"lost"`
	// Silent and Mixed are the 20 ms blocks with nothing in them, and with
	// something else than the tone. What is missing beyond them never came.
	Silent int `json:"silent"`
	Mixed  int `json:"mixed"`
	// Others are the 20 ms blocks with another tone of the table in them.
	Others map[string]int `json:"others"`
}

// gap is a time without the tone, in ms from the start.
type gap struct {
	At int64 `json:"at"`
	MS int64 `json:"ms"`
}

func (c *control) heard(id string, hz float64) (heard, error) {
	c.mu.Lock()
	l := c.listening[id]
	delete(c.listening, id)
	c.mu.Unlock()
	if l == nil {
		return heard{}, errors.New("nobody listens to this call")
	}
	close(l.stop)
	<-l.done
	h := heardIn(l.blocks, l.rate, l.start, time.Now(), hz)
	h.Start, h.Lost = l.start.UnixMilli(), l.call.Stats().PacketsLost-l.before.PacketsLost
	return h, nil
}

// A tone counts as heard as Hears and HearsOnly count it.
const (
	allOfIt  = 0.8
	partOfIt = 0.25
	silent   = 150
)

func heardIn(blocks []phonefarm.Block, rate int, start, end time.Time, hz float64) heard {
	h := heard{Seconds: end.Sub(start).Seconds(), Others: map[string]int{}, Gaps: []gap{}}
	last, n := start, 0
	until := func(at time.Time) {
		d := at.Sub(last).Milliseconds()
		h.Longest = max(h.Longest, d)
		if d >= 200 {
			h.Gaps = append(h.Gaps, gap{last.Sub(start).Milliseconds(), d})
		}
	}
	for _, b := range blocks {
		if share(b.Samples, rate, hz) >= allOfIt {
			until(b.At)
			last = b.At
			n++
		} else if level(b.Samples) < silent {
			h.Silent++
		} else {
			h.Mixed++
		}
		for _, other := range phonefarm.Tones {
			if other != hz && share(b.Samples, rate, other) >= partOfIt {
				h.Others[toneName(other)]++
			}
		}
	}
	until(end)
	if want := end.Sub(start).Seconds() * 50; want > 0 {
		h.Tone = math.Min(1, float64(n)/want)
	}
	return h
}

func toneName(hz float64) string { return strconv.FormatFloat(hz, 'f', -1, 64) }

// share is how much of a block's energy is at one frequency (Goertzel). A
// block of silence has none.
func share(samples []int16, rate int, hz float64) float64 {
	var sum, s1, s2 float64
	k := 2 * math.Cos(2*math.Pi*hz/float64(rate))
	for _, v := range samples {
		x := float64(v)
		sum += x * x
		s1, s2 = x+k*s1-s2, s1
	}
	if level(samples) < silent {
		return 0
	}
	return 2 * (s1*s1 + s2*s2 - k*s1*s2) / (float64(len(samples)) * sum)
}

// level is the root mean square of a block.
func level(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(samples)))
}

// The report names a gap, a foreign tone and nothing where there is none.
func TestWhatAPhoneHeard(t *testing.T) {
	const rate = 8000
	start := time.Now()
	block := func(i int, freqs ...float64) phonefarm.Block {
		b := phonefarm.Block{At: start.Add(time.Duration(i+1) * 20 * time.Millisecond), Samples: make([]int16, rate/50)}
		for j := range b.Samples {
			for _, f := range freqs {
				b.Samples[j] += int16(8000 * math.Sin(2*math.Pi*f*float64(i*rate/50+j)/rate))
			}
		}
		return b
	}
	var all []phonefarm.Block
	for i := range 100 {
		all = append(all, block(i, 2700))
	}
	end := start.Add(2 * time.Second)
	if h := heardIn(all, rate, start, end, 2700); h.Tone < 0.99 || h.Longest > 20 || len(h.Gaps) != 0 || len(h.Others) != 0 {
		t.Errorf("one tone all the time: %+v", h)
	}
	for i := 40; i < 60; i++ {
		all[i] = block(i)
	}
	for i := 85; i < 95; i++ {
		all[i] = block(i)
	}
	all[80] = block(80, 2700, 1700)
	if h := heardIn(all, rate, start, end, 2700); h.Longest != 420 || !slices.Equal(h.Gaps, []gap{{800, 420}, {1700, 220}}) || h.Silent != 30 || h.Mixed != 1 || h.Others[toneName(1700)] != 1 || len(h.Others) != 1 {
		t.Errorf("400 ms of silence and one block with another tone: %+v", h)
	}
	if h := heardIn(nil, rate, start, end, 2700); h.Tone != 0 || h.Longest != 2000 {
		t.Errorf("nothing at all: %+v", h)
	}
}
