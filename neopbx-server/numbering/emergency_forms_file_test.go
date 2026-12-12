package numbering

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// emergencyFormsFile is every emergency form of every plan, as
// EmergencyForms builds it, for the clients' tests to read: the web
// caller, the phone and desktop app, the call engine, the Electron app and
// the browser extension each check that they take every form, and none of
// them builds the forms itself (#1361).
const emergencyFormsFile = "testdata/emergency_forms.json"

// emergencyFormsJSON is the file's content: country to form to number,
// sorted by the encoder.
func emergencyFormsJSON(t *testing.T) []byte {
	t.Helper()
	all := map[string]map[string]string{}
	for _, c := range Countries() {
		p, err := Get(c)
		if err != nil {
			t.Fatal(err)
		}
		all[c] = p.EmergencyForms()
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// The file holds what the server takes today. NEOPBX_UPDATE_FORMS=1 writes
// it anew after a change to a plan or to EmergencyForms.
func TestEmergencyFormsFileIsCurrent(t *testing.T) {
	want := emergencyFormsJSON(t)
	if os.Getenv("NEOPBX_UPDATE_FORMS") == "1" {
		if err := os.WriteFile(emergencyFormsFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(emergencyFormsFile)
	if err != nil {
		t.Fatalf("%v; write it with NEOPBX_UPDATE_FORMS=1 go test ./numbering -run TestEmergencyFormsFileIsCurrent", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: write it with NEOPBX_UPDATE_FORMS=1 go test ./numbering -run TestEmergencyFormsFileIsCurrent", emergencyFormsFile)
	}
}
