//go:build contract

package contract_test

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// scheduleRevision is made of the schedule with the ids of its targets.
var scheduleRevision = []string{"?data.revision"}

// Backups. The seed made two backups (the newer one encrypted), the
// folder target Fernhill NAS and a daily schedule. Download, upload and
// restore need a step-up in a browser session, and so do a target, a
// passphrase and the schedule's targets: the system admin and the owner show the refusal of their sessions, then work with a token each
// makes and revokes. Downloading a backup with keys, uploading and
// restoring need backup.restore, which only the owner holds (#263): the
// system admin's token gets the backup without keys and refusals. Nothing here restores for real, which would restart the
// server, and nothing starts a backup, whose end the next role's requests
// would race; both end at the checks in front of them. The Go tests of
// the main package make and restore backups through the whole server.
func init() {
	admin := contract.Roles("system_admin")
	readers := contract.Roles("system_admin", "owner")
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:backups_token}"}
	ownerBearer := map[string]string{"Authorization": "Bearer {secret:owner_backups_token}"}
	// Sizes differ with the database's pages, the database's kind with
	// the stack's, and the schema version with every new migration
	sizes := []string{"data.items[*].size_bytes", "data.items[*].files_bytes", "data.items[*].files_count", "data.items[*].database", "data.items[*].schema_version"}
	one := []string{"data.size_bytes", "data.files_bytes", "data.files_count", "data.database", "data.schema_version"}
	contract.Group("backups",
		contract.Case{Name: "list", Path: "/api/backups", Volatile: sizes,
			Capture: map[string]string{"backup": "data.items[0].id", "backup_plain": "data.items[1].id"}},
		contract.Case{Name: "get", Path: "/api/backups/{backup}", Volatile: one, Roles: readers},
		contract.Case{Name: "status", Path: "/api/backups/status",
			Volatile: []string{"data.folder", "data.free_bytes", "data.contents"}},
		// No restore, so nothing without an entry; the tests of package
		// console have some
		contract.Case{Name: "found-files", Path: "/api/backups/found-files"},
		contract.Case{Name: "found-files-adopt-without-step-up", Method: "POST", Path: "/api/backups/found-files/adopt", Roles: readers,
			Body: map[string]any{"ids": []string{"voicemail:00112233445566778899aabb"}}},
		contract.Case{Name: "found-files-remove-without-step-up", Method: "POST", Path: "/api/backups/found-files/remove", Roles: readers,
			Body: map[string]any{"ids": []string{"voicemail:00112233445566778899aabb"}}},
		contract.Case{Name: "target-take-over-without-step-up", Method: "POST", Path: "/api/backup-targets/1/take-over", Roles: readers},
		contract.Case{Name: "schedule", Path: "/api/backups/schedule", Volatile: scheduleRevision},
		contract.Case{
			Name: "schedule-save", Method: "PUT", Path: "/api/backups/schedule", Roles: admin, StepUp: true, Volatile: scheduleRevision,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "03:15", "weekday": 0,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		contract.Case{
			Name: "schedule-keep-less-without-step-up", Method: "PUT", Path: "/api/backups/schedule", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "03:15", "weekday": 0,
				"keep_count": 4, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		// As many backups, one an hour, reach less far back
		contract.Case{
			Name: "schedule-more-often-without-step-up", Method: "PUT", Path: "/api/backups/schedule", Roles: contract.Roles("system_admin"),
			Body: map[string]any{"enabled": true, "frequency": "hourly", "time": "03:15", "weekday": 0,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		contract.Case{
			Name: "schedule-invalid", Method: "PUT", Path: "/api/backups/schedule", Roles: admin,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "keep_count": 0, "keep_days": 0},
		},
		contract.Case{
			Name: "schedule-back", Method: "PUT", Path: "/api/backups/schedule", Roles: admin, StepUp: true, Volatile: scheduleRevision,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{"1"}},
		},
		contract.Case{Name: "targets", Path: "/api/backup-targets", Volatile: []string{"data.items[*].path"}},
		contract.Case{
			Name: "target-create", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body:    map[string]any{"name": "Offsite S3", "kind": "s3", "endpoint": "https://s3.eu-central-1.amazonaws.com", "region": "eu-central-1", "bucket": "fernhill-pbx-backups", "access_key_id": "AKIDFERNHILLEXAMPLE", "secret_access_key": "{secret:e2e_password}"},
			Capture: map[string]string{"target": "data.id"},
		},
		contract.Case{
			Name: "target-same-place", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Offsite S3 again", "kind": "s3", "endpoint": "https://S3.eu-central-1.amazonaws.com:443/", "region": "eu-central-1", "bucket": "fernhill-pbx-backups", "access_key_id": "AKIDFERNHILLEXAMPLE", "secret_access_key": "{secret:e2e_password}"},
		},
		contract.Case{
			Name: "target-wrong-kind", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Floppy", "kind": "floppy"}, BadBody: "kind is folder, sftp or s3",
		},
		contract.Case{
			Name: "target-no-secret", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Offsite SFTP", "kind": "sftp", "host": "backup.fernhill-it.example", "user": "pbx"},
		},
		contract.Case{
			Name: "target-name-taken", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "fernhill nas", "kind": "folder", "path": "/srv/neopbx-copies", "own_disk": true},
		},
		contract.Case{
			Name: "target-create-without-step-up", Method: "POST", Path: "/api/backup-targets", Roles: owner,
			Body: map[string]any{"name": "Offsite folder", "kind": "folder", "path": "/srv/neopbx-offsite", "own_disk": true},
		},
		contract.Case{
			Name: "target-change-without-step-up", Method: "PATCH", Path: "/api/backup-targets/{target}", Roles: owner,
			Body: map[string]any{"name": "Offsite folder", "kind": "folder", "path": "/srv/neopbx-offsite", "own_disk": true},
		},
		contract.Case{
			Name: "backup-with-keys-without-step-up", Method: "POST", Path: "/api/backups", Roles: owner,
			Body: map[string]any{"name": "With keys", "passphrase": "a long passphrase for keys"},
		},
		contract.Case{
			Name: "schedule-targets-without-step-up", Method: "PUT", Path: "/api/backups/schedule", Roles: readers,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		contract.Case{Name: "target-get", Path: "/api/backup-targets/{target}", Roles: owner},
		contract.Case{
			Name: "target-change", Method: "PATCH", Path: "/api/backup-targets/{target}", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Offsite S3", "kind": "s3", "enabled": false, "endpoint": "https://s3.eu-central-1.amazonaws.com",
				"region": "eu-central-1", "bucket": "fernhill-pbx-backups", "prefix": "pbx", "access_key_id": "AKIDFERNHILLEXAMPLE"},
		},
		contract.Case{
			Name: "target-create-own-disk", Method: "POST", Path: "/api/backup-targets", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Not asked", "kind": "folder", "path": "/srv/neopbx-not-asked"},
		},
		contract.Case{Name: "target-in-use", Method: "DELETE", Path: "/api/backup-targets/1", Roles: owner},
		contract.Case{Name: "target-delete", Method: "DELETE", Path: "/api/backup-targets/{target}", Roles: owner},
		contract.Case{Name: "target-delete-left", Method: "DELETE", Path: "/api/backup-targets/{target}", As: "owner"},
		contract.Case{Name: "target-test-unknown", Method: "POST", Path: "/api/backup-targets/999999999/test", Roles: owner},
		contract.Case{Name: "target-test", Method: "POST", Path: "/api/backup-targets/1/test", Roles: owner},
		contract.Case{Name: "target-backups", Path: "/api/backup-targets/1/backups", Roles: readers,
			Volatile: []string{"data.items", "data.left_out", "data.total"}},
		// A restore from a target ends at the step-up of a session here and
		// at the refusal of a token below, as one of a backup on the server
		contract.Case{Name: "target-restore-without-step-up", Method: "POST", Path: "/api/backup-targets/1/backups/{backup}/restore", Roles: readers},
		// A backup with keys holds the server secret and a target is where
		// backups leave the server: both need backup.restore, which the
		// system admin does not hold (review 85 of #2254). The owner's
		// backup with keys is not started here (see above); the Go test
		// TestABackupWithKeysAndTheTargetsNeedBackupRestore makes one.
		contract.Case{
			Name: "target-create-refused", Method: "POST", Path: "/api/backup-targets", Roles: admin,
			Body: map[string]any{"name": "Mine", "kind": "folder", "path": "/srv/neopbx-mine", "own_disk": true},
		},
		contract.Case{Name: "target-change-refused", Method: "PATCH", Path: "/api/backup-targets/1", Roles: admin,
			Body: map[string]any{"name": "Elsewhere", "kind": "folder", "path": "/srv/neopbx-elsewhere", "own_disk": true}},
		contract.Case{Name: "target-test-refused", Method: "POST", Path: "/api/backup-targets/1/test", Roles: admin},
		contract.Case{Name: "target-delete-refused", Method: "DELETE", Path: "/api/backup-targets/1", Roles: admin},
		contract.Case{Name: "backup-with-keys-refused", Method: "POST", Path: "/api/backups", Roles: admin,
			Body: map[string]any{"name": "With keys", "passphrase": "a long passphrase for keys"}},
		contract.Case{
			Name: "schedule-passphrase-refused", Method: "PUT", Path: "/api/backups/schedule", Roles: admin,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{"1"}, "passphrase": "a long passphrase for keys"},
		},
		contract.Case{
			Name: "schedule-passphrase", Method: "PUT", Path: "/api/backups/schedule", As: "owner", StepUp: true, Volatile: scheduleRevision,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{"1"}, "passphrase": "a long passphrase for keys"},
		},
		// While the passphrase is saved, the targets are the owner's to change
		contract.Case{
			Name: "schedule-targets-refused", Method: "PUT", Path: "/api/backups/schedule", Roles: admin,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		contract.Case{
			Name: "schedule-targets", Method: "PUT", Path: "/api/backups/schedule", As: "owner", StepUp: true, Volatile: scheduleRevision,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{}},
		},
		contract.Case{
			Name: "schedule-passphrase-removed", Method: "PUT", Path: "/api/backups/schedule", As: "owner", StepUp: true, Volatile: scheduleRevision,
			Body: map[string]any{"enabled": true, "frequency": "daily", "time": "02:30", "weekday": 1,
				"keep_count": 7, "keep_days": 30, "leave_out": []string{}, "target_ids": []string{"1"}, "passphrase": ""},
		},
		contract.Case{Name: "download-without-step-up", Path: "/api/backups/{backup}/download", Roles: readers},
		contract.Case{
			Name: "restore-without-step-up", Method: "POST", Path: "/api/backups/{backup}/restore", Roles: readers,
			Body: map[string]any{"passphrase": "not the passphrase"},
		},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: admin,
			Body:          map[string]any{"name": "Backup script", "permissions": []string{"backup.view", "backup.run"}},
			Capture:       map[string]string{"backups_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"backups_token": "data.token"},
		},
		contract.Case{
			Name: "download", Path: "/api/backups/{backup_plain}/download", Roles: admin, Headers: bearer, NoCookies: true,
			Volatile: []string{"$"}, VolatileHeaders: []string{"Content-Length", "Last-Modified", "Content-Disposition"},
		},
		contract.Case{Name: "download-with-keys-refused", Path: "/api/backups/{backup}/download", Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{
			Name: "upload-refused", Method: "POST", Path: "/api/backups/upload", Roles: admin, Headers: bearer, NoCookies: true,
			RawBody: "not a backup file", ContentType: "application/x-tar",
		},
		contract.Case{Name: "restore-refused", Method: "POST", Path: "/api/backups/{backup}/restore",
			Roles: admin, Headers: bearer, NoCookies: true},
		contract.Case{Name: "delete-unknown", Method: "DELETE", Path: "/api/backups/neopbx-20261201-020000-manual-000000", Roles: admin},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{backups_token_id}", Roles: admin},
		contract.Case{
			Name: "owner-token", Method: "POST", Path: "/api/tokens", StepUp: true, Roles: owner,
			Body:          map[string]any{"name": "Restore script", "permissions": []string{"backup.view", "backup.run", "backup.restore"}},
			Capture:       map[string]string{"owner_token_id": "data.item.id"},
			CaptureSecret: map[string]string{"owner_backups_token": "data.token"},
		},
		contract.Case{
			Name: "download-with-keys", Path: "/api/backups/{backup}/download", Roles: owner, Headers: ownerBearer, NoCookies: true,
			Volatile: []string{"$"}, VolatileHeaders: []string{"Content-Length", "Last-Modified", "Content-Disposition"},
		},
		contract.Case{
			Name: "upload-not-a-backup", Method: "POST", Path: "/api/backups/upload", Roles: owner, Headers: ownerBearer, NoCookies: true,
			RawBody: "not a backup file", ContentType: "application/x-tar",
		},
		// A token never starts a restore, even the owner's with
		// backup.restore (decision P148a)
		contract.Case{Name: "restore-by-token", Method: "POST", Path: "/api/backups/neopbx-20261201-020000-manual-000000/restore",
			Roles: owner, Headers: ownerBearer, NoCookies: true},
		contract.Case{Name: "found-files-remove-by-token", Method: "POST", Path: "/api/backups/found-files/remove",
			Roles: owner, Headers: ownerBearer, NoCookies: true, Body: map[string]any{"ids": []string{"voicemail:00112233445566778899aabb"}}},
		contract.Case{Name: "target-take-over-by-token", Method: "POST", Path: "/api/backup-targets/1/take-over",
			Roles: owner, Headers: ownerBearer, NoCookies: true},
		contract.Case{Name: "owner-token-revoke", Method: "DELETE", Path: "/api/tokens/{owner_token_id}", Roles: owner},
		contract.Case{
			// The owner: a system admin's passphrase is refused before its length
			Name: "create-short-passphrase", Method: "POST", Path: "/api/backups", Roles: owner, StepUp: true,
			Body: map[string]any{"name": "Contract run", "passphrase": "short"},
		},
		contract.Case{
			Name: "create-unknown-target", Method: "POST", Path: "/api/backups", Roles: admin,
			Body: map[string]any{"name": "Contract run", "target_ids": []string{"999999999"}},
		},
	)
}
