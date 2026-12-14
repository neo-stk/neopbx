package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

func TestHelloDistinguishesEmptyWaitingAndUnknown(t *testing.T) {
	for _, waiting := range []*faxprinter.Waiting{nil, {}, {Count: 2, Since: "2026-12-10T09:30:00Z"}} {
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal([]byte(hello(23456, "", true, waiting)), &decoded); err != nil {
			t.Fatal(err)
		}
		raw, present := decoded["waiting"]
		if waiting == nil && present || waiting != nil && !present {
			t.Fatalf("waiting = %v, got %s", waiting, raw)
		}
		if present {
			var got struct {
				Count *int
				Since string
			}
			if err := json.Unmarshal(raw, &got); err != nil || got.Count == nil || *got.Count != waiting.Count || got.Since != waiting.Since {
				t.Fatalf("waiting = %v, got %s", waiting, raw)
			}
		}
	}
}

func TestReinstallRestoresRegistrationForTheUninstaller(t *testing.T) {
	dir := t.TempDir()
	state, err := faxprinter.LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	printer := control(dir, &state, faxprinter.Registration{}, true, nil, nil)
	if err := printer.OnRegistered(true, faxprinter.PrinterName); err != nil {
		t.Fatal(err)
	}
	registered := state
	if err := faxprinter.Forget(dir); err != nil {
		t.Fatal(err)
	}
	if err := printer.OnRegistered(true, faxprinter.PrinterName); err != nil {
		t.Fatal(err)
	}
	if !faxprinter.HasState(dir) {
		t.Fatal("the uninstaller would skip the reinstalled printer")
	}
	saved, err := faxprinter.LoadState(dir)
	if err != nil || !saved.Registered || saved != registered {
		t.Fatalf("restored %+v, want %+v: %v", saved, registered, err)
	}
}

func TestRegistrationWriteFailureCanBeRetried(t *testing.T) {
	dir := t.TempDir()
	state, err := faxprinter.LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	printer := control(dir, &state, faxprinter.Registration{}, true, nil, nil)
	blocked := filepath.Join(dir, "state.json.tmp")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := printer.OnRegistered(true, "NeoPBX_Fax"); err == nil || state.Registered {
		t.Fatalf("failed save: %v, registered=%t", err, state.Registered)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := printer.OnRegistered(true, "NeoPBX_Fax"); err != nil {
		t.Fatal(err)
	}
	saved, err := faxprinter.LoadState(dir)
	if err != nil || !saved.Registered || saved.Queue != "NeoPBX_Fax" {
		t.Fatalf("registration after retry: %+v, %v", saved, err)
	}
}
