package docker

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func frame(stream byte, payload string) []byte {
	b := make([]byte, 8+len(payload))
	b[0] = stream
	binary.BigEndian.PutUint32(b[4:], uint32(len(payload)))
	copy(b[8:], payload)
	return b
}

func TestDemuxSplitsTheStreams(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(1, "out one\n"))
	in.Write(frame(2, "err\n"))
	in.Write(frame(1, "out two\n"))
	var out, errs bytes.Buffer
	if err := Demux(&in, &out, &errs); err != nil {
		t.Fatal(err)
	}
	if out.String() != "out one\nout two\n" || errs.String() != "err\n" {
		t.Errorf("stdout %q, stderr %q", out.String(), errs.String())
	}
}

func TestDemuxRefusesBrokenStreams(t *testing.T) {
	var out bytes.Buffer
	if err := Demux(bytes.NewReader(frame(7, "x")), &out, &out); err == nil {
		t.Error("an unknown stream passed")
	}
	cut := frame(1, "longer payload")[:12]
	if err := Demux(bytes.NewReader(cut), &out, &out); err == nil {
		t.Error("a cut payload passed")
	}
	if err := Demux(bytes.NewReader([]byte{1, 0, 0}), &out, &out); err == nil {
		t.Error("a cut header passed")
	}
}

func TestTarMakesFoldersAndRoundTrips(t *testing.T) {
	data, err := Tar([]File{
		{Path: "custom/logger.conf", Data: []byte("b")},
		{Path: "asterisk.conf", Data: []byte("a")},
	})
	if err != nil {
		t.Fatal(err)
	}
	files, err := Untar(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(files["asterisk.conf"]) != "a" || string(files["custom/logger.conf"]) != "b" || len(files) != 2 {
		t.Errorf("files %v", files)
	}
	for _, bad := range []string{"/etc/x", "../x", "a/../../x", "", "a//b"} {
		if _, err := Tar([]File{{Path: bad}}); err == nil {
			t.Errorf("path %q passed", bad)
		}
	}
}

func TestSocketPathFollowsDockerHost(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	if p, err := SocketPath(); err != nil || p != DefaultSocket {
		t.Errorf("default: %q, %v", p, err)
	}
	t.Setenv("DOCKER_HOST", "unix:///run/user/1000/docker.sock")
	if p, err := SocketPath(); err != nil || p != "/run/user/1000/docker.sock" {
		t.Errorf("unix: %q, %v", p, err)
	}
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:2375")
	if _, err := SocketPath(); err == nil || !strings.Contains(err.Error(), "unix socket") {
		t.Errorf("tcp: %v", err)
	}
}

// Tests that run at once add networks to the client they share while
// others make containers with it. Run with -race it fails without the lock.
func TestAllowNetworkWhileTheClientIsUsed(t *testing.T) {
	c := New("/nonexistent/docker.sock").OnlyNetwork("run")
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			name := fmt.Sprintf("extra-%d", i)
			c.AllowNetwork(name)
			if !c.allowed(name) || !c.allowed("run") || c.allowed("bridge") {
				t.Errorf("networks after adding %s", name)
			}
		})
	}
	wg.Wait()
}

// A client limited to one network refuses containers on any other, and
// containers without a network, before it asks the daemon (#140).
func TestOnlyNetworkRefusesOtherNetworks(t *testing.T) {
	c := New("/nonexistent/docker.sock").OnlyNetwork("neopbx-calls-run")
	for _, network := range []string{"", "bridge", "host", "neopbx-calls-other"} {
		_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "x", Image: "neopbx-asterisk:dev", Network: network})
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("network %q: %v", network, err)
		}
	}
	// The run's own network gets as far as the daemon.
	_, err := c.CreateContainer(t.Context(), ContainerSpec{Name: "x", Image: "neopbx-asterisk:dev", Network: "neopbx-calls-run"})
	if err == nil || strings.Contains(err.Error(), "refused") {
		t.Errorf("own network: %v", err)
	}
}
