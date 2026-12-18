package chat

import "github.com/neodeskapp/neopbx/neopbx-server/backup"

// TargetUseCode refuses deleting the backup target the chat archive writes
// to (#2296).
const TargetUseCode = "backup_target_used_by_chat_archive"

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseCode, Uses: backup.SettingNamesTarget(keyArchive)})
}
