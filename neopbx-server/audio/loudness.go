package audio

import "math"

// Loudness is the integrated loudness of a mono signal in LUFS, measured
// as ITU-R BS.1770-4 and EBU R128 describe it: K-weighting, 400 ms blocks
// that overlap by 75 percent, an absolute gate at -70 LUFS and a relative
// gate 10 LU below the loudness of the blocks above it. A signal shorter
// than one block is measured as one block. Silence is -Inf.
//
// The K-weighting filters are computed for the signal's own rate from the
// analog prototype, as libebur128 does, so 8 and 16 kHz are measured
// without resampling.
func Loudness(s Signal) float64 {
	if len(s.Samples) == 0 || s.Rate <= 0 {
		return math.Inf(-1)
	}
	weighted := kWeight(s)
	block := int(0.4 * float64(s.Rate))
	step := block / 4
	if step == 0 {
		return math.Inf(-1)
	}
	var powers []float64
	if len(weighted) < block {
		powers = append(powers, meanSquare(weighted))
	} else {
		for start := 0; start+block <= len(weighted); start += step {
			powers = append(powers, meanSquare(weighted[start:start+block]))
		}
	}
	gate := func(threshold float64) (float64, int) {
		sum, n := 0.0, 0
		for _, p := range powers {
			if p > 0 && blockLUFS(p) > threshold {
				sum += p
				n++
			}
		}
		return sum, n
	}
	sum, n := gate(-70)
	if n == 0 {
		return math.Inf(-1)
	}
	relative := blockLUFS(sum/float64(n)) - 10
	sum, n = gate(max(relative, -70))
	if n == 0 {
		return math.Inf(-1)
	}
	return blockLUFS(sum / float64(n))
}

func blockLUFS(power float64) float64 { return -0.691 + 10*math.Log10(power) }

func meanSquare(x []float64) float64 {
	sum := 0.0
	for _, v := range x {
		sum += float64(v * v)
	}
	return sum / float64(len(x))
}

// kWeight runs the two filters of BS.1770: a high shelf of about +4 dB
// above 1.5 kHz and a high pass at about 38 Hz.
func kWeight(s Signal) []float64 {
	fs := float64(s.Rate)
	// Stage 1, the shelf
	f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / fs)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf := biquad{
		b0: (vh + vb*k/q + k*k) / a0,
		b1: 2 * (k*k - vh) / a0,
		b2: (vh - vb*k/q + k*k) / a0,
		a1: 2 * (k*k - 1) / a0,
		a2: (1 - k/q + k*k) / a0,
	}
	// Stage 2, the high pass
	f0, q = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f0 / fs)
	a0 = 1 + k/q + k*k
	high := biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	return high.run(shelf.run(s.Samples))
}

type biquad struct{ b0, b1, b2, a1, a2 float64 }

func (f biquad) run(x []float64) []float64 {
	y := make([]float64, len(x))
	var x1, x2, y1, y2 float64
	for i, v := range x {
		out := float64(f.b0*v) + float64(f.b1*x1) + float64(f.b2*x2) - float64(f.a1*y1) - float64(f.a2*y2)
		x2, x1 = x1, v
		y2, y1 = y1, out
		y[i] = out
	}
	return y
}

// Normalize sets the signal's integrated loudness to target LUFS and keeps
// every sample at or below ceiling dBFS with a limiter: its gain falls
// ahead of a peak (look-ahead) and comes back over the release time. A
// silent signal comes back unchanged.
func Normalize(s Signal, target, ceiling float64) Signal {
	l := Loudness(s)
	if math.IsInf(l, -1) {
		return Signal{Rate: s.Rate, Samples: append([]float64(nil), s.Samples...)}
	}
	return Limit(s.Gain(target-l), ceiling)
}

// Limit keeps every sample at or below ceiling dBFS. The gain at each
// sample is the lowest gain any sample within 5 ms on either side needs,
// and it recovers towards 1 with a 60 ms time constant.
func Limit(s Signal, ceiling float64) Signal {
	c := math.Pow(10, ceiling/20)
	n := len(s.Samples)
	need := make([]float64, n)
	over := false
	for i, v := range s.Samples {
		need[i] = 1
		if a := math.Abs(v); a > c {
			need[i] = c / a
			over = true
		}
	}
	out := append([]float64(nil), s.Samples...)
	if !over {
		return Signal{Rate: s.Rate, Samples: out}
	}
	w := max(1, s.Rate*5/1000)
	window := slidingMin(need, w)
	release := 1 - math.Exp(-1/(0.06*float64(s.Rate)))
	g := 1.0
	for i := range out {
		g += (1 - g) * release
		g = min(g, window[i])
		out[i] = s.Samples[i] * g
	}
	return Signal{Rate: s.Rate, Samples: out}
}

// slidingMin is the minimum of x over [i-w, i+w] for every i, with a
// monotonic queue.
func slidingMin(x []float64, w int) []float64 {
	n := len(x)
	out := make([]float64, n)
	var q []int
	next := 0
	for i := range n {
		for ; next < n && next <= i+w; next++ {
			for len(q) > 0 && x[q[len(q)-1]] >= x[next] {
				q = q[:len(q)-1]
			}
			q = append(q, next)
		}
		for q[0] < i-w {
			q = q[1:]
		}
		out[i] = x[q[0]]
	}
	return out
}
