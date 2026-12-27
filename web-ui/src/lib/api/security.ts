/**
 * Security (docs/security.md): the address list (/api/security/addresses
 * with its check), the state of the protection (/api/security/status),
 * the thresholds (/api/security/settings), the events
 * (/api/security/events), the address feeds (/api/security/feeds), the
 * password rules and the accounts that break them
 * (/api/security/password-policy, /api/security/weak-passwords), the
 * limits of outside calls (/api/security/call-limits) and the country
 * codes (/api/security/countries). Every route needs server.config;
 * changes need a step-up in the browser. Shapes as in openapi.json
 * (SecurityEntry, SecurityStatus, SecurityCheck, SecuritySettings,
 * SecurityEvent, SecurityFeed, SecurityFeedAnswer, SecurityPasswordPolicy,
 * SecurityWeakPassword, SecurityCallLimits, SecurityDepartmentLimits,
 * SecurityCallLimitsAnswer, SecurityCountry).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { PasswordPolicy } from './password-policy.ts';
import { pageOf } from './users.ts';

const IdOrNull = v.nullable(v.string());
const TimeOrNull = v.nullable(v.string());

export const SOURCES = [
	'manual',
	'local',
	'sip_password',
	'sip_unknown_user',
	'sip_bad_request',
	'web_sign_in'
] as const;
export type Source = (typeof SOURCES)[number];

export const SecurityEntry = v.object({
	id: v.string(),
	action: v.picklist(['allow', 'block']),
	address: v.string(),
	reason: v.string(),
	source: v.picklist(SOURCES),
	created_by_id: IdOrNull,
	created_by_name: v.string(),
	created_at: v.string(),
	expires_at: TimeOrNull
});
export type SecurityEntry = v.InferOutput<typeof SecurityEntry>;
export const SecurityEntryPage = pageOf(SecurityEntry);
export type SecurityEntryPage = v.InferOutput<typeof SecurityEntryPage>;

export const SecurityStatus = v.object({
	blocked_entries: v.number(),
	allowed_entries: v.number(),
	feed_networks: v.number(),
	acl_deny: v.number(),
	acl_permit: v.number(),
	acl_left_out: v.number(),
	sip_events: v.picklist(['connected', 'disconnected', 'off']),
	sip_block: v.object({
		mode: v.picklist(['firewall', 'acl', 'module']),
		reason: v.picklist(['', 'off', 'no_helper', 'helper_gone', 'no_nft', 'no_permission', 'failed']),
		entries: v.number(),
		protected: v.number(),
		applied_at: v.nullable(v.string()),
		left: v.array(v.string()),
		reload_held: v.picklist(['', 'calls', 'no_answer', 'no_engine'])
	}),
	your_address: v.string(),
	your_address_known: v.boolean()
});
export type SecurityStatus = v.InferOutput<typeof SecurityStatus>;

export const SecurityCheck = v.object({
	address: v.string(),
	action: v.picklist(['allow', 'block', 'none']),
	entry_id: IdOrNull,
	feed_id: IdOrNull,
	known: v.boolean()
});
export type SecurityCheck = v.InferOutput<typeof SecurityCheck>;

export const SecuritySettings = v.object({
	sip_password_failures: v.number(),
	sip_unknown_users: v.number(),
	sip_bad_requests: v.number(),
	sip_window_seconds: v.number(),
	sip_block_seconds: v.number(),
	sip_address_requests_per_second: v.number(),
	sip_phone_requests_per_second: v.number(),
	web_failures: v.number(),
	web_window_seconds: v.number(),
	web_block_seconds: v.number(),
	trust_known_addresses: v.boolean(),
	notify_mail: v.boolean(),
	notify_interval_seconds: v.number(),
	notify_to: v.array(v.string())
});
export type SecuritySettings = v.InferOutput<typeof SecuritySettings>;

export const EVENT_KINDS = [
	'blocked',
	'spared',
	'unproven',
	'limited',
	'emergency_call',
	'expired',
	'feed_fetched',
	'feed_failed'
] as const;
export type EventKind = (typeof EVENT_KINDS)[number];

export const SecurityEvent = v.object({
	id: v.string(),
	at: v.string(),
	kind: v.picklist(EVENT_KINDS),
	service: v.picklist(['sip', 'web', '']),
	address: v.string(),
	username: v.string(),
	attempts: v.number(),
	entry_id: IdOrNull,
	feed_id: IdOrNull,
	detail: v.string()
});
export type SecurityEvent = v.InferOutput<typeof SecurityEvent>;
export const SecurityEventPage = pageOf(SecurityEvent);
export type SecurityEventPage = v.InferOutput<typeof SecurityEventPage>;

export const SecurityFeed = v.object({
	id: v.string(),
	name: v.string(),
	url: v.string(),
	enabled: v.boolean(),
	refresh_seconds: v.number(),
	fetched_at: TimeOrNull,
	last_error: v.string(),
	entry_count: v.number(),
	created_at: v.string(),
	updated_at: v.string()
});
export type SecurityFeed = v.InferOutput<typeof SecurityFeed>;
export const SecurityFeedPage = pageOf(SecurityFeed);
export type SecurityFeedPage = v.InferOutput<typeof SecurityFeedPage>;

export const SecurityFeedAnswer = v.object({
	...SecurityFeed.entries,
	fetch: v.nullable(v.object({ entries: v.number(), skipped: v.number(), spared: v.number() })),
	fetch_error: v.string()
});
export type SecurityFeedAnswer = v.InferOutput<typeof SecurityFeedAnswer>;

export { PasswordPolicy } from './password-policy.ts';

export const PASSWORD_REASONS = ['too_short', 'mixed_case', 'digit', 'symbol', 'common', 'username'] as const;

export const WeakPassword = v.object({
	account_id: v.string(),
	username: v.string(),
	name: v.string(),
	reasons: v.array(v.picklist(PASSWORD_REASONS)),
	flagged_at: v.string()
});
export type WeakPassword = v.InferOutput<typeof WeakPassword>;
export const WeakPasswordPage = pageOf(WeakPassword);
export type WeakPasswordPage = v.InferOutput<typeof WeakPasswordPage>;

export const CallLimits = v.object({
	allowed_countries: v.array(v.string()),
	max_outbound_calls: v.number(),
	max_call_seconds: v.number(),
	/** Longest internal or incoming call; 0 is no limit */
	max_internal_call_seconds: v.number(),
	daily_national_minutes: v.number(),
	daily_mobile_minutes: v.number(),
	daily_international_minutes: v.number()
});
export type CallLimits = v.InferOutput<typeof CallLimits>;

const IntOrNull = v.nullable(v.number());
export const DepartmentLimits = v.object({
	department_id: v.string(),
	allowed_countries: v.nullable(v.array(v.string())),
	max_outbound_calls: IntOrNull,
	max_call_seconds: IntOrNull,
	max_internal_call_seconds: IntOrNull,
	daily_national_minutes: IntOrNull,
	daily_mobile_minutes: IntOrNull,
	daily_international_minutes: IntOrNull
});
export type DepartmentLimits = v.InferOutput<typeof DepartmentLimits>;

export const CallLimitsAnswer = v.object({
	server: CallLimits,
	departments: v.array(
		v.object({
			department_id: v.string(),
			department_name: v.string(),
			own: DepartmentLimits,
			effective: CallLimits
		})
	)
});
export type CallLimitsAnswer = v.InferOutput<typeof CallLimitsAnswer>;

export const Country = v.object({ code: v.string(), regions: v.array(v.string()) });
export type Country = v.InferOutput<typeof Country>;

const enc = encodeURIComponent;

export function getSecurityStatus(signal?: AbortSignal): Promise<SecurityStatus> {
	return api(wrapped(SecurityStatus), '/api/security/status', signal ? { signal } : {});
}

export interface EntryQuery {
	limit: number;
	offset: number;
	action?: 'allow' | 'block' | '';
	source?: Source | '';
	q?: string;
}

export function listSecurityAddresses(query: EntryQuery, signal?: AbortSignal): Promise<SecurityEntryPage> {
	return api(wrapped(SecurityEntryPage), '/api/security/addresses', {
		query: {
			limit: query.limit,
			offset: query.offset,
			action: query.action || undefined,
			source: query.source || undefined,
			q: query.q || undefined
		},
		...(signal ? { signal } : {})
	});
}

export interface NewEntryBody {
	action: 'allow' | 'block';
	address: string;
	reason?: string;
	expires_at?: string | null;
}

export function createSecurityAddress(body: NewEntryBody): Promise<SecurityEntry> {
	return api(wrapped(SecurityEntry), '/api/security/addresses', { method: 'POST', body });
}

export function updateSecurityAddress(
	id: string,
	body: { reason?: string; expires_at?: string | null }
): Promise<SecurityEntry> {
	return api(wrapped(SecurityEntry), `/api/security/addresses/${enc(id)}`, { method: 'PATCH', body });
}

export function deleteSecurityAddress(id: string): Promise<unknown> {
	return api(Ok, `/api/security/addresses/${enc(id)}`, { method: 'DELETE' });
}

/** Removes the entries of these ids, or every entry of a source, all or none */
export async function removeSecurityAddresses(what: { ids: string[] } | { source: Source }): Promise<number> {
	const r = await api(wrapped(v.object({ removed: v.number() })), '/api/security/addresses/remove', {
		method: 'POST',
		body: what
	});
	return r.removed;
}

export function checkSecurityAddress(address: string): Promise<SecurityCheck> {
	return api(wrapped(SecurityCheck), '/api/security/addresses/check', { method: 'POST', body: { address } });
}

export function getSecuritySettings(): Promise<SecuritySettings> {
	return api(wrapped(SecuritySettings), '/api/security/settings');
}

export function saveSecuritySettings(body: Partial<SecuritySettings>): Promise<SecuritySettings> {
	return api(wrapped(SecuritySettings), '/api/security/settings', { method: 'PATCH', body });
}

export function listSecurityEvents(
	query: { limit: number; offset: number; kind?: EventKind | '' },
	signal?: AbortSignal
): Promise<SecurityEventPage> {
	return api(wrapped(SecurityEventPage), '/api/security/events', {
		query: { limit: query.limit, offset: query.offset, kind: query.kind || undefined },
		...(signal ? { signal } : {})
	});
}

export function listSecurityFeeds(): Promise<SecurityFeedPage> {
	return api(wrapped(SecurityFeedPage), '/api/security/feeds', { query: { limit: 100, offset: 0 } });
}

export interface FeedBody {
	name?: string;
	url?: string;
	enabled?: boolean;
	refresh_seconds?: number;
}

export function createSecurityFeed(body: FeedBody): Promise<SecurityFeedAnswer> {
	return api(wrapped(SecurityFeedAnswer), '/api/security/feeds', { method: 'POST', body });
}

export function updateSecurityFeed(id: string, body: FeedBody): Promise<SecurityFeedAnswer> {
	return api(wrapped(SecurityFeedAnswer), `/api/security/feeds/${enc(id)}`, { method: 'PATCH', body });
}

export function deleteSecurityFeed(id: string): Promise<unknown> {
	return api(Ok, `/api/security/feeds/${enc(id)}`, { method: 'DELETE' });
}

export function fetchSecurityFeed(id: string): Promise<SecurityFeedAnswer> {
	return api(wrapped(SecurityFeedAnswer), `/api/security/feeds/${enc(id)}/fetch`, { method: 'POST' });
}

export function getPasswordPolicy(): Promise<PasswordPolicy> {
	return api(wrapped(PasswordPolicy), '/api/security/password-policy');
}

export function savePasswordPolicy(body: PasswordPolicy): Promise<PasswordPolicy> {
	return api(wrapped(PasswordPolicy), '/api/security/password-policy', { method: 'PUT', body });
}

export function listWeakPasswords(): Promise<WeakPasswordPage['items']> {
	return allItems((limit, offset) =>
		api(wrapped(WeakPasswordPage), '/api/security/weak-passwords', { query: { limit, offset } })
	);
}

export function getCallLimits(): Promise<CallLimitsAnswer> {
	return api(wrapped(CallLimitsAnswer), '/api/security/call-limits');
}

export function saveCallLimits(body: CallLimits): Promise<CallLimitsAnswer> {
	return api(wrapped(CallLimitsAnswer), '/api/security/call-limits', { method: 'PUT', body });
}

export function saveDepartmentLimits(
	id: string,
	body: Omit<DepartmentLimits, 'department_id'>
): Promise<CallLimitsAnswer> {
	return api(wrapped(CallLimitsAnswer), `/api/security/call-limits/departments/${enc(id)}`, {
		method: 'PUT',
		body
	});
}

export function listCountries(): Promise<Country[]> {
	return api(wrapped(v.array(Country)), '/api/security/countries');
}
