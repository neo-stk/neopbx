/**
 * The System page (docs/system.md, docs/updates.md, docs/failover.md):
 * updates (GET /api/system/updates, POST .../check, .../install, DELETE
 * .../request, GET and PUT /api/settings/updates), storage (GET
 * /api/system/storage, POST .../measure, GET and PUT /api/settings/storage),
 * system notifications (GET and PUT /api/settings/alerts, POST .../test),
 * the texts of the mails (/api/mail-templates), the advanced settings (GET
 * /api/system/parameters), the standby server (/api/system/standby) and
 * SSH on the VM image (GET, PUT and DELETE /api/system/ssh) and the VM
 * image's own system (GET and PUT /api/system/os).
 * Every route needs server.config; the standby's changes need
 * backup.restore. Shapes as in openapi.json (UpdateStatus, UpdateSettings,
 * StorageReport, StorageThresholds, AlertSettings, MailTemplateItemPage,
 * MailTemplate, MailPreview, ParameterPage, Standby, SSHStatus, SSHKey,
 * OSView, OSStatusView, OSSettings, OSRestartHold, OSRestart).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

const nullableTime = v.nullable(v.string());

// Updates

export const INSTALL_KINDS = ['binary', 'native', 'docker', 'appliance'] as const;
export const CHANNELS = ['stable', 'prerelease'] as const;
export const UPDATE_STATES = ['idle', 'downloading', 'restarting', 'requested', 'installing'] as const;
export const OUTCOMES = ['installed', 'rolled_back', 'failed', 'went_back'] as const;
/** The steps of an install on the VM image (docs/vm-image.md) */
export const UPDATE_STEPS = ['download', 'check', 'backup', 'install', 'go_back'] as const;

export const AvailableRelease = v.object({
	version: v.string(),
	created_at: v.string(),
	prerelease: v.boolean(),
	page_url: v.string()
});
export const UpdateResult = v.object({
	from: v.string(),
	to: v.string(),
	outcome: v.picklist(OUTCOMES),
	at: v.string(),
	/** no_space: the disk had no room and nothing changed; need_bytes and free_bytes say how much */
	reason: v.picklist(['', 'no_space', 'incomplete', 'asterisk_waits']),
	need_bytes: v.number(),
	free_bytes: v.number()
});
export const UpdateStatus = v.object({
	version: v.string(),
	install_kind: v.picklist(INSTALL_KINDS),
	channel: v.picklist(CHANNELS),
	check_enabled: v.boolean(),
	key_configured: v.boolean(),
	state: v.picklist(UPDATE_STATES),
	checked_at: nullableTime,
	available: v.nullable(AvailableRelease),
	check_error: v.string(),
	can_install: v.boolean(),
	command: v.string(),
	requested_version: v.string(),
	last_result: v.nullable(UpdateResult),
	/** The VM image's root unit at work; it survives the server's restart */
	progress: v.nullable(
		v.object({
			action: v.picklist(['install', 'go_back']),
			version: v.string(),
			step: v.picklist(UPDATE_STEPS),
			started_at: v.string()
		})
	),
	/** The version Go back puts back on the VM image, '' for none */
	previous_version: v.string(),
	/** The VM image takes an update file */
	can_upload: v.boolean(),
	/** The audio port range carries fewer calls at once than the call limits add up to, null when it carries them all */
	audio_ports_short: v.nullable(v.object({ calls: v.number(), limits: v.number() })),
	/** Who keeps the database from before an update; none is PostgreSQL */
	database_copy: v.picklist(['server', 'manager', 'none']),
	/** The disk has no room for that copy, so nothing installs */
	space_short: v.nullable(v.object({ need_bytes: v.number(), free_bytes: v.number() })),
	/** When the database kept from before the last update is deleted */
	database_kept_until: nullableTime
});
export type UpdateStatus = v.InferOutput<typeof UpdateStatus>;

export const UpdateSettings = v.object({ channel: v.picklist(CHANNELS), check_enabled: v.boolean() });
export type UpdateSettings = v.InferOutput<typeof UpdateSettings>;

export function getUpdates(signal?: AbortSignal): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates', { signal });
}
export function checkUpdates(): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates/check', { method: 'POST' });
}
export function installUpdate(): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates/install', { method: 'POST' });
}
/** The VM image: back to the version before the last update, with its database */
export function goBackUpdate(): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates/go-back', { method: 'POST' });
}
/** The VM image without internet access: the release's appliance bundle */
export function uploadUpdate(file: Blob): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates/upload', { method: 'POST', body: file });
}
/** SSH on the VM image (docs/vm-image.md): the account admin with sudo */
export const SSHKey = v.object({
	type: v.string(),
	fingerprint: v.string(),
	comment: v.optional(v.string())
});
export type SSHKey = v.InferOutput<typeof SSHKey>;
export const SSHStatus = v.object({
	available: v.boolean(),
	enabled: v.boolean(),
	user: v.string(),
	keys: v.array(SSHKey),
	waiting: v.boolean(),
	changed_at: v.nullable(v.string()),
	changed_by: v.string(),
	error: v.string()
});
export type SSHStatus = v.InferOutput<typeof SSHStatus>;
export function getSSH(signal?: AbortSignal): Promise<SSHStatus> {
	return api(wrapped(SSHStatus), '/api/system/ssh', { signal });
}
/** On with the public keys, one per line: server.ssh and a browser session; the VM's root unit carries it out */
export function switchSSHOn(keys: string): Promise<SSHStatus> {
	return api(wrapped(SSHStatus), '/api/system/ssh', { method: 'PUT', body: { keys } });
}
export function switchSSHOff(): Promise<SSHStatus> {
	return api(wrapped(SSHStatus), '/api/system/ssh', { method: 'DELETE' });
}
/** The VM image's own system (docs/vm-image.md): Debian's updates and the update window */
export const OSSettings = v.object({
	window_start: v.number(),
	window_hours: v.number(),
	restart: v.boolean()
});
export type OSSettings = v.InferOutput<typeof OSSettings>;
/** Why the restart an update needs let the window pass: calls up, Asterisk did not say, the updates still ran */
export const OSRestartHold = v.object({
	at: v.string(),
	reason: v.picklist(['calls', 'calls_unknown', 'updates_running', 'server_update']),
	calls: v.number(),
	since: v.string()
});
export type OSRestartHold = v.InferOutput<typeof OSRestartHold>;
/** The VM image's last restart for updates */
export const OSRestart = v.object({
	at: v.string(),
	packages: v.array(v.string()),
	needed_since: v.nullable(v.string()),
	held_since: v.nullable(v.string())
});
export type OSRestart = v.InferOutput<typeof OSRestart>;
export const OSStatusView = v.object({
	at: v.string(),
	updates: v.number(),
	security_updates: v.number(),
	security_since: v.nullable(v.string()),
	packages: v.array(v.string()),
	last_run: v.nullable(v.string()),
	restart_needed: v.boolean(),
	restart_packages: v.array(v.string()),
	restart_since: v.nullable(v.string()),
	restart_hold: v.nullable(OSRestartHold),
	last_restart: v.nullable(OSRestart),
	clock_synced: v.boolean(),
	journal_bytes: v.number(),
	error: v.string()
});
export type OSStatusView = v.InferOutput<typeof OSStatusView>;
export const OSView = v.object({
	available: v.boolean(),
	settings: OSSettings,
	waiting: v.boolean(),
	status: v.nullable(OSStatusView)
});
export type OSView = v.InferOutput<typeof OSView>;
export function getOS(signal?: AbortSignal): Promise<OSView> {
	return api(wrapped(OSView), '/api/system/os', { signal });
}
/** The update window: only what changes; the VM's root unit carries it out */
export function saveOS(body: Partial<OSSettings>): Promise<OSView> {
	return api(wrapped(OSView), '/api/system/os', { method: 'PUT', body });
}
export function cancelUpdate(): Promise<UpdateStatus> {
	return api(wrapped(UpdateStatus), '/api/system/updates/request', { method: 'DELETE' });
}
export function getUpdateSettings(): Promise<UpdateSettings> {
	return api(wrapped(UpdateSettings), '/api/settings/updates');
}
export function saveUpdateSettings(body: Partial<UpdateSettings>): Promise<UpdateSettings> {
	return api(wrapped(UpdateSettings), '/api/settings/updates', { method: 'PUT', body });
}

// Storage

export const DISK_STATES = ['ok', 'low', 'full'] as const;
export const AREAS = [
	'database',
	'recordings',
	'voicemail',
	'fax',
	'chat_files',
	'backups',
	'prompts',
	'call_journal',
	'event_log'
] as const;
export type AreaKey = (typeof AREAS)[number];

export const StorageDisk = v.object({
	path: v.string(),
	total_bytes: v.number(),
	free_bytes: v.number(),
	free_percent: v.number(),
	state: v.picklist(DISK_STATES)
});
export type StorageDisk = v.InferOutput<typeof StorageDisk>;
export const StorageArea = v.object({
	key: v.picklist(AREAS),
	size_bytes: v.number(),
	rows: v.number(),
	retention_days: v.nullable(v.number()),
	retention_count: v.nullable(v.number()),
	settings_path: v.string()
});
export type StorageArea = v.InferOutput<typeof StorageArea>;
export const StorageThresholds = v.object({ low_free_percent: v.number(), full_free_percent: v.number() });
export type StorageThresholds = v.InferOutput<typeof StorageThresholds>;
export const StorageReport = v.object({
	measured_at: v.string(),
	disks: v.array(StorageDisk),
	areas: v.array(StorageArea),
	thresholds: StorageThresholds
});
export type StorageReport = v.InferOutput<typeof StorageReport>;

/** The clock check's last result (docs/system.md) */
export const ServerClock = v.object({
	state: v.picklist(['ok', 'wrong', 'unknown', 'off']),
	/** The time server's clock minus this server's; null while none answered */
	offset_ms: v.nullable(v.number()),
	max_offset_ms: v.number(),
	time_server: v.nullable(v.string()),
	checked_at: v.nullable(v.string())
});
export type ServerClock = v.InferOutput<typeof ServerClock>;

export function getClock(signal?: AbortSignal): Promise<ServerClock> {
	return api(wrapped(ServerClock), '/api/system/clock', { signal });
}
export function getStorage(signal?: AbortSignal): Promise<StorageReport> {
	return api(wrapped(StorageReport), '/api/system/storage', { signal });
}
export function measureStorage(): Promise<StorageReport> {
	return api(wrapped(StorageReport), '/api/system/storage/measure', { method: 'POST' });
}
export function saveStorageThresholds(body: Partial<StorageThresholds>): Promise<StorageThresholds> {
	return api(wrapped(StorageThresholds), '/api/settings/storage', { method: 'PUT', body });
}

// System notifications

export const ALERT_TOPICS = [
	'trunk_down',
	'asterisk',
	'disk',
	'recording_storage',
	'clock',
	'certificate',
	'backup_failed',
	'attack',
	'updates',
	'failover',
	'accounts'
] as const;
export type AlertTopicKey = (typeof ALERT_TOPICS)[number];

export const AlertTopic = v.object({
	key: v.picklist(ALERT_TOPICS),
	on: v.boolean(),
	codes: v.array(v.string())
});
export const AlertSettings = v.object({
	topics: v.array(AlertTopic),
	to_admins: v.boolean(),
	addresses: v.array(v.string()),
	interval_minutes: v.number(),
	mail_ready: v.boolean(),
	admin_recipients: v.number()
});
export type AlertSettings = v.InferOutput<typeof AlertSettings>;

export interface AlertChange {
	topics?: Partial<Record<AlertTopicKey, boolean>>;
	to_admins?: boolean;
	addresses?: string[];
	interval_minutes?: number;
}

export function getAlerts(signal?: AbortSignal): Promise<AlertSettings> {
	return api(wrapped(AlertSettings), '/api/settings/alerts', { signal });
}
export function saveAlerts(body: AlertChange): Promise<AlertSettings> {
	return api(wrapped(AlertSettings), '/api/settings/alerts', { method: 'PUT', body });
}
export async function testAlerts(): Promise<number> {
	const r = await api(wrapped(v.object({ sent: v.number() })), '/api/settings/alerts/test', {
		method: 'POST'
	});
	return r.sent;
}

// The texts of the mails

export const MailTemplateItem = v.object({
	name: v.string(),
	subject: v.string(),
	keys: v.number(),
	changed: v.number()
});
export type MailTemplateItem = v.InferOutput<typeof MailTemplateItem>;
export const MailTemplateItemPage = pageOf(MailTemplateItem);
export const MailTemplateText = v.object({
	key: v.string(),
	default: v.string(),
	text: v.string(),
	variables: v.array(v.string())
});
export type MailTemplateText = v.InferOutput<typeof MailTemplateText>;
export const MailTemplate = v.object({
	name: v.string(),
	lang: v.string(),
	texts: v.array(MailTemplateText)
});
export type MailTemplate = v.InferOutput<typeof MailTemplate>;
export const MailPreview = v.object({ subject: v.string(), text: v.string(), html: v.string() });
export type MailPreview = v.InferOutput<typeof MailPreview>;

export function listMailTemplates(lang: string, signal?: AbortSignal) {
	return api(wrapped(MailTemplateItemPage), '/api/mail-templates', { query: { lang, limit: 500 }, signal });
}
export function getMailTemplate(name: string, lang: string, signal?: AbortSignal): Promise<MailTemplate> {
	return api(wrapped(MailTemplate), `/api/mail-templates/${encodeURIComponent(name)}`, {
		query: { lang },
		signal
	});
}
export function saveMailTemplate(
	name: string,
	lang: string,
	texts: Record<string, string>
): Promise<MailTemplate> {
	return api(wrapped(MailTemplate), `/api/mail-templates/${encodeURIComponent(name)}`, {
		method: 'PUT',
		body: { lang, texts }
	});
}
export function resetMailTemplate(name: string, lang: string): Promise<MailTemplate> {
	return api(wrapped(MailTemplate), `/api/mail-templates/${encodeURIComponent(name)}`, {
		method: 'DELETE',
		query: { lang }
	});
}
export function previewMailTemplate(
	name: string,
	lang: string,
	texts: Record<string, string>
): Promise<MailPreview> {
	return api(wrapped(MailPreview), `/api/mail-templates/${encodeURIComponent(name)}/preview`, {
		method: 'POST',
		body: { lang, texts }
	});
}

// The advanced settings

export const SOURCES = ['saved', 'environment', 'default'] as const;
export const Parameter = v.object({
	name: v.string(),
	default: v.string(),
	value: v.string(),
	source: v.picklist(SOURCES),
	saved_key: v.string(),
	secret: v.boolean(),
	set: v.boolean(),
	restart: v.boolean(),
	about: v.string()
});
export type Parameter = v.InferOutput<typeof Parameter>;
export const ParameterPage = pageOf(Parameter);
export type ParameterPage = v.InferOutput<typeof ParameterPage>;

export function listParameters(
	query: { q?: string; source?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<ParameterPage> {
	return api(wrapped(ParameterPage), '/api/system/parameters', { query: { ...query }, signal });
}

// The standby server

export const ROLES = ['active', 'standby'] as const;
export const ACTIVE_STATES = ['unknown', 'up', 'down'] as const;
export const WITNESS_STATES = ['off', 'none', 'alive', 'silent', 'away'] as const;
export const StandbyState = v.object({
	backup_id: v.string(),
	backup_created_at: nullableTime,
	backup_version: v.string(),
	synced_at: nullableTime,
	sync_error: v.string(),
	active: v.picklist(ACTIVE_STATES),
	failures: v.number(),
	probed_at: nullableTime,
	took_over_at: nullableTime,
	witness_state: v.picklist(WITNESS_STATES),
	witness_seen_at: nullableTime,
	witness_error: v.string()
});
export const Standby = v.object({
	role: v.picklist(ROLES),
	active_url: v.string(),
	target_id: v.string(),
	sync_minutes: v.number(),
	probe_seconds: v.number(),
	failures_to_take_over: v.number(),
	auto_take_over: v.boolean(),
	witness: v.boolean(),
	witness_decided: v.boolean(),
	hook: v.string(),
	passphrase_set: v.boolean(),
	running: v.boolean(),
	state: StandbyState,
	other_active: v.nullable(
		v.object({
			state: v.picklist(['stepped_back', 'both_active', 'no_lines']),
			since: v.string(),
			active_url: v.string(),
			target_id: v.string()
		})
	)
});
export type Standby = v.InferOutput<typeof Standby>;

export interface StandbyChange {
	role?: (typeof ROLES)[number];
	active_url?: string;
	target_id?: string;
	sync_minutes?: number;
	probe_seconds?: number;
	failures_to_take_over?: number;
	auto_take_over?: boolean;
	witness?: boolean;
	hook?: string;
	passphrase?: string;
}

export function getStandby(signal?: AbortSignal): Promise<Standby> {
	return api(wrapped(Standby), '/api/system/standby', { signal });
}
export function saveStandby(body: StandbyChange): Promise<Standby> {
	return api(wrapped(Standby), '/api/system/standby', { method: 'PUT', body });
}
export function syncStandby(): Promise<Standby> {
	return api(wrapped(Standby), '/api/system/standby/sync', { method: 'POST' });
}
export function goOnActive(): Promise<Standby> {
	return api(wrapped(Standby), '/api/system/standby/go-on', { method: 'POST' });
}
export function takeOver(): Promise<Standby> {
	return api(wrapped(Standby), '/api/system/standby/take-over', { method: 'POST' });
}
