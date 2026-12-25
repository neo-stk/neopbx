/**
 * Desk phones and their provisioning: /api/phones (the phones, their URL,
 * the preview of their files, resync, reboot, redirect, the fetch log),
 * /api/provisioning (the catalogue of vendors and models, the settings,
 * the whole fetch log) and, for the add sheet's device picker,
 * /api/extensions and /api/devices. Shapes as in openapi.json (Phone,
 * PhoneProvisioning, PhoneConfig, PhoneFetch, PhoneVendor, PhoneModel,
 * ProvisioningSettings; Extension, Device and DeviceSecret come from
 * extensions.ts);
 * docs/provisioning.md describes the model.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { Device, DevicePage, DeviceSecret, Extension, ExtensionPage } from './extensions.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

const Ok = v.object({ success: v.literal(true) });

export const KEY_KINDS = [
	'line',
	'blf',
	'speed_dial',
	'dtmf',
	'intercom',
	'voicemail',
	'park',
	'none'
] as const;
export const CODECS = ['opus', 'g722', 'pcma', 'pcmu', 'g729'] as const;

export const PhoneKey = v.object({
	index: v.number(),
	kind: v.picklist(KEY_KINDS),
	value: v.optional(v.string()),
	label: v.optional(v.string()),
	line: v.optional(v.number())
});
export type PhoneKey = v.InferOutput<typeof PhoneKey>;

export const PhoneSettings = v.object({
	language: v.string(),
	time_zone: v.string(),
	country: v.string(),
	ntp_servers: v.array(v.string()),
	phonebook: v.nullable(
		v.object({ name: v.optional(v.string()), url: v.string(), refresh_seconds: v.optional(v.number()) })
	),
	firmware: v.nullable(v.object({ url: v.string(), version: v.optional(v.string()) })),
	syslog: v.nullable(
		v.object({
			host: v.string(),
			port: v.optional(v.number()),
			transport: v.optional(v.picklist(['', 'udp', 'tcp', 'tls'])),
			level: v.optional(v.number())
		})
	),
	vlan_id: v.number(),
	vlan_priority: v.number(),
	lldp: v.nullable(v.boolean()),
	paging: v.array(v.object({ address: v.string(), label: v.optional(v.string()) })),
	resync_minutes: v.nullable(v.number()),
	auto_answer: v.boolean(),
	voicemail_number: v.string(),
	// What an extension key does during a call; '' as the server's setting
	key_transfer: v.picklist(['', 'blind', 'attended'])
});
export type PhoneSettings = v.InferOutput<typeof PhoneSettings>;

const PhoneWarning = v.object({
	code: v.picklist([
		'no_tones',
		'no_codec',
		'server_unchecked',
		'authority_by_hand',
		'authority_missing',
		'authority_one_place',
		'certificate_name',
		'window_closed'
	]),
	message: v.string()
});
export type PhoneWarning = v.InferOutput<typeof PhoneWarning>;

export const Phone = v.object({
	id: v.string(),
	mac: v.string(),
	model: v.string(),
	vendor: v.string(),
	device_id: v.nullable(v.string()),
	department_id: v.nullable(v.string()),
	device_name: v.string(),
	extension_number: v.string(),
	extension_name: v.string(),
	handsets: v.array(
		v.object({
			slot: v.number(),
			device_id: v.string(),
			device_name: v.string(),
			extension_number: v.string(),
			extension_name: v.string(),
			ipui: v.optional(v.string())
		})
	),
	// Handset 1's IPUI on a base that takes handsets in by it (handset_ipui)
	ipui: v.optional(v.string()),
	keys: v.array(PhoneKey),
	settings: PhoneSettings,
	redirect: v.string(),
	window_until: v.nullable(v.string()),
	window_address: v.nullable(v.string()),
	certificate_bound: v.optional(v.boolean()),
	can_edit: v.boolean(),
	can_reset_certificate: v.boolean(),
	last_fetch: v.nullable(
		v.object({ at: v.string(), address: v.string(), user_agent: v.string(), firmware: v.string() })
	),
	redirect_error: v.nullable(v.string()),
	// On a handset change the base could not be told of: it takes the
	// change at its next fetch
	resync_error: v.optional(v.string()),
	firmware_needed: v.nullable(v.string()),
	// A DECT base only: since when it has not fetched its configuration of now
	config_waiting_since: v.nullable(v.string()),
	// Only getPhone's answer has them
	warnings: v.optional(v.array(PhoneWarning)),
	// Handsets that get a Snom base's settings: it holds no further set
	handsets_over_sets: v.optional(v.array(v.number())),
	created_at: v.string(),
	updated_at: v.string()
});
export type Phone = v.InferOutput<typeof Phone>;
export const PhonePage = pageOf(Phone);
export type PhonePage = v.InferOutput<typeof PhonePage>;

export const PhoneProvisioning = v.object({
	url: v.string(),
	mac_url: v.string(),
	window_until: v.nullable(v.string()),
	known_addresses: v.array(v.string()),
	admin_user: v.string(),
	admin_password: v.string(),
	redirect_error: v.nullable(v.string()),
	manual: v.object({
		sip_server: v.string(),
		sip_port: v.number(),
		transport: v.string(),
		user: v.string(),
		// The device whose password Show password asks for; "" while the
		// phone has none. No password comes with it (decision P91).
		device_id: v.string(),
		// A DECT base's handsets past the first (#1121)
		handsets: v.array(
			v.object({
				slot: v.number(),
				extension_number: v.string(),
				user: v.string(),
				device_id: v.string(),
				sip_port: v.number(),
				transport: v.string()
			})
		)
	})
});
export type PhoneProvisioning = v.InferOutput<typeof PhoneProvisioning>;

export const PhoneConfig = v.object({
	files: v.array(v.object({ name: v.string(), content: v.string(), warnings: v.array(v.string()) }))
});
export type PhoneConfig = v.InferOutput<typeof PhoneConfig>;

export const FETCH_REASONS = [
	'config',
	'bootstrap',
	'placeholder',
	'address_locked',
	'rate_limited',
	'unknown_phone',
	'wrong_token',
	'unknown_file',
	'user_agent_mismatch',
	'mac_mismatch',
	'certificate_invalid',
	'certificate_required',
	'needs_https',
	'first_contact',
	'not_ready',
	'identity_changed',
	'window_closed',
	'untrusted_proxy',
	'tls_refused',
	'authority',
	'phonebook',
	'error'
] as const;
export type FetchReason = (typeof FETCH_REASONS)[number];

/** What the device certificate of a request was; unknown, authority_expired and expired count as none */
export const FETCH_CERTIFICATES = [
	'verified',
	'none',
	'unknown',
	'authority_expired',
	'expired',
	'invalid'
] as const;

export const PhoneFetch = v.object({
	id: v.string(),
	at: v.string(),
	phone_id: v.nullable(v.string()),
	department_id: v.nullable(v.string()),
	mac: v.string(),
	address: v.string(),
	user_agent: v.string(),
	file: v.string(),
	status: v.number(),
	result: v.picklist(['served', 'refused']),
	reason: v.picklist(FETCH_REASONS),
	secure: v.boolean(),
	certificate: v.picklist(FETCH_CERTIFICATES),
	// The phone identified itself differently from its last fetch (P98)
	identity_changed: v.boolean()
});
export type PhoneFetch = v.InferOutput<typeof PhoneFetch>;
export const PhoneFetchPage = pageOf(PhoneFetch);
export type PhoneFetchPage = v.InferOutput<typeof PhoneFetchPage>;

export const PhoneVendor = v.object({
	id: v.string(),
	name: v.string(),
	client_certificate: v.boolean(),
	redirect: v.string(),
	pnp: v.boolean(),
	unconfirmed: v.array(v.string()),
	models: v.number(),
	sources: v.array(v.object({ title: v.string(), version: v.string(), url: v.string() }))
});
export type PhoneVendor = v.InferOutput<typeof PhoneVendor>;
export const PhoneVendorPage = pageOf(PhoneVendor);

export const PhoneModel = v.object({
	id: v.string(),
	vendor: v.string(),
	name: v.string(),
	family: v.string(),
	lines: v.number(),
	line_keys: v.number(),
	expansion: v.nullable(
		v.object({ name: v.string(), modules: v.number(), keys: v.number(), first_index: v.number() })
	),
	key_capacity: v.number(),
	codecs: v.array(v.picklist(CODECS)),
	tls_versions: v.array(v.string()),
	srtp: v.boolean(),
	files: v.array(v.string()),
	firmware: v.string(),
	tested_firmware: v.string(),
	min_firmware: v.nullable(v.string()),
	dect_handsets: v.number(),
	// A DECT base with one transport and encryption for all its handsets
	shared_sip_settings: v.optional(v.boolean()),
	// A DECT base that takes its handsets in by their IPUI
	handset_ipui: v.optional(v.boolean()),
	// The phone's own settings NeoPBX writes into the model's files
	settings: v.array(v.picklist(['phonebook', 'firmware', 'syslog', 'vlan', 'lldp', 'paging', 'key_transfer']))
});
export type PhoneModel = v.InferOutput<typeof PhoneModel>;
export const PhoneModelPage = pageOf(PhoneModel);

export const ProvisioningSettings = v.object({
	base_url: v.string(),
	sip_host: v.string(),
	transport: v.picklist(['udp', 'tcp', 'tls']),
	tls_min_version: v.picklist(['1.2', '1.3']),
	register_seconds: v.number(),
	country: v.string(),
	first_contact: v.picklist(['window', 'open']),
	window_seconds: v.number(),
	client_certificates: v.picklist(['verify', 'require']),
	resync_minutes: v.number(),
	pnp: v.boolean(),
	pnp_interface: v.string(),
	/** What the SIP PnP listener does; blocked: another program holds its port */
	pnp_state: v.picklist(['off', 'starting', 'listening', 'blocked']),
	key_transfer: v.picklist(['', 'blind', 'attended']),
	syslog_outside: v.boolean(),
	/** Phones that can load a phonebook load the server's */
	phonebook: v.boolean(),
	/** Hosts phones load firmware from, besides this server and their maker */
	firmware_hosts: v.array(v.string()),
	mac_url: v.nullable(v.string()),
	default_base_url: v.string(),
	yealink_rps: v.object({ configured: v.boolean(), base_url: v.string(), access_key_id: v.string() }),
	untrusted_proxy_seen_at: v.nullable(v.string())
});
export type ProvisioningSettings = v.InferOutput<typeof ProvisioningSettings>;

// The device picker reads extensions and devices with the shapes of the
// extension pages
export { Device, DeviceSecret, Extension };

const enc = encodeURIComponent;

export interface PhoneQuery {
	vendor?: string;
	search?: string;
	limit: number;
	offset: number;
}

export function listPhones(query: PhoneQuery, signal?: AbortSignal): Promise<PhonePage> {
	return api(wrapped(PhonePage), '/api/phones', { query: { ...query }, signal });
}

/* ── Every desk phone, set up automatically or by hand: /api/desk-phones ── */

export const DESK_SETUPS = ['automatic', 'manual'] as const;
export type DeskSetup = (typeof DESK_SETUPS)[number];

export const DeskPhone = v.object({
	setup: v.picklist(DESK_SETUPS),
	/** The provisioned phone; null for one set up by hand */
	phone_id: v.nullable(v.string()),
	/** Null only for a provisioned phone without a device */
	device_id: v.nullable(v.string()),
	device_name: v.string(),
	model: v.string(),
	vendor: v.string(),
	mac: v.string(),
	extension_number: v.string(),
	extension_name: v.string(),
	department_id: v.nullable(v.string()),
	registration: v.picklist(['online', 'offline', 'unknown']),
	login_change_pending: v.optional(v.boolean()),
	/** What an admin should change for the phone to sound right (#1285) */
	warnings: v.optional(v.array(PhoneWarning)),
	last_fetch_at: v.nullable(v.string())
});
export type DeskPhone = v.InferOutput<typeof DeskPhone>;
export const DeskPhonePage = pageOf(DeskPhone);
export type DeskPhonePage = v.InferOutput<typeof DeskPhonePage>;

export interface DeskPhoneQuery extends PhoneQuery {
	setup?: DeskSetup;
}

export function listDeskPhones(query: DeskPhoneQuery, signal?: AbortSignal): Promise<DeskPhonePage> {
	return api(wrapped(DeskPhonePage), '/api/desk-phones', { query: { ...query }, signal });
}

/** What to type into a phone set up by hand, without the password */
export const DeviceSIP = v.object({
	device_id: v.string(),
	name: v.string(),
	kind: v.string(),
	sip_server: v.string(),
	sip_port: v.number(),
	transport: v.string(),
	sip_username: v.string(),
	/** The provisioned phone that uses the device, null for none */
	phone_id: v.nullable(v.string()),
	extension_id: v.string(),
	extension_number: v.string(),
	extension_name: v.string(),
	/** Whether the device is registered now, as in the desk phone list */
	registration: v.picklist(['online', 'offline', 'unknown'])
});
export type DeviceSIP = v.InferOutput<typeof DeviceSIP>;

export function getDeviceSIP(id: string, signal?: AbortSignal): Promise<DeviceSIP> {
	return api(wrapped(DeviceSIP), `/api/devices/${enc(id)}/sip`, { signal });
}

export function getPhone(id: string, signal?: AbortSignal): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}`, { signal });
}

export interface PhoneInput {
	mac?: string;
	model?: string;
	device_id?: string;
	/** On create only: a new desk phone device on this extension, made with the phone (#469) */
	new_device?: { extension_id: string; name?: string };
	keys?: PhoneKey[];
	settings?: Partial<PhoneSettings>;
}

export function createPhone(input: PhoneInput): Promise<Phone> {
	return api(wrapped(Phone), '/api/phones', { method: 'POST', body: input });
}

function ifMatch(version: string) {
	return { 'If-Match': `"${version}"` };
}

/**
 * Changes a phone. With `version`, the updated_at of the copy the change was
 * made on, the server refuses it with 412 changed_meanwhile when the phone
 * changed since (#1383).
 */
export function updatePhone(id: string, input: PhoneInput, version: string): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}`, {
		method: 'PATCH',
		body: input,
		headers: ifMatch(version)
	});
}

export function deletePhone(id: string, version: string, keepRedirect = false): Promise<unknown> {
	return api(Ok, `/api/phones/${enc(id)}`, {
		method: 'DELETE',
		headers: ifMatch(version),
		query: keepRedirect ? { keep_redirect: 'true' } : undefined
	});
}

/** The phone's URL and secrets: a browser session needs a step-up; reading it is audited */
export function getProvisioning(id: string): Promise<PhoneProvisioning> {
	return api(wrapped(PhoneProvisioning), `/api/phones/${enc(id)}/provisioning`);
}

export function rotateURL(id: string): Promise<PhoneProvisioning> {
	return api(wrapped(PhoneProvisioning), `/api/phones/${enc(id)}/provisioning/rotate`, { method: 'POST' });
}

export function resetPhoneCertificate(phone: Phone): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(phone.id)}/provisioning/reset-certificate`, {
		method: 'POST',
		headers: ifMatch(phone.updated_at)
	});
}

export function openWindow(id: string): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}/provisioning/window`, { method: 'POST' });
}

export function getConfig(id: string, signal?: AbortSignal): Promise<PhoneConfig> {
	return api(wrapped(PhoneConfig), `/api/phones/${enc(id)}/config`, { signal });
}

export function resyncPhone(id: string, reboot: boolean): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}/${reboot ? 'reboot' : 'resync'}`, { method: 'POST' });
}

/**
 * Gives handset `slot` of a DECT base an extension: an existing device of
 * the base's department, or a new desk phone device on an extension. Its
 * SIP password goes into the base's files, so a browser session steps up.
 * `version` as for updatePhone. On a base that takes handsets in by it,
 * `ipui` binds the handset; alone it keeps the device, also for handset 1.
 */
export function setHandset(
	id: string,
	slot: number,
	input: { device_id?: string; new_device?: { extension_id: string; name?: string }; ipui?: string },
	version: string
): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}/handsets/${slot}`, {
		method: 'PUT',
		body: input,
		headers: ifMatch(version)
	});
}

export function removeHandset(id: string, slot: number, version: string): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}/handsets/${slot}`, {
		method: 'DELETE',
		headers: ifMatch(version)
	});
}

export function setRedirect(id: string, on: boolean): Promise<Phone> {
	return api(wrapped(Phone), `/api/phones/${enc(id)}/redirect`, { method: on ? 'POST' : 'DELETE' });
}

export function phoneFetches(
	id: string,
	limit: number,
	offset: number,
	signal?: AbortSignal
): Promise<PhoneFetchPage> {
	return api(wrapped(PhoneFetchPage), `/api/phones/${enc(id)}/fetches`, { query: { limit, offset }, signal });
}

export function allFetches(limit: number, offset: number, signal?: AbortSignal): Promise<PhoneFetchPage> {
	return api(wrapped(PhoneFetchPage), '/api/provisioning/fetches', { query: { limit, offset }, signal });
}

/** A phone that asked for its address over SIP PnP, as it describes itself */
export const DiscoveredPhone = v.object({
	mac: v.string(),
	vendor: v.string(),
	model: v.string(),
	firmware: v.string(),
	address: v.string(),
	at: v.string(),
	/** The catalogue's model it says it is, null for none NeoPBX knows */
	model_id: v.nullable(v.string()),
	/** The phone NeoPBX has with this MAC address */
	phone_id: v.nullable(v.string())
});
export type DiscoveredPhone = v.InferOutput<typeof DiscoveredPhone>;
export const DiscoveredPhonePage = pageOf(DiscoveredPhone);
export type DiscoveredPhonePage = v.InferOutput<typeof DiscoveredPhonePage>;

export function listDiscovered(
	limit: number,
	offset: number,
	signal?: AbortSignal
): Promise<DiscoveredPhonePage> {
	return api(wrapped(DiscoveredPhonePage), '/api/provisioning/discovered', {
		query: { limit, offset },
		signal
	});
}

export async function listVendors(signal?: AbortSignal): Promise<PhoneVendor[]> {
	return (await api(wrapped(PhoneVendorPage), '/api/provisioning/vendors', { query: { limit: 200 }, signal }))
		.items;
}

/** Every model of the catalogue (the server caps a page at 200) */
export async function listModels(signal?: AbortSignal): Promise<PhoneModel[]> {
	const out: PhoneModel[] = [];
	// The route answers up to 1000 models a page: the whole catalogue at once
	for (let offset = 0; ; offset += 1000) {
		const page = await api(wrapped(PhoneModelPage), '/api/provisioning/models', {
			query: { limit: 1000, offset },
			signal
		});
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export function getSettings(signal?: AbortSignal): Promise<ProvisioningSettings> {
	return api(wrapped(ProvisioningSettings), '/api/provisioning/settings', { signal });
}

export interface SettingsInput {
	base_url?: string;
	sip_host?: string;
	transport?: ProvisioningSettings['transport'];
	tls_min_version?: ProvisioningSettings['tls_min_version'];
	register_seconds?: number;
	country?: string;
	first_contact?: ProvisioningSettings['first_contact'];
	window_seconds?: number;
	client_certificates?: ProvisioningSettings['client_certificates'];
	resync_minutes?: number;
	pnp?: boolean;
	pnp_interface?: string;
	key_transfer?: ProvisioningSettings['key_transfer'];
	syslog_outside?: boolean;
	phonebook?: boolean;
	firmware_hosts?: string[];
	yealink_rps?: { base_url?: string; access_key_id?: string; access_key_secret?: string };
}

export function saveSettings(input: SettingsInput): Promise<ProvisioningSettings> {
	return api(wrapped(ProvisioningSettings), '/api/provisioning/settings', { method: 'PATCH', body: input });
}

/** Every extension the person may see, for the device picker */
export function listExtensions(signal?: AbortSignal): Promise<Extension[]> {
	return allItems((limit, offset) =>
		api(wrapped(ExtensionPage), '/api/extensions', { query: { limit, offset }, signal })
	);
}

export async function listDevices(extensionId: string, signal?: AbortSignal): Promise<Device[]> {
	return (
		await api(wrapped(DevicePage), '/api/devices', {
			query: { extension_id: extensionId, limit: 500 },
			signal
		})
	).items;
}

export function getDevice(id: string, signal?: AbortSignal): Promise<Device> {
	return api(wrapped(Device), `/api/devices/${enc(id)}`, { signal });
}
