package console

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
)

// Admin home names the directory's own authority before it ends and a full
// recording storage, to a system role only; the clock route says off while
// the check is.
func TestAdminHomeNamesAnEndingAuthorityAndAFullRecordingStorage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		setHealthyDisks(t)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Fernhill Directory CA"},
			NotBefore: s.clock.Now().Add(-time.Hour), NotAfter: s.clock.Now().Add(9*24*time.Hour + time.Hour), IsCA: true, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/settings/ldap", map[string]any{"enabled": true, "host": "dc.fernhill.example", "port": 636, "security": "ldaps",
			"base_dn": "dc=fernhill,dc=example", "ca_certificate": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}).want(t, 200, "directory")
		owner.do("PATCH", "/api/recordings/settings", map[string]any{"quota_bytes": 1 << 20}).want(t, 200, "quota")
		addRecording(t, s, "00000000000000f1", defaultDepartment(t, owner))
		if _, err := db.Exec(ctx, `UPDATE recordings SET size_bytes = ?`, 2<<20); err != nil {
			t.Fatal(err)
		}
		// One found again after a stop, of a call nobody can name (#2836)
		if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, created_at)
			VALUES ('00000000000000f2', '', 'recovered', ?, 'ready', ?)`, store.TimeValue(s.clock.Now()), store.TimeValue(s.clock.Now())); err != nil {
			t.Fatal(err)
		}
		if st := s.srv.deps.Recording.CheckStorage(ctx); !st.Full {
			t.Fatalf("storage %+v", st)
		}
		home := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
		newSchemaCheck(t).want(home, "ConsoleHome")
		att := homeAttentionMap(t, home)
		ca := att[overview.AttentionDirectoryCertificate]
		if ca == nil || ca["severity"] != "warning" || ca["details"].(map[string]any)["days"] != "9" || ca["details"].(map[string]any)["host"] != "dc.fernhill.example" {
			t.Errorf("the directory's authority: %v", ca)
		}
		if full := att[overview.AttentionRecordingStorageFull]; full == nil || full["severity"] != "critical" || full["details"].(map[string]any)["reason"] != "quota" {
			t.Errorf("the recording storage: %v", full)
		}
		if lost := att[overview.AttentionRecordingsWithoutCall]; lost == nil || lost["count"] != float64(1) {
			t.Errorf("a recording without its call: %v", lost)
		}
		list := owner.do("GET", "/api/recordings", nil).want(t, 200, "recordings").data()
		newSchemaCheck(t).want(list, "RecordingPage")
		s.clock.Add(10 * 24 * time.Hour)
		again := s.login("olivia", ownerPassword, "192.0.2.10")
		ca = homeAttentionMap(t, again.do("GET", "/api/console/home", nil).want(t, 200, "home later").data())[overview.AttentionDirectoryCertificate]
		if ca == nil || ca["severity"] != "critical" || ca["details"].(map[string]any)["ended"] != "true" {
			t.Errorf("after its end: %v", ca)
		}
		clock := again.do("GET", "/api/system/clock", nil).want(t, 200, "clock").data()
		newSchemaCheck(t).want(clock, "Clock")
		if clock["state"] != timesync.StateOff || clock["offset_ms"] != nil {
			t.Errorf("clock %v", clock)
		}
		if a := s.client("192.0.2.77").send("GET", "/api/system/clock", nil, ""); a.status != 401 {
			t.Errorf("the clock without a sign-in: %d", a.status)
		}
	})
}
