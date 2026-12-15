package main

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
)

// The System page has notifications with an extra address, a changed
// German mail text and disk events in the event log.
func TestTheSeedHasSystemNotificationsAndAChangedMailText(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	s, err := alerts.Read(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Addresses, []string{SystemAlertAddress}) || !s.ToAdmins || len(s.Topics) != len(alerts.Topics) {
		t.Fatalf("alert settings %+v", s)
	}
	for k, on := range s.Topics {
		if on {
			t.Errorf("topic %s is on: the test stack would mail by itself", k)
		}
	}
	de, err := mailtemplates.Changed(ctx, db, "de")
	if err != nil {
		t.Fatal(err)
	}
	if de[mailtemplates.Prefix+"system_alert.heading"] != SystemAlertHeadingDE || len(de) != 1 {
		t.Fatalf("German changes %v", de)
	}
	if en, _ := mailtemplates.Changed(ctx, db, "en"); len(en) != 0 {
		t.Fatalf("English changes %v", en)
	}
	events, _, err := eventlog.List(ctx, db, eventlog.Filter{Source: eventlog.SourceStorage}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, e := range events {
		codes = append(codes, e.Code)
	}
	slices.Sort(codes)
	if !slices.Equal(codes, []string{eventlog.CodeStorageLow, eventlog.CodeStorageOK}) {
		t.Fatalf("storage events %v", codes)
	}
}
