/**
 * Settings › Backups without DOM (unit tested): the words of kinds, groups
 * and steps, the schedule's values to and from the API, the target sheet's
 * values, their checks and the request body, and what a target row says.
 */

import { formatNumber } from '#lib/i18n/format.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import type {
	Backup,
	BackupOperation,
	BackupSchedule,
	BackupTarget,
	FoundFile,
	ScheduleBody,
	TargetBody,
	TargetKind,
	TargetTls
} from '#lib/api/backups.ts';

/** The word of a backup's kind */
export const KIND_KEY: Readonly<Record<Backup['kind'], string>> = {
	manual: 'backups.kind_manual',
	scheduled: 'backups.kind_scheduled',
	safety: 'backups.kind_safety'
};

/** The words of the content groups a backup holds; a group a later feature adds shows its own name */
export const GROUP_KEY: Readonly<Record<string, string>> = {
	database: 'backups.group_database',
	keys: 'backups.group_keys',
	settings_file: 'backups.group_settings_file',
	asterisk_custom: 'backups.group_asterisk_custom',
	prompts: 'backups.group_prompts',
	music: 'backups.group_music',
	meeting_recordings: 'backups.group_meeting_recordings',
	recordings: 'backups.group_recordings',
	voicemail: 'backups.group_voicemail'
};

/** What a running operation does */
/** What opens a backup on a target */
export const OPENS_KEY = {
	server_key: 'backups.opens_server',
	passphrase: 'backups.opens_passphrase'
} as const;

export const STEP_KEY: Readonly<Record<string, string>> = {
	download: 'backups.step_download',
	database: 'backups.step_database',
	upload: 'backups.step_upload',
	retention: 'backups.step_retention',
	check: 'backups.step_check',
	safety_backup: 'backups.step_safety_backup',
	prepare: 'backups.step_prepare',
	speech: 'backups.step_speech'
};

export const TARGET_KIND_KEY: Readonly<Record<TargetKind, string>> = {
	folder: 'backups.target_kind_folder',
	sftp: 'backups.target_kind_sftp',
	smb: 'backups.target_kind_smb',
	ftp: 'backups.target_kind_ftp',
	s3: 'backups.target_kind_s3'
};

export const FREQUENCY_KEY: Readonly<Record<BackupSchedule['frequency'], string>> = {
	hourly: 'backups.frequency_hourly',
	daily: 'backups.frequency_daily',
	weekly: 'backups.frequency_weekly'
};

/** The words of the files a restored database does not know */
export const FOUND_KIND_KEY: Readonly<Record<FoundFile['kind'], string>> = {
	voicemail: 'system.storage.area_voicemail',
	greeting: 'system.storage.area_voicemail',
	fax: 'fax.section',
	recording: 'backups.group_recordings',
	prompt: 'backups.group_prompts',
	chat_file: 'system.storage.area_chat_files',
	meeting_recording: 'backups.found_kind_meeting_recording',
	music: 'settings.calling.music',
	menu_greeting: 'server.nav.menus'
};

export function groupKey(group: string): string | null {
	return GROUP_KEY[group] ?? null;
}

/** The line a running operation shows: its kind, the step's key and its values */
export function operationLine(op: BackupOperation): {
	title: string;
	step: string | null;
	vars: Record<string, string>;
} {
	const title =
		op.kind === 'restore'
			? op.state === 'restarting'
				? 'backups.restore_restarting'
				: 'backups.restore_running'
			: 'backups.backup_running';
	const vars: Record<string, string> =
		op.step === 'speech' && op.speech
			? { done: formatNumber(op.speech.done), total: formatNumber(op.speech.total) }
			: {};
	return { title, step: STEP_KEY[op.step] ?? null, vars };
}

/** Whether an operation that finished went wrong somewhere: itself or a copy to a target */
/** What a PostgreSQL restore left out, by kind: "COMMENT 3, CREATE 12"; '' for nothing */
export function leftOut(skipped: Record<string, number>): string {
	return joinParts(
		Object.keys(skipped)
			.sort()
			.map((kind) => `${kind} ${formatNumber(skipped[kind])}`)
	);
}

export function operationFailed(op: BackupOperation): boolean {
	return op.state === 'failed' || op.uploads.some((u) => !u.ok);
}

export interface ScheduleValues {
	[field: string]: unknown;
	enabled: boolean;
	frequency: BackupSchedule['frequency'];
	time: string;
	weekday: number;
	keep_count: number;
	keep_days: number;
	leave_out: string[];
	target_ids: string[];
	/** A new passphrase; '' keeps the saved one */
	passphrase: string;
	remove_passphrase: boolean;
}

export function scheduleValues(s: BackupSchedule | null): ScheduleValues {
	return {
		enabled: s?.enabled ?? false,
		frequency: s?.frequency ?? 'daily',
		time: s?.time ?? '02:30',
		weekday: s?.weekday ?? 1,
		keep_count: s?.keep_count ?? 7,
		keep_days: s?.keep_days ?? 30,
		leave_out: [...(s?.leave_out ?? [])],
		target_ids: [...(s?.target_ids ?? [])],
		passphrase: '',
		remove_passphrase: false
	};
}

/** The request of a schedule save: the passphrase only when it changes */
export function scheduleBody(v: ScheduleValues): ScheduleBody {
	const body: ScheduleBody = {
		enabled: v.enabled,
		frequency: v.frequency,
		time: v.time,
		weekday: Number(v.weekday),
		keep_count: Number(v.keep_count) || 0,
		keep_days: Number(v.keep_days) || 0,
		leave_out: [...v.leave_out],
		target_ids: [...v.target_ids]
	};
	if (v.remove_passphrase) body.passphrase = '';
	else if (v.passphrase) body.passphrase = v.passphrase;
	return body;
}

/** The schedule's refused fields with the key of the reason */
export function scheduleProblems(v: ScheduleValues, minPassphrase: number): Record<string, string> {
	const out: Record<string, string> = {};
	if (!/^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(v.time)) out.time = 'backups.time_invalid';
	const count = Number(v.keep_count);
	const days = Number(v.keep_days);
	if (!Number.isInteger(count) || count < 0 || count > 1000) out.keep_count = 'backups.keep_count_invalid';
	if (!Number.isInteger(days) || days < 0 || days > 3650) out.keep_days = 'backups.keep_days_invalid';
	if (!out.keep_count && !out.keep_days && count === 0 && days === 0) out.keep_count = 'backups.keep_none';
	if (v.passphrase && [...v.passphrase].length < minPassphrase) out.passphrase = 'backups.passphrase_short';
	return out;
}

/** The problem of a new backup's passphrase and its repeat, as a key; '' when it is fine or empty */
export function passphraseProblem(
	pass: string,
	repeat: string,
	min: number
): { field: 'passphrase' | 'repeat'; key: string } | null {
	if (!pass) return null;
	if ([...pass].length < min) return { field: 'passphrase', key: 'backups.passphrase_short' };
	if (pass !== repeat) return { field: 'repeat', key: 'backups.passphrase_mismatch' };
	return null;
}

export interface TargetValues {
	[field: string]: unknown;
	name: string;
	kind: TargetKind;
	enabled: boolean;
	path: string;
	host: string;
	port: string;
	user: string;
	folder: string;
	host_key: string;
	share: string;
	domain: string;
	tls: TargetTls;
	password: string;
	private_key: string;
	endpoint: string;
	region: string;
	bucket: string;
	prefix: string;
	path_style: boolean;
	access_key_id: string;
	secret_access_key: string;
	allowed_networks: string[];
}

export function targetValues(t: BackupTarget | null): TargetValues {
	return {
		name: t?.name ?? '',
		kind: t?.kind ?? 'folder',
		enabled: t?.enabled ?? true,
		path: t?.path ?? '',
		host: t?.host ?? '',
		// The usual one stays empty, so it follows another kind or encryption
		port: t?.port && t.port !== usualPort({ kind: t.kind, tls: t.tls || 'explicit' }) ? String(t.port) : '',
		user: t?.user ?? '',
		folder: t?.folder ?? '',
		host_key: t?.host_key ?? '',
		share: t?.share ?? '',
		domain: t?.domain ?? '',
		tls: t?.tls || 'explicit',
		password: '',
		private_key: '',
		endpoint: t?.endpoint ?? '',
		region: t?.region ?? '',
		bucket: t?.bucket ?? '',
		prefix: t?.prefix ?? '',
		path_style: t?.path_style ?? true,
		access_key_id: t?.access_key_id ?? '',
		secret_access_key: '',
		allowed_networks: [...(t?.allowed_networks ?? [])]
	};
}

/** The port a server of the kind usually has; an empty field stands for it */
export function usualPort(v: Pick<TargetValues, 'kind' | 'tls'>): number {
	if (v.kind === 'smb') return 445;
	if (v.kind === 'ftp') return v.tls === 'implicit' ? 990 : 21;
	return 22;
}

/** The fields of a kind, for the sheet and the body */
export function targetBody(v: TargetValues): TargetBody {
	const body: TargetBody = { name: v.name.trim(), kind: v.kind, enabled: v.enabled };
	const networks = v.allowed_networks.map((n) => n.trim()).filter(Boolean);
	switch (v.kind) {
		case 'folder':
			body.path = v.path.trim();
			break;
		case 'sftp':
			Object.assign(body, {
				host: v.host.trim(),
				port: Number(v.port) || usualPort(v),
				user: v.user.trim(),
				folder: v.folder.trim(),
				host_key: v.host_key.trim(),
				allowed_networks: networks
			});
			if (v.password) body.password = v.password;
			if (v.private_key.trim()) body.private_key = v.private_key;
			break;
		case 'smb':
		case 'ftp':
			Object.assign(body, {
				host: v.host.trim(),
				port: Number(v.port) || usualPort(v),
				user: v.user.trim(),
				folder: v.folder.trim(),
				...(v.kind === 'smb'
					? { share: v.share.trim(), domain: v.domain.trim() }
					: { tls: v.tls, host_key: v.host_key.trim() }),
				allowed_networks: networks
			});
			if (v.password) body.password = v.password;
			break;
		case 's3':
			Object.assign(body, {
				endpoint: v.endpoint.trim(),
				region: v.region.trim(),
				bucket: v.bucket.trim(),
				prefix: v.prefix.trim(),
				path_style: v.path_style,
				access_key_id: v.access_key_id.trim(),
				allowed_networks: networks
			});
			if (v.secret_access_key) body.secret_access_key = v.secret_access_key;
			break;
	}
	return body;
}

/** The target sheet's refused fields with the key of the reason; `stored` is the target being changed */
/**
 * Whether the stored secrets stay with the target: the server keeps them
 * only while they would go to the same place (SFTP, SMB and FTP: host, port
 * and user, for SMB the domain and for FTP the encryption too; S3: endpoint and
 * access key).
 */
export function secretsStay(v: TargetValues, stored: BackupTarget | null): stored is BackupTarget {
	if (!stored || stored.kind !== v.kind) return false;
	switch (v.kind) {
		case 'sftp':
		case 'smb':
		case 'ftp':
			return (
				v.host.trim().toLowerCase() === stored.host.toLowerCase() &&
				(Number(v.port) || usualPort(v)) === stored.port &&
				v.user.trim() === stored.user &&
				(v.kind !== 'smb' || v.domain.trim().toLowerCase() === stored.domain.toLowerCase()) &&
				(v.kind !== 'ftp' || v.tls === stored.tls)
			);
		case 's3':
			return (
				v.endpoint.trim().replace(/\/$/, '') === stored.endpoint.replace(/\/$/, '') &&
				v.access_key_id.trim() === stored.access_key_id
			);
	}
	return true;
}

/**
 * Whether the stored password stays: not when another host key or certificate
 * is trusted than before, as for another server.
 */
export function passwordStays(v: TargetValues, stored: BackupTarget | null): boolean {
	if (!secretsStay(v, stored) || !stored.password_set) return false;
	const first = !stored.host_key && !stored.answered;
	return !['sftp', 'ftp'].includes(v.kind) || first || v.host_key.trim() === stored.host_key;
}

export function targetProblems(v: TargetValues, stored: BackupTarget | null): Record<string, string> {
	const out: Record<string, string> = {};
	if (!v.name.trim()) out.name = 'backups.target_name_required';
	const same = secretsStay(v, stored);
	switch (v.kind) {
		case 'folder':
			if (!v.path.trim().startsWith('/')) out.path = 'backups.path_absolute';
			break;
		case 'sftp':
		case 'smb':
		case 'ftp': {
			if (!v.host.trim()) out.host = 'backups.host_required';
			const port = Number(v.port) || (v.port ? NaN : usualPort(v));
			if (!Number.isInteger(port) || port < 1 || port > 65535) out.port = 'backups.port_invalid';
			if (!v.user.trim()) out.user = 'backups.user_required';
			if (v.kind === 'sftp') {
				const hasSecret =
					v.password || v.private_key.trim() || (same && (stored.password_set || stored.private_key_set));
				if (!hasSecret) out.password = 'backups.password_or_key';
				else if (same && stored.password_set && !v.password && !passwordStays(v, stored))
					out.password = 'backups.password_needed';
				break;
			}
			if (!v.password && !passwordStays(v, stored)) out.password = 'backups.password_needed';
			if (v.kind === 'smb' && !v.share.trim()) out.share = 'backups.share_required';
			if (v.kind === 'ftp' && v.tls === 'none' && !v.allowed_networks.some((n) => n.trim()))
				out.tls = 'backups.tls_needs_network';
			break;
		}
		case 's3':
			if (!/^https?:\/\/[^/\s]+\/?$/.test(v.endpoint.trim())) out.endpoint = 'backups.endpoint_invalid';
			if (!/^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/.test(v.bucket.trim())) out.bucket = 'backups.bucket_invalid';
			if (!v.access_key_id.trim()) out.access_key_id = 'backups.access_key_required';
			if (!v.secret_access_key && !(same && stored.secret_access_key_set))
				out.secret_access_key = 'backups.secret_key_required';
			break;
	}
	return out;
}

/** The field a server refusal names (backup_target_invalid carries it in the sentence's code data) */
export function fieldOfTargetCode(code: string | undefined): string | null {
	switch (code) {
		case 'backup_target_name':
		case 'backup_target_name_taken':
			return 'name';
		default:
			return null;
	}
}

/** Where a target puts its copies, for its row */
export function targetPlace(t: BackupTarget): string {
	switch (t.kind) {
		case 'folder':
			return t.path;
		case 'smb':
			return `\\\\${[t.host, t.share, ...t.folder.split(/[\\/]+/).filter(Boolean)].join('\\')}`;
		case 'sftp':
		case 'ftp':
			return `${t.user}@${t.host}${t.port && t.port !== usualPort({ kind: t.kind, tls: t.tls || 'explicit' }) ? `:${t.port}` : ''}${t.folder ? `/${t.folder.replace(/^\/+/, '')}` : ''}`;
		case 's3':
			return `${t.bucket}${t.prefix ? `/${t.prefix}` : ''}`;
	}
}

/** A target row's state: off, failing, copied, or not used yet */
export function targetState(t: BackupTarget): { tone: string; key: string } {
	if (!t.enabled) return { tone: 'neutral', key: 'backups.target_off' };
	if (t.last_error) return { tone: 'danger', key: 'backups.target_failing' };
	if (t.last_upload_at) return { tone: 'good', key: 'backups.target_ok' };
	return { tone: 'waiting', key: 'backups.target_unused' };
}
