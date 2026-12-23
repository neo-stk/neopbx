package overview

import (
	"reflect"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// Admin home names a target whose drive is away, and one by one those that
// were pointed at another place, with both places and the empty files that go
// on without the old copies (#2816, #2817).
func TestTargetsWithoutTheirCopies(t *testing.T) {
	got := targetsAway([]copies.AwayPlace{
		{TargetID: 1, Target: "NAS", Feature: "backups", Place: "/mnt/nas"},
		{TargetID: 1, Target: "NAS", Feature: "fax", Place: "/mnt/nas", Folder: "fax/a1"},
		{TargetID: 1, Target: "NAS", Feature: "recordings", Place: "/mnt/nas", Folder: "recordings"},
		{TargetID: 2, Target: "Storage", Feature: "fax", Place: "sftp://b@new:22/x", Was: "sftp://b@old:22/x", Folder: "fax/a1"},
		{TargetID: 2, Target: "Storage", Feature: "voicemail", Place: "sftp://b@new:22/x", Was: "sftp://b@old:22/x", Folder: "voicemail/a1"},
	})
	want := []AttentionItem{
		{Kind: "backup_target_moved", Severity: "critical", Count: 1, Href: "/admin/settings/backup", Details: map[string]string{
			"target": "Storage", "place": "sftp://b@new:22/x", "was": "sftp://b@old:22/x",
			"files": "sftp://b@new:22/x/fax/a1/.neopbx-files, sftp://b@new:22/x/voicemail/a1/.neopbx-files"}},
		{Kind: "backup_target_away", Severity: "critical", Count: 1, Href: "/admin/settings/backup", Details: map[string]string{
			"targets": "NAS", "backups": "true", "files": "/mnt/nas/.neopbx-files, /mnt/nas/fax/a1/.neopbx-files, /mnt/nas/recordings/.neopbx-files"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Targets that were at one place before a second one there was refused are
// named together, one item for each place, unless only one of them is on
// (#2874).
func TestTargetsAtTheSamePlaceAreNamedTogether(t *testing.T) {
	folder := func(id int64, name, path string, on bool) backup.TargetRow {
		return backup.TargetRow{ID: id, Name: name, Enabled: on, Settings: target.Settings{Kind: target.KindFolder, Path: path}}
	}
	got := targetsAtOnePlace([]backup.TargetRow{
		folder(1, "Cellar", "/mnt/a", true), folder(2, "Cloud", "/mnt/b", true), folder(3, "Garage", "/mnt/a/", true),
		folder(4, "Office", "/mnt/b", true), folder(5, "Old", "/mnt/c", false), folder(6, "Roof", "/mnt/c", true), folder(7, "Shed", "/mnt/d", true),
	})
	item := func(targets string) AttentionItem {
		return AttentionItem{Kind: "backup_targets_same_place", Severity: "warning", Count: 2, Href: "/admin/settings/backup", Details: map[string]string{"targets": targets}}
	}
	if want := []AttentionItem{item("Cellar, Garage"), item("Cloud, Office")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
