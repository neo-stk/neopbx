//go:build asterisk

package ari

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
)

// The sandbox Asterisk's address and its phones' password; empty with an
// Asterisk of one's own (NEOPBX_TEST_ARI_URL).
var sandboxAsteriskIP, redirectPassword string

// TestMain runs the integration tests against the Asterisk that
// NEOPBX_TEST_ARI_URL names, or else starts NeoPBX's Asterisk image in the
// sandbox (package calls/sandbox) and runs them against that.
func TestMain(m *testing.M) {
	switch {
	case os.Getenv("NEOPBX_TEST_ARI_URL") != "":
		os.Exit(m.Run())
	case !sandbox.Inside():
		os.Exit(sandbox.Main(m))
	}
	stop, err := startSandboxAsterisk()
	if err != nil {
		fmt.Fprintln(os.Stderr, "start Asterisk:", err)
		os.Exit(1)
	}
	code := m.Run()
	stop()
	os.Exit(code)
}

// startSandboxAsterisk starts an Asterisk with NeoPBX's configuration and
// points the tests at its ARI.
func startSandboxAsterisk() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := sandbox.Current()
	if err != nil {
		return nil, err
	}
	mods, err := s.ModuleList(ctx)
	if err != nil {
		return nil, err
	}
	cfg := astconf.Defaults()
	cfg.Modules = mods
	cfg.System.ARIPassword = "test-only-ari-password"
	// The tests reach ARI over the sandbox network, on the container's
	// own address.
	ip, err := s.NewIP(ctx)
	if err != nil {
		return nil, err
	}
	cfg.System.HTTP.Address = ip
	cfg.System.HTTP.AllowPrivateAddress = true
	// Two phones for TestRealRedirect.
	redirectPassword = strings.ReplaceAll(rand.Text(), "=", "")
	for i, id := range []string{"a1", "b1"} {
		cfg.Devices = append(cfg.Devices, astconf.Device{ID: id, Extension: strconv.Itoa(201 + i), Password: redirectPassword,
			Transport: astconf.TransportUDP, Codecs: []string{"ulaw"}})
	}
	sandboxAsteriskIP = ip
	cfg.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: "/var/lib/neopbx/moh/default"}}
	files, err := astconf.Render(cfg)
	if err != nil {
		return nil, err
	}
	a, err := s.StartAsterisk(ctx, sandbox.AsteriskSpec{
		Role: "ari",
		IP:   ip,
		Uploads: []sandbox.Upload{
			{Dir: sandbox.ConfigDir, Files: files},
			{Dir: "/var/lib", Files: map[string][]byte{"neopbx/moh/default/music.wav": sandbox.ToneWAV([]float64{523, 659}, time.Second)}},
		},
	})
	stop := func() {
		if a != nil {
			_ = a.Remove(context.Background())
		}
	}
	if err != nil {
		if a != nil {
			fmt.Fprintln(os.Stderr, a.Report(context.Background()))
		}
		stop()
		return nil, err
	}
	os.Setenv("NEOPBX_TEST_ARI_URL", "http://"+a.IP+":8088/ari")
	os.Setenv("NEOPBX_TEST_ARI_USER", astconf.ARIUser)
	os.Setenv("NEOPBX_TEST_ARI_PASSWORD", cfg.System.ARIPassword)
	return stop, nil
}
