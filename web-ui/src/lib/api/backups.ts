/**
 * Backups (docs/backup.md): the server's backups (/api/backups, with the
 * status, upload, download and restore), the schedule
 * (/api/backups/schedule) and the targets backups are copied to
 * (/api/backup-targets). Reading needs backup.view, changes backup.run,
 * and a download with keys, an upload or a restore backup.restore;
 * download, upload and restore need a step-up in the browser. Secrets of
 * targets and the schedule's passphrase are write-only. Shapes as in
 * openapi.json (Backup, BackupPage, BackupOperation, BackupStatus,
 * BackupSchedule, BackupTarget, BackupTargetPage, BackupTargetTest,
 * RemoteBackup, RemoteBackupPage, FoundFile, FoundFilePage,
 * FoundFilesChanged).
 */

import * as v from 'valibot';
import { Ok, api, request, wrapped } from './client.ts';
import { pageOf } from './users.ts';

const TimeOrNull = v.nullable(v.string());

export const Backup = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.picklist(['manual', 'scheduled', 'safety']),
	created_at: v.string(),
	product_version: v.string(),
	schema_version: v.number(),
	database: v.picklist(['sqlite', 'postgres']),
	/** Made with a passphrase: only then does it hold the keys and the settings file */
	encrypted: v.boolean(),
	contents: v.array(v.string()),
	left_out: v.array(
		v.object({ group: v.string(), reason: v.picklist(['passphrase', 'not_found', 'unreadable', 'asked']) })
	),
	size_bytes: v.number(),
	files_count: v.number(),
	files_bytes: v.number(),
	/** This server has the secret the backup needs; a backup without keys restores here */
	secret_matches: v.boolean(),
	/** A signature or its passphrase vouches for it; restoring another takes its name typed */
	signed: v.boolean()
});
export type Backup = v.InferOutput<typeof Backup>;

export const BackupPage = pageOf(Backup);
export type BackupPage = v.InferOutput<typeof BackupPage>;

export const BackupOperation = v.object({
	id: v.string(),
	kind: v.picklist(['backup', 'restore']),
	trigger: v.picklist(['manual', 'schedule']),
	state: v.picklist(['running', 'succeeded', 'failed', 'restarting']),
	step: v.string(),
	started_at: v.string(),
	finished_at: TimeOrNull,
	backup_id: v.nullable(v.string()),
	safety_backup_id: v.nullable(v.string()),
	error_code: v.nullable(v.string()),
	error: v.nullable(v.string()),
	uploads: v.array(
		v.object({
			target_id: v.string(),
			target_name: v.string(),
			ok: v.boolean(),
			error: v.nullable(v.string())
		})
	),
	/** How far the conversion of recording transcripts got that the backup waits for */
	speech: v.nullable(v.object({ done: v.number(), total: v.number() }))
});
export type BackupOperation = v.InferOutput<typeof BackupOperation>;

export const BackupStatus = v.object({
	running: v.nullable(BackupOperation),
	last: v.nullable(BackupOperation),
	next_run_at: TimeOrNull,
	last_restore: v.nullable(
		v.object({
			backup_id: v.string(),
			backup_created_at: v.string(),
			restored_at: TimeOrNull,
			safety_backup_id: v.nullable(v.string()),
			restart_pending: v.boolean(),
			restored_env_file: v.nullable(v.string()),
			requested_by: v.string(),
			backup_product_version: v.string(),
			/** pending, restored, or for a restore the start could not swap in rolled_back or stopped */
			outcome: v.picklist(['pending', 'restored', 'rolled_back', 'stopped']),
			error_code: v.nullable(v.string()),
			/** Why it did not go through and what to do next */
			error: v.nullable(v.string()),
			skipped_postgres_lines: v.record(v.string(), v.number()),
			adjusted_postgres_sequences: v.array(v.string())
		})
	),
	folder: v.string(),
	free_bytes: v.nullable(v.number()),
	contents: v.array(
		v.object({
			group: v.string(),
			size_bytes: v.nullable(v.number()),
			optional: v.boolean(),
			key: v.boolean()
		})
	),
	passphrase_min_length: v.number(),
	upload_max_bytes: v.number()
});
export type BackupStatus = v.InferOutput<typeof BackupStatus>;

export const BackupSchedule = v.object({
	/** Names what is saved, for setBackupSchedule */
	revision: v.string(),
	enabled: v.boolean(),
	frequency: v.picklist(['hourly', 'daily', 'weekly']),
	time: v.string(),
	weekday: v.number(),
	keep_count: v.number(),
	keep_days: v.number(),
	leave_out: v.array(v.string()),
	target_ids: v.array(v.string()),
	passphrase_set: v.boolean(),
	time_zone: v.string(),
	next_run_at: TimeOrNull
});
export type BackupSchedule = v.InferOutput<typeof BackupSchedule>;

export const BackupTarget = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.picklist(['folder', 'sftp', 'smb', 'ftp', 's3']),
	enabled: v.boolean(),
	path: v.string(),
	host: v.string(),
	port: v.number(),
	user: v.string(),
	folder: v.string(),
	/** What the admin trusts: an SFTP server's keys, the fingerprint of an FTP server's certificate */
	host_key: v.string(),
	share: v.string(),
	domain: v.string(),
	/** How an FTP target is encrypted, '' for the other kinds */
	tls: v.picklist(['', 'explicit', 'implicit', 'none']),
	endpoint: v.string(),
	region: v.string(),
	bucket: v.string(),
	prefix: v.string(),
	path_style: v.boolean(),
	access_key_id: v.string(),
	allowed_networks: v.array(v.string()),
	password_set: v.boolean(),
	private_key_set: v.boolean(),
	secret_access_key_set: v.boolean(),
	created_at: v.string(),
	updated_at: v.string(),
	last_upload_at: TimeOrNull,
	last_error: v.nullable(v.string()),
	same_place_as: v.array(v.string()),
	/** Since when another server with the same id uses it: neither removes anything there */
	other_server_since: TimeOrNull,
	/** The folder is on the server's own disk, and an admin said that it may be */
	on_own_disk: v.boolean(),
	own_disk: v.boolean(),
	/** The files can be read on the way there */
	open_line: v.boolean(),
	/** It took the sign-in before: another host key or certificate needs the password again */
	answered: v.boolean()
});
export type BackupTarget = v.InferOutput<typeof BackupTarget>;
export type TargetKind = BackupTarget['kind'];
export type TargetTls = Exclude<BackupTarget['tls'], ''>;

export const BackupTargetPage = pageOf(BackupTarget);
export type BackupTargetPage = v.InferOutput<typeof BackupTargetPage>;

export const BackupTargetTest = v.object({
	ok: v.boolean(),
	backups_count: v.number(),
	error_code: v.nullable(v.string()),
	error: v.nullable(v.string()),
	host_key: v.nullable(v.object({ presented: v.string(), fingerprint: v.string() })),
	warning_code: v.nullable(v.string()),
	warning: v.nullable(v.string())
});
export type BackupTargetTest = v.InferOutput<typeof BackupTargetTest>;

/** A backup on a target that this server can open */
export const RemoteBackup = v.object({
	backup: Backup,
	opens_with: v.picklist(['server_key', 'passphrase']),
	/** The server's signature or the passphrase vouches for it */
	signed: v.boolean()
});
export type RemoteBackup = v.InferOutput<typeof RemoteBackup>;

export const RemoteBackupPage = v.object({
	...pageOf(RemoteBackup).entries,
	left_out: v.number(),
	/** When the newest signed backup on the target was made; null for none, or when every item is signed */
	newest_signed_at: TimeOrNull
});
export type RemoteBackupPage = v.InferOutput<typeof RemoteBackupPage>;

/** A file of the server or of a backup target that a restored database does not know */
export const FoundFile = v.object({
	id: v.string(),
	kind: v.picklist([
		'voicemail',
		'greeting',
		'fax',
		'recording',
		'prompt',
		'chat_file',
		'meeting_recording',
		'music',
		'menu_greeting'
	]),
	file: v.string(),
	size_bytes: v.number(),
	made_at: v.string(),
	on_server: v.boolean(),
	/** The target with a copy, '' for none */
	target_id: v.string(),
	target: v.string(),
	/** The mailbox or fax box it goes back to, '' when nothing says it */
	into: v.string(),
	can_adopt: v.boolean(),
	/** Why it cannot be taken back, '' for one that can */
	reason: v.picklist(['', 'no_owner', 'unproven'])
});
export type FoundFile = v.InferOutput<typeof FoundFile>;

export const FoundFilePage = v.object({
	...pageOf(FoundFile).entries,
	database_from: TimeOrNull,
	noticed_at: TimeOrNull,
	kept_until: TimeOrNull,
	looked_at: TimeOrNull,
	not_looked_at: v.array(v.object({ kind: FoundFile.entries.kind, target: v.string() }))
});
export type FoundFilePage = v.InferOutput<typeof FoundFilePage>;

export const FoundFilesChanged = v.object({
	done: v.number(),
	failed: v.array(
		v.object({
			id: v.string(),
			code: v.picklist([
				'found_file_gone',
				'found_file_unreadable',
				'found_file_no_owner',
				'found_file_changed',
				'found_file_failed'
			]),
			error: v.string()
		})
	)
});
export type FoundFilesChanged = v.InferOutput<typeof FoundFilesChanged>;

/** The most files one request takes back or deletes */
export const FOUND_FILES_MAX = 50;

export function listFoundFiles(query: { limit: number; offset: number }): Promise<FoundFilePage> {
	return api(wrapped(FoundFilePage), '/api/backups/found-files', { query: { ...query } });
}

export function changeFoundFiles(what: 'adopt' | 'remove', ids: string[]): Promise<FoundFilesChanged> {
	// Two routes, each written out in full: the check of console actions reads them from here
	if (what === 'adopt') {
		return api(wrapped(FoundFilesChanged), '/api/backups/found-files/adopt', {
			method: 'POST',
			body: { ids }
		});
	}
	return api(wrapped(FoundFilesChanged), '/api/backups/found-files/remove', {
		method: 'POST',
		body: { ids }
	});
}

/** limit, offset and total count the target's files, also those left_out counts */
export function listRemoteBackups(
	target: string,
	query: { limit: number; offset: number }
): Promise<RemoteBackupPage> {
	return api(wrapped(RemoteBackupPage), `/api/backup-targets/${encodeURIComponent(target)}/backups`, {
		query: { ...query }
	});
}

export function restoreRemoteBackup(
	target: string,
	id: string,
	/** confirm: the name, or the id without one, typed for a backup without a signature */
	body: { passphrase?: string; confirm?: string }
): Promise<BackupOperation> {
	return api(
		wrapped(BackupOperation),
		`/api/backup-targets/${encodeURIComponent(target)}/backups/${encodeURIComponent(id)}/restore`,
		{ method: 'POST', body }
	);
}

export function listBackups(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<BackupPage> {
	return api(wrapped(BackupPage), '/api/backups', { query: { ...query }, ...(signal ? { signal } : {}) });
}

export function getBackupStatus(signal?: AbortSignal): Promise<BackupStatus> {
	return api(wrapped(BackupStatus), '/api/backups/status', signal ? { signal } : {});
}

export interface CreateBackupBody {
	name?: string;
	passphrase?: string;
	leave_out?: string[];
	target_ids?: string[];
}

/** Starts a backup; the answer is its operation (202) */
export function createBackup(body: CreateBackupBody): Promise<BackupOperation> {
	return api(wrapped(BackupOperation), '/api/backups', { method: 'POST', body });
}

/**
 * Asks for the file's first byte, so a missing step-up shows before the
 * browser fetches the whole file (a link cannot answer a 403 itself)
 */
export function checkBackupDownload(id: string): Promise<unknown> {
	return request(`/api/backups/${encodeURIComponent(id)}/download`, { headers: { Range: 'bytes=0-0' } });
}

export function backupDownloadHref(id: string): string {
	return `/api/backups/${encodeURIComponent(id)}/download`;
}

export function uploadBackup(file: Blob): Promise<Backup> {
	return api(wrapped(Backup), '/api/backups/upload', { method: 'POST', body: file });
}

export function restoreBackup(
	id: string,
	body: { passphrase?: string; secret?: string; confirm?: string }
): Promise<BackupOperation> {
	return api(wrapped(BackupOperation), `/api/backups/${encodeURIComponent(id)}/restore`, {
		method: 'POST',
		body
	});
}

export function deleteBackup(id: string): Promise<unknown> {
	return api(Ok, `/api/backups/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function getBackupSchedule(signal?: AbortSignal): Promise<BackupSchedule> {
	return api(wrapped(BackupSchedule), '/api/backups/schedule', signal ? { signal } : {});
}

export interface ScheduleBody {
	enabled: boolean;
	frequency: BackupSchedule['frequency'];
	time: string;
	weekday: number;
	keep_count: number;
	keep_days: number;
	leave_out: string[];
	target_ids: string[];
	/** Left out keeps the saved passphrase, '' removes it */
	passphrase?: string;
}

/** The body is the whole schedule: one made on an older copy than `revision` names is refused with 412 changed_meanwhile */
export function setBackupSchedule(body: ScheduleBody, revision: string): Promise<BackupSchedule> {
	return api(wrapped(BackupSchedule), '/api/backups/schedule', {
		method: 'PUT',
		body,
		headers: { 'If-Match': `"${revision}"` }
	});
}

export function listBackupTargets(signal?: AbortSignal): Promise<BackupTargetPage> {
	return api(wrapped(BackupTargetPage), '/api/backup-targets', {
		query: { limit: 200, offset: 0 },
		...(signal ? { signal } : {})
	});
}

/** What a create or a change sends; a secret left empty keeps the stored one */
export interface TargetBody {
	name: string;
	kind: TargetKind;
	enabled: boolean;
	path?: string;
	host?: string;
	port?: number;
	user?: string;
	folder?: string;
	host_key?: string;
	share?: string;
	domain?: string;
	tls?: TargetTls;
	password?: string;
	private_key?: string;
	endpoint?: string;
	region?: string;
	bucket?: string;
	prefix?: string;
	path_style?: boolean;
	access_key_id?: string;
	secret_access_key?: string;
	allowed_networks?: string[];
	own_disk?: boolean;
}

export function createBackupTarget(body: TargetBody): Promise<BackupTarget> {
	return api(wrapped(BackupTarget), '/api/backup-targets', { method: 'POST', body });
}

export function updateBackupTarget(id: string, body: TargetBody): Promise<BackupTarget> {
	return api(wrapped(BackupTarget), `/api/backup-targets/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body
	});
}

export function deleteBackupTarget(id: string): Promise<unknown> {
	return api(Ok, `/api/backup-targets/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** Says that this server goes on at the target, of two with one id */
export function takeOverBackupTarget(id: string): Promise<BackupTarget> {
	return api(wrapped(BackupTarget), `/api/backup-targets/${encodeURIComponent(id)}/take-over`, {
		method: 'POST'
	});
}

export function testBackupTarget(id: string): Promise<BackupTargetTest> {
	return api(wrapped(BackupTargetTest), `/api/backup-targets/${encodeURIComponent(id)}/test`, {
		method: 'POST'
	});
}
