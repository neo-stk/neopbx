/**
 * Remote sites and their gateways (docs/sbc.md). Shapes as in openapi.json
 * (Site, SitePage, SiteSettings, SiteCode, SiteStatus, SiteRefusal,
 * SiteEmergencyLine, SiteLineStatus, SiteLineTest,
 * SiteDevicePage, SitePhonePage, SiteDiscoveredPage).
 *
 *   GET    /api/sites                      the list
 *   POST   /api/sites                      a new site
 *   GET    /api/sites/countries            the countries a site can take
 *   GET    /api/sites/{id}, PATCH, DELETE
 *   POST   /api/sites/{id}/code            a one-time pairing code (step-up in the browser)
 *   POST   /api/sites/{id}/unpair          forget the gateway
 *   PUT    /api/sites/{id}/emergency-line, DELETE  the site's own emergency line (step-up)
 *   POST   /api/sites/{id}/emergency-line/test     a test call over it (step-up)
 *   GET    /api/sites/{id}/status          the tunnel's state
 *   GET    /api/sites/{id}/devices, PUT    the devices that may come through
 *   GET    /api/sites/{id}/phones          the phones seen there
 *   GET    /api/sites/{id}/discovered      the phones found by plug and play
 *   GET    /api/devices                    every device, for the chooser
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { DevicePage, type Device } from './extensions.ts';
import { pageOf } from './users.ts';

export const SITE_STATES = ['connected', 'disconnected', 'not_paired', 'off'] as const;
export type SiteState = (typeof SITE_STATES)[number];
export const LOG_LEVELS = ['', 'error', 'info', 'debug'] as const;
export const REFUSAL_REASONS = [
	'device_not_of_site',
	'no_device',
	'auth_user_mismatch',
	'device_disabled',
	'malformed'
] as const;
export type RefusalReason = (typeof REFUSAL_REASONS)[number];

export const SiteSettings = v.object({
	sip_port: v.number(),
	media_ports: v.string(),
	provisioning_port: v.number(),
	provisioning_http_port: v.number(),
	pnp: v.boolean(),
	log_level: v.picklist(LOG_LEVELS)
});
export type SiteSettings = v.InferOutput<typeof SiteSettings>;

export const LINE_STATES = ['ok', 'silent', 'refused', 'unknown', 'outdated_gateway'] as const;
export type LineState = (typeof LINE_STATES)[number];

/** A line of the site's own for emergency calls while its gateway can't reach the server */
export const SiteEmergencyLine = v.object({
	address: v.string(),
	port: v.number(),
	user: v.string(),
	has_password: v.boolean(),
	/** How many calls the line takes at once */
	calls: v.number()
});
export type SiteEmergencyLine = v.InferOutput<typeof SiteEmergencyLine>;

export const SiteLineTest = v.object({
	number: v.string(),
	at: v.string(),
	/** '' while the call runs */
	outcome: v.picklist(['', 'answered', 'failed']),
	reason: v.string(),
	status: v.number()
});
export type SiteLineTest = v.InferOutput<typeof SiteLineTest>;

export const SiteLineStatus = v.object({
	state: v.picklist(LINE_STATES),
	status: v.number(),
	checked_at: v.nullable(v.string()),
	test: v.nullable(SiteLineTest)
});
export type SiteLineStatus = v.InferOutput<typeof SiteLineStatus>;

const TRANSPORT = v.picklist(['', 'quic', 'websocket']);

export const Site = v.object({
	id: v.string(),
	name: v.string(),
	department_id: v.nullable(v.string()),
	/** The site's own country for emergency numbers and tones; '' for the server's */
	country: v.string(),
	/** What an emergency call from a phone at the site shows (E.164), before the department's; '' for none */
	emergency_caller_id: v.string(),
	enabled: v.boolean(),
	settings: SiteSettings,
	paired: v.boolean(),
	gateway_host: v.string(),
	gateway_version: v.string(),
	gateway_arch: v.string(),
	/** Where phones at the site connect to; '' until the gateway connected */
	gateway_lan_address: v.string(),
	paired_at: v.nullable(v.string()),
	last_seen_at: v.nullable(v.string()),
	last_address: v.string(),
	code_expires_at: v.nullable(v.string()),
	device_count: v.number(),
	phone_count: v.number(),
	state: v.picklist(SITE_STATES),
	transport: TRANSPORT,
	connected_since: v.nullable(v.string()),
	created_at: v.string(),
	updated_at: v.string(),
	emergency_line: v.nullable(SiteEmergencyLine)
});
export type Site = v.InferOutput<typeof Site>;
export const SitePage = pageOf(Site);

export const SiteCode = v.object({
	site_id: v.string(),
	code: v.string(),
	expires_at: v.string(),
	server: v.string(),
	pin: v.string(),
	pair_command: v.string(),
	install_command: v.string()
});
export type SiteCode = v.InferOutput<typeof SiteCode>;

export const SiteRefusal = v.object({
	at: v.string(),
	address: v.string(),
	user: v.string(),
	reason: v.picklist(REFUSAL_REASONS)
});

/** Why the UDP port of the sites' tunnel is not open (#3587) */
export const SitesPortProblem = v.object({
	port: v.number(),
	code: v.picklist(['taken', 'refused']),
	/** The program that has it, or its user; '' when the system does not say */
	by: v.string()
});
export type SitesPortProblem = v.InferOutput<typeof SitesPortProblem>;

export const SiteStatus = v.object({
	site_id: v.string(),
	state: v.picklist(SITE_STATES),
	connected: v.boolean(),
	transport: TRANSPORT,
	connected_since: v.nullable(v.string()),
	remote_address: v.string(),
	rtt_ms: v.number(),
	phones: v.number(),
	media_sessions: v.number(),
	packets_in: v.number(),
	packets_out: v.number(),
	bytes_in: v.number(),
	bytes_out: v.number(),
	refusals: v.number(),
	last_refusal: v.nullable(SiteRefusal),
	emergency_line: v.nullable(SiteLineStatus),
	port_problem: v.nullable(SitesPortProblem)
});
export type SiteStatus = v.InferOutput<typeof SiteStatus>;

export const SiteDevice = v.object({
	device_id: v.string(),
	name: v.string(),
	kind: v.picklist(['desk_phone', 'web', 'app', 'adapter', 'sip']),
	extension_id: v.string(),
	extension_number: v.string(),
	extension_name: v.string(),
	department_id: v.string(),
	enabled: v.boolean()
});
export type SiteDevice = v.InferOutput<typeof SiteDevice>;
export const SiteDevicePage = pageOf(SiteDevice);

export const SitePhone = v.object({
	device_id: v.string(),
	name: v.string(),
	extension_number: v.string(),
	lan_address: v.string(),
	user_agent: v.string(),
	last_seen_at: v.string()
});
export type SitePhone = v.InferOutput<typeof SitePhone>;
export const SitePhonePage = pageOf(SitePhone);

export const SiteDiscovered = v.object({
	mac: v.string(),
	vendor: v.string(),
	model: v.string(),
	firmware: v.string(),
	lan_address: v.string(),
	last_seen_at: v.string()
});
export type SiteDiscovered = v.InferOutput<typeof SiteDiscovered>;
export const SiteDiscoveredPage = pageOf(SiteDiscovered);

/** What a create or an update may send */
export interface SiteFields {
	name?: string;
	/** '' for every department */
	department_id?: string;
	/** '' for the server's */
	country?: string;
	/** E.164; '' for none */
	emergency_caller_id?: string;
	enabled?: boolean;
	settings?: SiteSettings;
}

const enc = encodeURIComponent;

export async function listSites(signal?: AbortSignal): Promise<Site[]> {
	return (await api(wrapped(SitePage), '/api/sites', { query: { limit: 1000 }, signal })).items;
}

export function getSite(id: string, signal?: AbortSignal): Promise<Site> {
	return api(wrapped(Site), `/api/sites/${enc(id)}`, { signal });
}

export function createSite(fields: SiteFields): Promise<Site> {
	return api(wrapped(Site), '/api/sites', { method: 'POST', body: fields });
}

export function updateSite(id: string, fields: SiteFields): Promise<Site> {
	return api(wrapped(Site), `/api/sites/${enc(id)}`, { method: 'PATCH', body: fields });
}

export async function deleteSite(id: string): Promise<void> {
	await api(Ok, `/api/sites/${enc(id)}`, { method: 'DELETE' });
}

export function makeSiteCode(id: string): Promise<SiteCode> {
	return api(wrapped(SiteCode), `/api/sites/${enc(id)}/code`, { method: 'POST' });
}

export function unpairSite(id: string): Promise<Site> {
	return api(wrapped(Site), `/api/sites/${enc(id)}/unpair`, { method: 'POST' });
}

/** What a save of a site's own emergency line sends; without a password the saved one stays */
export interface SiteLineFields {
	address: string;
	port: number;
	user: string;
	password?: string;
	calls: number;
}

export function setSiteLine(id: string, fields: SiteLineFields): Promise<Site> {
	return api(wrapped(Site), `/api/sites/${enc(id)}/emergency-line`, { method: 'PUT', body: fields });
}

export function removeSiteLine(id: string): Promise<Site> {
	return api(wrapped(Site), `/api/sites/${enc(id)}/emergency-line`, { method: 'DELETE' });
}

export function testSiteLine(id: string, number: string): Promise<SiteLineStatus> {
	return api(wrapped(SiteLineStatus), `/api/sites/${enc(id)}/emergency-line/test`, {
		method: 'POST',
		body: { number }
	});
}

export function getSiteStatus(id: string, signal?: AbortSignal): Promise<SiteStatus> {
	return api(wrapped(SiteStatus), `/api/sites/${enc(id)}/status`, { signal });
}

export async function listSiteDevices(id: string, signal?: AbortSignal): Promise<SiteDevice[]> {
	return (
		await api(wrapped(SiteDevicePage), `/api/sites/${enc(id)}/devices`, { query: { limit: 1000 }, signal })
	).items;
}

export async function setSiteDevices(id: string, deviceIds: string[]): Promise<SiteDevice[]> {
	return (
		await api(wrapped(SiteDevicePage), `/api/sites/${enc(id)}/devices`, {
			method: 'PUT',
			body: { device_ids: deviceIds }
		})
	).items;
}

export async function listSitePhones(id: string, signal?: AbortSignal): Promise<SitePhone[]> {
	return (
		await api(wrapped(SitePhonePage), `/api/sites/${enc(id)}/phones`, { query: { limit: 1000 }, signal })
	).items;
}

export async function listSiteDiscovered(id: string, signal?: AbortSignal): Promise<SiteDiscovered[]> {
	return (
		await api(wrapped(SiteDiscoveredPage), `/api/sites/${enc(id)}/discovered`, {
			query: { limit: 1000 },
			signal
		})
	).items;
}

/** Every device the account may see, page after page, for the chooser of a site's devices */
export async function allDevices(signal?: AbortSignal): Promise<Device[]> {
	const out: Device[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await api(wrapped(DevicePage), '/api/devices', { query: { limit: 500, offset }, signal });
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export const SiteCountries = v.object({
	server_country: v.string(),
	server_emergency_numbers: v.array(v.string()),
	items: v.array(v.object({ country: v.string(), emergency_numbers: v.array(v.string()) }))
});
export type SiteCountries = v.InferOutput<typeof SiteCountries>;

export function siteCountries(signal?: AbortSignal): Promise<SiteCountries> {
	return api(wrapped(SiteCountries), '/api/sites/countries', { signal });
}
