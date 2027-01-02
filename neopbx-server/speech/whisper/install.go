package whisper

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/speech"
)

// Folder is the speech folder's name in the data folder.
const Folder = "speech"

//go:embed engines.json
var lockFile []byte

// Lock is engines.json: the builds of the helper the Speech engine
// workflow published, each pinned by the SHA-256 of its archive.
type Lock struct {
	About    string  `json:"about"`
	Registry string  `json:"registry"`
	Source   Source  `json:"source"`
	Builds   []Build `json:"builds"`
}

// Source is the whisper.cpp source the builds come from.
type Source struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Commit     string `json:"commit"`
}

// Build is one published archive.
type Build struct {
	Arch      string `json:"arch"`
	Version   string `json:"version"`
	Tag       string `json:"tag"`
	Digest    string `json:"digest"`
	SizeBytes int64  `json:"size_bytes"`
}

// ReadLock reads the lock built into the server.
func ReadLock() (Lock, error) {
	var l Lock
	if err := json.Unmarshal(lockFile, &l); err != nil {
		return l, err
	}
	return l, nil
}

// BuildFor is the published build for an architecture.
func (l Lock) BuildFor(arch string) (Build, bool) {
	for _, b := range l.Builds {
		if b.Arch == arch && b.Version == l.Source.Tag {
			return b, true
		}
	}
	return Build{}, false
}

// ProgramPath is where the helper is.
func ProgramPath(dir string) string { return filepath.Join(dir, "engine", Program) }

// ModelPath is where a model's file is.
func ModelPath(dir string, m speech.Model) string { return filepath.Join(dir, "models", m.File) }

// ModelInstalled reports whether the model's file is there with its
// size. The checksum is checked when the file is installed.
func ModelInstalled(dir string, m speech.Model) bool {
	fi, err := os.Stat(ModelPath(dir, m))
	return err == nil && fi.Mode().IsRegular() && fi.Size() == m.SizeBytes
}

// Status is what is installed.
type Status struct {
	EngineInstalled bool     `json:"engine_installed"`
	EngineVersion   string   `json:"engine_version"`
	Arch            string   `json:"arch"`
	CPUSupported    bool     `json:"cpu_supported"`
	BuildPublished  bool     `json:"build_published"`
	Models          []string `json:"models"`
}

// Check looks at the speech folder.
func Check(dir string) Status {
	st := Status{Arch: runtime.GOARCH, CPUSupported: CPUSupported(), Models: []string{}}
	if fi, err := os.Stat(ProgramPath(dir)); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o100 != 0 {
		st.EngineInstalled = true
		if v, err := os.ReadFile(filepath.Join(dir, "engine", "VERSION")); err == nil {
			st.EngineVersion = strings.TrimSpace(string(v))
		}
	}
	if l, err := ReadLock(); err == nil {
		_, st.BuildPublished = l.BuildFor(runtime.GOARCH)
	}
	for _, m := range speech.Models {
		if ModelInstalled(dir, m) {
			st.Models = append(st.Models, m.Name)
		}
	}
	return st
}

// CPUSupported reports whether this machine can run the published
// helper: arm64 always, amd64 with AVX2, FMA, F16C and BMI2.
func CPUSupported() bool {
	switch runtime.GOARCH {
	case "arm64":
		return true
	case "amd64":
		return cpuFlags("/proc/cpuinfo", "avx2", "fma", "f16c", "bmi2")
	}
	return false
}

func cpuFlags(path string, want ...string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "flags") {
			continue
		}
		_, list, _ := strings.Cut(line, ":")
		have := map[string]bool{}
		for _, f := range strings.Fields(list) {
			have[f] = true
		}
		for _, w := range want {
			if !have[w] {
				return false
			}
		}
		return true
	}
	return false
}

// Errors of an install.
var (
	ErrNoBuild  = errors.New("whisper: no build of the engine is published for this architecture")
	ErrChecksum = errors.New("whisper: the download does not match its pinned checksum")
	ErrArchive  = errors.New("whisper: the archive is not an engine build")
)

// InstallArchive installs the helper from an archive Build made: it
// takes only its four files and swaps the engine folder in whole.
func InstallArchive(dir string, r io.Reader, version string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".engine-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	zr, err := gzip.NewReader(r)
	if err != nil {
		return ErrArchive
	}
	tr := tar.NewReader(zr)
	want := map[string]os.FileMode{Program: 0o750, "LICENSE": 0o640, "NOTICE.md": 0o640, "COMMIT": 0o640}
	got := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrArchive
		}
		mode, ok := want[h.Name]
		if !ok || h.Typeflag != tar.TypeReg || h.Size > 256<<20 {
			return fmt.Errorf("%w: unexpected entry %q", ErrArchive, h.Name)
		}
		f, err := os.OpenFile(filepath.Join(tmp, h.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, io.LimitReader(tr, h.Size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		got++
	}
	if got != len(want) {
		return fmt.Errorf("%w: files are missing", ErrArchive)
	}
	if version == "" {
		version = "custom"
	}
	if err := os.WriteFile(filepath.Join(tmp, "VERSION"), []byte(version+"\n"), 0o640); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o750); err != nil {
		return err
	}
	final := filepath.Join(dir, "engine")
	old := final + ".old"
	_ = os.RemoveAll(old)
	if err := os.Rename(final, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	return os.RemoveAll(old)
}

// Progress is told how many bytes of how many arrived.
type Progress func(done, total int64)

// FetchEngine downloads the published build for this architecture from
// the registry the lock names, checks it against the lock and installs
// it.
func FetchEngine(ctx context.Context, client *http.Client, dir string, progress Progress) error {
	l, err := ReadLock()
	if err != nil {
		return err
	}
	b, ok := l.BuildFor(runtime.GOARCH)
	if !ok {
		return ErrNoBuild
	}
	host, repo, _ := strings.Cut(l.Registry, "/")
	tok, err := registryToken(ctx, client, host, repo)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/v2/"+repo+"/blobs/"+b.Digest, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	tmp, err := download(client, req, dir, strings.TrimPrefix(b.Digest, "sha256:"), b.SizeBytes, progress)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer f.Close()
	return InstallArchive(dir, f, b.Version)
}

func registryToken(ctx context.Context, client *http.Client, host, repo string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://"+host+"/token?scope=repository:"+repo+":pull&service="+host, nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("whisper: the registry answered %s", res.Status)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil || out.Token == "" {
		return "", errors.New("whisper: the registry gave no token")
	}
	return out.Token, nil
}

// InstallModel downloads a model from its pinned address and installs it
// once its size and checksum match.
func InstallModel(ctx context.Context, client *http.Client, dir string, m speech.Model, progress Progress) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL(), nil)
	if err != nil {
		return err
	}
	tmp, err := download(client, req, dir, m.SHA256, m.SizeBytes, progress)
	if err != nil {
		return err
	}
	return placeModel(dir, m, tmp)
}

// InstallModelFile installs a model from a file on this machine, for a
// server without internet access. The file must be the pinned one.
func InstallModelFile(dir string, m speech.Model, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o750); err != nil {
		return err
	}
	tmp, err := copyChecked(dir, src, m.SHA256, m.SizeBytes, nil)
	if err != nil {
		return err
	}
	return placeModel(dir, m, tmp)
}

// RemoveModel deletes a model's file.
func RemoveModel(dir string, m speech.Model) error {
	err := os.Remove(ModelPath(dir, m))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func placeModel(dir string, m speech.Model, tmp string) error {
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o750); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o640); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, ModelPath(dir, m)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// download fetches a request's body into a temporary file of dir and
// checks it; it returns the file's path.
func download(client *http.Client, req *http.Request, dir, sha string, size int64, progress Progress) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("whisper: %s answered %s", req.URL.Host, res.Status)
	}
	return copyChecked(dir, res.Body, sha, size, progress)
}

func copyChecked(dir string, r io.Reader, sha string, size int64, progress Progress) (string, error) {
	f, err := os.CreateTemp(dir, ".download-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	h := sha256.New()
	var done int64
	buf := make([]byte, 256<<10)
	limited := io.LimitReader(r, size+1)
	for {
		n, rerr := limited.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(name)
				return "", err
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, size)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(name)
			return "", rerr
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	if done != size || hex.EncodeToString(h.Sum(nil)) != sha {
		os.Remove(name)
		return "", ErrChecksum
	}
	return name, nil
}
