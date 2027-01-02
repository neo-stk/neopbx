package overview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/people"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/serversettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/incoming"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// HomeDisks lets tests replace storage.Disks when checking disk alerts.
var HomeDisks func(*config.Config, storage.Thresholds) []storage.Disk

// HomeDeps holds the services Admin Home reads alongside kit.Deps.
type HomeDeps struct {
	Backups  *backup.Service
	Meetings *meetings.Service
	Updates  *updater.Service
	// Security says who sends more SIP requests than allowed; may be nil.
	Security *security.Service
	Now      func() time.Time
}

type homeHandlers struct {
	d        *kit.Deps
	backups  *backup.Service
	meetings *meetings.Service
	updates  *updater.Service
	sec      *security.Service
	now      func() time.Time
}

// RegisterHome adds GET /api/console/home for Admin > Home.
func RegisterHome(d *kit.Deps, deps HomeDeps) {
	if d.Store == nil {
		return
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	h := &homeHandlers{d: d, backups: deps.Backups, meetings: deps.Meetings, updates: deps.Updates, sec: deps.Security, now: now}
	d.Router.Get("/api/console/home", h.get, d.RequireAuth)
}

// Home modes.
const (
	HomeModeRunning = "running"
	HomeModeSetup   = "setup"
)

// Attention severities.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
)

// Attention item kinds.
const (
	AttentionPhoneEngineDown   = "phone_engine_down"
	AttentionPhoneEngineOff    = "phone_engine_off"
	AttentionPhoneLoginPending = "phone_login_pending"
	// AttentionPhoneConfigNotLoaded: Asterisk refused to reload the phone
	// system's configuration (its dialplan among it) and runs the one
	// before; the server retries on its own.
	AttentionPhoneConfigNotLoaded = "phone_config_not_loaded"
	// AttentionAsteriskOutdated: the Asterisk the server talks to is an
	// older build than the server expects (pbx.ExpectedAsteriskLevel, P159);
	// what needs the newer one stays off until it is updated.
	AttentionAsteriskOutdated = "asterisk_outdated"
	// AttentionAsteriskUpdate: a later build of Asterisk replaced the one that
	// runs (pbx.AsteriskBuild.Replaced); details name the build, how the server
	// was installed (install) and the command that updates Asterisk there.
	AttentionAsteriskUpdate = "asterisk_update"
	// AttentionCallSettingsOld: calls run on older settings, as the database
	// could not be read again after a change (#2943); details name since when
	// and the reason: timeout or error.
	AttentionCallSettingsOld = "call_settings_old"
	// AttentionOpusMissing: Asterisk runs without its Opus module, so
	// calls use the other codecs (#2650).
	AttentionOpusMissing = "opus_missing"
	// AttentionSIPRequestsLimited: addresses or phones that have sent more
	// SIP requests than allowed for a minute and still do (#409); count
	// names how many, details the one that began first: address, and phone
	// and extension when it is a phone that registered.
	AttentionSIPRequestsLimited = "sip_requests_limited"
	// AttentionAddressBlocked: a block of the address list keeps phones, people
	// who are signed in or a remote site out (security.Hits), one item for each
	// block, at most three. count is how many it keeps out, details names (who),
	// address, and entry, the id of the entry to remove; without it the address
	// is on a feed and has to be allowed. Only with server.config.
	AttentionAddressBlocked = "address_blocked"
	AttentionLinesDown      = "lines_down"
	// AttentionLinesOnSecondServer: lines that registered at their second
	// server because the first failed (#213); details names, and name and
	// since for one.
	AttentionLinesOnSecondServer = "lines_on_second_server"
	// AttentionEmergency: emergency calls have no line (critical) or no
	// chosen line (warning); details gap is lines.EmergencyGap's word.
	AttentionEmergency         = "emergency"
	AttentionPeopleUnreachable = "people_unreachable"
	AttentionVoicemailFull     = "voicemail_full"
	// AttentionFlowMessagesCapped: call flows whose texts, mails, posts or
	// events went over a cap of the call flow settings in the last 24
	// hours, so some were not sent (P99).
	AttentionFlowMessagesCapped = "call_flow_messages_capped"
	// AttentionFlowNumbersInternal: published call flows with a step that
	// takes its number from the caller and reaches internal numbers only, as
	// nobody chose what it may reach (callflows.LimitedNumbers). It
	// goes when a version with a choice is published. Details names.
	AttentionFlowNumbersInternal = "call_flow_numbers_internal"
	AttentionBackupFailed        = "backup_failed"
	AttentionBackupOverdue       = "backup_overdue"
	AttentionDiskFull            = "disk_full"
	AttentionDiskLow             = "disk_low"
	AttentionCertificateExpired  = "certificate_expired"
	AttentionCertificateExpiring = "certificate_expiring"
	// AttentionDirectoryCertificate: the certificate authority saved for the
	// directory connection ends within the warning days or has ended; after
	// that nobody signs in through the directory. Details host, days ("0"
	// once it ended).
	AttentionDirectoryCertificate = "directory_certificate_expiring"
	// AttentionRecordingStorageFull: the recording storage is full, so new
	// calls are not recorded; details reason "quota" or "disk".
	AttentionRecordingStorageFull = "recording_storage_full"
	// AttentionMessagesLost: messages callers left in call flows, or were
	// about to, could not be recorded or kept in the last 7 days (#2828).
	// Count is how many; the event log says which and why.
	AttentionMessagesLost = "call_flow_messages_lost"
	AttentionMailFailing  = "mail_failing"
	AttentionUpdateReady  = "update_ready"
	// AttentionRTPBlockedPort: the audio ports hold 10080, which browsers
	// never send to, so a browser call that gets it has no sound (#1201).
	AttentionRTPBlockedPort = "rtp_blocked_port"
	// AttentionNATAddress: the external address or the local networks make
	// the server name an address the other side cannot reach, so calls have
	// no sound (#156); details problem (astconf.NATProblem), address,
	// network, external and names (the lines). Count is how many lines or
	// phones.
	AttentionNATAddress = "nat_address"
	// AttentionLineAddressesCut: the host names of lines lead to more
	// addresses than Asterisk takes, so calls go to only some of them
	// (#3031); details names (the lines).
	AttentionLineAddressesCut = "line_addresses_cut"
	// AttentionBridgeWithoutLimit: bridges whose other side calls out over
	// this server's lines without daily minutes (#2641); details names.
	AttentionBridgeWithoutLimit = "bridge_without_limit"
	// AttentionPlainHTTPOpen: with HTTPS on, the plain HTTP port still
	// answers on the network, so a sign-in there goes without TLS (#857);
	// details port.
	AttentionPlainHTTPOpen = "plain_http_open"
	// AttentionDevicesWithoutTLS: devices set to TLS run on UDP (or TCP)
	// because the server does not offer SIP over TLS now (#2573); a
	// device that requires TLS or SRTP takes emergency calls only until
	// then. count is the devices, details cause "restart" (Asterisk has
	// the TLS listener after its next restart) or "off" (SIP over TLS off
	// or no certificate for it).
	AttentionDevicesWithoutTLS = "devices_without_tls"
	// AttentionHandsetsDiffer: handsets of DECT bases with one SIP setting
	// for all of them whose devices have another transport or other
	// encryption than the base's own (#2628). count is the handsets,
	// details names.
	AttentionHandsetsDiffer = "handsets_differ"
	// AttentionPhonesAway: phones that were registered before Asterisk started
	// the last time and are not back (#3149). It goes once they are, and after
	// a day. count is the phones, details late "true" once phonesLate is over,
	// with names from then on.
	AttentionPhonesAway = "phones_not_back"
	// AttentionPhonesUntrusting: phones that do not have the authority of
	// the server's certificate, which is not from a public one, so they
	// refuse the server once they check it (#110). count is the phones.
	AttentionPhonesUntrusting = "phones_without_authority"
	// AttentionPhonesUnchecked: phones of models nothing hands that
	// authority to, or every phone while the server does not have it: they do
	// not check the server or need it by hand. count is the phones, details
	// cause "model" or "missing".
	AttentionPhonesUnchecked = "phones_cannot_check"
	// AttentionCertificateWaits: the server's next certificate waits because
	// desk phones cannot check it yet (#2986). count is the phones.
	AttentionCertificateWaits = "certificate_waits_for_phones"
	// AttentionMakerAuthority: the authority a phone maker's device
	// certificates come from ends within a year or has ended (#3012). From then
	// on those certificates count as none. One item for each maker; count is its
	// phones, details maker, ends (when), ended "true" or "false", required
	// "true" when phones without a certificate get no settings, names of phones
	// the server saw such a certificate of, and newer "true" when this version
	// ships the maker's next authority: count is then the phones that still have
	// a certificate of the earlier one (#3155). It gives way to
	// AttentionPhoneCertificateEnded once that names phones of the maker.
	AttentionMakerAuthority = "phone_maker_authority_ending"
	// The VM image's own items (#819), from what its root timer read
	// (updater.OSStatus) and the update service's last result:
	// security updates waiting longer than ApplianceSecurityGrace (details
	// count, since), a restart an update needs that waits because the VM
	// may not restart by itself, or that waited through more than
	// ApplianceRestartWindows windows for calls to end (details packages,
	// since, allowed "true" or "false"), the clock not synced, no backup
	// target outside the VM, and an update that rolled back (details from,
	// to).
	AttentionApplianceSecurityUpdates = "appliance_security_updates"
	AttentionApplianceRestart         = "appliance_restart_waiting"
	AttentionApplianceClock           = "appliance_clock_not_synced"
	AttentionApplianceBackupLocal     = "appliance_backup_on_vm_only"
	AttentionApplianceRolledBack      = "appliance_update_rolled_back"
	// AttentionClockWrong: the clock is further off than the clock check
	// allows; details seconds, direction "ahead" or "behind".
	AttentionClockWrong = "clock_wrong"
	// AttentionRTPTooSmall: the audio ports carry fewer calls at once than
	// the trunks' and bridges' call limits add up to (decision P96).
	AttentionRTPTooSmall = "rtp_too_small"
	// AttentionOutsideAtOnce: in the last 30 days more outside calls without
	// a department were up at once than the server's limit lets through now
	// (security.PeakWithoutDepartment). Details calls and limit.
	AttentionOutsideAtOnce = "outside_calls_without_department"
	// AttentionMusicUnreadable: Asterisk cannot read the default music on
	// hold, so callers on hold and in queues hear nothing (#1885).
	AttentionMusicUnreadable = "music_unreadable"
	// AttentionSoundPacksMissing: the server's start could not install sound
	// packs, so calls lack prompts or music (#3065); details packs.
	AttentionSoundPacksMissing = "sound_packs_missing"
	// AttentionRecordingsBehind: the server could not read the recordings
	// of prompts and announcements after a change, so calls miss it (#2717).
	AttentionRecordingsBehind = "recordings_behind"
	// AttentionRecordingsWithoutCall: call recordings whose entry was lost
	// with a server that stopped, and whose call nobody can name any more;
	// Count is how many. It goes once they are deleted, by hand or when
	// their time is over (#2836).
	AttentionRecordingsWithoutCall = "recordings_without_call"
	// AttentionFilesAway: the folder of the call recordings, of voicemail, of
	// greetings, faxes, prompts, music on hold, menus or chat files does not hold the
	// files the server expects, as with a drive
	// that is not mounted. Details folder and file, the marker, and area
	// "meetings" for the recordings of meetings, whose folder is a path.
	AttentionFilesAway = "files_away"
	// AttentionRecordingsWaiting: call recordings made while their drive was
	// away, which the server moves there once it is back (#2873). Details
	// error, why the last one could not be moved.
	AttentionRecordingsWaiting = "recordings_waiting"
	// AttentionFilesWaiting: voicemail messages, faxes and meeting recordings
	// that came while their drive was away, which the server moves there once
	// it is back (#2888). Details error, why the last one could not be moved.
	AttentionFilesWaiting = "files_waiting"
	// AttentionMeetingsLost: meeting recordings of the last 7 days whose file is
	// nowhere, and AttentionMeetingsCut those the server ended because its own
	// disk was nearly full (#2925).
	AttentionMeetingsLost = "meeting_recordings_lost"
	AttentionMeetingsCut  = "meeting_recordings_cut"
	// AttentionMeetingsFailed: meeting recordings of the last 7 days Egress did
	// not write (#2962). Details reason, why the last one failed: disk_full,
	// not_writable, drive_away or unknown.
	AttentionMeetingsFailed = "meeting_recordings_failed"
	// AttentionTargetsSamePlace: backup targets at the same place, from before
	// that was refused (#2874), one item for each place. Details targets.
	AttentionTargetsSamePlace = "backup_targets_same_place"
	// AttentionEmailsUnconfirmed and AttentionEmailsDuplicate: addresses
	// that link no provider's person (emails.go).
	AttentionEmailsUnconfirmed = "emails_unconfirmed"
	AttentionEmailsDuplicate   = "emails_duplicate"
	// AttentionDirectoryDisabled and AttentionDirectoryCheckHeld: what
	// the directory check did or held back from (emails.go).
	AttentionDirectoryDisabled  = "directory_accounts_disabled"
	AttentionDirectoryCheckHeld = "directory_check_held"
	// AttentionDirectoryUnchecked: directory accounts whose entry the
	// check could not check for longer than the set time.
	AttentionDirectoryUnchecked = "directory_accounts_unchecked"
	// AttentionEmergencyCallerID: a chosen emergency line, of the server
	// or a department, that cannot carry the emergency caller ID (chosen
	// before the check of #921, or changed by a template or a restore):
	// its emergency calls show the line's own number (P42a (3)). Details
	// line and department name the first; it goes once the line carries
	// the number or another line is chosen.
	AttentionEmergencyCallerID = "emergency_line_caller_id"
	// AttentionNumberEmergency: internal numbers that call the emergency
	// services when dialled (P153), so nobody reaches what they belong to.
	AttentionNumberEmergency = "number_emergency"
	// AttentionDialCodeEmergency: saved dial codes that call the
	// emergency services when dialled, so their feature never runs.
	AttentionDialCodeEmergency = "dial_code_emergency"
	// AttentionSiteEmergencyLine: sites with their own country (P156)
	// whose department has no emergency line of its own any more, so
	// their emergency calls take the server's lines, which may not reach
	// that country's emergency services. Details site names the first.
	AttentionSiteEmergencyLine = "site_emergency_line"
	// AttentionSiteOwnLine: sites whose own emergency line did not answer its
	// gateway's last check, or refused its account (#2868). Details site and
	// line_state ("silent", "refused") are the first's.
	AttentionSiteOwnLine = "site_own_line"
	// AttentionLiveChatFull: live chat widgets that took no new chats for
	// LiveChatFullFor or longer (#1069).
	AttentionLiveChatFull = "live_chat_widget_full"
	// AttentionChatArchiveBehind: the chat archive has not written a day
	// that is due (chat.ArchiveLag), so retention keeps the chats it has
	// not written (#519). Count is the days behind; details days,
	// through (the last day written), failed, and error, the last run's
	// error, only for backup.view from a system role.
	AttentionChatArchiveBehind = "chat_archive_behind"
	// AttentionVoicemailArchiveFailed: the last run of the voicemail
	// archive did not copy everything.
	AttentionVoicemailArchiveFailed = "voicemail_archive_failed"
	// AttentionFaxArchiveFailed: the last run of the fax archive did not
	// copy everything.
	AttentionFaxArchiveFailed = "fax_archive_failed"
	// AttentionFaxPrinter: a printer has not taken the faxes that wait for it
	// for faxPrinterLate. Count is the faxes; details printer, the first
	// one's name, reason (the reasons of a fax's print) and printers, how many.
	AttentionFaxPrinter = "fax_printer_stopped"
	// AttentionFaxPrinterLeft: fax boxes print on a computer whose account was
	// deleted. Count is the boxes; details printer and computer.
	AttentionFaxPrinterLeft = "fax_printer_left"
	// AttentionRecordingArchiveFailed: the last run of the recordings' archive
	// stopped, so no recording is copied or moved. Count is the recordings
	// that wait, details error why for backup.view.
	AttentionRecordingArchiveFailed = "recording_archive_failed"
	// AttentionRecordingsNotArchived: call recordings the archive could not
	// copy in its last run while it went through (#2834), for backup.view.
	// Details oldest_at, when the oldest of them was made, and error, why it
	// stayed.
	AttentionRecordingsNotArchived = "recordings_not_archived"
	// AttentionRecordingsNotDeleted: call recordings that somebody deleted,
	// or that expired, and that could not go (#2789); the server tries again
	// every hour. Details error, why the last one stayed, only for
	// backup.view from a system role.
	AttentionRecordingsNotDeleted = "recordings_not_deleted"
	// AttentionFilesWithoutEntry: after a restore the server has files, or
	// copies on its backup targets, that the older database does not know
	// (#2755, #2801), for backup.view. Count is how many, details
	// kept_until, until when the server deletes none by itself. It goes when
	// none is left or that time is over.
	AttentionFilesWithoutEntry = "files_without_entry"
	// AttentionTargetAway: the folder of a backup target on this server does
	// not hold the copies the server expects, as when its drive is away
	// (#2790), so none is removed or made there. Count is the targets,
	// details targets names them and files the empty files that say a folder
	// is new on purpose (#2816); backups is true when scheduled backups are
	// copied to one of them, which the server then keeps itself (#2823).
	AttentionTargetAway = "backup_target_away"
	// AttentionTargetMoved: a backup target was pointed at another server,
	// bucket or folder, and the copies made before are not there (#2817).
	// One item a target; details target, place (where it points), was
	// (where the copies were last) and files, as above.
	AttentionTargetMoved = "backup_target_moved"
	// AttentionTargetOtherServer: another server with this one's id uses a
	// backup target, as a copy of the whole install or a backup restored on a
	// second machine does (#2924), so none of the two removes anything there
	// until an admin says which one goes on. Details targets.
	AttentionTargetOtherServer = "backup_target_other_server"
	// AttentionStandbySyncFailed: this standby server could not fetch or
	// check the active server's backup at its last sync (#2815). Details
	// error, and backup_created_at of the newest backup it checked.
	AttentionStandbySyncFailed = "standby_sync_failed"
	// AttentionTakeoverUnfinished: the hook of an automatic takeover moved the
	// address to this standby server, which has not taken over yet and goes on
	// by itself. Details since, and error of the last try.
	AttentionTakeoverUnfinished = "standby_takeover_unfinished"
	// AttentionMalwareCheckFailing: the clamd of the chat's settings does not
	// check, so every file is refused (chat.ReadScanFailure). Details since,
	// and error with server.config.
	AttentionMalwareCheckFailing = "malware_check_failing"
	// AttentionVoicemailPINs: mailboxes that are locked now and were locked
	// several times without the right PIN in between, so somebody keeps
	// trying PINs.
	AttentionVoicemailPINs = "voicemail_wrong_pins"
	// AttentionPhoneRefused: desk phones whose requests are refused
	// because they identified themselves differently from their last
	// fetch (provisioning.ReasonIdentity), so they keep working with old
	// settings (#1433), or because they ask for their own URL and their
	// window is closed (provisioning.ReasonWindowClosed). Details: name (one
	// phone) and names, and window "true" when one of them is of the second
	// kind.
	AttentionPhoneRefused = "phone_identity_changed"
	// AttentionPhoneCertificateEnded: desk phones that get no settings since
	// their factory certificate, or its maker's authority, has ended (#3155).
	// Details: name (one phone) and names, and required "true" when Device
	// certificates is set to Require: a window alone does not help then.
	AttentionPhoneCertificateEnded = "phone_certificate_ended"
	// AttentionCallRecords: the call record output gave records up (count,
	// they can be sent again) or its target has taken none for a while
	// (#536). Details waiting, dropped and error, the reason (cdr.Err...).
	AttentionCallRecords = "call_records_not_written"
	// AttentionLookupSignIn: lookup providers that are on and wait for an
	// admin to sign in at them, because the provider refused to renew the
	// sign-in or nobody signed in yet (#594); calls get no name from them
	// until then. Details names, and name for one.
	AttentionLookupSignIn = "lookup_sign_in_needed"
)

// Setup step keys.
const (
	StepConnectLine = "connect_line"
	StepAddNumbers  = "add_numbers"
	StepAddPeople   = "add_people"
	StepRouteCalls  = "route_calls"
)

// HomeAnswer is the payload of GET /api/console/home.
type HomeAnswer struct {
	Mode       string `json:"mode"`
	ServerName string `json:"server_name"`
	// Company is the default department's name: the company the first run
	// asked for, which the setup guide's heading names; "" without one
	Company        string          `json:"company"`
	Attention      []AttentionItem `json:"attention"`
	Figures        HomeFigures     `json:"figures"`
	RecentActivity *[]ActivityItem `json:"recent_activity"`
	Setup          SetupGuide      `json:"setup"`
}

// AttentionItem is one problem that needs an admin's attention now, with one
// action leading to the page that fixes it. Href is "" when no page does.
type AttentionItem struct {
	Kind     string            `json:"kind"`
	Severity string            `json:"severity"`
	Count    int               `json:"count"`
	Href     string            `json:"href"`
	Details  map[string]string `json:"details"`
}

// HomeFigures holds the summary figures the signed-in admin may see. Any
// figure outside the admin's permissions is null.
type HomeFigures struct {
	People    *PeopleFigure    `json:"people"`
	Lines     *LinesFigure     `json:"lines"`
	LiveCalls *LiveCallsFigure `json:"live_calls"`
	Version   *VersionFigure   `json:"version"`
}

type PeopleFigure struct {
	Reachable int    `json:"reachable"`
	Count     int    `json:"count"`
	Href      string `json:"href"`
}

type LinesFigure struct {
	Registered int    `json:"registered"`
	Count      int    `json:"count"`
	Href       string `json:"href"`
}

type LiveCallsFigure struct {
	Count int    `json:"count"`
	Href  string `json:"href"`
}

type VersionFigure struct {
	Current   string  `json:"current"`
	Available *string `json:"available"`
	Href      string  `json:"href"`
}

// ActivityItem is one recent administrative change from the audit log.
type ActivityItem struct {
	ID         string     `json:"id"`
	At         httpx.Time `json:"at"`
	ActorName  string     `json:"actor_name"`
	Action     string     `json:"action"`
	TargetType string     `json:"target_type"`
	TargetID   string     `json:"target_id"`
	Summary    string     `json:"summary"`
}

// SetupGuide is the server-evaluated setup progress for a new system.
type SetupGuide struct {
	Done  int         `json:"done"`
	Count int         `json:"count"`
	Steps []SetupStep `json:"steps"`
}

// SetupStep is one step of the setup guide.
type SetupStep struct {
	Key     string `json:"key"`
	Done    bool   `json:"done"`
	Href    string `json:"href"`
	Summary string `json:"summary"`
}

func hasAdminArea(g *access.Grants) bool {
	for _, area := range access.Nav(g, func(string) string { return "" }) {
		if area.ID == "admin" {
			return true
		}
	}
	return false
}

// intersectScope returns the departments present in both a and b.
func intersectScope(a, b access.Scope) access.Scope {
	if a.None() || b.None() {
		return access.Scope{}
	}
	if a.All {
		return b
	}
	if b.All {
		return a
	}
	var ids []int64
	for _, id := range a.IDs {
		if slices.Contains(b.IDs, id) {
			ids = append(ids, id)
		}
	}
	return access.Scope{IDs: ids}
}

func joinTop(names []string, limit int) string {
	if len(names) == 0 {
		return ""
	}
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s (+%d)", strings.Join(names[:limit], ", "), len(names)-limit)
}

func (h *homeHandlers) get(w http.ResponseWriter, r *http.Request) {
	g := authn.Grants(r)
	if !hasAdminArea(g) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.admin_area_required", "permission_denied")
		return
	}
	ctx := r.Context()
	now := h.now().UTC()

	gen, err := serversettings.Read(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "home settings", err)
		return
	}
	serverName := strings.TrimSpace(gen.ServerName)
	if serverName == "" {
		serverName = "NeoPBX"
	}

	var company string
	if err := h.d.Store.QueryRow(ctx, `SELECT name FROM departments WHERE is_default = 1 ORDER BY id LIMIT 1`).Scan(&company); err != nil && !errors.Is(err, sql.ErrNoRows) {
		routeutil.Internal(w, r, "home company", err)
		return
	}
	out := HomeAnswer{
		Mode:       HomeModeRunning,
		ServerName: serverName,
		Company:    company,
		Attention:  []AttentionItem{},
		Setup:      SetupGuide{Steps: []SetupStep{}},
	}

	var attention []AttentionItem

	// For every admin: what they change does not hold for calls meanwhile
	if since, err := h.d.Readings.Behind(); !since.IsZero() {
		item := AttentionItem{Kind: AttentionCallSettingsOld, Severity: SeverityWarning, Count: 1,
			Details: map[string]string{"since": engine.FormatTime(since), "reason": "error"}}
		if errors.Is(err, context.DeadlineExceeded) {
			item.Details["reason"] = "timeout"
		}
		attention = append(attention, item)
	}

	// The models of the phone makers whose authority has ended, by the maker
	endedMakers := map[string][]string{}
	// 1. Server-level checks (server.config)
	if g.Has("server.config") {
		if h.d.CallRecords != nil {
			st, err := h.d.CallRecords.Status(ctx)
			if err != nil {
				routeutil.Internal(w, r, "home call records", err)
				return
			}
			if st.Failing(now) {
				attention = append(attention, AttentionItem{
					Kind: AttentionCallRecords, Severity: SeverityWarning, Count: max(st.Dropped, 1), Href: "/admin/settings/logs#call-records",
					Details: map[string]string{"waiting": strconv.Itoa(st.Waiting), "dropped": strconv.Itoa(st.Dropped), "error": st.LastError},
				})
			}
		}
		if h.d.PBX == nil {
			attention = append(attention, AttentionItem{
				Kind: AttentionPhoneEngineOff, Severity: SeverityWarning, Count: 1,
				Href: "/admin/settings/network#phone-engine", Details: map[string]string{},
			})
		} else if !h.d.PBX.Connected() {
			attention = append(attention, AttentionItem{
				Kind: AttentionPhoneEngineDown, Severity: SeverityCritical, Count: 1,
				Href: "/admin/settings/network#phone-engine", Details: map[string]string{},
			})
		} else {
			var waiting int
			err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM devices d JOIN extensions e ON e.id = d.extension_id
				WHERE d.login_change <> '' AND d.enabled = 1 AND e.enabled = 1 AND d.login_changed_at < ?`, store.TimeValue(now.Add(-5*time.Minute))).Scan(&waiting)
			if err != nil {
				routeutil.Internal(w, r, "home phone login changes", err)
				return
			}
			if waiting > 0 {
				attention = append(attention, AttentionItem{
					Kind: AttentionPhoneLoginPending, Severity: SeverityWarning, Count: waiting,
					Href: "/admin/settings/network#phone-engine", Details: map[string]string{},
				})
			}
			// Asterisk refused to reload the configuration: it runs the
			// one before, and the server tries again on its own (P153b).
			if e := h.d.PBX.Status(ctx).Config.LastError; e != nil && e.Code == pbx.ErrCodeReload {
				attention = append(attention, AttentionItem{
					Kind: AttentionPhoneConfigNotLoaded, Severity: SeverityCritical, Count: 1,
					Href: "/admin/settings/network#phone-engine", Details: map[string]string{},
				})
			}
			if b, ok := h.d.PBX.AsteriskOutdated(); ok {
				attention = append(attention, AttentionItem{
					Kind: AttentionAsteriskOutdated, Severity: SeverityWarning, Count: 1,
					Href: "/admin/settings/network#phone-engine", Details: map[string]string{"build": b.User},
				})
			}
			if b, ok := h.d.PBX.AsteriskReplaced(); ok {
				kind := updater.KindBinary
				if h.d.Config != nil {
					kind = updater.ResolveKind(h.d.Config.InstallKind, updater.InContainer)
				}
				install, command := asteriskUpdate(kind, os.Getenv("KUBERNETES_SERVICE_HOST") != "")
				attention = append(attention, AttentionItem{
					Kind: AttentionAsteriskUpdate, Severity: SeverityWarning, Count: 1,
					Href:    "/admin/settings/network#phone-engine",
					Details: map[string]string{"build": b.User, "install": install, "command": command},
				})
			}
			if item, ok, err := h.phonesAwayAttention(ctx, now); err != nil {
				routeutil.Internal(w, r, "home phones not back", err)
				return
			} else if ok {
				attention = append(attention, item)
			}
			if h.d.PBX.OpusMissing() {
				attention = append(attention, AttentionItem{
					Kind: AttentionOpusMissing, Severity: SeverityWarning, Count: 1,
					Href: "/admin/settings/network#phone-engine", Details: map[string]string{},
				})
			}
		}

		if item, ok := h.limitedAttention(ctx); ok {
			attention = append(attention, item)
		}
		blocked, err := h.blockedAttention(ctx)
		if err != nil {
			routeutil.Internal(w, r, "home blocked addresses", err)
			return
		}
		attention = append(attention, blocked...)
		if item, ok, err := h.rtpAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home audio ports", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.natAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home external address", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if ids := h.d.PBX.LinesCut(); len(ids) > 0 {
			names, err := h.lineNames(ctx, ids)
			if err != nil {
				routeutil.Internal(w, r, "home line addresses", err)
				return
			}
			attention = append(attention, AttentionItem{Kind: AttentionLineAddressesCut, Severity: SeverityWarning, Count: len(ids),
				Href: "/admin/lines", Details: map[string]string{"names": joinTop(names, 3)}})
		}
		if names, err := bridges.WithoutOutsideLimit(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "home bridges", err)
			return
		} else if len(names) > 0 {
			attention = append(attention, AttentionItem{Kind: AttentionBridgeWithoutLimit, Severity: SeverityWarning, Count: len(names),
				Href: "/admin/lines/sites", Details: map[string]string{"names": joinTop(names, 3)}})
		}
		if item, ok, err := h.rtpSizeAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home audio port range", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if calls, limit, err := security.PeakWithoutDepartment(ctx, h.d.Store, now.AddDate(0, 0, -30)); err != nil {
			routeutil.Internal(w, r, "home outside calls without a department", err)
			return
		} else if limit > 0 && calls > limit {
			attention = append(attention, AttentionItem{Kind: AttentionOutsideAtOnce, Severity: SeverityWarning, Count: 1,
				Href: "/admin/settings/security#max-outbound-calls", Details: map[string]string{"calls": strconv.Itoa(calls), "limit": strconv.Itoa(limit)}})
		}
		if item, ok := h.musicAttention(); ok {
			attention = append(attention, item)
		}
		if h.d.Media != nil {
			if missing := h.d.Media.PacksMissing(); len(missing) > 0 {
				attention = append(attention, AttentionItem{Kind: AttentionSoundPacksMissing, Severity: SeverityWarning, Count: len(missing),
					Href: "/admin/incoming-calls/announcements", Details: map[string]string{"packs": strings.Join(missing, ", ")}})
			}
		}
		if h.d.Media != nil && h.d.Media.Behind(ctx) {
			attention = append(attention, AttentionItem{Kind: AttentionRecordingsBehind, Severity: SeverityWarning, Count: 1,
				Href: "/admin/incoming-calls/announcements", Details: map[string]string{}})
		}
		if item, ok := h.diskAttention(ctx); ok {
			attention = append(attention, item)
		}
		items, err := h.filesAttention(ctx)
		if err != nil {
			routeutil.Internal(w, r, "home files away", err)
			return
		}
		attention = append(attention, items...)
		if item, ok := h.recordingStorageAttention(); ok {
			attention = append(attention, item)
		}
		if g.Has("log.view") {
			_, lost, err := eventlog.List(ctx, h.d.Store, eventlog.Filter{Codes: eventlog.MessageLostCodes, From: now.AddDate(0, 0, -7)}, 1, 0)
			if err != nil {
				routeutil.Internal(w, r, "home lost messages", err)
				return
			}
			if lost > 0 {
				attention = append(attention, AttentionItem{Kind: AttentionMessagesLost, Severity: SeverityWarning, Count: lost,
					Href: "/admin/settings/logs?log=events&search=recording.message", Details: map[string]string{}})
			}
		}
		if n, err := recording.WithoutCall(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "home recordings without a call", err)
			return
		} else if n > 0 {
			attention = append(attention, AttentionItem{Kind: AttentionRecordingsWithoutCall, Severity: SeverityWarning, Count: n,
				Href: "/supervisor/calls/recordings", Details: map[string]string{}})
		}
		if item, ok, err := h.directoryCertificateAttention(ctx, now); err != nil {
			routeutil.Internal(w, r, "directory certificate", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok := h.clockAttention(); ok {
			attention = append(attention, item)
		}
		if item, ok := h.certificateAttention(now); ok {
			attention = append(attention, item)
		}
		if item, ok := h.plainHTTPAttention(); ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.tlsAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home devices without TLS", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if items, err := h.authorityAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home phones and the certificate", err)
			return
		} else {
			attention = append(attention, items...)
		}
		if items, err := h.makerAuthorityAttention(ctx, now, endedMakers); err != nil {
			routeutil.Internal(w, r, "home phone makers' authorities", err)
			return
		} else {
			attention = append(attention, items...)
		}
		if item, ok, err := h.handsetsAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home handsets", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.mailAttention(ctx, now); err != nil {
			routeutil.Internal(w, r, "home mail", err)
			return
		} else if ok {
			attention = append(attention, item)
		}

		var avail *string
		if h.updates != nil {
			if st := h.updates.Status(); st.Available != nil && st.Available.Version != "" {
				v := st.Available.Version
				avail = &v
				attention = append(attention, AttentionItem{
					Kind: AttentionUpdateReady, Severity: SeverityWarning, Count: 1,
					Href:    "/admin/settings/backup#system-updates",
					Details: map[string]string{"current": h.d.Version, "available": v},
				})
			}
		}
		if h.updates != nil && h.updates.Status().Kind == updater.KindAppliance {
			items, err := h.applianceAttention(ctx, now)
			if err != nil {
				routeutil.Internal(w, r, "home appliance", err)
				return
			}
			attention = append(attention, items...)
		}
		out.Figures.Version = &VersionFigure{
			Current:   h.d.Version,
			Available: avail,
			Href:      "/admin/settings/backup#system-updates",
		}
	}

	// 2. Backups (backup.view)
	if g.Has("backup.view") {
		if item, ok, err := h.backupAttention(ctx, now); err != nil {
			routeutil.Internal(w, r, "home backups", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}

	// 3. Lines / trunks (trunk.view)
	const maxHomeTrunks = 10000
	if trunkScope := g.Scope("trunk.view"); !trunkScope.None() {
		trunks, _, err := calling.ListTrunks(ctx, h.d.Store, trunkScope, maxHomeTrunks, 0)
		if err != nil {
			routeutil.Internal(w, r, "home trunks", err)
			return
		}
		var downIDs []int64
		var downNames []string
		var downStates []lines.State
		var secondIDs []int64
		var secondNames []string
		var secondStates []lines.State
		registeredCount := 0
		enabledCount := 0
		firstEnabledID := int64(0)
		firstEnabledName := ""
		firstUpName := ""
		// A line's state as the Lines pages say it (package lines)
		states := lines.Reader{PBX: h.d.PBX, Live: h.d.Live}.All(trunks)
		for i, t := range trunks {
			if !t.Enabled {
				continue
			}
			enabledCount++
			if firstEnabledID == 0 {
				firstEnabledID = t.ID
				firstEnabledName = t.Name
			}
			if states[i].Server == pbx.ServerSecond && states[i].State != lines.StateOff {
				secondIDs = append(secondIDs, t.ID)
				secondNames = append(secondNames, t.Name)
				secondStates = append(secondStates, states[i])
			}
			switch states[i].State {
			case lines.StateUp:
				registeredCount++
				if firstUpName == "" {
					firstUpName = t.Name
				}
			case lines.StateDown:
				downIDs = append(downIDs, t.ID)
				downNames = append(downNames, t.Name)
				downStates = append(downStates, states[i])
			}
		}
		out.Figures.Lines = &LinesFigure{
			Registered: registeredCount,
			Count:      len(trunks),
			Href:       "/admin/lines",
		}
		if len(downIDs) > 0 {
			href := "/admin/lines"
			if len(downIDs) == 1 {
				href = "/admin/lines/providers/" + idText(downIDs[0])
			}
			details := map[string]string{"names": joinTop(downNames, 3)}
			if len(downNames) == 1 {
				details["name"] = downNames[0]
				// Why and since when, as the line's page says it
				details["reason"] = downStates[0].Reason
				if downStates[0].Since != nil {
					details["since"] = httpx.ISOTime(downStates[0].Since.Time)
					if downStates[0].SinceAtLeast {
						details["since_at_least"] = "true"
					}
				}
			}
			attention = append(attention, AttentionItem{
				Kind: AttentionLinesDown, Severity: SeverityCritical, Count: len(downIDs),
				Href: href, Details: details,
			})
		}
		if len(secondIDs) > 0 {
			href := "/admin/lines"
			if len(secondIDs) == 1 {
				href = "/admin/lines/providers/" + idText(secondIDs[0])
			}
			details := map[string]string{"names": joinTop(secondNames, 3)}
			if len(secondNames) == 1 {
				details["name"] = secondNames[0]
				if secondStates[0].ServerSince != nil {
					details["since"] = httpx.ISOTime(secondStates[0].ServerSince.Time)
				}
			}
			attention = append(attention, AttentionItem{
				Kind: AttentionLinesOnSecondServer, Severity: SeverityWarning, Count: len(secondIDs),
				Href: href, Details: details,
			})
		}
		lineSummary := firstUpName
		if lineSummary == "" {
			lineSummary = firstEnabledName
		}
		lineHref := "/admin/lines"
		if enabledCount == 1 && firstEnabledID != 0 {
			lineHref = "/admin/lines/providers/" + idText(firstEnabledID)
		}
		// Done once a line is up: signed in at its provider, or answering
		// for a line by address. A line that is only switched on is not
		// connected yet, and the lines-down item says why.
		out.Setup.Steps = append(out.Setup.Steps, SetupStep{
			Key: StepConnectLine, Done: registeredCount > 0, Href: lineHref, Summary: lineSummary,
		})
	}

	// 3b. Emergency calls (route.view): what an emergency call does, from
	// the engine's own order (lines.EmergencyGap), as the Emergency calls
	// page says it, and saved dial codes that call the emergency services.
	// A server without any line has the setup guide's first step instead.
	if !g.Scope("route.view").None() && h.d.Calling != nil {
		item, ok, err := h.emergencyAttention(ctx, g)
		if err != nil {
			routeutil.Internal(w, r, "home emergency", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.emergencyCallerIDAttention(ctx, g); err != nil {
			routeutil.Internal(w, r, "home emergency caller id", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.numberAttention(ctx, g.Scope("route.view")); err != nil {
			routeutil.Internal(w, r, "home internal numbers", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.dialCodeAttention(ctx); err != nil {
			routeutil.Internal(w, r, "home dial codes", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		if item, ok, err := h.siteLineAttention(ctx, g.Scope("route.view")); err != nil {
			routeutil.Internal(w, r, "home site lines", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}
	if g.Has("trunk.view") {
		if item, ok, err := h.siteOwnLineAttention(ctx, g.Scope("trunk.view")); err != nil {
			routeutil.Internal(w, r, "home own lines of the sites", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}

	// 4. Numbers / DIDs (number.view)
	didStepDone := false
	if numScope := g.Scope("number.view"); !numScope.None() {
		cond, args := numScope.SQL("department_id")
		var didCount int
		if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM dids WHERE `+cond, args...).Scan(&didCount); err != nil {
			routeutil.Internal(w, r, "home dids", err)
			return
		}
		didStepDone = didCount > 0
		summary := ""
		if didCount > 0 {
			summary = strconv.Itoa(didCount)
		}
		out.Setup.Steps = append(out.Setup.Steps, SetupStep{
			Key: StepAddNumbers, Done: didStepDone, Href: "/admin/incoming-calls", Summary: summary,
		})
	}

	// 5. People reachability & Add people step
	extScope := g.Scope("extension.view")
	devScope := g.Scope("device.view")
	acctScope := g.Scope("account.view")
	peopleHref := "/admin/people"
	if acctScope.None() {
		peopleHref = "/admin/people/extensions"
	}
	if peopleScope := intersectScope(extScope, devScope); !acctScope.None() && !peopleScope.None() {
		fig, item, err := h.peopleReachability(ctx, peopleScope, acctScope)
		if err != nil {
			routeutil.Internal(w, r, "home people", err)
			return
		}
		out.Figures.People = fig
		if item != nil {
			attention = append(attention, *item)
		}
	}

	if editScope := g.Scope("account.edit"); !editScope.None() {
		items, err := h.accountAttention(ctx, editScope)
		if err != nil {
			routeutil.Internal(w, r, "home accounts", err)
			return
		}
		attention = append(attention, items...)
	}
	if g.Has("integration.view") {
		item, err := h.directoryCheckAttention(ctx)
		if err != nil {
			routeutil.Internal(w, r, "home directory", err)
			return
		}
		if item != nil {
			attention = append(attention, *item)
		}
		waiting, err := lookup.SignInsWaiting(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "home lookup providers", err)
			return
		}
		if len(waiting) > 0 {
			details := map[string]string{"names": strings.Join(waiting, ", ")}
			if len(waiting) == 1 {
				details["name"] = waiting[0]
			}
			attention = append(attention, AttentionItem{Kind: AttentionLookupSignIn, Severity: SeverityWarning, Count: len(waiting),
				Href: "/admin/settings/integrations#caller-lookup", Details: details})
		}
	}

	peopleStepDone := false
	enabledExtCount := 0
	if !extScope.None() {
		cond, args := extScope.SQL("department_id")
		if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM extensions WHERE enabled = 1 AND `+cond, args...).Scan(&enabledExtCount); err != nil {
			routeutil.Internal(w, r, "home extensions", err)
			return
		}
		peopleStepDone = enabledExtCount > 0
		summary := ""
		if enabledExtCount > 0 {
			summary = strconv.Itoa(enabledExtCount)
		}
		out.Setup.Steps = append(out.Setup.Steps, SetupStep{
			Key: StepAddPeople, Done: peopleStepDone, Href: peopleHref, Summary: summary,
		})
	} else if !acctScope.None() {
		acctCount, err := h.activeAccountCount(ctx, acctScope)
		if err != nil {
			routeutil.Internal(w, r, "home accounts", err)
			return
		}
		peopleStepDone = acctCount > 1
		summary := ""
		if acctCount > 1 {
			summary = strconv.Itoa(acctCount)
		}
		out.Setup.Steps = append(out.Setup.Steps, SetupStep{
			Key: StepAddPeople, Done: peopleStepDone, Href: "/admin/people", Summary: summary,
		})
	}

	// 6. Incoming call routing step (number/officehours/ringgroup/queue/ivr/callflow view)
	routeStepDone := false
	if routeHref, hasRoutePerm := firstRoutingHref(g); hasRoutePerm {
		var err error
		routeStepDone, err = h.hasIncomingRouting(ctx, g)
		if err != nil {
			routeutil.Internal(w, r, "home routing", err)
			return
		}
		out.Setup.Steps = append(out.Setup.Steps, SetupStep{
			Key: StepRouteCalls, Done: routeStepDone, Href: routeHref, Summary: "",
		})
	}

	// 7. Voicemail capacity (voicemail.view)
	if vmScope := g.Scope("voicemail.view"); !vmScope.None() {
		if item, ok, err := h.voicemailAttention(ctx, vmScope, g.Has("server.config")); err != nil {
			routeutil.Internal(w, r, "home voicemail", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}

	// 7a. Somebody keeps trying the PINs of mailboxes (voicemail.view)
	if vmScope := g.Scope("voicemail.view"); !vmScope.None() {
		boxes, err := voicemail.WrongPINs(ctx, h.d.Store, vmScope, now)
		if err != nil {
			routeutil.Internal(w, r, "home voicemail PINs", err)
			return
		}
		if len(boxes) > 0 {
			attention = append(attention, AttentionItem{Kind: AttentionVoicemailPINs, Severity: SeverityWarning, Count: len(boxes),
				Href: "/admin/incoming-calls/voicemail", Details: map[string]string{"names": joinTop(boxes, 3)}})
		}
	}

	// 7b. Messages of call flows that went over a cap (callflow.view)
	if flowScope := g.Scope("callflow.view"); !flowScope.None() {
		if item, ok, err := h.flowMessagesAttention(ctx, flowScope, now); err != nil {
			routeutil.Internal(w, r, "home call flow messages", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}

	// 7b2. Call flows whose numbers from the caller stay inside (callflow.view)
	if flowScope := g.Scope("callflow.view"); !flowScope.None() {
		limited, err := callflows.LimitedNumbers(ctx, h.d.Store, flowScope)
		if err != nil {
			routeutil.Internal(w, r, "home call flow numbers", err)
			return
		}
		if len(limited) > 0 {
			attention = append(attention, flowNumbersAttention(limited))
		}
	}

	// 7c. Live chat widgets full for a while (chat.edit, which the Live
	// chat page needs)
	if chatScope := g.Scope("chat.edit"); !chatScope.None() && h.d.Widgets != nil {
		if item, ok, err := h.liveChatFullAttention(ctx, chatScope, now); err != nil {
			routeutil.Internal(w, r, "home live chat widgets", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}

	// 7d. Desk phones refused for a changed identification, a closed window
	// or an ended certificate (device.view)
	if phoneScope := g.Scope("device.view"); !phoneScope.None() {
		if item, _, err := h.phoneRefusedAttention(ctx, phoneScope, AttentionPhoneRefused, `f.reason IN (?, ?)`, provisioning.ReasonIdentity, provisioning.ReasonWindowClosed); err != nil {
			routeutil.Internal(w, r, "home refused phones", err)
			return
		} else if item.Count > 0 {
			attention = append(attention, item)
		}
		item, models, err := h.phoneCertificateAttention(ctx, phoneScope)
		if err != nil {
			routeutil.Internal(w, r, "home phones with an ended certificate", err)
			return
		}
		if item.Count > 0 {
			attention = append(attention, item)
			// Named here: the maker's own item would be a second one for them
			attention = slices.DeleteFunc(attention, func(a AttentionItem) bool {
				return a.Kind == AttentionMakerAuthority && slices.ContainsFunc(endedMakers[a.Details["maker"]], func(m string) bool { return models[m] })
			})
		}
	}

	// 7e. Backup targets without the copies the server expects (backup.view).
	// The archives of voicemail, faxes and recordings that fail for it have no item of
	// their own; the one of the chat says how many days are missing
	away := map[string]bool{}
	if g.HasSystem("backup.view") {
		places, err := copies.AwayPlaces(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "home targets away", err)
			return
		}
		for _, p := range places {
			away[p.Feature] = true
		}
		attention = append(attention, targetsAway(places)...)
		if h.backups != nil {
			list, err := h.backups.Targets(ctx)
			if err != nil {
				routeutil.Internal(w, r, "home targets", err)
				return
			}
			attention = append(attention, targetsAtOnePlace(list)...)
			others, err := h.backups.OtherServers(ctx, list)
			if err != nil {
				routeutil.Internal(w, r, "home other servers", err)
				return
			}
			var names []string
			for _, t := range list {
				if t.Enabled && !others[t.ID].IsZero() {
					names = append(names, t.Name)
				}
			}
			if len(names) > 0 {
				attention = append(attention, AttentionItem{Kind: AttentionTargetOtherServer, Severity: SeverityCritical, Count: len(names),
					Href: "/admin/settings/backup#backup-targets", Details: map[string]string{"targets": joinTop(names, 3)}})
			}
		}
	}
	// What a restore left without an entry (backup.view)
	if g.HasSystem("backup.view") && h.d.Found != nil {
		if last := h.d.Found.Last(); last.Gap != nil && last.Gap.Holds(now) && len(last.Items) > 0 {
			attention = append(attention, AttentionItem{Kind: AttentionFilesWithoutEntry, Severity: SeverityWarning, Count: len(last.Items),
				Href: "/admin/settings/backup#found-files", Details: map[string]string{"kept_until": httpx.ISOTime(last.Gap.Until)}})
		}
	}
	// Single recordings that could not be archived (backup.view). When the
	// archive as a whole stands still its own item says why
	if g.HasSystem("backup.view") && !away[recording.Dir] {
		if item, ok, err := h.recordingsNotArchived(ctx, now); err != nil {
			routeutil.Internal(w, r, "home recordings not archived", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}
	// The chat archive behind (chat.edit, which reads Chat settings)
	if !g.Scope(chat.PermSupervisor).None() {
		if item, ok, err := h.chatArchiveAttention(ctx, now, g.HasSystem("backup.view")); err != nil {
			routeutil.Internal(w, r, "home chat archive", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
		// and the malware check of its files
		failure, err := chat.ReadScanFailure(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "home malware check", err)
			return
		}
		if failure != nil {
			item := AttentionItem{Kind: AttentionMalwareCheckFailing, Severity: SeverityWarning, Count: 1, Href: "/admin/messaging",
				Details: map[string]string{"since": httpx.ISOTime(failure.Since)}}
			// It can name the server clamd runs on
			if g.HasSystem("server.config") {
				item.Details["error"] = failure.Error
			}
			attention = append(attention, item)
		}
	}
	// Recordings that could not be deleted (recording.delete)
	if scope := g.Scope("recording.delete"); !scope.None() {
		if item, ok, err := h.recordingsNotDeleted(ctx, scope, g.HasSystem("backup.view")); err != nil {
			routeutil.Internal(w, r, "home recordings not deleted", err)
			return
		} else if ok {
			attention = append(attention, item)
		}
	}
	// A standby whose sync fails, and the voicemail archive failing
	// (server.config, which reads their settings)
	if g.HasSystem("server.config") {
		sync, err := failover.LastSync(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "home standby", err)
			return
		}
		if sync.SyncError != "" {
			why := strings.TrimPrefix(sync.SyncError, "failover: ")
			if sync.Dropped != "" {
				// First, as there is nothing to take over with
				why = sync.Dropped + "; " + why
			}
			details := map[string]string{"error": why}
			if !sync.BackupCreatedAt.IsZero() {
				details["backup_created_at"] = httpx.ISOTime(sync.BackupCreatedAt)
			}
			attention = append(attention, AttentionItem{Kind: AttentionStandbySyncFailed, Severity: SeverityWarning, Count: 1,
				Href: "/admin/settings/backup#system-standby", Details: details})
		}
		if a := sync.Attempts; a.Hook != "" {
			details := map[string]string{"since": httpx.ISOTime(a.Moved)}
			if a.Error != "" {
				details["error"] = a.Error
			}
			attention = append(attention, AttentionItem{Kind: AttentionTakeoverUnfinished, Severity: SeverityCritical, Count: 1,
				Href: "/admin/settings/backup#system-standby", Details: details})
		}
		st, err := voicemail.ReadArchiveStatus(ctx, h.d.Store, now)
		if err != nil {
			routeutil.Internal(w, r, "home voicemail archive", err)
			return
		}
		if st.Failed && !away[voicemail.Folder] {
			item := AttentionItem{Kind: AttentionVoicemailArchiveFailed, Severity: SeverityWarning, Count: st.Waiting,
				Href: "/admin/incoming-calls/voicemail?tab=settings"}
			// The error can name the target's path, host or bucket
			if g.HasSystem("backup.view") {
				item.Details = map[string]string{"error": st.LastError}
			}
			attention = append(attention, item)
		}
		// The fax archive likewise
		if st, err = fax.ReadArchiveStatus(ctx, h.d.Store, now); err != nil {
			routeutil.Internal(w, r, "home fax archive", err)
			return
		}
		if st.Failed && !away[fax.Dir] {
			item := AttentionItem{Kind: AttentionFaxArchiveFailed, Severity: SeverityWarning, Count: st.Waiting, Href: "/admin/settings/mail#fax-archive"}
			if g.HasSystem("backup.view") {
				item.Details = map[string]string{"error": st.LastError}
			}
			attention = append(attention, item)
		}
		late, err := fax.PrintersInTrouble(ctx, h.d.Store, now.Add(-faxPrinterLate))
		if err != nil {
			routeutil.Internal(w, r, "home fax printers", err)
			return
		}
		if len(late) > 0 {
			waiting := 0
			for _, p := range late {
				waiting += p.Waiting
			}
			item := AttentionItem{Kind: AttentionFaxPrinter, Severity: SeverityWarning, Count: waiting, Href: "/admin/settings/mail#fax-printers",
				Details: map[string]string{"printer": late[0].Name, "reason": late[0].Problem, "printers": strconv.Itoa(len(late))}}
			if late[0].Problem == fax.PrintComputerGone {
				// Its fax offers another printer
				id, err := fax.OldestPrint(ctx, h.d.Store, late[0].ID)
				if err != nil {
					routeutil.Internal(w, r, "home fax printers", err)
					return
				}
				if id != 0 {
					item.Href = "/supervisor/calls/faxes?fax=" + strconv.FormatInt(id, 10)
				}
			}
			attention = append(attention, item)
		}
		left, err := fax.PrintersLeft(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "home fax printers", err)
			return
		}
		if len(left) > 0 {
			boxes := 0
			for _, p := range left {
				boxes += p.Boxes
			}
			// The box opens with its printers to choose from
			box, err := fax.BoxOn(ctx, h.d.Store, left[0].ID)
			if err != nil {
				routeutil.Internal(w, r, "home fax printers", err)
				return
			}
			attention = append(attention, AttentionItem{Kind: AttentionFaxPrinterLeft, Severity: SeverityWarning, Count: boxes, Href: "/supervisor/calls/faxes?tab=boxes&edit=" + strconv.FormatInt(box, 10),
				Details: map[string]string{"printer": left[0].Name, "computer": left[0].Computer}})
		}
		// And the recordings' archive
		why, waiting, err := recording.ReadArchiveFailure(ctx, h.d.Store, now)
		if err != nil {
			routeutil.Internal(w, r, "home recording archive", err)
			return
		}
		if why != "" && !away[recording.Dir] {
			item := AttentionItem{Kind: AttentionRecordingArchiveFailed, Severity: SeverityWarning, Count: waiting, Href: "/admin/settings/recording"}
			if g.HasSystem("backup.view") {
				item.Details = map[string]string{"error": why}
			}
			attention = append(attention, item)
		}
	}

	// 8. Live calls figure (call.view)
	if callScope := g.Scope("call.view"); !callScope.None() {
		liveCount := 0
		if h.d.PBX != nil {
			calls, err := h.d.PBX.Calls(ctx)
			if err != nil && !errors.Is(err, engine.ErrStopped) {
				routeutil.Internal(w, r, "home live calls", err)
				return
			}
			for _, c := range calls {
				lc := live.CallOf(c, nil)
				if g.HasIn("call.view", lc.Department()) {
					liveCount++
				}
			}
		}
		out.Figures.LiveCalls = &LiveCallsFigure{Count: liveCount, Href: "/supervisor/live"}
	}

	// 9. Recent activity (audit.view)
	if auditScope := g.Scope("audit.view"); !auditScope.None() {
		items, err := h.recentActivity(ctx, auditScope, acctScope)
		if err != nil {
			routeutil.Internal(w, r, "home activity", err)
			return
		}
		out.RecentActivity = &items
	}

	// Order attention: critical outages before warnings, telephony outages before background system items.
	sort.SliceStable(attention, func(i, j int) bool {
		si, sj := severityRank(attention[i].Severity), severityRank(attention[j].Severity)
		if si != sj {
			return si < sj
		}
		return kindRank(attention[i].Kind) < kindRank(attention[j].Kind)
	})
	if attention != nil {
		out.Attention = attention
	}

	// Compute setup progress and whether the system is new (setup) or running.
	out.Setup.Count = len(out.Setup.Steps)
	for _, s := range out.Setup.Steps {
		if s.Done {
			out.Setup.Done++
		}
	}
	running, err := h.serverIsRunning(ctx, g, adminDeptScope(g))
	if err != nil {
		routeutil.Internal(w, r, "home mode", err)
		return
	}
	if out.Setup.Count > 0 && out.Setup.Done < out.Setup.Count && !running {
		out.Mode = HomeModeSetup
	} else {
		out.Mode = HomeModeRunning
	}

	kit.OK(w, r, out)
}

// limitedAttention is the item for the sources of too many SIP requests.
func (h *homeHandlers) limitedAttention(ctx context.Context) (AttentionItem, bool) {
	over := h.sec.LimitedNow()
	if len(over) == 0 {
		return AttentionItem{}, false
	}
	details := map[string]string{"address": over[0].Address}
	if id, err := strconv.ParseInt(strings.TrimPrefix(over[0].User, "dev-"), 10, 64); err == nil && strings.HasPrefix(over[0].User, "dev-") && over[0].Registered {
		var phone, extension string
		// A user that is no phone here is only shown by its address
		if h.d.Store.QueryRow(ctx, `SELECT d.name, e.number FROM devices d JOIN extensions e ON e.id = d.extension_id WHERE d.id = ?`,
			id).Scan(&phone, &extension) == nil {
			details["phone"], details["extension"] = phone, extension
		}
	}
	return AttentionItem{Kind: AttentionSIPRequestsLimited, Severity: SeverityWarning, Count: len(over),
		Href: "/admin/settings/security#security-events", Details: details}, true
}

// maxBlockedItems is how many blocks Admin Home names at once.
const maxBlockedItems = 3

// blockedAttention are the items for the blocks that keep somebody out.
func (h *homeHandlers) blockedAttention(ctx context.Context) ([]AttentionItem, error) {
	if h.sec == nil {
		return nil, nil
	}
	hits := h.sec.Hits()
	names := make([][]string, len(hits))
	add := func(i int, label string) {
		// A person with two phones is named once
		if label = strings.TrimSpace(label); label != "" && !slices.Contains(names[i], label) {
			names[i] = append(names[i], label)
		}
	}
	for _, q := range []struct {
		ids                  func(security.Hit) []string
		column, label, where string
	}{
		{func(hit security.Hit) []string { return hit.Devices }, "d.id",
			`e.number || ' ' || e.name FROM devices d JOIN extensions e ON e.id = d.extension_id`, "d.enabled = 1 AND e.enabled = 1"},
		{func(hit security.Hit) []string { return hit.Accounts }, "id",
			`CASE WHEN first_name || last_name = '' THEN username ELSE first_name || ' ' || last_name END FROM accounts`, "status = 'active'"},
	} {
		var ids []int64
		for _, hit := range hits {
			for _, text := range q.ids(hit) {
				if id, err := strconv.ParseInt(text, 10, 64); err == nil {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		labels, err := h.labels(ctx, "SELECT "+q.column+", "+q.label+" WHERE "+q.where+" AND "+store.AmongSQL(q.column, ids))
		if err != nil {
			return nil, err
		}
		for i, hit := range hits {
			for _, id := range q.ids(hit) {
				add(i, labels[id])
			}
		}
	}
	rows, err := h.d.Store.Query(ctx, `SELECT name, last_address FROM sites WHERE enabled = 1 AND secret_hash <> '' AND last_address <> '' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, address string
		if err := rows.Scan(&name, &address); err != nil {
			return nil, err
		}
		if host, _, err := net.SplitHostPort(address); err == nil {
			address = host
		}
		v := h.sec.CheckConsole(address)
		if !v.Blocked() || v.Reach != security.ReachAll {
			continue
		}
		i := slices.IndexFunc(hits, func(b security.Hit) bool {
			return v.EntryID != "" && b.EntryID == v.EntryID || v.EntryID == "" && b.Address == address
		})
		if i < 0 {
			hits, names, i = append(hits, security.Hit{Address: address, EntryID: v.EntryID, FeedID: v.FeedID}), append(names, nil), len(hits)
		}
		add(i, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []AttentionItem
	for i, hit := range hits {
		if len(names[i]) == 0 {
			continue
		}
		details := map[string]string{"address": hit.Address, "names": joinTop(names[i], 3)}
		if id, err := strconv.ParseInt(hit.EntryID, 10, 64); err == nil {
			e, err := security.GetEntry(ctx, h.d.Store, id)
			if errors.Is(err, security.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			details["entry"], details["address"] = e.ID, e.Address
		}
		out = append(out, AttentionItem{Kind: AttentionAddressBlocked, Severity: SeverityWarning, Count: len(names[i]),
			Href: "/admin/settings/security/protection", Details: details})
		if len(out) == maxBlockedItems {
			break
		}
	}
	return out, nil
}

// labels are the rows of a query for an id and a text, by id.
func (h *homeHandlers) labels(ctx context.Context, query string) (map[string]string, error) {
	rows, err := h.d.Store.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id int64
		var label string
		if err := rows.Scan(&id, &label); err != nil {
			return nil, err
		}
		out[strconv.FormatInt(id, 10)] = label
	}
	return out, rows.Err()
}

// faxPrinterLate is how long a printer may be in trouble before Home says so:
// somebody refilling the paper needs no notice.
const faxPrinterLate = 2 * time.Minute

func severityRank(s string) int {
	if s == SeverityCritical {
		return 0
	}
	return 1
}

// asteriskUpdate is what updates Asterisk on an install of this kind: where the
// notice says it is ("" for a server somebody runs by hand) and the command, if one
// does it. The update from the console leaves Asterisk as it is on a native install.
func asteriskUpdate(kind string, kubernetes bool) (install, command string) {
	switch {
	case kubernetes:
		return "kubernetes", ""
	case updater.ByRootUnit(kind):
		return "native", "sudo bash /opt/neopbx/neopbx.sh update --download"
	case kind == updater.KindDocker:
		return "docker", "sudo bash /opt/neopbx/neopbx-docker.sh update"
	}
	return "", ""
}

func kindRank(kind string) int {
	switch kind {
	case AttentionTakeoverUnfinished, AttentionPhoneEngineDown, AttentionPhoneEngineOff, AttentionPhoneConfigNotLoaded:
		return 0
	case AttentionLinesDown, AttentionLinesOnSecondServer, AttentionEmergency, AttentionNumberEmergency, AttentionDialCodeEmergency, AttentionSiteEmergencyLine, AttentionSiteOwnLine, AttentionEmergencyCallerID, AttentionLineAddressesCut, AttentionNATAddress, AttentionBridgeWithoutLimit, AttentionRTPBlockedPort,
		AttentionRTPTooSmall, AttentionOutsideAtOnce, AttentionMusicUnreadable, AttentionSoundPacksMissing, AttentionRecordingsBehind, AttentionRecordingsWithoutCall, AttentionFilesAway, AttentionRecordingsWaiting, AttentionFilesWaiting, AttentionPhoneLoginPending, AttentionAsteriskOutdated, AttentionAsteriskUpdate, AttentionCallSettingsOld, AttentionOpusMissing, AttentionSIPRequestsLimited, AttentionAddressBlocked, AttentionClockWrong, AttentionPhonesAway:
		return 1
	case AttentionPeopleUnreachable:
		return 2
	case AttentionVoicemailFull, AttentionVoicemailPINs, AttentionMessagesLost:
		return 3
	case AttentionBackupFailed, AttentionBackupOverdue, AttentionChatArchiveBehind, AttentionVoicemailArchiveFailed, AttentionFaxArchiveFailed, AttentionRecordingArchiveFailed, AttentionRecordingsNotArchived, AttentionRecordingsNotDeleted, AttentionFilesWithoutEntry, AttentionTargetAway, AttentionTargetMoved, AttentionTargetsSamePlace, AttentionTargetOtherServer, AttentionStandbySyncFailed, AttentionCallRecords, AttentionMalwareCheckFailing:
		return 4
	case AttentionCertificateExpired, AttentionCertificateExpiring, AttentionDirectoryCertificate, AttentionDevicesWithoutTLS, AttentionHandsetsDiffer, AttentionPhonesUntrusting, AttentionPhonesUnchecked, AttentionCertificateWaits, AttentionMakerAuthority, AttentionPhoneRefused, AttentionPhoneCertificateEnded:
		return 5
	case AttentionDiskFull, AttentionDiskLow, AttentionRecordingStorageFull:
		return 6
	case AttentionMailFailing, AttentionFaxPrinter, AttentionFaxPrinterLeft:
		return 7
	case AttentionUpdateReady:
		return 8
	default:
		return 9
	}
}

func adminDeptScope(g *access.Grants) access.Scope {
	if g == nil {
		return access.Scope{}
	}
	if g.Owner {
		return access.Scope{All: true}
	}
	seen := map[int64]bool{}
	for d := range g.Memberships() {
		seen[d] = true
	}
	for _, p := range g.Permissions() {
		s := g.Scope(p)
		if s.All {
			return access.Scope{All: true}
		}
		for _, id := range s.IDs {
			seen[id] = true
		}
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return access.Scope{IDs: ids}
}

func (h *homeHandlers) hasRow(ctx context.Context, query string, args ...any) (bool, error) {
	var one int
	err := h.d.Store.QueryRow(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// serverIsRunning decides between the setup guide and the running page: a
// server with calls, or with a line and a number whose path takes calls
// (the same paths the step "Decide what happens to a call" reads), or
// with something set up a call could go to, is running.
func (h *homeHandlers) serverIsRunning(ctx context.Context, g *access.Grants, deptScope access.Scope) (bool, error) {
	if deptScope.None() {
		return false, nil
	}
	cond, args := deptScope.SQL("department_id")
	hasExts, err := h.hasRow(ctx, `SELECT 1 FROM extensions WHERE enabled = 1 AND `+cond+` LIMIT 1`, args...)
	if err != nil || !hasExts {
		return false, err
	}
	hasCalls, err := h.hasRow(ctx, `SELECT 1 FROM calls WHERE `+cond+` LIMIT 1`, args...)
	if err != nil || hasCalls {
		return hasCalls, err
	}
	_, trunkTotal, err := calling.ListTrunks(ctx, h.d.Store, deptScope, 1, 0)
	if err != nil || trunkTotal == 0 {
		return false, err
	}
	hasDIDs, err := h.hasRow(ctx, `SELECT 1 FROM dids WHERE `+cond+` LIMIT 1`, args...)
	if err != nil || !hasDIDs {
		return false, err
	}
	if h.d.Calling != nil {
		routed, err := h.numberTakesCalls(ctx, g, deptScope, true)
		if err != nil || routed {
			return routed, err
		}
	}
	for _, table := range []string{"schedules", "ring_groups", "queues", "ivr_menus", "call_flows"} {
		ok, err := h.hasRow(ctx, `SELECT 1 FROM `+table+` WHERE `+cond+` LIMIT 1`, args...)
		if err != nil || ok {
			return ok, err
		}
	}
	return h.hasRow(ctx, `SELECT 1 FROM voicemail_boxes WHERE kind = 'shared' AND `+cond+` LIMIT 1`, args...)
}

func (h *homeHandlers) diskAttention(ctx context.Context) (AttentionItem, bool) {
	if h.d.Config == nil {
		return AttentionItem{}, false
	}
	fn := HomeDisks
	if fn == nil {
		fn = storage.Disks
	}
	disks := fn(h.d.Config, storage.ReadThresholds(ctx, h.d.Store))
	var worst *storage.Disk
	affected := 0
	for i := range disks {
		d := &disks[i]
		if d.State != storage.StateLow && d.State != storage.StateFull {
			continue
		}
		affected++
		if worst == nil ||
			(d.State == storage.StateFull && worst.State != storage.StateFull) ||
			(d.State == worst.State && d.FreePercent < worst.FreePercent) {
			worst = d
		}
	}
	if worst == nil {
		return AttentionItem{}, false
	}
	kind, sev := AttentionDiskLow, SeverityWarning
	if worst.State == storage.StateFull {
		kind, sev = AttentionDiskFull, SeverityCritical
	}
	details := map[string]string{
		"free_percent": strconv.Itoa(worst.FreePercent),
	}
	if worst.TotalBytes > 0 {
		details["free_bytes"] = strconv.FormatInt(worst.FreeBytes, 10)
		details["total_bytes"] = strconv.FormatInt(worst.TotalBytes, 10)
	}
	return AttentionItem{
		Kind: kind, Severity: sev, Count: affected,
		Href:    "/admin/settings/backup#system-storage",
		Details: details,
	}, true
}

// filesAttention names the folders of recordings, voicemail, faxes and meeting
// recordings whose files are not there, and counts the files that wait for theirs.
func (h *homeHandlers) filesAttention(ctx context.Context) ([]AttentionItem, error) {
	var out []AttentionItem
	waiting := AttentionItem{Kind: AttentionFilesWaiting, Severity: SeverityWarning, Href: "/admin/settings/backup#system-storage", Details: map[string]string{}}
	count := func(wait func(context.Context) (int, string, error)) error {
		n, why, err := wait(ctx)
		if waiting.Count += n; why != "" {
			waiting.Details["error"] = why
		}
		return err
	}
	check := func(folder string, away func(context.Context) (bool, error)) error {
		is, err := away(ctx)
		if is {
			out = append(out, AttentionItem{Kind: AttentionFilesAway, Severity: SeverityCritical, Count: 1,
				Href: "/admin/settings/backup#system-storage", Details: map[string]string{"folder": folder, "file": copies.Marker}})
		}
		return err
	}
	if h.d.Recording != nil {
		if err := check(recording.Dir, h.d.Recording.FilesAway); err != nil {
			return nil, err
		}
		n, why, err := recording.ReadWaiting(ctx, h.d.Store)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			details := map[string]string{}
			if why != "" {
				details["error"] = why
			}
			out = append(out, AttentionItem{Kind: AttentionRecordingsWaiting, Severity: SeverityWarning, Count: n,
				Href: "/admin/settings/backup#system-storage", Details: details})
		}
	}
	if h.d.Voicemail != nil {
		if err := errors.Join(check(voicemail.MessagesFolder, h.d.Voicemail.FilesAway), check(voicemail.GreetingsFolder, h.d.Voicemail.GreetingsAway),
			count(h.d.Voicemail.Waiting)); err != nil {
			return nil, err
		}
	}
	if h.d.Fax != nil {
		if err := errors.Join(check(fax.Dir, h.d.Fax.FilesAway), count(h.d.Fax.Waiting)); err != nil {
			return nil, err
		}
	}
	if h.d.Media != nil {
		if err := check(media.CustomDir, h.d.Media.FilesAway); ctx.Err() != nil {
			return nil, ctx.Err()
		} else if err != nil {
			// Home says already that they cannot be read (AttentionRecordingsBehind)
			logging.Logf("overview", "WARN: look for the uploaded prompts: %v", err)
		}
		if err := check(media.MOHDir, music.New(h.d.Store, h.d.Media).FilesAway); err != nil {
			return nil, err
		}
	}
	if h.d.Config != nil && h.d.Config.MediaDir != "" {
		if err := check(chat.FilesFolder, func(ctx context.Context) (bool, error) {
			return chat.FilesAway(ctx, h.d.Store, filepath.Join(h.d.Config.MediaDir, chat.FilesFolder), h.now())
		}); err != nil {
			return nil, err
		}
		if err := check(ivr.GreetingsFolder, func(ctx context.Context) (bool, error) {
			return ivr.GreetingsAway(ctx, h.d.Store, filepath.Join(h.d.Config.MediaDir, ivr.GreetingsFolder), h.now())
		}); err != nil {
			return nil, err
		}
	}
	if h.meetings != nil {
		n := len(out)
		if err := check(h.meetings.RecordingsDir(), h.meetings.FilesAway); err != nil {
			return nil, err
		}
		if len(out) > n {
			out[n].Details["area"] = "meetings"
		}
		if err := count(h.meetings.Waiting); err != nil {
			return nil, err
		}
		had, err := h.meetings.Trouble(ctx)
		if err != nil {
			return nil, err
		}
		for _, it := range []AttentionItem{{Kind: AttentionMeetingsLost, Count: had.Lost, Details: map[string]string{}},
			{Kind: AttentionMeetingsCut, Count: had.Cut, Details: map[string]string{}},
			{Kind: AttentionMeetingsFailed, Count: had.Failed, Details: map[string]string{"reason": had.Why}}} {
			if it.Count > 0 {
				it.Severity, it.Href = SeverityWarning, "/admin/settings/backup#system-storage"
				out = append(out, it)
			}
		}
	}
	if waiting.Count > 0 {
		out = append(out, waiting)
	}
	return out, nil
}

// rtpAttention names an RTP range that holds the port browsers never send
// to: one that was set before such a range was refused, and kept. The row
// leads to the audio ports, where a range above 10080 fixes it.
func (h *homeHandlers) rtpAttention(ctx context.Context) (AttentionItem, bool, error) {
	if h.d.Config == nil {
		return AttentionItem{}, false, nil
	}
	saved, err := h.d.Store.AllConfig(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	cfg, _ := h.d.Config.Reload(saved)
	if cfg == nil || !config.RTPRangeHoldsBlockedPort(cfg.RTPPortStart, cfg.RTPPortEnd) {
		return AttentionItem{}, false, nil
	}
	return AttentionItem{
		Kind: AttentionRTPBlockedPort, Severity: SeverityWarning, Count: 1,
		Href: "/admin/settings/network#rtp-group",
		Details: map[string]string{
			"start": strconv.Itoa(cfg.RTPPortStart),
			"end":   strconv.Itoa(cfg.RTPPortEnd),
		},
	}, true, nil
}

// natAttention names the worst of what the check of the external address and
// the local networks found (pbx.Service.NATProblems). One row: the same two
// settings fix all of them, and the next one shows once this one is gone.
func (h *homeHandlers) natAttention(ctx context.Context) (AttentionItem, bool, error) {
	found := h.d.PBX.NATProblems(ctx)
	if len(found) == 0 {
		return AttentionItem{}, false, nil
	}
	p := found[0]
	item := AttentionItem{Kind: AttentionNATAddress, Severity: SeverityWarning, Count: max(len(p.Trunks), p.Phones, 1),
		Href: "/admin/settings/network#nat-group", Details: map[string]string{"problem": p.Kind, "network": p.Network}}
	if p.Address.IsValid() {
		item.Details["address"] = p.Address.String()
	}
	saved, err := h.d.Store.AllConfig(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	if h.d.Config != nil {
		if cfg, _ := h.d.Config.Reload(saved); cfg != nil {
			item.Details["external"] = cfg.ExternalAddress
		}
	}
	lines, err := h.lineNames(ctx, p.Trunks)
	if err != nil {
		return AttentionItem{}, false, err
	}
	item.Details["names"] = strings.Join(lines, ", ")
	return item, true, nil
}

// lineNames are the names of the lines and bridges with the given trunk ids.
func (h *homeHandlers) lineNames(ctx context.Context, ids []string) ([]string, error) {
	names := map[string]string{}
	trunks, _, err := calling.ListTrunks(ctx, h.d.Store, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, t := range trunks {
		names[strconv.FormatInt(t.ID, 10)] = t.Name
	}
	list, _, err := bridges.List(ctx, h.d.Store, 1000000, 0)
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		names[b.TrunkID()] = b.Name
	}
	var lines []string
	for _, id := range ids {
		if n := names[id]; n != "" {
			lines = append(lines, n)
		}
	}
	return lines, nil
}

// tlsAttention says when devices set to TLS run on another transport
// because the server does not offer SIP over TLS now (#2573). Its cause
// says why: "restart" while the configuration writes the TLS listener
// and Asterisk does not have it before its next restart, the entry then
// leading to the phone engine's restart; "off" while SIP over TLS is off
// or the server has no certificate for it. Only devices that run count:
// enabled, of an enabled extension.
func (h *homeHandlers) tlsAttention(ctx context.Context) (AttentionItem, bool, error) {
	if h.d.Calling == nil || h.d.Calling.Offer().TLS {
		return AttentionItem{}, false, nil
	}
	var n int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE d.transport = 'tls' AND d.enabled = 1 AND e.enabled = 1`).Scan(&n); err != nil {
		return AttentionItem{}, false, err
	}
	if n == 0 {
		return AttentionItem{}, false, nil
	}
	item := AttentionItem{
		Kind: AttentionDevicesWithoutTLS, Severity: SeverityWarning, Count: n,
		Href: "/admin/settings/network#certificate-in-use", Details: map[string]string{"cause": "off"},
	}
	if h.d.Calling.TLSWaitsForRestart() {
		item.Href, item.Details["cause"] = "/admin/settings/network#phone-engine", "restart"
	}
	return item, true, nil
}

// phonesLate is when a phone that is not back after a restart of Asterisk is
// named: phones on TCP and TLS come back within some 90 seconds (#3077).
const phonesLate = 5 * time.Minute

// phonesAwayAttention says how many phones are not back since Asterisk started
// again. Apps and browsers are left out: they come and go by themselves.
func (h *homeHandlers) phonesAwayAttention(ctx context.Context, now time.Time) (AttentionItem, bool, error) {
	away, since := h.d.PBX.DevicesAway()
	if len(away) == 0 {
		return AttentionItem{}, false, nil
	}
	rows, err := h.d.Store.Query(ctx, `SELECT d.id, e.number, e.name FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE d.enabled = 1 AND e.enabled = 1 AND d.kind IN (?, ?, ?) ORDER BY length(e.number), e.number, d.id`,
		calling.DeviceDeskPhone, calling.DeviceAdapter, calling.DeviceSIP)
	if err != nil {
		return AttentionItem{}, false, err
	}
	defer rows.Close()
	var names []string
	count := 0
	for rows.Next() {
		var id int64
		var number, name string
		if err := rows.Scan(&id, &number, &name); err != nil {
			return AttentionItem{}, false, err
		}
		if _, ok := slices.BinarySearch(away, engine.EndpointPrefix+strconv.FormatInt(id, 10)); !ok {
			continue
		}
		count++
		// A person with two phones is named once
		if label := strings.TrimSpace(number + " " + name); !slices.Contains(names, label) {
			names = append(names, label)
		}
	}
	if err := rows.Err(); err != nil || count == 0 {
		return AttentionItem{}, false, err
	}
	item := AttentionItem{Kind: AttentionPhonesAway, Severity: SeverityWarning, Count: count, Href: "/admin/devices", Details: map[string]string{"late": "false"}}
	if now.Sub(since) >= phonesLate {
		item.Details["late"], item.Details["names"] = "true", joinTop(names, 3)
	}
	return item, true, nil
}

// authorityAttention says how many phones cannot check the server's
// certificate, or would refuse it.
func (h *homeHandlers) authorityAttention(ctx context.Context) ([]AttentionItem, error) {
	if h.d.PhoneAuthority == nil {
		return nil, nil
	}
	waits, never, err := h.d.PhoneAuthority(ctx)
	if err != nil {
		return nil, err
	}
	var items []AttentionItem
	if h.d.PhonesLacking != nil {
		_, n, err := h.d.PhonesLacking(ctx)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			items = append(items, AttentionItem{Kind: AttentionCertificateWaits, Severity: SeverityWarning, Count: n,
				Href: "/admin/settings/network#certificate-next", Details: map[string]string{}})
		}
	}
	if waits > 0 {
		items = append(items, AttentionItem{Kind: AttentionPhonesUntrusting, Severity: SeverityWarning, Count: waits, Href: "/admin/devices", Details: map[string]string{}})
	}
	if never > 0 {
		cause := "model"
		if h.d.Certs != nil && len(h.d.Certs.Trust().Authorities) == 0 {
			cause = "missing"
		}
		items = append(items, AttentionItem{Kind: AttentionPhonesUnchecked, Severity: SeverityWarning, Count: never,
			Href: "/admin/settings/network#certificate-in-use", Details: map[string]string{"cause": cause}})
	}
	return items, nil
}

// makerAuthorityAttention warns before the server can no longer check the
// factory certificates of a maker's phones, and after.
// It notes the models of the makers whose authority has ended in ended.
func (h *homeHandlers) makerAuthorityAttention(ctx context.Context, now time.Time, ended map[string][]string) ([]AttentionItem, error) {
	if h.d.EndingMakerAuthorities == nil {
		return nil, nil
	}
	list, err := h.d.EndingMakerAuthorities(ctx, now)
	if err != nil {
		return nil, err
	}
	var items []AttentionItem
	for _, a := range list {
		item := AttentionItem{Kind: AttentionMakerAuthority, Severity: SeverityWarning, Count: a.Phones,
			Href: "/admin/settings/backup#system-updates", Details: map[string]string{"maker": a.Maker, "ends": engine.FormatTime(a.Ends),
				"ended": strconv.FormatBool(now.After(a.Ends)), "required": strconv.FormatBool(a.Required), "newer": strconv.FormatBool(a.Newer)}}
		if len(a.Names) > 0 {
			item.Details["names"] = joinTop(a.Names, 3)
		}
		if a.Newer {
			item.Href = "/admin/devices/phones"
		}
		if now.After(a.Ends) {
			ended[a.Maker] = a.Models
		}
		items = append(items, item)
	}
	return items, nil
}

// handsetsAttention names the handsets that cannot work the way their base
// registers them. A change that would leave one so is refused (#2616), but
// one from before that stays until somebody changes it.
func (h *homeHandlers) handsetsAttention(ctx context.Context) (AttentionItem, bool, error) {
	odd, err := routeutil.HandsetsUnlikeTheirBase(ctx, h.d.Store, h.d)
	if err != nil || len(odd) == 0 {
		return AttentionItem{}, false, err
	}
	names := make([]string, len(odd))
	for i, o := range odd {
		var number, name string
		if err := h.d.Store.QueryRow(ctx, `SELECT e.number, e.name FROM devices d JOIN extensions e ON e.id = d.extension_id WHERE d.id = ?`,
			o.Device).Scan(&number, &name); err != nil {
			return AttentionItem{}, false, err
		}
		names[i] = strings.TrimSpace(number + " " + name)
	}
	return AttentionItem{Kind: AttentionHandsetsDiffer, Severity: SeverityWarning, Count: len(odd),
		Href: "/admin/devices/phones/" + routeutil.IDText(odd[0].Phone), Details: map[string]string{"names": joinTop(names, 3)}}, true, nil
}

// plainHTTPAttention says when the server serves HTTPS and its plain HTTP
// port still answers on the network: on every address, or on one that is
// not this machine's own. Installs made before NEOPBX_PLAIN_HOST kept the
// port open; the settings file closes it (docs/install.md#https).
func (h *homeHandlers) plainHTTPAttention() (AttentionItem, bool) {
	if h.d.Config == nil || !h.d.Config.HTTPS {
		return AttentionItem{}, false
	}
	host := h.d.Config.Host
	if h.d.Config.PlainHost != "" {
		host = h.d.Config.PlainHost
	}
	if host == "localhost" {
		return AttentionItem{}, false
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.IsLoopback() {
		return AttentionItem{}, false
	}
	return AttentionItem{
		Kind: AttentionPlainHTTPOpen, Severity: SeverityWarning, Count: 1,
		Href:    "/admin/settings/network#certificate-in-use",
		Details: map[string]string{"port": strconv.Itoa(h.d.Config.Port)},
	}, true
}

// ApplianceSecurityGrace is how long a security update may wait on the VM
// image before Home names it: the window installs it the next night, so a
// few days mean the window does not run or the install fails.
const ApplianceSecurityGrace = 3 * 24 * time.Hour

// ApplianceRestartWindows is how many nightly windows a restart may wait
// for calls to end before Home names it (#2184).
const ApplianceRestartWindows = 3

// applianceAttention is what the VM image needs attention for (#819).
func (h *homeHandlers) applianceAttention(ctx context.Context, now time.Time) ([]AttentionItem, error) {
	var out []AttentionItem
	const updatesHref = "/admin/settings/backup#system-updates"
	dir := h.d.Config.DataDir
	if st := updater.ReadOSStatus(dir); st != nil && !st.At.IsZero() {
		if count := st.SecurityUpdates; count > 0 && st.SecuritySince != nil && now.Sub(*st.SecuritySince) > ApplianceSecurityGrace {
			out = append(out, AttentionItem{Kind: AttentionApplianceSecurityUpdates, Severity: SeverityWarning, Count: count, Href: updatesHref,
				Details: map[string]string{"count": strconv.Itoa(count), "since": httpx.ISOTime(*st.SecuritySince)}})
		}
		// The window comes once a day: more than three days since the
		// restart became needed is more than three windows
		waitedLong := st.RestartSince != nil && now.Sub(*st.RestartSince) > ApplianceRestartWindows*24*time.Hour
		if st.RestartNeeded && (!st.Settings.Restart || waitedLong) {
			d := map[string]string{"packages": joinTop(st.RestartPackages, 3), "allowed": strconv.FormatBool(st.Settings.Restart), "since": ""}
			if st.RestartSince != nil {
				d["since"] = httpx.ISOTime(*st.RestartSince)
			}
			out = append(out, AttentionItem{Kind: AttentionApplianceRestart, Severity: SeverityWarning, Count: 1, Href: updatesHref, Details: d})
		}
		// The clock check's own row says more
		if !st.ClockSynced && h.d.Clock.State() != timesync.StateWrong {
			out = append(out, AttentionItem{Kind: AttentionApplianceClock, Severity: SeverityWarning, Count: 1, Href: updatesHref,
				Details: map[string]string{}})
		}
	}
	var targets int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM backup_targets WHERE enabled = 1`).Scan(&targets); err != nil {
		return nil, err
	}
	if targets == 0 {
		out = append(out, AttentionItem{Kind: AttentionApplianceBackupLocal, Severity: SeverityWarning, Count: 1,
			Href: "/admin/settings/backup", Details: map[string]string{}})
	}
	if r := updater.LastResult(dir); r != nil && r.Outcome == updater.OutcomeRolledBack {
		out = append(out, AttentionItem{Kind: AttentionApplianceRolledBack, Severity: SeverityWarning, Count: 1, Href: updatesHref,
			Details: map[string]string{"from": r.From, "to": r.To}})
	}
	return out, nil
}

// musicAttention names the default music on hold when Asterisk cannot
// read it through the media folder's group: a folder or file of another
// group or mode that the start could not put right (#1885). Its path is
// relative to the media folder.
func (h *homeHandlers) musicAttention() (AttentionItem, bool) {
	if h.d.Media == nil {
		return AttentionItem{}, false
	}
	path, err := h.d.Media.MusicProblem()
	if err != nil {
		logging.Logf("media", "WARN: check the music on hold: %v", err)
		return AttentionItem{}, false
	}
	if path == "" {
		return AttentionItem{}, false
	}
	if rel, err := filepath.Rel(h.d.Media.Dir(), path); err == nil && !strings.HasPrefix(rel, "..") {
		path = rel
	}
	return AttentionItem{
		Kind: AttentionMusicUnreadable, Severity: SeverityWarning, Count: 1,
		Href: "/admin/incoming-calls/announcements", Details: map[string]string{"path": path},
	}, true
}

// rtpSizeAttention names an audio port range that carries fewer calls at
// once than the trunks' and bridges' call limits add up to: one saved
// before such a range was refused, or the limits of a restored backup. It
// is never refused at start nor changed by itself (decision P96); the row
// leads to the audio ports.
func (h *homeHandlers) rtpSizeAttention(ctx context.Context) (AttentionItem, bool, error) {
	carried, ok, err := routeutil.RTPCallsCarried(ctx, h.d)
	if err != nil || !ok {
		return AttentionItem{}, false, err
	}
	limits, err := calling.CallLimitsTotal(ctx, h.d.Store, 0, 0)
	if err != nil || carried >= limits {
		return AttentionItem{}, false, err
	}
	return AttentionItem{
		Kind: AttentionRTPTooSmall, Severity: SeverityWarning, Count: 1,
		Href:    "/admin/settings/network#rtp-group",
		Details: map[string]string{"calls": strconv.Itoa(carried), "limits": strconv.Itoa(limits)},
	}, true, nil
}

func (h *homeHandlers) recordingStorageAttention() (AttentionItem, bool) {
	if h.d.Recording == nil {
		return AttentionItem{}, false
	}
	st := h.d.Recording.Storage()
	if !st.Full {
		return AttentionItem{}, false
	}
	return AttentionItem{
		Kind: AttentionRecordingStorageFull, Severity: SeverityCritical, Count: 1,
		Href: "/admin/settings/recording", Details: map[string]string{"reason": st.Reason},
	}, true
}

// directoryCertificateAttention names the directory's own certificate
// authority before it ends, with the same warning days as the server's
// certificate.
func (h *homeHandlers) directoryCertificateAttention(ctx context.Context, now time.Time) (AttentionItem, bool, error) {
	if h.d.Certs == nil {
		return AttentionItem{}, false, nil
	}
	c, err := identity.DirectoryAuthority(ctx, h.d.Store)
	days := h.d.Certs.Status().WarnDays
	if err != nil || c == nil || days <= 0 || c.NotAfter.Sub(now) > time.Duration(days)*24*time.Hour {
		return AttentionItem{}, false, err
	}
	item := AttentionItem{
		Kind: AttentionDirectoryCertificate, Severity: SeverityWarning, Count: 1, Href: "/admin/settings/security#ldap-enabled",
		Details: map[string]string{"host": c.Host, "days": strconv.Itoa(max(int(c.NotAfter.Sub(now).Hours()/24), 0)), "ended": "false"},
	}
	if now.After(c.NotAfter) {
		item.Severity = SeverityCritical
		item.Details["ended"] = "true"
	}
	return item, true, nil
}

// clockAttention names a clock that is further off than the check allows. A
// check no time server answered is no fault of the clock and no row.
func (h *homeHandlers) clockAttention() (AttentionItem, bool) {
	if h.d.Clock.State() != timesync.StateWrong {
		return AttentionItem{}, false
	}
	st := h.d.Clock.GetStatus()
	direction := "behind"
	if st.OffsetMS < 0 {
		direction = "ahead"
	}
	return AttentionItem{
		Kind: AttentionClockWrong, Severity: SeverityWarning, Count: 1, Href: "/admin/settings/backup#system-clock",
		Details: map[string]string{"seconds": st.OffsetSeconds(), "direction": direction},
	}, true
}

func (h *homeHandlers) certificateAttention(now time.Time) (AttentionItem, bool) {
	if h.d.Certs == nil {
		return AttentionItem{}, false
	}
	st := h.d.Certs.Status()
	if st.Active == nil || st.Active.NotAfter.IsZero() || st.ActiveSource != st.Source {
		for _, ss := range st.Sources {
			if ss.Source != st.Source {
				continue
			}
			if ss.ErrorCode == certs.ProblemExpired || (ss.Certificate != nil && !ss.Certificate.NotAfter.IsZero() && now.After(ss.Certificate.NotAfter)) {
				return AttentionItem{
					Kind: AttentionCertificateExpired, Severity: SeverityCritical, Count: 1,
					Href:    "/admin/settings/network#certificate-in-use",
					Details: map[string]string{"host": st.PublicHost},
				}, true
			}
		}
	}
	if st.Active == nil || st.Active.NotAfter.IsZero() {
		return AttentionItem{}, false
	}
	if now.After(st.Active.NotAfter) {
		return AttentionItem{
			Kind: AttentionCertificateExpired, Severity: SeverityCritical, Count: 1,
			Href:    "/admin/settings/network#certificate-in-use",
			Details: map[string]string{"host": st.PublicHost},
		}, true
	}
	if st.WarnWithin > 0 && st.Active.NotAfter.Sub(now) <= st.WarnWithin {
		days := int(st.Active.NotAfter.Sub(now).Hours() / 24)
		if days < 0 {
			days = 0
		}
		return AttentionItem{
			Kind: AttentionCertificateExpiring, Severity: SeverityWarning, Count: 1,
			Href: "/admin/settings/network#certificate-in-use",
			Details: map[string]string{
				"days": strconv.Itoa(days),
				"host": st.PublicHost,
			},
		}, true
	}
	return AttentionItem{}, false
}

func (h *homeHandlers) mailAttention(ctx context.Context, now time.Time) (AttentionItem, bool, error) {
	if h.d.Mail == nil {
		return AttentionItem{}, false, nil
	}
	var lastSent httpx.Time
	if err := h.d.Store.QueryRow(ctx, `SELECT MAX(sent_at) FROM mail_queue WHERE status = 'sent'`).Scan(&lastSent); err != nil {
		return AttentionItem{}, false, err
	}
	since := now.Add(-7 * 24 * time.Hour)
	if !lastSent.IsZero() && lastSent.After(since) {
		since = lastSent.Time
	}
	if testRows, err := h.d.Store.Query(ctx, `SELECT at, details FROM audit_log WHERE action = 'settings.mail_test_sent' AND at > ? ORDER BY at DESC LIMIT 5`, store.TimeValue(since)); err == nil {
		for testRows.Next() {
			var at httpx.Time
			var raw string
			if testRows.Scan(&at, &raw) == nil && !at.IsZero() && at.After(since) {
				var det struct {
					OK bool `json:"ok"`
				}
				if json.Unmarshal([]byte(raw), &det) == nil && det.OK {
					since = at.Time
					break
				}
			}
		}
		testRows.Close()
	}
	var cfgRaw string
	var cfgUpdated httpx.Time
	if err := h.d.Store.QueryRow(ctx, `SELECT value, updated_at FROM server_config WHERE key = 'mail.settings'`).Scan(&cfgRaw, &cfgUpdated); err == nil {
		var cfgSet pbxmail.Settings
		if !cfgUpdated.IsZero() && cfgUpdated.After(since) && json.Unmarshal([]byte(cfgRaw), &cfgSet) == nil && !cfgSet.Configured() {
			since = cfgUpdated.Time
		}
	}
	rows, err := h.d.Store.Query(ctx, `SELECT status FROM mail_queue
		WHERE updated_at > ? AND (status = 'failed' OR (status = 'pending' AND attempts > 0 AND last_error <> ''))`,
		store.TimeValue(since))
	if err != nil {
		return AttentionItem{}, false, err
	}
	defer rows.Close()
	failed, retrying := 0, 0
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			return AttentionItem{}, false, err
		}
		if status == "failed" {
			failed++
		} else {
			retrying++
		}
	}
	if err := rows.Err(); err != nil {
		return AttentionItem{}, false, err
	}
	total := failed + retrying
	if total == 0 {
		return AttentionItem{}, false, nil
	}
	sev := SeverityWarning
	if failed > 0 {
		sev = SeverityCritical
	}
	return AttentionItem{
		Kind: AttentionMailFailing, Severity: sev, Count: total,
		Href: "/admin/settings/mail",
		Details: map[string]string{
			"failed":   strconv.Itoa(failed),
			"retrying": strconv.Itoa(retrying),
		},
	}, true, nil
}

func (h *homeHandlers) backupAttention(ctx context.Context, now time.Time) (AttentionItem, bool, error) {
	var running, last *backup.Operation
	if h.backups != nil {
		running, last, _ = h.backups.Status()
	}
	if last == nil {
		if raw, ok, err := h.d.Store.GetConfig(ctx, "backup.last_operation"); err != nil {
			return AttentionItem{}, false, err
		} else if ok {
			var op backup.Operation
			if json.Unmarshal([]byte(raw), &op) == nil {
				last = &op
			}
		}
	}
	var latestArchive time.Time
	if h.d.Config != nil && h.d.Config.BackupDir != "" {
		if list, err := backup.List(h.d.Config.BackupDir); err == nil && len(list) > 0 {
			latestArchive = list[0].Manifest.CreatedAt
		}
	}
	if last != nil && last.Kind == "backup" {
		uploadTarget := ""
		uploadFailed := false
		for _, u := range last.Uploads {
			if !u.OK {
				uploadFailed = true
				if uploadTarget == "" {
					uploadTarget = u.TargetName
				}
			}
		}
		if (last.State == "failed" || uploadFailed) && (latestArchive.IsZero() || !latestArchive.After(last.FinishedAt)) {
			details := map[string]string{}
			if last.ErrorCode != "" {
				details["error_code"] = last.ErrorCode
			}
			if uploadTarget != "" {
				details["target"] = uploadTarget
			}
			return AttentionItem{
				Kind: AttentionBackupFailed, Severity: SeverityCritical, Count: 1,
				Href: "/admin/settings/backup", Details: details,
			}, true, nil
		}
	}

	// Check whether an enabled schedule is overdue.
	var schRaw string
	var schUpdated httpx.Time
	err := h.d.Store.QueryRow(ctx, `SELECT value, updated_at FROM server_config WHERE key = 'backup.schedule'`).Scan(&schRaw, &schUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return AttentionItem{}, false, nil
	}
	if err != nil {
		return AttentionItem{}, false, err
	}
	var sch backup.Schedule
	if json.Unmarshal([]byte(schRaw), &sch) != nil || !sch.Enabled {
		return AttentionItem{}, false, nil
	}
	if running != nil && running.Kind == "backup" {
		return AttentionItem{}, false, nil
	}
	var latestOK time.Time
	if last != nil && last.Kind == "backup" && last.State == "succeeded" && !last.FinishedAt.IsZero() {
		latestOK = last.FinishedAt
	}
	if latestArchive.After(latestOK) {
		latestOK = latestArchive
	}
	threshold := backupOverdueAfter(sch.Frequency)
	ref := latestOK
	if !schUpdated.IsZero() && schUpdated.Time.After(ref) {
		ref = schUpdated.Time
	}
	if ref.IsZero() || now.Sub(ref) <= threshold {
		return AttentionItem{}, false, nil
	}
	return AttentionItem{
		Kind: AttentionBackupOverdue, Severity: SeverityWarning, Count: 1,
		Href:    "/admin/settings/backup",
		Details: map[string]string{"frequency": sch.Frequency},
	}, true, nil
}

func backupOverdueAfter(frequency string) time.Duration {
	switch frequency {
	case backup.Hourly:
		return 2 * time.Hour
	case backup.Weekly:
		return 8 * 24 * time.Hour
	default:
		return 26 * time.Hour
	}
}

// peopleReachability counts the people of the People page by its reach
// rule (people.ReachOf): the accounts the reader may see with an extension
// in scope whose devices the reader may see too. Disabled accounts and
// extensions that are off are not counted; while the engine's registrations
// are unknown nobody counts as reachable or offline.
func (h *homeHandlers) peopleReachability(ctx context.Context, scope, acctScope access.Scope) (*PeopleFigure, *AttentionItem, error) {
	engineState, online, err := people.EngineState(h.d.PBX)
	if err != nil {
		return nil, nil, err
	}
	cond, args := scope.SQL("e.department_id")
	if !acctScope.All {
		ac, aa := acctScope.SQL("m.department_id")
		cond += ` AND EXISTS (SELECT 1 FROM memberships m WHERE m.account_id = a.id AND ` + ac + `)`
		args = append(args, aa...)
	}
	rows, err := h.d.Store.Query(ctx, `SELECT e.id, e.number, e.name, e.enabled, a.status, COALESCE(a.first_name, ''), COALESCE(a.last_name, ''), COALESCE(a.username, '')
		FROM extensions e
		JOIN accounts a ON a.id = e.account_id
		WHERE `+cond+`
		ORDER BY length(e.number), e.number`, args...)
	if err != nil {
		return nil, nil, err
	}
	type person struct {
		id       int64
		label    string
		disabled bool
		enabled  bool
	}
	var list []person
	for rows.Next() {
		var id int64
		var enabled int
		var number, extName, status, first, last, username string
		if err := rows.Scan(&id, &number, &extName, &enabled, &status, &first, &last, &username); err != nil {
			rows.Close()
			return nil, nil, err
		}
		name := access.DisplayName(first, last, username)
		if name == "" {
			name = extName
		}
		label := name
		if number != "" {
			label = fmt.Sprintf("%s (%s)", name, number)
		}
		list = append(list, person{id: id, label: label, disabled: status == "disabled", enabled: enabled != 0})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	devRows, err := h.d.Store.Query(ctx, `SELECT d.id, d.extension_id
		FROM devices d
		JOIN extensions e ON e.id = d.extension_id
		JOIN accounts a ON a.id = e.account_id
		WHERE d.enabled = 1 AND `+cond, args...)
	if err != nil {
		return nil, nil, err
	}
	on := map[int64]int{}
	up := map[int64]int{}
	for devRows.Next() {
		var devID, extID int64
		if err := devRows.Scan(&devID, &extID); err != nil {
			devRows.Close()
			return nil, nil, err
		}
		on[extID]++
		if online[astconf.DeviceEndpoint(idText(devID))] {
			up[extID]++
		}
	}
	devRows.Close()
	if err := devRows.Err(); err != nil {
		return nil, nil, err
	}

	fig := &PeopleFigure{Href: "/admin/people"}
	var offlineNames, noDeviceNames []string
	for _, p := range list {
		switch people.ReachOf(p.disabled, p.enabled, on[p.id], up[p.id], engineState) {
		case people.ReachReachable:
			fig.Reachable++
			fig.Count++
		case people.ReachUnreachable:
			offlineNames = append(offlineNames, p.label)
			fig.Count++
		case people.ReachNoDevice:
			noDeviceNames = append(noDeviceNames, p.label)
			fig.Count++
		case people.ReachUnknown:
			fig.Count++
		}
	}
	if engineState != "connected" {
		// Who is reachable is not known: say nothing rather than "0 of 9".
		fig = nil
	}
	unreachable := len(offlineNames) + len(noDeviceNames)
	if unreachable == 0 {
		return fig, nil, nil
	}
	details := map[string]string{
		"offline":   strconv.Itoa(len(offlineNames)),
		"no_device": strconv.Itoa(len(noDeviceNames)),
	}
	if len(offlineNames) > 0 {
		details["offline_names"] = joinTop(offlineNames, 2)
	}
	if len(noDeviceNames) > 0 {
		details["no_device_names"] = joinTop(noDeviceNames, 2)
	}
	// The People page's filter that lists them: those whose devices are all
	// offline first, as the mock-up's "Review in People" does.
	href := "/admin/people?reach=" + people.ReachUnreachable
	if len(offlineNames) == 0 {
		href = "/admin/people?reach=" + people.ReachNoDevice
	}
	item := &AttentionItem{
		Kind: AttentionPeopleUnreachable, Severity: SeverityWarning, Count: unreachable,
		Href: href, Details: details,
	}
	return fig, item, nil
}

func (h *homeHandlers) voicemailAttention(ctx context.Context, scope access.Scope, canServerConfig bool) (AttentionItem, bool, error) {
	set, err := voicemail.LoadSettings(ctx, h.d.Store)
	if err != nil {
		return AttentionItem{}, false, err
	}
	warnPct := set.WarnPercent
	if warnPct <= 0 {
		warnPct = 80
	}
	scoped, args := scope.SQL("b.department_id")
	rows, err := h.d.Store.Query(ctx, `SELECT COALESCE(e.number, n.number, ''),
		CASE WHEN b.kind = 'extension' THEN COALESCE(e.name, '') ELSE b.name END,
		b.max_messages, mc.cnt
		FROM (SELECT box_id, COUNT(*) AS cnt FROM voicemail_messages GROUP BY box_id) mc
		JOIN voicemail_boxes b ON b.id = mc.box_id
		LEFT JOIN extensions e ON e.id = b.extension_id
		LEFT JOIN numbers n ON n.kind = 'voicemail' AND n.owner_id = b.id
		WHERE b.enabled = 1 AND (b.extension_id IS NOT NULL OR b.kind = 'shared') AND `+scoped+`
		ORDER BY length(COALESCE(e.number, n.number, '')), COALESCE(e.number, n.number, ''), b.id`, args...)
	if err != nil {
		return AttentionItem{}, false, err
	}
	var fullNames, nearNames []string
	for rows.Next() {
		var num, name string
		var maxMsgs, totalMsgs int
		if err := rows.Scan(&num, &name, &maxMsgs, &totalMsgs); err != nil {
			rows.Close()
			return AttentionItem{}, false, err
		}
		limit := maxMsgs
		if limit <= 0 {
			limit = set.MaxMessages
		}
		if limit <= 0 {
			continue
		}
		label := strings.TrimSpace(name)
		if label == "" {
			label = num
		} else if num != "" {
			label = fmt.Sprintf("%s (%s)", label, num)
		}
		if totalMsgs >= limit {
			fullNames = append(fullNames, label)
		} else if totalMsgs*100 >= limit*warnPct {
			nearNames = append(nearNames, label)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AttentionItem{}, false, err
	}

	quotaState := ""
	if scope.All && canServerConfig && set.QuotaBytes > 0 {
		var used int64
		if err := h.d.Store.QueryRow(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM voicemail_messages`).Scan(&used); err != nil {
			return AttentionItem{}, false, err
		}
		if used >= set.QuotaBytes {
			quotaState = "full"
		} else if used*100 >= set.QuotaBytes*int64(warnPct) {
			quotaState = "nearly_full"
		}
	}

	total := len(fullNames) + len(nearNames)
	if total == 0 && quotaState == "" {
		return AttentionItem{}, false, nil
	}
	sev := SeverityWarning
	if len(fullNames) > 0 || quotaState == "full" {
		sev = SeverityCritical
	}
	count := total
	if count == 0 {
		count = 1
	}
	allNames := append(append([]string{}, fullNames...), nearNames...)
	details := map[string]string{
		"full":        strconv.Itoa(len(fullNames)),
		"nearly_full": strconv.Itoa(len(nearNames)),
	}
	if len(allNames) > 0 {
		details["names"] = joinTop(allNames, 3)
	}
	if quotaState != "" {
		details["quota"] = quotaState
	}
	return AttentionItem{
		Kind: AttentionVoicemailFull, Severity: sev, Count: count,
		Href: "/admin/incoming-calls/voicemail", Details: details,
	}, true, nil
}

func (h *homeHandlers) activeAccountCount(ctx context.Context, scope access.Scope) (int, error) {
	if scope.All {
		var n int
		err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE status = 'active'`).Scan(&n)
		return n, err
	}
	cond, args := scope.SQL("m.department_id")
	var n int
	err := h.d.Store.QueryRow(ctx, `SELECT COUNT(DISTINCT a.id) FROM accounts a
		JOIN memberships m ON m.account_id = a.id
		WHERE a.status = 'active' AND `+cond, args...).Scan(&n)
	return n, err
}

func firstRoutingHref(g *access.Grants) (string, bool) {
	for _, c := range []struct {
		perm string
		href string
	}{
		{"number.view", "/admin/incoming-calls"},
		{"officehours.view", "/admin/incoming-calls/office-hours"},
		{"ivr.view", "/admin/incoming-calls/menus"},
		{"ringgroup.view", "/admin/incoming-calls/ring-groups"},
		{"queue.edit", "/admin/incoming-calls/queues"},
		{"callflow.view", "/admin/incoming-calls/call-flows"},
		{"voicemail.view", "/admin/incoming-calls/voicemail"},
	} {
		if !g.Scope(c.perm).None() {
			return c.href, true
		}
	}
	return "", false
}

// hasIncomingRouting says whether a call from outside goes somewhere: with
// number.view, whether a number's path (GET /api/incoming-paths, the
// engine's own choice) takes calls while office hours are open; else
// whether anything a call could be sent to is set up in the reader's scope.
func (h *homeHandlers) hasIncomingRouting(ctx context.Context, g *access.Grants) (bool, error) {
	if s := g.Scope("number.view"); !s.None() && h.d.Calling != nil {
		return h.numberTakesCalls(ctx, g, s, false)
	}
	for _, q := range []struct {
		perm  string
		table string
	}{
		{"officehours.view", "schedules"},
		{"ringgroup.view", "ring_groups"},
		{"queue.edit", "queues"},
		{"ivr.view", "ivr_menus"},
		{"callflow.view", "call_flows"},
	} {
		s := g.Scope(q.perm)
		if s.None() {
			continue
		}
		cond, args := s.SQL("department_id")
		ok, err := h.hasRow(ctx, `SELECT 1 FROM `+q.table+` WHERE `+cond+` LIMIT 1`, args...)
		if err != nil || ok {
			return ok, err
		}
	}
	if s := g.Scope("voicemail.view"); !s.None() {
		cond, args := s.SQL("department_id")
		ok, err := h.hasRow(ctx, `SELECT 1 FROM voicemail_boxes WHERE kind = 'shared' AND `+cond+` LIMIT 1`, args...)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// numberTakesCalls says whether a number in scope has a path (GET
// /api/incoming-paths, the engine's own choice) that takes calls while
// office hours are open. With lineOff, a number whose path refuses also
// counts when the number has a destination or office hours: a server that
// ran does not go back to the setup guide while a line is switched off
// (the line's own step and the lines-down item say so), also for someone
// who cannot see the line and gets the refusal without its reason.
func (h *homeHandlers) numberTakesCalls(ctx context.Context, g *access.Grants, scope access.Scope, lineOff bool) (bool, error) {
	// Whether a number refuses its calls is decided by its line and its
	// first step, so the paths need only the routing data: not the
	// statuses, presence or phone apps the Incoming calls page adds.
	var src *incoming.Sources
	const page = 50
	for offset := 0; ; offset += page {
		dids, total, err := calling.ListDIDsBy(ctx, h.d.Store, scope, calling.DIDFilter{}, page, offset)
		if err != nil || len(dids) == 0 {
			return false, err
		}
		if src == nil {
			view, err := h.d.Calling.Directory().Fresh(ctx)
			if err != nil {
				return false, err
			}
			routing, err := view.Routing(ctx)
			if err != nil {
				return false, err
			}
			src = &incoming.Sources{Q: h.d.Store, Routing: routing, Grants: g, Now: h.now()}
		}
		paths, err := incoming.Paths(ctx, *src, dids)
		if err != nil {
			return false, err
		}
		decided := map[string]bool{}
		for _, d := range dids {
			decided[idText(d.ID)] = d.Destination != nil || d.ScheduleID != ""
		}
		for _, p := range paths {
			if !p.Refuses() || lineOff && decided[p.DIDID] {
				return true, nil
			}
		}
		if offset+page >= total {
			return false, nil
		}
	}
}

func (h *homeHandlers) recentActivity(ctx context.Context, scope, acctScope access.Scope) ([]ActivityItem, error) {
	f := auditlog.Filter{}
	if !scope.All {
		f.ScopeSQL, f.ScopeArgs = scope.SQL("department_id")
	}
	rows, _, err := auditlog.List(ctx, h.d.Store, f, 100, 0)
	if err != nil {
		return nil, err
	}
	actorIDs := map[int64]bool{}
	var candidates []auditlog.Row
	for _, r := range rows {
		if isActivityNoise(r.Action) {
			continue
		}
		candidates = append(candidates, r)
		if !acctScope.None() && r.ActorID != nil {
			if id, err := strconv.ParseInt(*r.ActorID, 10, 64); err == nil && id > 0 {
				actorIDs[id] = true
			}
		}
		if len(candidates) >= 30 {
			break
		}
	}
	displayNames := map[string]string{}
	if len(actorIDs) > 0 && !acctScope.None() {
		args := make([]any, 0, len(actorIDs))
		for id := range actorIDs {
			args = append(args, id)
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
		query := `SELECT id, first_name, last_name, username FROM accounts WHERE id IN (` + ph + `)`
		if !acctScope.All {
			ac, aa := acctScope.SQL("m.department_id")
			query += ` AND EXISTS (SELECT 1 FROM memberships m WHERE m.account_id = accounts.id AND ` + ac + `)`
			args = append(args, aa...)
		}
		aRows, err := h.d.Store.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for aRows.Next() {
			var id int64
			var first, last, username string
			if err := aRows.Scan(&id, &first, &last, &username); err != nil {
				aRows.Close()
				return nil, err
			}
			displayNames[idText(id)] = access.DisplayName(first, last, username)
		}
		aRows.Close()
		if err := aRows.Err(); err != nil {
			return nil, err
		}
	}

	out := make([]ActivityItem, 0, 5)
	for _, r := range candidates {
		actor := r.ActorName
		if r.ActorID != nil {
			if dn := displayNames[*r.ActorID]; dn != "" {
				actor = dn
			}
		}
		sum := activitySummary(r.Details)
		if n := len(out); n > 0 {
			prev := out[n-1]
			if prev.ActorName == actor && prev.Action == r.Action && prev.TargetType == r.TargetType && prev.Summary == sum {
				continue
			}
		}
		out = append(out, ActivityItem{
			ID:         r.ID,
			At:         r.At,
			ActorName:  actor,
			Action:     r.Action,
			TargetType: r.TargetType,
			TargetID:   r.TargetID,
			Summary:    sum,
		})
		if len(out) >= 5 {
			break
		}
	}
	return out, nil
}

func isActivityNoise(action string) bool {
	if strings.HasPrefix(action, "devseed.") || strings.HasPrefix(action, "profile.") {
		return true
	}
	if strings.HasPrefix(action, "call.") && action != "call.exported" {
		return true
	}
	switch action {
	case "auth.signed_in", "auth.signed_out", "auth.stepped_up", "auth.signed_out_everywhere",
		"auth.passkey_sign_in", "auth.sign_in_failed", "auth.provider_sign_in_failed", "auth.step_up_failed",
		"app_session.signed_in", "app_session.stepped_up", "app_session.step_up_failed", "app_session.sip_credentials_issued",
		"webcaller.credentials_issued",
		"queue.agent_logged_in", "queue.agent_logged_out", "queue.break_started", "queue.break_ended",
		"recording.played", "recording.downloaded", "meeting.recording_downloaded",
		"voicemail.message_listened", "speech.transcript_read",
		"phone.config_fetched":
		return true
	}
	return false
}

// activitySummary names what an entry is about. A reason is a code
// (endpoint_changed), so it never stands in for a name.
func activitySummary(details map[string]any) string {
	for _, key := range []string{
		"name", "label", "title", "number", "username", "email",
		"target", "host", "domain", "address", "filename", "version",
		"to", "from", "error", "mac",
	} {
		if v, ok := details[key]; ok {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" && s != "[redacted]" {
				return s
			}
		}
	}
	return ""
}

// emergencyAttention says when emergency calls have no line to go out on
// (critical, to everyone), when the server's route has no chosen line or
// its chosen line is off (a warning to someone who can change it), or a
// department's own line is off (a warning to someone who can change that
// department's route), from the engine's own order (lines.Warning). A
// server without any line says nothing here.
func (h *homeHandlers) emergencyAttention(ctx context.Context, g *access.Grants) (AttentionItem, bool, error) {
	view, err := h.d.Calling.Directory().Fresh(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	routing, err := view.Routing(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	if routing == nil || len(routing.Trunks) == 0 {
		return AttentionItem{}, false, nil
	}
	edits := g.Scope("route.edit")
	warn, ok := lines.Warning(routing, g.Scope("trunk.edit").All, func(d string) bool {
		n, err := strconv.ParseInt(d, 10, 64)
		return err == nil && edits.Contains(n)
	})
	if !ok {
		return AttentionItem{}, false, nil
	}
	item := AttentionItem{Kind: AttentionEmergency, Severity: SeverityWarning, Count: 1, Href: "/admin/lines/emergency",
		Details: map[string]string{"gap": warn.Gap}}
	if warn.Gap == lines.EmergencyNoLine {
		item.Severity = SeverityCritical
	}
	if len(warn.Departments) > 0 {
		item.Count = len(warn.Departments)
		names, err := departmentNames(ctx, h.d.Store, warn.Departments)
		if err != nil {
			return AttentionItem{}, false, err
		}
		item.Details["department"] = names[0]
	}
	return item, true, nil
}

// emergencyCallerIDAttention names a chosen emergency line that cannot
// carry the emergency caller ID: the server's to someone who may change
// the server's route (trunk.edit everywhere), a department's to someone
// who may change that department's route (route.edit). Lines that are off
// take no emergency calls and say nothing here.
func (h *homeHandlers) emergencyCallerIDAttention(ctx context.Context, g *access.Grants) (AttentionItem, bool, error) {
	view, err := h.d.Calling.Directory().Fresh(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	routing, err := view.Routing(ctx)
	if err != nil || routing == nil {
		return AttentionItem{}, false, err
	}
	hides := func(id string) bool {
		t, ok := routing.Trunks[id]
		return ok && t.Enabled && t.HidesCallerID
	}
	type stale struct{ line, department string }
	var found []stale
	if id := routing.Emergency.TrunkID; id != "" && hides(id) && g.Scope("trunk.edit").All {
		found = append(found, stale{line: id})
	}
	edits := g.Scope("route.edit")
	for _, dept := range slices.Sorted(maps.Keys(routing.DepartmentEmergency)) {
		id := routing.DepartmentEmergency[dept].TrunkID
		n, err := strconv.ParseInt(dept, 10, 64)
		if id != "" && hides(id) && err == nil && edits.Contains(n) {
			found = append(found, stale{line: id, department: dept})
		}
	}
	if len(found) == 0 {
		return AttentionItem{}, false, nil
	}
	first := found[0]
	details := map[string]string{"line": routing.Trunks[first.line].Name, "department": ""}
	if first.department != "" {
		names, err := departmentNames(ctx, h.d.Store, []string{first.department})
		if err != nil {
			return AttentionItem{}, false, err
		}
		details["department"] = names[0]
	}
	return AttentionItem{Kind: AttentionEmergencyCallerID, Severity: SeverityWarning, Count: len(found),
		Href: "/admin/lines/providers/" + first.line, Details: details}, true, nil
}

// numberAttention names the internal numbers in the scope that call the
// emergency services when dialled: saved before such a number was
// refused, or under other rules or another country. The emergency number
// wins.
func (h *homeHandlers) numberAttention(ctx context.Context, scope access.Scope) (AttentionItem, bool, error) {
	all, err := calling.NumberClashes(ctx, h.d.Store)
	if err != nil {
		return AttentionItem{}, false, err
	}
	var seen []calling.NumberClash
	for _, c := range all {
		if scope.Contains(c.DepartmentID) {
			seen = append(seen, c)
		}
	}
	if len(seen) == 0 {
		return AttentionItem{}, false, nil
	}
	names := make([]string, len(seen))
	for i, c := range seen {
		names[i] = c.Number
	}
	return AttentionItem{Kind: AttentionNumberEmergency, Severity: SeverityWarning, Count: len(seen), Href: "/admin/lines/emergency",
		Details: map[string]string{"number": seen[0].Number, "emergency": seen[0].Emergency, "numbers": firstThree(names)}}, true, nil
}

// dialCodeAttention names the saved dial codes that clash with the
// server's emergency numbers: saved before such a code was refused. The
// emergency number wins, so dialling one calls the emergency services.
func (h *homeHandlers) dialCodeAttention(ctx context.Context) (AttentionItem, bool, error) {
	plan, err := calling.Plan(ctx, h.d.Store)
	if err != nil {
		return AttentionItem{}, false, err
	}
	clashes, err := calling.FeatureCodeClashes(ctx, h.d.Store, plan)
	if err != nil || len(clashes) == 0 {
		return AttentionItem{}, false, err
	}
	names := make([]string, len(clashes))
	for i, c := range clashes {
		names[i] = c.Code
	}
	return AttentionItem{Kind: AttentionDialCodeEmergency, Severity: SeverityWarning, Count: len(clashes),
		Href: "/admin/lines/dial-codes", Details: map[string]string{"code": clashes[0].Code, "feature": clashes[0].Feature, "codes": firstThree(names)}}, true, nil
}

// siteOwnLineAttention names the sites in the scope whose own emergency line does
// not work, as their gateway found.
func (h *homeHandlers) siteOwnLineAttention(ctx context.Context, scope access.Scope) (AttentionItem, bool, error) {
	if h.d.Sites == nil {
		return AttentionItem{}, false, nil
	}
	all, err := sites.List(ctx, h.d.Store, scope)
	if err != nil {
		return AttentionItem{}, false, err
	}
	var item AttentionItem
	for _, s := range all {
		if s.EmergencyLine == nil || !s.Enabled {
			continue
		}
		st := h.d.Sites.LineStatus(s.ID)
		if st.State != sbc.LineSilent && st.State != sbc.LineRefused {
			continue
		}
		if item.Count++; item.Count == 1 {
			item = AttentionItem{Kind: AttentionSiteOwnLine, Severity: SeverityWarning, Count: 1, Href: "/admin/lines/sites/" + idText(s.ID),
				Details: map[string]string{"site": s.Name, "line_state": st.State}}
		}
	}
	return item, item.Count > 0, nil
}

// siteLineAttention names the sites in the scope with their own country
// whose department has no emergency line of its own (P156).
func (h *homeHandlers) siteLineAttention(ctx context.Context, scope access.Scope) (AttentionItem, bool, error) {
	all, err := calling.SiteEmergencies(ctx, h.d.Store)
	if err == nil {
		err = lines.Reader{PBX: h.d.PBX, Live: h.d.Live}.SiteLines(ctx, h.d.Store, all)
	}
	if err != nil {
		return AttentionItem{}, false, err
	}
	var cut []calling.SiteEmergency
	for _, s := range all {
		if s.Line != calling.SiteLineOK && (s.DepartmentID == nil || scope.Contains(*s.DepartmentID)) {
			cut = append(cut, s)
		}
	}
	if len(cut) == 0 {
		return AttentionItem{}, false, nil
	}
	// The first site: its line's state, the line and department by name,
	// and its numbers that now reach nobody (P156a).
	first := cut[0]
	details := map[string]string{"site": first.Name, "line_state": first.Line, "numbers": strings.Join(first.Unreached, ", ")}
	if first.DepartmentID != nil {
		if names, err := departmentNames(ctx, h.d.Store, []string{idText(*first.DepartmentID)}); err == nil {
			details["department"] = names[0]
		}
	}
	if first.TrunkID != "" {
		if id, err := strconv.ParseInt(first.TrunkID, 10, 64); err == nil {
			if t, err := calling.GetTrunk(ctx, h.d.Store, id); err == nil {
				details["line"] = t.Name
			}
		}
	}
	return AttentionItem{Kind: AttentionSiteEmergencyLine, Severity: SeverityCritical, Count: len(cut),
		Href: "/admin/lines/emergency", Details: details}, true, nil
}

// departmentNames are the names of departments, by their ids as text, in
// the same order; a department that is gone keeps its id.
func departmentNames(ctx context.Context, q store.Querier, ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			out = append(out, id)
			continue
		}
		d, found, err := access.GetDepartment(ctx, q, n)
		if err != nil {
			return nil, err
		}
		if !found {
			out = append(out, id)
			continue
		}
		out = append(out, d.Name)
	}
	return out, nil
}

// flowMessagesAttention lists the call flows of the scope whose texts,
// mails, team chat posts or webhook events went over a cap of the call
// flow settings in the last 24 hours. Count is the number of flows,
// details "names" the first three and "refused" how many messages were
// not sent.
func (h *homeHandlers) flowMessagesAttention(ctx context.Context, scope access.Scope, now time.Time) (AttentionItem, bool, error) {
	scoped, args := scope.SQL("f.department_id")
	rows, err := h.d.Store.Query(ctx, `SELECT f.id, f.name, COUNT(*) FROM call_flow_messages m JOIN call_flows f ON f.id = m.flow_id
		WHERE m.refused IN ('flow_hour', 'recipient_day') AND m.created_at > ? AND `+scoped+`
		GROUP BY f.id, f.name ORDER BY f.name, f.id`, append([]any{store.TimeValue(now.Add(-24 * time.Hour))}, args...)...)
	if err != nil {
		return AttentionItem{}, false, err
	}
	defer rows.Close()
	var ids []int64
	var names []string
	refused := 0
	for rows.Next() {
		var id int64
		var name string
		var n int
		if err := rows.Scan(&id, &name, &n); err != nil {
			return AttentionItem{}, false, err
		}
		ids, names, refused = append(ids, id), append(names, name), refused+n
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return AttentionItem{}, false, err
	}
	return AttentionItem{Kind: AttentionFlowMessagesCapped, Severity: SeverityWarning, Count: len(ids), Href: flowsHref(ids),
		Details: map[string]string{"names": joinTop(names, 3), "refused": strconv.Itoa(refused)}}, true, nil
}

// flowsHref is the page of the one call flow, or the list for several.
func flowsHref(ids []int64) string {
	href := "/admin/incoming-calls/call-flows"
	if len(ids) == 1 {
		href += "/" + idText(ids[0])
	}
	return href
}

// flowNumbersAttention names the call flows of AttentionFlowNumbersInternal,
// all of them: each one is for an admin to look at.
func flowNumbersAttention(flows []callflows.Flow) AttentionItem {
	var ids []int64
	var names []string
	for _, f := range flows {
		ids, names = append(ids, f.ID), append(names, f.Name)
	}
	return AttentionItem{Kind: AttentionFlowNumbersInternal, Severity: SeverityWarning, Count: len(ids), Href: flowsHref(ids),
		Details: map[string]string{"names": strings.Join(names, ", ")}}
}

// LiveChatFullFor is how long a live chat widget stays full before Admin
// Home names it: a widget fills up for a few minutes on a busy morning,
// and a flood keeps it full.
const LiveChatFullFor = 15 * time.Minute

// liveChatFullAttention names the live chat widgets of scope that are
// full now and were for LiveChatFullFor (widget.FullWidgets): their
// waiting chats or the day's new chats are used up, so new visitors are
// asked to try later or get the offline form. Details: name (one
// widget), names, and seconds, how long the longest is full.
func (h *homeHandlers) liveChatFullAttention(ctx context.Context, scope access.Scope, now time.Time) (AttentionItem, bool, error) {
	full, err := h.d.Widgets.FullWidgets(ctx)
	if err != nil {
		return AttentionItem{}, false, err
	}
	var names []string
	var longest time.Duration
	for _, f := range full {
		dept, _ := strconv.ParseInt(f.Widget.DepartmentID, 10, 64)
		d := now.Sub(f.Since)
		if !scope.Contains(dept) || d < LiveChatFullFor {
			continue
		}
		names = append(names, f.Widget.Name)
		longest = max(longest, d)
	}
	if len(names) == 0 {
		return AttentionItem{}, false, nil
	}
	details := map[string]string{"names": joinTop(names, 3), "seconds": strconv.Itoa(int(longest/time.Minute) * 60)}
	if len(names) == 1 {
		details["name"] = names[0]
	}
	return AttentionItem{Kind: AttentionLiveChatFull, Severity: SeverityWarning, Count: len(names), Href: "/admin/messaging/live-chat",
		Details: details}, true, nil
}

// chatArchiveAttention names the chat archive when it fell behind
// (chat.ReadArchiveLag): a run failed with a day due, or yesterday is not
// written two hours after its time. The last run's error can name the
// target's path, host or bucket, so only a reader with backup.view from a
// system role gets it, as on Chat settings; the others read that the run
// failed.
func (h *homeHandlers) chatArchiveAttention(ctx context.Context, now time.Time, withError bool) (AttentionItem, bool, error) {
	lag, err := chat.ReadArchiveLag(ctx, h.d.Store, now, serverzone.Location())
	if err != nil || !lag.Late {
		return AttentionItem{}, false, err
	}
	details := map[string]string{"days": strconv.Itoa(lag.Days), "through": lag.Status.ArchivedThrough,
		"failed": strconv.FormatBool(lag.Status.Failed)}
	if withError && lag.Status.LastError != "" {
		details["error"] = lag.Status.LastError
	}
	return AttentionItem{Kind: AttentionChatArchiveBehind, Severity: SeverityWarning, Count: lag.Days, Href: "/admin/messaging",
		Details: details}, true, nil
}

// targetsAway names the backup targets that do not hold their copies: in one
// item those that point where they did, and in one each those that moved.
func targetsAway(places []copies.AwayPlace) []AttentionItem {
	var out []AttentionItem
	var names, files []string
	backups := false
	moved := map[int64]int{} // the target's item in out
	for _, p := range places {
		file := copies.Path(p.Place, p.Folder, copies.Marker)
		if p.Was == "" {
			backups = backups || p.Feature == copies.Backups
			files = append(files, file)
			if !slices.Contains(names, p.Target) {
				names = append(names, p.Target)
			}
			continue
		}
		if i, there := moved[p.TargetID]; there {
			out[i].Details["files"] += ", " + file
			continue
		}
		moved[p.TargetID] = len(out)
		out = append(out, AttentionItem{Kind: AttentionTargetMoved, Severity: SeverityCritical, Count: 1, Href: "/admin/settings/backup",
			Details: map[string]string{"target": p.Target, "place": p.Place, "was": p.Was, "files": file}})
	}
	if len(names) > 0 {
		details := map[string]string{"targets": joinTop(names, 3), "files": strings.Join(files, ", ")}
		if backups {
			details["backups"] = "true"
		}
		out = append(out, AttentionItem{Kind: AttentionTargetAway, Severity: SeverityCritical, Count: len(names), Href: "/admin/settings/backup", Details: details})
	}
	return out
}

// targetsAtOnePlace names the targets that are on and at the same place.
func targetsAtOnePlace(list []backup.TargetRow) []AttentionItem {
	list = slices.DeleteFunc(slices.Clone(list), func(t backup.TargetRow) bool { return !t.Enabled })
	same := backup.SamePlaces(list)
	var out []AttentionItem
	named := map[string]bool{}
	for _, t := range list {
		if len(same[t.ID]) == 0 || named[t.Name] {
			continue
		}
		names := append([]string{t.Name}, same[t.ID]...)
		for _, n := range names {
			named[n] = true
		}
		out = append(out, AttentionItem{Kind: AttentionTargetsSamePlace, Severity: SeverityWarning, Count: len(names), Href: "/admin/settings/backup",
			Details: map[string]string{"targets": strings.Join(names, ", ")}})
	}
	return out
}

// recordingsNotArchived counts the recordings the archive's last run could
// not copy while it went through.
func (h *homeHandlers) recordingsNotArchived(ctx context.Context, now time.Time) (AttentionItem, bool, error) {
	stopped, _, err := recording.ReadArchiveFailure(ctx, h.d.Store, now)
	if err != nil || stopped != "" {
		return AttentionItem{}, false, err
	}
	n, err := recording.ReadNotArchived(ctx, h.d.Store)
	return AttentionItem{Kind: AttentionRecordingsNotArchived, Severity: SeverityWarning, Count: n.Count, Href: "/admin/settings/backup",
		Details: map[string]string{"oldest_at": httpx.ISOTime(n.OldestAt.Time), "error": n.Error}}, n.Count > 0 && err == nil, err
}

// recordingsNotDeleted counts the recordings of scope whose deletion failed.
// The error can name the archive target's path, host or bucket.
func (h *homeHandlers) recordingsNotDeleted(ctx context.Context, scope access.Scope, withError bool) (AttentionItem, bool, error) {
	cond, args := scope.SQL("department_id")
	item := AttentionItem{Kind: AttentionRecordingsNotDeleted, Severity: SeverityWarning,
		Href: "/phone/recordings?state=" + recording.FilterNotDeleted, Details: map[string]string{}}
	err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM recordings WHERE delete_failed_at IS NOT NULL AND `+cond, args...).Scan(&item.Count)
	if err != nil || item.Count == 0 {
		return item, false, err
	}
	if withError {
		var why string
		err := h.d.Store.QueryRow(ctx, `SELECT delete_error FROM recordings WHERE delete_failed_at IS NOT NULL AND `+cond+` ORDER BY delete_failed_at DESC, id LIMIT 1`, args...).Scan(&why)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return item, false, err
		}
		item.Details["error"] = why
	}
	return item, true, nil
}

// phoneRefusedAttention names the desk phones of scope that were refused
// since their last served fetch, by the newest line whose reason is one of
// refused. A phone may ask for its phonebook with another program, which does
// not count. One phone
// links to its page, where Open the window is; several to the list.
func (h *homeHandlers) phoneRefusedAttention(ctx context.Context, scope access.Scope, kind, refused string, args ...any) (AttentionItem, map[string]bool, error) {
	scoped, scopeArgs := scope.SQL("e.department_id")
	rows, err := h.d.Store.Query(ctx, `SELECT p.id, p.mac, p.model, COALESCE(e.number, ''), COALESCE(e.name, ''), p.last_fetch_at, l.at, l.reason
		FROM phones p JOIN phone_fetches l ON l.id = (SELECT f.id FROM phone_fetches f
			WHERE f.phone_id = p.id AND f.result = 'refused' AND `+refused+` AND f.file NOT LIKE 'phonebook%'
				AND (p.last_fetch_at IS NULL OR f.at > p.last_fetch_at) ORDER BY f.at DESC LIMIT 1)
		LEFT JOIN devices d ON d.id = p.device_id LEFT JOIN extensions e ON e.id = d.extension_id
		WHERE `+scoped+`
		ORDER BY length(COALESCE(e.number, '')), COALESCE(e.number, ''), p.mac`, append(args, scopeArgs...)...)
	if err != nil {
		return AttentionItem{}, nil, err
	}
	defer rows.Close()
	var names []string
	var first int64
	window := false
	models := map[string]bool{}
	for rows.Next() {
		var id int64
		var mac, model, number, name string
		var reason string
		var last, at httpx.Time
		if err := rows.Scan(&id, &mac, &model, &number, &name, &last, &at, &reason); err != nil {
			return AttentionItem{}, nil, err
		}
		if reason == provisioning.ReasonWindowClosed {
			if !last.IsZero() && at.Sub(last.Time) <= provisioning.SameStart {
				// It got its files at that start, from its own URL
				continue
			}
			window = true
		}
		label := strings.TrimSpace(number + " " + name)
		if label == "" {
			label = provisioning.FormatMAC(mac)
		}
		if len(names) == 0 {
			first = id
		}
		names, models[model] = append(names, label), true
	}
	if err := rows.Err(); err != nil || len(names) == 0 {
		return AttentionItem{}, nil, err
	}
	item := AttentionItem{Kind: kind, Severity: SeverityWarning, Count: len(names), Href: "/admin/devices/phones",
		Details: map[string]string{"names": joinTop(names, 3)}}
	if len(names) == 1 {
		item.Href += "/" + strconv.FormatInt(first, 10)
		item.Details["name"] = names[0]
	}
	if window {
		item.Details["window"] = "true"
	}
	return item, models, nil
}

// phoneCertificateAttention names the desk phones of scope that get no settings
// since their certificate or its maker's authority has ended, and their models.
func (h *homeHandlers) phoneCertificateAttention(ctx context.Context, scope access.Scope) (AttentionItem, map[string]bool, error) {
	item, models, err := h.phoneRefusedAttention(ctx, scope, AttentionPhoneCertificateEnded,
		`f.certificate IN (?, ?) AND f.reason IN (?, ?, ?)`, provisioning.CertExpired, provisioning.CertAuthorityExpired,
		provisioning.ReasonCertRequired, provisioning.ReasonFirstContact, provisioning.ReasonProxy)
	if err != nil || item.Count == 0 || h.d.PhoneCertificatesRequired == nil {
		return item, models, err
	}
	required, err := h.d.PhoneCertificatesRequired(ctx)
	item.Details["required"] = strconv.FormatBool(required)
	return item, models, err
}

// firstThree names up to three items and how many more ("9112, 9110,
// 9113, +2"), for the details of an attention item (P153b).
func firstThree(items []string) string {
	if len(items) <= 3 {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:3], ", ") + ", +" + strconv.Itoa(len(items)-3)
}
