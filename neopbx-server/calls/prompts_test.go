//go:build calls

package calls_test

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
	"github.com/neo-stk/neopbx/neopbx-server/prompts"
	"github.com/neo-stk/neopbx/neopbx-server/prompts/pack"
)

// promptPack is a sound pack with one German prompt, read from testdata,
// installed where the server would install it.
const promptPackDir = "/var/lib/neopbx/media/sounds/calltest-000000000001"

func promptSetup(t *testing.T) (*prompts.Library, audio.Encoded, []sandbox.Upload) {
	t.Helper()
	raw, err := os.ReadFile("testdata/unavailable-person-de.wav")
	must(t, err)
	sig, err := audio.ReadWAV(raw, time.Minute)
	must(t, err)
	enc := audio.Encode(sig)
	m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: "calltest", Version: "000000000001", Language: "de",
		Formats: audio.Formats, Sounds: []pack.Sound{{ID: "unavailable.person", Key: "unavailable.person", DurationMS: enc.DurationMS}}}
	files := map[string][]byte{}
	for f, b := range enc.Files {
		files["neopbx/media/sounds/calltest-000000000001/"+m.FilePath("unavailable.person", f)] = b
	}
	lib := prompts.NewLibrary(prompts.MustLoad())
	lib.SetPacks([]*pack.Installed{{Manifest: m, Dir: promptPackDir}})
	return lib, enc, []sandbox.Upload{{Dir: "/var/lib", Files: files}}
}

// envelope is the level of each 20 ms block of 8 kHz audio in dBFS, with
// silence held at -55 dB.
func envelope(levels []float64) []float64 {
	out := make([]float64, len(levels))
	for i, l := range levels {
		out[i] = math.Max(-55, 20*math.Log10(math.Max(l, 1)/32768))
	}
	return out
}

func blockLevels(pcm []int16) []float64 {
	var out []float64
	for i := 0; i+160 <= len(pcm); i += 160 {
		sum := 0.0
		for _, s := range pcm[i : i+160] {
			sum += float64(s) * float64(s)
		}
		out = append(out, math.Sqrt(sum/160))
	}
	return out
}

// bestMatch slides want over got and returns the best Pearson correlation
// of the two envelopes and the block offset of want[0] in got. Up to
// maxClip blocks (capped at a tenth of want) may be missing at the start
// or end, because early media (183) can lose its first 20 ms frame while
// Asterisk opens the RTP stream.
func bestMatch(want, got []float64) (float64, int) {
	const maxClip = 5
	if len(want) == 0 {
		return -1.0, -1
	}
	clip := min(maxClip, len(want)/10)
	minOverlap := len(want) - clip
	if len(got) < minOverlap {
		return -1.0, -1
	}
	best, at := -1.0, -1
	for lag := -clip; lag <= len(got)-minOverlap; lag++ {
		ws, gs := 0, lag
		if lag < 0 {
			ws, gs = -lag, 0
		}
		n := min(len(want)-ws, len(got)-gs)
		if n < minOverlap {
			continue
		}
		if c := correlation(want[ws:ws+n], got[gs:gs+n]); c > best {
			best, at = c, lag
		}
	}
	return best, at
}

func correlation(a, b []float64) float64 {
	n := float64(len(a))
	var ma, mb float64
	for i := range a {
		ma += a[i]
		mb += b[i]
	}
	ma, mb = ma/n, mb/n
	var sab, saa, sbb float64
	for i := range a {
		sab += (a[i] - ma) * (b[i] - mb)
		saa += (a[i] - ma) * (a[i] - ma)
		sbb += (b[i] - mb) * (b[i] - mb)
	}
	if saa == 0 || sbb == 0 {
		return 0
	}
	return sab / math.Sqrt(saa*sbb)
}

// expected is what a phone should receive of the prompt in a codec, at
// 8 kHz as the phone farm analyses it.
func expected(enc audio.Encoded, codec string) []float64 {
	var pcm []int16
	switch codec {
	case "ulaw":
		for _, b := range enc.Files[audio.FormatULaw] {
			pcm = append(pcm, audio.ULawLinear(b))
		}
	case "g722":
		wide := audio.NewG722Decoder().Decode(nil, enc.Files[audio.FormatG722])
		for i := 0; i+1 < len(wide); i += 2 {
			pcm = append(pcm, int16((int32(wide[i])+int32(wide[i+1]))/2))
		}
	}
	return envelope(blockLevels(pcm))
}

func TestBestMatchAllowsShortEarlyMediaClip(t *testing.T) {
	_, enc, _ := promptSetup(t)
	want := expected(enc, "ulaw")
	if corr, at := bestMatch(want, want); corr < 0.999 || at != 0 {
		t.Fatalf("exact match: corr=%.3f at=%d", corr, at)
	}
	// Early media (183) can lose the first 20 ms frame while Asterisk opens
	// the RTP stream, leaving one fewer block than want (#633).
	if corr, at := bestMatch(want, want[1:]); corr < 0.999 || at != -1 {
		t.Fatalf("one leading block clipped: corr=%.3f at=%d", corr, at)
	}
	if corr, at := bestMatch(want, want[:len(want)-1]); corr < 0.999 || at != 0 {
		t.Fatalf("one trailing block clipped: corr=%.3f at=%d", corr, at)
	}
	padded := make([]float64, 0, len(want)+20)
	for range 10 {
		padded = append(padded, -55)
	}
	padded = append(padded, want...)
	for range 10 {
		padded = append(padded, -55)
	}
	if corr, at := bestMatch(want, padded); corr < 0.999 || at != 10 {
		t.Fatalf("padded match: corr=%.3f at=%d", corr, at)
	}
	// Heavy truncation must still fail.
	if corr, _ := bestMatch(want, want[10:]); corr >= 0.85 {
		t.Fatalf("10 leading blocks clipped should fail, got corr=%.3f", corr)
	}
	if corr, _ := bestMatch(want, want[:len(want)-10]); corr >= 0.85 {
		t.Fatalf("10 trailing blocks clipped should fail, got corr=%.3f", corr)
	}
}

// TestPromptReachesThePhone plays a prompt of a sound pack through the
// engine and Asterisk to a G.711 phone and a G.722 phone. Each must hear
// audio that is no phone tone, and what it hears must follow the file's
// loudness over time.
func TestPromptReachesThePhone(t *testing.T) {
	t.Parallel()
	lib, enc, uploads := promptSetup(t)
	player := prompts.Player{Library: lib, Languages: []string{"de"}}
	const kind engine.DestinationKind = "test-prompt"
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
			{ID: "gina", Number: "202", Name: "Gina Example", Devices: []calls.Device{{ID: "g1", Codecs: []phonefarm.Codec{phonefarm.G722}}}},
		},
		Resolve: func(n string) (engine.Destination, bool) {
			return engine.Destination{Kind: kind, Number: n}, n == "800"
		},
		Route: func(c *engine.Call, dest engine.Destination) engine.Application {
			if dest.Kind == kind {
				return player.Announce(prompts.Say("unavailable.person", nil))
			}
			return engine.DefaultRoute(20*time.Second)(c, dest)
		},
		Uploads: uploads,
	})
	for i, tc := range []struct {
		device, codec string
		farm          phonefarm.Codec
	}{
		{"a1", "ulaw", phonefarm.PCMU},
		{"g1", "g722", phonefarm.G722},
	} {
		ctx := pbx.Context()
		out, err := pbx.Phone(tc.device).Dial(ctx, "800")
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOtherAudio(ctx))
		// The announcement ends the call when it has played
		must(t, out.WaitEnded(ctx))
		rec, err := pbx.WaitEnded(ctx, []string{"c1", "c2"}[i])
		must(t, err)
		wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedBySystem)

		var got []float64
		for _, l := range out.Levels() {
			got = append(got, l.RMS)
		}
		want := expected(enc, tc.codec)
		corr, at := bestMatch(want, envelope(got))
		t.Logf("%s (%s): the received envelope matches the file's with %.3f at offset %d of %d", tc.device, tc.codec, corr, at, len(got))
		if corr < 0.85 {
			t.Errorf("%s (%s): what the phone heard does not follow the prompt (correlation %.3f)", tc.device, tc.codec, corr)
		}
	}
	pbx.AssertIdle(pbx.Context())
}
