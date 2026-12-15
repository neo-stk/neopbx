package routeutil

import (
	"bytes"
	"errors"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestAuditAfterLogsAFailedWrite(t *testing.T) {
	d := &kit.Deps{Store: storetest.SQLite(t)}
	var captured bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&captured)
	t.Cleanup(func() { log.SetOutput(previous) })

	r := httptest.NewRequest("POST", "/api/calls/7/park", nil)
	AuditAfter(r, d, "call.parked", "7", func(*store.Tx) error { return nil })
	if captured.Len() != 0 {
		t.Fatalf("a written entry logged %q", captured.String())
	}
	AuditAfter(r, d, "call.parked", "7", func(*store.Tx) error { return errors.New("audit refused") })
	line := captured.String()
	for _, want := range []string{"/api/calls/7/park", "call.parked", "7", "audit refused"} {
		if !strings.Contains(line, want) {
			t.Errorf("log %q lacks %q", line, want)
		}
	}
}
