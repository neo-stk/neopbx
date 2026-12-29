package whisper

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/speech"
)

func TestMain(m *testing.M) {
	MaybeLimitedExec()
	code := m.Run()
	if installed.dir != "" {
		os.RemoveAll(installed.dir)
	}
	os.Exit(code)
}

// sampleOutput is whisper-cli's JSON for a short German sentence, as
// v1.9.6 writes it with -oj -ojf (cut to what the engine reads).
const sampleOutput = `{
	"systeminfo": "AVX = 1",
	"result": {"language": "de"},
	"transcription": [
		{"offsets": {"from": 0, "to": 2400}, "text": " Guten Tag, hier ist Anna.",
		 "tokens": [
			{"text": "[_BEG_]", "offsets": {"from": 0, "to": 0}},
			{"text": " Gut", "offsets": {"from": 0, "to": 300}},
			{"text": "en", "offsets": {"from": 300, "to": 500}},
			{"text": " Tag", "offsets": {"from": 500, "to": 900}},
			{"text": ",", "offsets": {"from": 900, "to": 950}},
			{"text": " hier", "offsets": {"from": 1000, "to": 1300}},
			{"text": " ist", "offsets": {"from": 1300, "to": 1600}},
			{"text": " Anna.", "offsets": {"from": 1600, "to": 2400}},
			{"text": "[_TT_120]", "offsets": {"from": 2400, "to": 2400}}
		 ]},
		{"offsets": {"from": 2400, "to": 5000}, "text": " [BLANK_AUDIO]", "tokens": []},
		{"offsets": {"from": 5000, "to": 6000}, "text": " Danke.", "tokens": [{"text": " Danke.", "offsets": {"from": 5000, "to": 6000}}]}
	]
}`

func TestParseReadsWordsAndDropsMarkers(t *testing.T) {
	got, err := Parse([]byte(sampleOutput))
	if err != nil {
		t.Fatal(err)
	}
	if got.Language != "de" || got.Text != "Guten Tag, hier ist Anna. Danke." || len(got.Segments) != 2 {
		t.Fatalf("parsed: %+v", got)
	}
	var words []string
	for _, w := range got.Segments[0].Words {
		words = append(words, w.Text)
	}
	if strings.Join(words, "|") != "Guten|Tag,|hier|ist|Anna." {
		t.Fatalf("words: %q", words)
	}
	if w := got.Segments[0].Words[0]; w.StartMS != 0 || w.EndMS != 500 {
		t.Fatalf("the first word's times: %+v", w)
	}
	if _, err := Parse([]byte("whisper_init: failed")); !errors.Is(err, ErrOutput) {
		t.Fatalf("not JSON: %v", err)
	}
}

// A character of two bytes split over two tokens is whole in its word.
func TestParseJoinsACharacterSplitOverTokens(t *testing.T) {
	got, err := Parse([]byte("{\"transcription\": [{\"text\": \" Да \\\"так\\\"\", \"tokens\": [{\"text\": \" \xd0\"}, {\"text\": \"\x94а\"}, " +
		"{\"text\": \" \\\"та\"}, {\"text\": \"к\\\"\"}, {\"text\": \" \xd0\"}]}]}"))
	if err != nil || len(got.Segments) != 1 || len(got.Segments[0].Words) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if w := got.Segments[0].Words; w[0].Text != "Да" || w[1].Text != `"так"` || w[2].Text != "\uFFFD" {
		t.Fatalf("words %+v", w)
	}
}

// fakeHelper writes a helper that answers like whisper-cli and writes
// what it ran with (its nice level, its CPU limit, the language) next to
// its output. With sleep it waits first.
func fakeHelper(t *testing.T, dir string, sleep bool) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the helper runs on Linux only")
	}
	script := `#!/bin/sh
out=""; lang=""
while [ $# -gt 0 ]; do
	case "$1" in
	-of) out="$2"; shift ;;
	-l) lang="$2"; shift ;;
	esac
	shift
done
` + map[bool]string{true: "sleep 30\n", false: ""}[sleep] + `
nice=$(cut -d' ' -f19 /proc/$$/stat)
echo "nice=$nice cpu=$(ulimit -t) lang=$lang" > "$(dirname "$out")/../../ran.txt"
cat > "$out.json" <<'EOF'
` + sampleOutput + `
EOF
`
	if err := os.MkdirAll(filepath.Join(dir, "engine"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ProgramPath(dir), []byte(script), 0o750); err != nil {
		t.Fatal(err)
	}
}

func testEngine(t *testing.T, dir string, budget time.Duration) *Engine {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m, _ := speech.ModelByName("tiny")
	return &Engine{Dir: dir, Self: self, Model: m, Threads: 2, Nice: 12, Budget: budget}
}

func TestEngineRunsTheHelperWithItsLimits(t *testing.T) {
	dir := t.TempDir()
	fakeHelper(t, dir, false)
	e := testEngine(t, dir, time.Minute)
	got, err := e.Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF"), Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Guten Tag, hier ist Anna. Danke." {
		t.Fatalf("text %q", got.Text)
	}
	ran, err := os.ReadFile(filepath.Join(dir, "ran.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// 60 seconds for each of two threads, and ten to start.
	if want := "nice=12 cpu=130 lang=de"; strings.TrimSpace(string(ran)) != want {
		t.Fatalf("the helper ran with %q, want %q", strings.TrimSpace(string(ran)), want)
	}
	// The job's folder is gone.
	left, _ := os.ReadDir(filepath.Join(dir, "tmp"))
	if len(left) != 0 {
		t.Fatalf("the job left %d entries", len(left))
	}
	// Without a language the helper detects it.
	if _, err := e.Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF")}); err != nil {
		t.Fatal(err)
	}
	ran, _ = os.ReadFile(filepath.Join(dir, "ran.txt"))
	if !strings.Contains(string(ran), "lang=auto") {
		t.Fatalf("no language: %q", ran)
	}
}

func TestBudgetEndsALongJob(t *testing.T) {
	dir := t.TempDir()
	fakeHelper(t, dir, true)
	e := testEngine(t, dir, 500*time.Millisecond)
	start := time.Now()
	_, err := e.Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF")})
	if !errors.Is(err, speech.ErrBudget) {
		t.Fatalf("err = %v, want ErrBudget", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("the job ran %v past its budget", d)
	}
}

func TestNewNeedsTheEngineAndTheModel(t *testing.T) {
	dir := t.TempDir()
	set := speech.DefaultSettings()
	set.Local.Model = "tiny"
	if _, err := New(dir, "self", set); !errors.Is(err, speech.ErrNotReady) {
		t.Fatalf("nothing installed: %v", err)
	}
	fakeHelper(t, dir, false)
	if _, err := New(dir, "self", set); !errors.Is(err, speech.ErrNotReady) {
		t.Fatalf("no model: %v", err)
	}
	m, _ := speech.ModelByName("tiny")
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o750); err != nil {
		t.Fatal(err)
	}
	// A file of the wrong size is no installed model.
	if err := os.WriteFile(ModelPath(dir, m), []byte("short"), 0o640); err != nil {
		t.Fatal(err)
	}
	if ModelInstalled(dir, m) {
		t.Fatal("a cut model counts as installed")
	}
	if err := os.Truncate(ModelPath(dir, m), m.SizeBytes); err != nil {
		t.Fatal(err)
	}
	if !CPUSupported() {
		t.Skip("this CPU cannot run the published engine")
	}
	e, err := New(dir, "self", set)
	if err != nil || e.Threads < 1 || e.Nice != 10 || e.Budget != 10*time.Minute {
		t.Fatalf("ready: %+v %v", e, err)
	}
	if st := Check(dir); !st.EngineInstalled || len(st.Models) != 1 || st.Models[0] != "tiny" {
		t.Fatalf("status %+v", st)
	}
}

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	zw.Close()
	return b.Bytes()
}

func TestInstallArchiveTakesOnlyTheEngine(t *testing.T) {
	dir := t.TempDir()
	good := map[string]string{Program: "#!/bin/sh\n", "LICENSE": "MIT", "NOTICE.md": "n", "COMMIT": "abc"}
	bad := map[string]string{Program: "x", "LICENSE": "MIT", "NOTICE.md": "n", "COMMIT": "abc", "../evil": "x"}
	if err := InstallArchive(dir, bytes.NewReader(archive(t, bad)), "v1"); !errors.Is(err, ErrArchive) {
		t.Fatalf("an archive with another file: %v", err)
	}
	short := map[string]string{Program: "x"}
	if err := InstallArchive(dir, bytes.NewReader(archive(t, short)), "v1"); !errors.Is(err, ErrArchive) {
		t.Fatalf("an archive without the licence: %v", err)
	}
	if Check(dir).EngineInstalled {
		t.Fatal("a refused archive left an engine")
	}
	if err := InstallArchive(dir, bytes.NewReader(archive(t, good)), "v1.9.6"); err != nil {
		t.Fatal(err)
	}
	st := Check(dir)
	if !st.EngineInstalled || st.EngineVersion != "v1.9.6" {
		t.Fatalf("status %+v", st)
	}
	// A second install replaces the first.
	if err := InstallArchive(dir, bytes.NewReader(archive(t, good)), "v1.9.7"); err != nil {
		t.Fatal(err)
	}
	if Check(dir).EngineVersion != "v1.9.7" {
		t.Fatal("not replaced")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestModelDownloadIsCheckedAgainstItsPin(t *testing.T) {
	body := []byte("model weights")
	sum := sha256.Sum256(body)
	m := speech.Model{Name: "test", File: "ggml-test.bin", SizeBytes: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}
	var asked string
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.String()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	})}
	dir := t.TempDir()
	var last int64
	if err := InstallModel(context.Background(), client, dir, m, func(done, total int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	if !ModelInstalled(dir, m) || last != m.SizeBytes {
		t.Fatalf("not installed, progress %d", last)
	}
	if !strings.HasPrefix(asked, speech.ModelRepository+"/resolve/"+speech.ModelRevision+"/") {
		t.Fatalf("fetched %s, not the pinned revision", asked)
	}
	body = []byte("model weightz")
	m2 := m
	m2.File = "ggml-other.bin"
	if err := InstallModel(context.Background(), client, dir, m2, nil); !errors.Is(err, ErrChecksum) {
		t.Fatalf("a changed file: %v", err)
	}
	if ModelInstalled(dir, m2) {
		t.Fatal("a file with the wrong checksum was installed")
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".download-*"))
	if len(left) != 0 {
		t.Fatalf("downloads left: %v", left)
	}
	if err := RemoveModel(dir, m); err != nil || ModelInstalled(dir, m) {
		t.Fatalf("remove: %v", err)
	}
}

func TestEveryModelIsPinned(t *testing.T) {
	for _, m := range speech.Models {
		if len(m.SHA256) != 64 || m.SizeBytes <= 0 || !strings.HasPrefix(m.File, "ggml-") || strings.Contains(m.Name, ".en") {
			t.Errorf("model %+v", m)
		}
	}
}

func TestLockFollowsTheBuildSource(t *testing.T) {
	l, err := ReadLock()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../../../docker/whisper/source.env")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok && !strings.HasPrefix(k, "#") {
			env[k] = v
		}
	}
	if l.Source.Tag != env["WHISPER_TAG"] || l.Source.Commit != env["WHISPER_COMMIT"] || l.Source.Repository != env["WHISPER_REPOSITORY"] {
		t.Fatalf("engines.json names %+v, source.env %v", l.Source, env)
	}
	for _, b := range l.Builds {
		if b.Tag != "speech-whisper-"+b.Version+"-"+b.Arch || !strings.HasPrefix(b.Digest, "sha256:") {
			t.Errorf("build %+v", b)
		}
	}
}
