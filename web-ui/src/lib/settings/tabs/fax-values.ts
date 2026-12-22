/**
 * Settings › Fax as the page edits it (no DOM, unit tested): the values of
 * GET /api/fax/settings with the largest file in MB, and those of GET
 * /api/fax/mail-to-fax with the prefix mail_, and the change each PATCH
 * takes for the fields that changed.
 */

import type { FaxMailChange, FaxMailSettings, FaxSettings } from '#lib/api/fax.ts';

export const FAX_RATES = [2400, 4800, 7200, 9600, 12000, 14400] as const;

const MB = 1_000_000;

export interface FaxValues {
	[field: string]: unknown;
	ecm: boolean;
	t38: boolean;
	adapter_t38: boolean;
	min_rate_bps: number;
	max_rate_bps: number;
	resolution: 'fine' | 'normal';
	attempts: number;
	retry_minutes: number;
	max_upload_mb: number;
	max_pages: number;
	cover_template: string;
	detect_seconds: number;
	max_faxes_per_10_minutes: number;
	retention_days: number;
	detect_new_numbers: 'all' | 'direct' | 'off';
	/** Where faxes may be forwarded by mail (decision P109) */
	forward: 'any' | 'domains' | 'off';
	/** The domains of forward 'domains', one per line as typed */
	forward_domains: string;
	forward_addresses: number;
	forwards_per_hour: number;
	/** The backup target faxes are copied to; '' for none */
	archive_target_id: string;
	archive_after_days: number;
	archive_keep: boolean;
	mail_enabled: boolean;
	mail_host: string;
	mail_port: number;
	mail_security: 'tls' | 'starttls';
	mail_username: string;
	/** Empty keeps the stored password */
	mail_password: string;
	mail_folder: string;
	mail_address: string;
	mail_number_in: 'address' | 'subject';
	mail_authserv_id: string;
	mail_secrets: boolean;
	mail_cover: boolean;
	mail_max_per_hour: number;
	mail_poll_seconds: number;
	mail_delete: boolean;
}

/** The default port of a security of the mailbox */
export const MAIL_PORT = { tls: 993, starttls: 143 } as const;

/** The page's values from the settings; null gives the server's defaults */
export function faxValues(s: FaxSettings | null, m: FaxMailSettings | null = null): FaxValues {
	return {
		ecm: s?.ecm ?? true,
		t38: s?.t38 ?? true,
		adapter_t38: s?.adapter_t38 ?? true,
		min_rate_bps: s?.min_rate_bps ?? 2400,
		max_rate_bps: s?.max_rate_bps ?? 14400,
		resolution: s?.resolution ?? 'fine',
		attempts: s?.attempts ?? 3,
		retry_minutes: s?.retry_minutes ?? 5,
		max_upload_mb: Math.round((s?.max_upload_bytes ?? 20 * MB) / MB),
		max_pages: s?.max_pages ?? 50,
		cover_template: s?.cover_template ?? '',
		detect_seconds: s?.detect_seconds ?? 5,
		max_faxes_per_10_minutes: s?.max_faxes_per_10_minutes ?? 30,
		retention_days: s?.retention_days ?? 365,
		detect_new_numbers: s?.detect_new_numbers ?? 'all',
		forward: s?.forward ?? 'any',
		forward_domains: (s?.forward_domains ?? []).join('\n'),
		forward_addresses: s?.forward_addresses ?? 5,
		forwards_per_hour: s?.forwards_per_hour ?? 20,
		archive_target_id: s?.archive_target_id ?? '',
		archive_after_days: s?.archive_after_days ?? 0,
		archive_keep: s?.archive_keep ?? false,
		mail_enabled: m?.enabled ?? false,
		mail_host: m?.host ?? '',
		mail_port: m?.port ?? 993,
		mail_security: m?.security ?? 'tls',
		mail_username: m?.username ?? '',
		mail_password: '',
		mail_folder: m?.folder ?? 'INBOX',
		mail_address: m?.address ?? '',
		mail_number_in: m?.number_in ?? 'address',
		mail_authserv_id: m?.authserv_id ?? '',
		mail_secrets: m?.secrets ?? true,
		mail_cover: m?.cover ?? true,
		mail_max_per_hour: m?.max_per_hour ?? 20,
		mail_poll_seconds: m?.poll_seconds ?? 60,
		mail_delete: m?.delete ?? true
	};
}

/** Whether a field belongs to mail to fax */
export function isMailField(field: string): boolean {
	return field.startsWith('mail_');
}

/** The body of PATCH /api/fax/settings for the fields that changed */
export function faxChange(v: FaxValues, fields: readonly (keyof FaxValues)[]): Partial<FaxSettings> {
	const out: Partial<FaxSettings> = {};
	for (const f of fields) {
		if (isMailField(String(f))) continue;
		if (f === 'max_upload_mb') out.max_upload_bytes = Math.round(v.max_upload_mb) * MB;
		else if (f === 'forward_domains') out.forward_domains = domainList(v.forward_domains);
		else (out as Record<string, unknown>)[f] = v[f];
	}
	return out;
}

/**
 * The domains of a list as typed: on lines, commas or spaces, in lower
 * case, without a leading @, each once (as the server reads them).
 */
export function domainList(text: string): string[] {
	const out: string[] = [];
	for (const part of text.split(/[\s,;]+/)) {
		const d = part.trim().toLowerCase().replace(/^@/, '');
		if (d && !out.includes(d)) out.push(d);
	}
	return out;
}

/** The first entry of a list that is no domain name, as the server checks it; '' when all are */
export function badDomain(text: string): string {
	const label = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
	return (
		domainList(text).find(
			(d) => d.length > 253 || !d.includes('.') || !d.split('.').every((l) => label.test(l))
		) ?? ''
	);
}

/**
 * The body of PATCH /api/fax/mail-to-fax for the fields that changed. An
 * empty password is left out, so the stored one stays.
 */
export function mailChange(v: FaxValues, fields: readonly (keyof FaxValues)[]): FaxMailChange {
	const out: Record<string, unknown> = {};
	for (const f of fields) {
		const name = String(f);
		if (!isMailField(name)) continue;
		if (name === 'mail_password' && v.mail_password === '') continue;
		out[name.slice('mail_'.length)] = v[f];
	}
	return out as FaxMailChange;
}

/**
 * Whether a save needs the password typed again: the stored one goes only
 * to the server it was typed for, so a new host, port, security or user
 * name needs it.
 */
export function mailNeedsPassword(v: FaxValues, saved: FaxMailSettings | null): boolean {
	if (!saved?.password_set || v.mail_password !== '') return false;
	return (
		v.mail_host.trim().toLowerCase() !== saved.host ||
		Number(v.mail_port) !== saved.port ||
		v.mail_security !== saved.security ||
		v.mail_username.trim() !== saved.username
	);
}

/**
 * The settings under Advanced: few admins change them, each has a default
 * that works. In the page's order.
 */
export const ADVANCED_FIELDS = [
	'ecm',
	't38',
	'adapter_t38',
	'min_rate_bps',
	'max_rate_bps',
	'resolution',
	'attempts',
	'retry_minutes',
	'max_upload_mb',
	'max_pages',
	'detect_seconds',
	'max_faxes_per_10_minutes',
	'forward_addresses',
	'forwards_per_hour'
] as const satisfies readonly (keyof FaxValues)[];

/** The fields of a list whose value is not the server's default, in the list's order */
export function notDefault(v: FaxValues, fields: readonly (keyof FaxValues)[]): (keyof FaxValues)[] {
	const d = faxValues(null);
	return fields.filter((f) => v[f] !== d[f]);
}
