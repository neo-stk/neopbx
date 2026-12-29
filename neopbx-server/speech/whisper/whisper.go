// Package whisper is NeoPBX's local speech-to-text engine: whisper.cpp's
// command line program, started as a helper process for each job and
// never linked into the server. The program and the models are optional
// downloads into the server's data folder (install.go); nothing is sent
// anywhere while a job runs.
//
// A job writes the audio into a folder of its own, starts the program
// through the server's own binary, which lowers its priority and limits
// its CPU time before it becomes the program (limited_linux.go), reads
// the JSON the program writes and removes the folder. The context ends a
// job that runs past its time budget.
package whisper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/speech"
)

// Program is the file name of the helper in the engine folder.
const Program = "whisper-cli"

// Engine runs the helper for one model.
type Engine struct {
	// Dir is the speech folder (Folder of the data folder).
	Dir string
	// Self is the server's binary, which starts the helper with its
	// limits; tests pass their own test binary.
	Self string
	// Model is the model to use.
	Model speech.Model
	// Threads, Nice and Budget are the job's limits.
	Threads int
	Nice    int
	Budget  time.Duration
}

// New makes the engine of the settings, ErrNotReady when the program or
// the model is not installed or the CPU cannot run the program.
func New(dir, self string, set speech.Settings) (*Engine, error) {
	m, ok := speech.ModelByName(set.Local.Model)
	if !ok {
		return nil, fmt.Errorf("%w: no model %q", speech.ErrNotReady, set.Local.Model)
	}
	st := Check(dir)
	if !st.EngineInstalled {
		return nil, fmt.Errorf("%w: the local engine is not installed", speech.ErrNotReady)
	}
	if !st.CPUSupported {
		return nil, fmt.Errorf("%w: this CPU cannot run the local engine", speech.ErrNotReady)
	}
	if !ModelInstalled(dir, m) {
		return nil, fmt.Errorf("%w: the model %s is not installed", speech.ErrNotReady, m.Name)
	}
	threads := set.Local.Threads
	if threads <= 0 {
		threads = DefaultThreads()
	}
	return &Engine{Dir: dir, Self: self, Model: m, Threads: threads, Nice: set.Local.Nice,
		Budget: time.Duration(set.Local.TimeBudgetSeconds) * time.Second}, nil
}

// DefaultThreads is half the server's CPUs, at least one and at most
// eight: the rest stays for calls.
func DefaultThreads() int {
	return min(max(runtime.NumCPU()/2, 1), 8)
}

// Factory is the registry's factory of the local engine.
func Factory(dir, self string) speech.Factory {
	return func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		if role != speech.RoleSpeechToText {
			return speech.Engine{}, speech.ErrUnsupported
		}
		e, err := New(dir, self, set)
		if err != nil {
			return speech.Engine{}, err
		}
		return speech.Engine{Name: speech.EngineLocal, Model: e.Model.Name, STT: e}, nil
	}
}

// Transcribe implements speech.Transcriber.
func (e *Engine) Transcribe(ctx context.Context, req speech.TranscribeRequest) (speech.Transcript, error) {
	tmp := filepath.Join(e.Dir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return speech.Transcript{}, err
	}
	work, err := os.MkdirTemp(tmp, "job-")
	if err != nil {
		return speech.Transcript{}, err
	}
	defer os.RemoveAll(work)
	in := filepath.Join(work, "audio.wav")
	if err := os.WriteFile(in, req.WAV, 0o600); err != nil {
		return speech.Transcript{}, err
	}
	lang := req.Language
	if lang == "" {
		lang = "auto"
	}
	args := []string{"-m", ModelPath(e.Dir, e.Model), "-f", in, "-l", lang, "-t", fmt.Sprint(e.Threads),
		"-np", "-oj", "-ojf", "-of", filepath.Join(work, "out")}
	budget := e.Budget
	if budget <= 0 {
		budget = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// The CPU limit is the budget for every thread, a second line behind
	// the context: a helper that hangs without using the CPU is ended by
	// the context, one that spins by the limit.
	cpu := uint64(budget.Seconds())*uint64(max(e.Threads, 1)) + 10
	cmd := exec.CommandContext(ctx, e.Self, limitedArgs(e.Nice, cpu, 1<<30, ProgramPath(e.Dir), args...)...)
	cmd.Dir = work
	var stderr bytes.Buffer
	cmd.Stderr = &capped{b: &stderr, max: 64 << 10}
	cmd.Stdout = &capped{b: &bytes.Buffer{}, max: 1 << 20}
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return speech.Transcript{}, speech.ErrBudget
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return speech.Transcript{}, ctxErr
		}
		return speech.Transcript{}, fmt.Errorf("whisper: %v: %s", err, lastLine(stderr.String()))
	}
	raw, err := os.ReadFile(filepath.Join(work, "out.json"))
	if err != nil {
		return speech.Transcript{}, fmt.Errorf("whisper: no output: %w", err)
	}
	t, err := Parse(raw)
	if err != nil {
		return t, err
	}
	if t.Language == "" && req.Language != "" {
		t.Language = req.Language
	}
	return t, nil
}

// capped keeps at most max bytes of a program's output.
type capped struct {
	b   *bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// output is the part of whisper-cli's JSON (-oj -ojf) the engine reads.
type output struct {
	Result struct {
		Language string `json:"language"`
	} `json:"result"`
	Transcription []struct {
		Offsets struct {
			From int64 `json:"from"`
			To   int64 `json:"to"`
		} `json:"offsets"`
		// The texts are the strings as written: a token can end in the
		// middle of a character that the next one goes on with.
		Text   json.RawMessage `json:"text"`
		Tokens []struct {
			Text    json.RawMessage `json:"text"`
			Offsets struct {
				From int64 `json:"from"`
				To   int64 `json:"to"`
			} `json:"offsets"`
		} `json:"tokens"`
	} `json:"transcription"`
}

// ErrOutput says the helper wrote something that is not its JSON.
var ErrOutput = errors.New("whisper: the output is not whisper-cli's JSON")

// Parse reads whisper-cli's JSON output into a transcript. Words come
// from the tokens: a token that starts with a space starts a word, the
// others continue it; special tokens ("[_BEG_]", "[_TT_42]") are left
// out. The times are the tokens' and are approximate.
func Parse(raw []byte) (speech.Transcript, error) {
	var o output
	if err := json.Unmarshal(raw, &o); err != nil {
		return speech.Transcript{}, ErrOutput
	}
	t := speech.Transcript{Language: o.Result.Language, Segments: []speech.Segment{}}
	for _, s := range o.Transcription {
		text := strings.TrimSpace(unquote(s.Text))
		var word []byte // the last word's text in its quotes
		if text == "" || isNoise(text) {
			continue
		}
		seg := speech.Segment{StartMS: s.Offsets.From, EndMS: s.Offsets.To, Text: text, Words: []speech.Word{}}
		for _, tok := range s.Tokens {
			text := unquote(tok.Text)
			if strings.HasPrefix(text, "[_") || text == "" {
				continue
			}
			if strings.HasPrefix(text, " ") || len(seg.Words) == 0 {
				w := strings.TrimSpace(text)
				if w == "" {
					continue
				}
				word = append([]byte(nil), tok.Text...)
				seg.Words = append(seg.Words, speech.Word{Text: w, StartMS: tok.Offsets.From, EndMS: tok.Offsets.To})
				continue
			}
			last := &seg.Words[len(seg.Words)-1]
			word = append(word[:len(word)-1], tok.Text[1:]...)
			last.Text = strings.TrimLeft(unquote(word), " ")
			last.EndMS = tok.Offsets.To
		}
		t.Segments = append(t.Segments, seg)
	}
	t.Text = speech.JoinSegments(t.Segments, nil)
	return t, nil
}

// unquote reads a JSON string that can hold broken UTF-8, "" for anything
// else.
func unquote(raw []byte) string {
	var s string
	if json.Unmarshal(bytes.ToValidUTF8(raw, []byte("\uFFFD")), &s) != nil {
		return ""
	}
	return s
}

// isNoise reports whether a segment is only a marker Whisper writes for
// sounds without words: "[BLANK_AUDIO]", "(music)", "[Musik]".
func isNoise(text string) bool {
	if len(text) < 2 {
		return false
	}
	open, close := text[0], text[len(text)-1]
	return (open == '[' && close == ']') || (open == '(' && close == ')')
}
