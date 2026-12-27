/**
 * The Security page's logic without a DOM (unit tested): its tabs and
 * their addresses, the words for sources, events and password reasons,
 * the end of a new entry, and the conversions between the server's
 * seconds and the minutes the page shows.
 */

import type {
	CallLimits,
	DepartmentLimits,
	EventKind,
	SecurityEntry,
	SecuritySettings,
	SecurityStatus,
	Source
} from '#lib/api/security.ts';

export const SECURITY_TABS = ['addresses', 'protection', 'feeds', 'events', 'passwords', 'limits'] as const;
export type SecurityTab = (typeof SECURITY_TABS)[number];

export const TAB_TITLE: Readonly<Record<SecurityTab, string>> = {
	addresses: 'security.tab_addresses',
	protection: 'security.tab_protection',
	feeds: 'security.tab_feeds',
	events: 'security.tab_events',
	passwords: 'security.tab_passwords',
	limits: 'security.tab_limits'
};

/** The settings each tab shows, by element id, so a #<id> in the address opens its tab */
export const TAB_IDS: Readonly<Partial<Record<SecurityTab, readonly string[]>>> = {
	protection: [
		'sip-password-failures',
		'sip-unknown-users',
		'sip-bad-requests',
		'sip-window',
		'sip-block',
		'web-failures',
		'web-window',
		'web-block',
		'trust-known',
		'notify-mail',
		'notify-interval',
		'notify-to'
	],
	passwords: [
		'min-length',
		'require-mixed-case',
		'require-digit',
		'require-symbol',
		'refuse-common',
		'refuse-username'
	],
	limits: [
		'allowed-countries',
		'max-outbound-calls',
		'max-call-minutes',
		'daily-national',
		'daily-mobile',
		'daily-international'
	]
};

/** ?tab= to a tab; a #<id> of a setting picks that setting's tab; anything else is the address list */
export function parseSecurityTab(raw: string | null | undefined, hash = ''): SecurityTab {
	const name = String(raw ?? '').toLowerCase();
	if ((SECURITY_TABS as readonly string[]).includes(name)) return name as SecurityTab;
	const id = hash.replace(/^#/, '');
	if (id) {
		for (const [tab, ids] of Object.entries(TAB_IDS)) if (ids?.includes(id)) return tab as SecurityTab;
	}
	return 'addresses';
}

/** The address of a tab, without the base */
export function securityHref(tab: SecurityTab): string {
	return tab === 'addresses'
		? '/admin/settings/security/protection'
		: `/admin/settings/security/protection?tab=${tab}`;
}

export const SOURCE_KEY: Readonly<Record<Source, string>> = {
	manual: 'security.source.manual',
	local: 'security.source.local',
	sip_password: 'security.source.sip_password',
	sip_unknown_user: 'security.source.sip_unknown_user',
	sip_bad_request: 'security.source.sip_bad_request',
	web_sign_in: 'security.source.web_sign_in'
};

export const EVENT_KEY: Readonly<Record<EventKind, string>> = {
	blocked: 'security.kind.blocked',
	spared: 'security.kind.spared',
	unproven: 'security.kind.unproven',
	limited: 'security.kind.limited',
	emergency_call: 'calls.direction_emergency',
	expired: 'security.kind.expired',
	feed_fetched: 'security.kind.feed_fetched',
	feed_failed: 'security.kind.feed_failed'
};

/** The tone of an event's status mark */
export function eventTone(kind: EventKind): string {
	switch (kind) {
		case 'blocked':
		case 'feed_failed':
			return 'danger';
		case 'spared':
		case 'unproven':
		case 'limited':
		case 'emergency_call':
			return 'warning';
		case 'feed_fetched':
			return 'good';
	}
	return 'neutral';
}

export const REASON_KEY: Readonly<Record<string, string>> = {
	too_short: 'security.reason.too_short',
	mixed_case: 'security.reason.mixed_case',
	digit: 'security.reason.digit',
	symbol: 'security.reason.symbol',
	common: 'security.reason.common',
	username: 'security.reason.username'
};

/** The status of an entry: a word and its tone */
export function entryStatus(e: Pick<SecurityEntry, 'action'>): { tone: string; key: string } {
	return e.action === 'block'
		? { tone: 'danger', key: 'security.status_blocked' }
		: { tone: 'good', key: 'security.status_allowed' };
}

/** Whether the automatic protection made the entry */
export function automatic(source: Source): boolean {
	return source.startsWith('sip_') || source === 'web_sign_in';
}

export const EXPIRY_CHOICES = ['never', 'hour', 'day', 'week', 'month'] as const;
export type ExpiryChoice = (typeof EXPIRY_CHOICES)[number];

export const EXPIRY_KEY: Readonly<Record<ExpiryChoice, string>> = {
	never: 'security.expiry_never',
	hour: 'security.expiry_hour',
	day: 'security.expiry_day',
	week: 'security.expiry_week',
	month: 'security.expiry_month'
};

const HOUR = 3_600_000;
const SPAN: Readonly<Record<Exclude<ExpiryChoice, 'never'>, number>> = {
	hour: HOUR,
	day: 24 * HOUR,
	week: 7 * 24 * HOUR,
	month: 30 * 24 * HOUR
};

/** When an entry made now with a choice ends: RFC 3339 in UTC with milliseconds, null for never */
export function expiresAt(choice: ExpiryChoice, now: number = Date.now()): string | null {
	if (choice === 'never') return null;
	return new Date(now + SPAN[choice]).toISOString();
}

/** A rough check of what the server takes, so a typo shows at once; the server decides */
export function looksLikeAddress(s: string): boolean {
	const v = s.trim();
	if (!v) return false;
	const one = String.raw`[0-9a-fA-F.:]+`;
	return new RegExp(`^${one}(/\\d{1,3})?$`).test(v) || new RegExp(`^${one}-${one}$`).test(v);
}

/** The Automatic blocks tab shows minutes; the server keeps seconds */
export interface ProtectionValues {
	[field: string]: unknown;
	sip_password_failures: number;
	sip_unknown_users: number;
	sip_bad_requests: number;
	sip_window_minutes: number;
	sip_block_minutes: number;
	sip_address_requests_per_second: number;
	sip_phone_requests_per_second: number;
	web_failures: number;
	web_window_minutes: number;
	web_block_minutes: number;
	trust_known_addresses: boolean;
	notify_mail: boolean;
	notify_interval_minutes: number;
	notify_to: string[];
}

const minutes = (s: number) => Math.round(s / 60);

/**
 * A typed number as the server takes it, whole. Only 0 becomes 0, which
 * turns a limit off; a negative number stays one and the server refuses it.
 */
const whole = (n: number) => Math.round(n) || Math.sign(n);

export function toProtectionValues(s: SecuritySettings | null): ProtectionValues {
	return {
		sip_password_failures: s?.sip_password_failures ?? 10,
		sip_unknown_users: s?.sip_unknown_users ?? 5,
		sip_bad_requests: s?.sip_bad_requests ?? 20,
		sip_window_minutes: minutes(s?.sip_window_seconds ?? 600),
		sip_block_minutes: minutes(s?.sip_block_seconds ?? 86400),
		sip_address_requests_per_second: s?.sip_address_requests_per_second ?? 100,
		sip_phone_requests_per_second: s?.sip_phone_requests_per_second ?? 30,
		web_failures: s?.web_failures ?? 20,
		web_window_minutes: minutes(s?.web_window_seconds ?? 900),
		web_block_minutes: minutes(s?.web_block_seconds ?? 3600),
		trust_known_addresses: s?.trust_known_addresses ?? true,
		notify_mail: s?.notify_mail ?? true,
		notify_interval_minutes: minutes(s?.notify_interval_seconds ?? 3600),
		notify_to: [...(s?.notify_to ?? [])]
	};
}

/** The least limits of SIP requests that are not 0 (off), as the server takes them */
const REQUEST_FLOOR = { sip_phone_requests_per_second: 10, sip_address_requests_per_second: 20 } as const;

/** Whether a limit of SIP requests is below what an office needs to come back after an outage */
export function requestLimitLow(field: keyof typeof REQUEST_FLOOR, value: number): boolean {
	return value > 0 && value < REQUEST_FLOOR[field];
}

/** The request for the changed fields only */
export function toProtectionChange(
	v: ProtectionValues,
	changed: readonly string[]
): Partial<SecuritySettings> {
	const out: Partial<SecuritySettings> = {};
	const has = (f: string) => changed.includes(f);
	if (has('sip_password_failures')) out.sip_password_failures = whole(v.sip_password_failures);
	if (has('sip_unknown_users')) out.sip_unknown_users = whole(v.sip_unknown_users);
	if (has('sip_bad_requests')) out.sip_bad_requests = whole(v.sip_bad_requests);
	if (has('sip_window_minutes')) out.sip_window_seconds = whole(v.sip_window_minutes * 60);
	if (has('sip_block_minutes')) out.sip_block_seconds = whole(v.sip_block_minutes * 60);
	if (has('sip_address_requests_per_second'))
		out.sip_address_requests_per_second = whole(v.sip_address_requests_per_second);
	if (has('sip_phone_requests_per_second'))
		out.sip_phone_requests_per_second = whole(v.sip_phone_requests_per_second);
	if (has('web_failures')) out.web_failures = whole(v.web_failures);
	if (has('web_window_minutes')) out.web_window_seconds = whole(v.web_window_minutes * 60);
	if (has('web_block_minutes')) out.web_block_seconds = whole(v.web_block_minutes * 60);
	if (has('trust_known_addresses')) out.trust_known_addresses = v.trust_known_addresses;
	if (has('notify_mail')) out.notify_mail = v.notify_mail;
	if (has('notify_interval_minutes')) out.notify_interval_seconds = whole(v.notify_interval_minutes * 60);
	if (has('notify_to')) out.notify_to = v.notify_to.map((e) => e.trim()).filter(Boolean);
	return out;
}

/** The Call limits tab shows the longest call in minutes */
export interface LimitValues {
	[field: string]: unknown;
	allowed_countries: string[];
	max_outbound_calls: number;
	max_call_minutes: number;
	max_internal_call_minutes: number;
	daily_national_minutes: number;
	daily_mobile_minutes: number;
	daily_international_minutes: number;
}

export function toLimitValues(l: CallLimits | null): LimitValues {
	return {
		allowed_countries: [...(l?.allowed_countries ?? [])],
		max_outbound_calls: l?.max_outbound_calls ?? 3,
		max_call_minutes: minutes(l?.max_call_seconds ?? 10800),
		max_internal_call_minutes: minutes(l?.max_internal_call_seconds ?? 0),
		daily_national_minutes: l?.daily_national_minutes ?? 0,
		daily_mobile_minutes: l?.daily_mobile_minutes ?? 0,
		daily_international_minutes: l?.daily_international_minutes ?? 0
	};
}

/** The whole limits the server's PUT takes */
export function toCallLimits(v: LimitValues): CallLimits {
	return {
		allowed_countries: [...v.allowed_countries].sort(),
		max_outbound_calls: whole(v.max_outbound_calls),
		max_call_seconds: whole(v.max_call_minutes * 60),
		max_internal_call_seconds: whole(v.max_internal_call_minutes * 60),
		daily_national_minutes: whole(v.daily_national_minutes),
		daily_mobile_minutes: whole(v.daily_mobile_minutes),
		daily_international_minutes: whole(v.daily_international_minutes)
	};
}

/**
 * A department's own limits as the sheet edits them: each value is the
 * department's (a number, or the country list) or null for the server's
 */
export interface DepartmentValues {
	allowed_countries: string[] | null;
	max_outbound_calls: number | null;
	max_call_minutes: number | null;
	max_internal_call_minutes: number | null;
	daily_national_minutes: number | null;
	daily_mobile_minutes: number | null;
	daily_international_minutes: number | null;
}

export function toDepartmentValues(d: DepartmentLimits): DepartmentValues {
	return {
		allowed_countries: d.allowed_countries ? [...d.allowed_countries] : null,
		max_outbound_calls: d.max_outbound_calls,
		max_call_minutes: d.max_call_seconds === null ? null : minutes(d.max_call_seconds),
		max_internal_call_minutes:
			d.max_internal_call_seconds === null ? null : minutes(d.max_internal_call_seconds),
		daily_national_minutes: d.daily_national_minutes,
		daily_mobile_minutes: d.daily_mobile_minutes,
		daily_international_minutes: d.daily_international_minutes
	};
}

export function toDepartmentLimits(v: DepartmentValues): Omit<DepartmentLimits, 'department_id'> {
	const own = (n: number | null, times = 1) => (n === null ? null : whole(n * times));
	return {
		allowed_countries: v.allowed_countries ? [...v.allowed_countries].sort() : null,
		max_outbound_calls: own(v.max_outbound_calls),
		max_call_seconds: own(v.max_call_minutes, 60),
		max_internal_call_seconds: own(v.max_internal_call_minutes, 60),
		daily_national_minutes: own(v.daily_national_minutes),
		daily_mobile_minutes: own(v.daily_mobile_minutes),
		daily_international_minutes: own(v.daily_international_minutes)
	};
}

/** Whether a department sets any value of its own */
export function hasOwnLimits(d: DepartmentLimits): boolean {
	return (
		d.allowed_countries !== null ||
		d.max_outbound_calls !== null ||
		d.max_call_seconds !== null ||
		d.max_internal_call_seconds !== null ||
		d.daily_national_minutes !== null ||
		d.daily_mobile_minutes !== null ||
		d.daily_international_minutes !== null
	);
}

/**
 * The line that says how blocked addresses' SIP packets are kept out: the
 * server's firewall set drops them, or Asterisk rejects them, and why the
 * firewall does not (decision P154). NeoPBX's module in Asterisk rejects them
 * too but for their emergency calls.
 */
export function sipBlockKey(s: Pick<SecurityStatus['sip_block'], 'mode' | 'reason'>): string {
	if (s.mode === 'firewall') return 'security.sip_block_firewall';
	if (s.mode === 'module') return 'security.sip_block_module';
	switch (s.reason) {
		case 'no_helper':
			return 'security.sip_block_acl_no_helper';
		case 'helper_gone':
			return 'security.sip_block_acl_helper_gone';
		case 'no_nft':
			return 'security.sip_block_acl_no_nft';
		case 'no_permission':
			return 'security.sip_block_acl_no_permission';
		case 'failed':
			return 'security.sip_block_acl_failed';
		default:
			return 'security.sip_block_acl_off';
	}
}
