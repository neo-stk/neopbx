/**
 * Settings › General and › Network: the page's values from the server's
 * answers and the changed values back into the requests (unit tested).
 * Network settings that live in Asterisk's transports take effect only
 * after a restart of Asterisk (RESTART_FIELDS); the audio ports apply to
 * new calls after the reload the save brings.
 */

import type { GeneralSettings, NetworkSettings } from '#lib/api/settings.ts';

export interface GeneralValues {
	[field: string]: unknown;
	multi_company: boolean;
	server_name: string;
	default_language: string;
	time_zone: string;
	default_formats: string;
	default_clock: string;
}

/** The fields of /api/settings/general */
export const GENERAL_FIELDS = [
	'server_name',
	'default_language',
	'time_zone',
	'default_formats',
	'default_clock'
] as const;

export function generalValues(g: GeneralSettings | null, multiCompany: boolean): GeneralValues {
	return {
		multi_company: multiCompany,
		server_name: g?.server_name ?? '',
		default_language: g?.default_language ?? 'en',
		time_zone: g?.time_zone ?? 'UTC',
		default_formats: g?.default_formats ?? '',
		default_clock: g?.default_clock ?? ''
	};
}

/** The request for the changed general fields only; null when none changed */
export function generalChange(v: GeneralValues, changed: readonly string[]): Partial<GeneralSettings> | null {
	const out: Partial<GeneralSettings> = {};
	for (const f of GENERAL_FIELDS) if (changed.includes(f)) out[f] = String(v[f]).trim();
	return Object.keys(out).length ? out : null;
}

/** The account settings of Settings › General, as the page holds them */
export interface AccountValues {
	public_url: string;
	multi_company?: boolean;
	api_tokens_change_sign_in: boolean;
}

/** The changed account settings for PATCH /api/settings/accounts, or null */
export function accountChange(
	v: AccountValues,
	changed: readonly string[]
): { public_url?: string; multi_company?: boolean; api_tokens_change_sign_in?: boolean } | null {
	const out = {
		...(changed.includes('public_url') ? { public_url: v.public_url.trim() } : {}),
		...(changed.includes('multi_company') ? { multi_company: v.multi_company } : {}),
		...(changed.includes('api_tokens_change_sign_in')
			? { api_tokens_change_sign_in: v.api_tokens_change_sign_in }
			: {})
	};
	return Object.keys(out).length ? out : null;
}

export interface NetworkValues {
	[field: string]: unknown;
	sip_port: number;
	sip_tls_port: number;
	rtp_port_start: number;
	rtp_port_end: number;
	sip_ipv6: string;
	external_address: string;
	local_networks: string[];
}

/** Settings that need a restart of Asterisk before they take effect */
export const RESTART_FIELDS: readonly string[] = [
	'sip_port',
	'sip_tls_port',
	'sip_ipv6',
	'external_address',
	'local_networks'
];

export function networkValues(n: NetworkSettings | null): NetworkValues {
	return {
		sip_port: n?.sip_port ?? 5060,
		sip_tls_port: n?.sip_tls_port ?? 5061,
		rtp_port_start: n?.rtp_port_start ?? 10000,
		rtp_port_end: n?.rtp_port_end ?? 10999,
		sip_ipv6: n?.sip_ipv6 ?? 'off',
		external_address: n?.external_address ?? '',
		local_networks: [...(n?.local_networks ?? [])]
	};
}

/** The request for the changed fields only: a field left out keeps its saved value */
export function networkChange(v: NetworkValues, changed: readonly string[]): Partial<NetworkSettings> {
	const out: Partial<NetworkSettings> = {};
	const has = (f: string) => changed.includes(f);
	for (const f of ['sip_port', 'sip_tls_port', 'rtp_port_start', 'rtp_port_end'] as const)
		if (has(f)) out[f] = Math.round(Number(v[f]));
	if (has('sip_ipv6')) out.sip_ipv6 = v.sip_ipv6;
	if (has('external_address')) out.external_address = v.external_address.trim();
	if (has('local_networks')) out.local_networks = v.local_networks.map((e) => e.trim()).filter(Boolean);
	return out;
}

/** Whether a change of these fields needs a restart of Asterisk */
export function needsRestart(changed: readonly string[]): boolean {
	return changed.some((f) => RESTART_FIELDS.includes(f));
}

/** A SIP port: a whole number from 1024 to 65535; Asterisk runs without any
 * capability and cannot listen below 1024 (#218) */
export function portOk(value: unknown): boolean {
	const n = Number(value);
	return Number.isInteger(n) && n >= 1024 && n <= 65535;
}

/** A network in CIDR form, IPv4 or IPv6 */
export function cidrOk(entry: string): boolean {
	const s = entry.trim();
	const v4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/.exec(s);
	if (v4) return v4.slice(1, 5).every((p) => Number(p) <= 255) && Number(v4[5]) <= 32;
	const v6 = /^([0-9a-fA-F:]+)\/(\d{1,3})$/.exec(s);
	return !!v6 && (v6[1] ?? '').includes(':') && Number(v6[2]) <= 128;
}
