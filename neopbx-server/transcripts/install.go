package transcripts

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
	"github.com/neo-stk/neopbx/neopbx-server/speech/whisper"
)

// InstallState is the state of the last install of the local engine.
type InstallState struct {
	// State is idle, running, done or failed.
	State string `json:"state"`
	Model string `json:"model"`
	// Step is engine or model: what is being fetched.
	Step       string      `json:"step"`
	DoneBytes  int64       `json:"done_bytes"`
	TotalBytes int64       `json:"total_bytes"`
	Error      string      `json:"error"`
	StartedAt  *httpx.Time `json:"started_at"`
	FinishedAt *httpx.Time `json:"finished_at"`
}

// Errors of an install.
var (
	ErrInstallRunning = errors.New("transcripts: an install is running")
	ErrUnknownModel   = errors.New("transcripts: no such model")
	ErrCPU            = errors.New("transcripts: this CPU cannot run the local engine")
)

// Install fetches the local engine, when it is not installed, and a
// model in the background. done is told the result. It refuses while
// another install runs.
func (s *Service) Install(name string, done func(err error)) error {
	m, ok := speech.ModelByName(name)
	if !ok {
		return ErrUnknownModel
	}
	if !whisper.CPUSupported() {
		return ErrCPU
	}
	s.mu.Lock()
	if s.install.State == "running" {
		s.mu.Unlock()
		return ErrInstallRunning
	}
	at := httpx.TimeOf(s.o.Now())
	s.install = InstallState{State: "running", Model: m.Name, StartedAt: &at}
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		err := s.installNow(ctx, m)
		s.mu.Lock()
		end := httpx.TimeOf(s.o.Now())
		s.install.FinishedAt = &end
		if err != nil {
			s.install.State, s.install.Error = "failed", installReason(err)
		} else {
			s.install.State = "done"
		}
		s.mu.Unlock()
		if done != nil {
			done(err)
		}
		s.kick()
	}()
	return nil
}

func installReason(err error) string {
	switch {
	case errors.Is(err, whisper.ErrNoBuild):
		return "no_build"
	case errors.Is(err, whisper.ErrChecksum):
		return "checksum"
	case errors.Is(err, whisper.ErrArchive):
		return "archive"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "download"
}

func (s *Service) progress(step string) whisper.Progress {
	return func(done, total int64) {
		s.mu.Lock()
		s.install.Step, s.install.DoneBytes, s.install.TotalBytes = step, done, total
		s.mu.Unlock()
	}
}

func (s *Service) installNow(ctx context.Context, m speech.Model) error {
	if err := os.MkdirAll(s.o.Dir, 0o750); err != nil {
		return err
	}
	if !whisper.Check(s.o.Dir).EngineInstalled {
		if err := whisper.FetchEngine(ctx, s.o.Download, s.o.Dir, s.progress("engine")); err != nil {
			return err
		}
	}
	if whisper.ModelInstalled(s.o.Dir, m) {
		return nil
	}
	return whisper.InstallModel(ctx, s.o.Download, s.o.Dir, m, s.progress("model"))
}

// InstallStatus is the state of the last install.
func (s *Service) InstallStatus() InstallState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.install
	if st.State == "" {
		st.State = "idle"
	}
	return st
}

// InstallEngineFile installs the local engine from an archive the Speech
// engine workflow built, for a server without internet access.
func (s *Service) InstallEngineFile(r io.Reader, version string) error {
	return whisper.InstallArchive(s.o.Dir, r, version)
}

// RemoveModel deletes an installed model. The model the settings use
// can be removed too; transcripts then wait until one is installed.
func (s *Service) RemoveModel(name string) error {
	m, ok := speech.ModelByName(name)
	if !ok {
		return ErrUnknownModel
	}
	s.mu.Lock()
	running := s.install.State == "running" && s.install.Model == name
	s.mu.Unlock()
	if running {
		return ErrInstallRunning
	}
	return whisper.RemoveModel(s.o.Dir, m)
}

// LocalStatus is what the local engine has installed.
func (s *Service) LocalStatus() whisper.Status {
	return whisper.Check(s.o.Dir)
}
