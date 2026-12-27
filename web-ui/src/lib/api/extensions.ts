/**
 * Core calling as the extension pages read it: /api/extensions,
 * /api/devices, /api/numbers and the DIDs of an extension (/api/dids).
 * The shapes are those of neopbx-server/openapi/openapi.json (Extension,
 * ExtensionPage, ExtensionList, ExtensionBulkCheck, Device, DevicePage,
 * DeviceSecret, DeviceRegistrations, NumberEntry, NumberPage, FreeNumbers,
 * NumberSpace, DID, DIDPage); docs/calling.md describes the model. The
 * server checks every permission and answers 404 for a record of a
 * department the permission does not reach.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { NamedLine } from './departments.ts';
import { DID, DIDPage } from './schedules.ts';
import { pageOf } from './users.ts';
import { RECORDING_TRANSCRIPTS, type RecordingTranscripts } from './speech.ts';

const Time = v.string();

export const OUTBOUND_CALLS = ['all', 'national', 'internal'] as const;
export type OutboundCalls = (typeof OUTBOUND_CALLS)[number];

/** Whether outside calls show the extension's number: its department's default, or its own (#1873) */
export const SHOW_NUMBER = ['department', 'always', 'never'] as const;
export type ShowNumber = (typeof SHOW_NUMBER)[number];
/** What a call the extension forwards to an outside number shows */
export const FORWARDED_CALLER = ['server', 'own', 'caller'] as const;
export type ForwardedCaller = (typeof FORWARDED_CALLER)[number];

export const Extension = v.object({
	id: v.string(),
	number: v.string(),
	department_id: v.string(),
	/** The linked account, null for none */
	account_id: v.nullable(v.string()),
	/** The linked account's name, '' for none */
	account_name: v.string(),
	name: v.string(),
	enabled: v.boolean(),
	/** E.164, '' for the trunk's main number */
	outbound_caller_id: v.string(),
	emergency_caller_id: v.string(),
	outbound_calls: v.picklist(OUTBOUND_CALLS),
	show_number: v.picklist(SHOW_NUMBER),
	forwarded_caller: v.picklist(FORWARDED_CALLER),
	/** 0 for the server's default */
	ring_seconds: v.number(),
	/** Left out of the lists people pick colleagues from */
	hide_in_phonebook: v.boolean(),
	recording_mail: v.boolean(),
	recording_transcripts: v.picklist(RECORDING_TRANSCRIPTS),
	voicemail_transcripts: v.picklist(RECORDING_TRANSCRIPTS),
	/** The prompt set it hears and its voicemail speaks with, '' for its department's */
	prompt_set_id: v.string(),
	devices: v.number(),
	created_at: Time,
	updated_at: Time,
	/** Only on one extension's answer: the lines a hidden call of it never uses, as their provider cannot hide a number */
	lines_that_cannot_hide: v.optional(v.array(NamedLine)),
	/** The lines where a forwarded call shows our number whatever the extension chose */
	lines_with_own_number: v.optional(v.array(NamedLine))
});
export type Extension = v.InferOutput<typeof Extension>;

export const ExtensionPage = pageOf(Extension);
export type ExtensionPage = v.InferOutput<typeof ExtensionPage>;
export const ExtensionList = v.object({ items: v.array(Extension) });

export const BulkVerdict = v.object({
	index: v.number(),
	number: v.string(),
	ok: v.boolean(),
	code: v.string(),
	error: v.string()
});
export type BulkVerdict = v.InferOutput<typeof BulkVerdict>;
export const ExtensionBulkCheck = v.object({ items: v.array(BulkVerdict), valid: v.number() });
export type ExtensionBulkCheck = v.InferOutput<typeof ExtensionBulkCheck>;

export const DEVICE_KINDS = ['desk_phone', 'web', 'app', 'adapter', 'sip'] as const;
export type DeviceKind = (typeof DEVICE_KINDS)[number];
export const TRANSPORTS = ['udp', 'tcp', 'tls', 'ws'] as const;
export type Transport = (typeof TRANSPORTS)[number];

const deviceEntries = {
	id: v.string(),
	extension_id: v.string(),
	department_id: v.string(),
	name: v.string(),
	kind: v.picklist(DEVICE_KINDS),
	transport: v.picklist(TRANSPORTS),
	/** The SIP user name and PJSIP endpoint, dev-<id> */
	sip_username: v.string(),
	emergency_caller_id: v.string(),
	enabled: v.boolean(),
	credential_expires_at: v.nullable(v.string()),
	/** web, desktop or mobile for a device a client of the person made; '' for one an admin made */
	client_kind: v.picklist(['', 'web', 'desktop', 'mobile']),
	/** When the device's client last asked for credentials or opened its socket */
	last_seen_at: v.nullable(v.string()),
	created_at: Time,
	updated_at: Time
};

export const Device = v.object(deviceEntries);
export type Device = v.InferOutput<typeof Device>;
export const DevicePage = pageOf(Device);

/** A device with its SIP password and where it registers; answered on creation, a new password and a reveal */
export const DeviceSecret = v.object({
	...deviceEntries,
	sip_password: v.string(),
	sip_server: v.string(),
	/** 0 for WebSocket, which goes through the console's address */
	sip_port: v.number()
});
export type DeviceSecret = v.InferOutput<typeof DeviceSecret>;

export const REGISTRATION_STATES = ['online', 'offline', 'unknown'] as const;
export type RegistrationState = (typeof REGISTRATION_STATES)[number];
export const DeviceRegistrations = v.object({
	asterisk: v.picklist(['off', 'connected', 'disconnected']),
	items: v.array(v.object({ device_id: v.string(), state: v.picklist(REGISTRATION_STATES) }))
});
export type DeviceRegistrations = v.InferOutput<typeof DeviceRegistrations>;

export const NumberEntry = v.object({
	number: v.string(),
	/** What owns it: extension now, more kinds later */
	kind: v.string(),
	owner_id: v.string(),
	department_id: v.string(),
	name: v.string(),
	created_at: Time
});
export type NumberEntry = v.InferOutput<typeof NumberEntry>;
export const NumberPage = pageOf(NumberEntry);
export type NumberPage = v.InferOutput<typeof NumberPage>;

export const FreeNumbers = v.object({ department_id: v.string(), numbers: v.array(v.string()) });

export const FreeRange = v.object({ start: v.string(), end: v.string(), count: v.number() });
export type FreeRange = v.InferOutput<typeof FreeRange>;
export const NumberSpace = v.object({
	department_id: v.string(),
	start: v.string(),
	end: v.string(),
	/** The department's own number range; false: the default space 100 to 999 */
	own_range: v.boolean(),
	taken: v.number(),
	free: v.number(),
	/** Emergency numbers inside the space */
	reserved: v.number(),
	/** The runs asked for (runs_limit from runs_offset) */
	ranges: v.array(FreeRange),
	/** How many runs of free numbers the space has */
	ranges_total: v.number()
});
export type NumberSpace = v.InferOutput<typeof NumberSpace>;

/* DIDs have one schema, the office hours members included (schedules.ts) */
export { DID, DIDPage, Destination } from './schedules.ts';

/* ── Extensions ── */

export interface ExtensionQuery {
	q?: string;
	department_id?: string;
	account_id?: string;
	enabled?: '' | 'true' | 'false';
	linked?: '' | 'true' | 'false';
	limit: number;
	offset: number;
}

export function listExtensions(query: ExtensionQuery, signal?: AbortSignal): Promise<ExtensionPage> {
	return api(wrapped(ExtensionPage), '/api/extensions', { query: { ...query }, signal });
}

/** Every extension that matches, page after page (the server caps a page at 500) */
export async function allExtensions(
	query: Omit<ExtensionQuery, 'limit' | 'offset'>,
	signal?: AbortSignal
): Promise<Extension[]> {
	const out: Extension[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await listExtensions({ ...query, limit: 500, offset }, signal);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

/** The account's extension, null when it has none */
export async function extensionOfAccount(accountId: string, signal?: AbortSignal): Promise<Extension | null> {
	const page = await listExtensions({ account_id: accountId, limit: 1, offset: 0 }, signal);
	return page.items[0] ?? null;
}

export function getExtension(id: string, signal?: AbortSignal): Promise<Extension> {
	return api(wrapped(Extension), `/api/extensions/${encodeURIComponent(id)}`, { signal });
}

export interface ExtensionFields {
	number?: string;
	department_id?: string;
	/** '' removes the link */
	account_id?: string;
	name?: string;
	enabled?: boolean;
	outbound_caller_id?: string;
	emergency_caller_id?: string;
	outbound_calls?: OutboundCalls;
	show_number?: ShowNumber;
	forwarded_caller?: ForwardedCaller;
	ring_seconds?: number;
	hide_in_phonebook?: boolean;
	recording_mail?: boolean;
	recording_transcripts?: RecordingTranscripts;
	voicemail_transcripts?: RecordingTranscripts;
	prompt_set_id?: string;
}

export type NewExtension = ExtensionFields & { number: string; name: string };

export function createExtension(body: NewExtension): Promise<Extension> {
	return api(wrapped(Extension), '/api/extensions', { method: 'POST', body });
}

/** With `version` (the copy's updated_at), a change on an older copy is refused with 412 changed_meanwhile */
export function updateExtension(id: string, body: ExtensionFields, version?: string): Promise<Extension> {
	return api(wrapped(Extension), `/api/extensions/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body,
		...(version ? { headers: { 'If-Match': `"${version}"` } } : {})
	});
}

export function deleteExtension(id: string): Promise<unknown> {
	return api(Ok, `/api/extensions/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** All or nothing: one refused item refuses the request */
export function createExtensions(items: NewExtension[]): Promise<Extension[]> {
	return api(wrapped(ExtensionList), '/api/extensions/bulk', { method: 'POST', body: { items } }).then(
		(l) => l.items
	);
}

/** What createExtensions would do with each item; makes nothing */
export function checkExtensions(items: NewExtension[]): Promise<ExtensionBulkCheck> {
	return api(wrapped(ExtensionBulkCheck), '/api/extensions/bulk/check', { method: 'POST', body: { items } });
}

/* ── Devices ── */

export function listDevices(extensionId: string, signal?: AbortSignal): Promise<Device[]> {
	return api(wrapped(DevicePage), '/api/devices', {
		query: { extension_id: extensionId, limit: 500, offset: 0 },
		signal
	}).then((p) => p.items);
}

export function deviceRegistrations(extensionId: string, signal?: AbortSignal): Promise<DeviceRegistrations> {
	return api(wrapped(DeviceRegistrations), '/api/devices/registrations', {
		query: { extension_id: extensionId },
		signal
	});
}

export interface DeviceFields {
	name?: string;
	transport?: Transport;
	emergency_caller_id?: string;
	enabled?: boolean;
}

export function createDevice(
	body: DeviceFields & { extension_id: string; name: string; kind: DeviceKind }
): Promise<DeviceSecret> {
	return api(wrapped(DeviceSecret), '/api/devices', { method: 'POST', body });
}

export function updateDevice(id: string, body: DeviceFields): Promise<Device> {
	return api(wrapped(Device), `/api/devices/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteDevice(id: string): Promise<unknown> {
	return api(Ok, `/api/devices/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** A new SIP password; the old one stops working within seconds */
export function newDevicePassword(id: string): Promise<DeviceSecret> {
	return api(wrapped(DeviceSecret), `/api/devices/${encodeURIComponent(id)}/password`, { method: 'POST' });
}

export const DevicePasswords = v.object({ items: v.array(DeviceSecret) });
export type DevicePasswords = v.InferOutput<typeof DevicePasswords>;

/**
 * New SIP passwords for every device of the extensions, except web callers
 * and apps on WebSocket; all or nothing. Each password is in the answer
 * this once.
 */
export function newDevicePasswords(extensionIds: string[]): Promise<DevicePasswords> {
	return api(wrapped(DevicePasswords), '/api/devices/passwords', {
		method: 'POST',
		body: { extension_ids: extensionIds }
	});
}

/** Needs a step-up within five minutes from a browser session */
export function revealDevicePassword(id: string): Promise<DeviceSecret> {
	return api(wrapped(DeviceSecret), `/api/devices/${encodeURIComponent(id)}/password/reveal`, {
		method: 'POST'
	});
}

/* ── The number space ── */

export interface NumberQuery {
	q?: string;
	kind?: string;
	department_id?: string;
	limit: number;
	offset: number;
}

export function listNumbers(query: NumberQuery, signal?: AbortSignal): Promise<NumberPage> {
	return api(wrapped(NumberPage), '/api/numbers', { query: { ...query }, signal });
}

export function freeNumbers(departmentId: string, count: number, signal?: AbortSignal): Promise<string[]> {
	return api(wrapped(FreeNumbers), '/api/numbers/free', {
		query: { department_id: departmentId, count },
		signal
	}).then((f) => f.numbers);
}

/** A page of a department's free runs: limit of them from offset on */
export function numberSpace(
	departmentId: string,
	limit = 100,
	offset = 0,
	signal?: AbortSignal
): Promise<NumberSpace> {
	return api(wrapped(NumberSpace), '/api/numbers/space', {
		query: { department_id: departmentId, runs_limit: limit, runs_offset: offset },
		signal
	});
}

/* ── DIDs ── */

/** The DIDs that lead to an extension */
export function didsOfExtension(extensionId: string, signal?: AbortSignal): Promise<DID[]> {
	return api(wrapped(DIDPage), '/api/dids', {
		query: { destination_kind: 'extension', destination_id: extensionId, limit: 500, offset: 0 },
		signal
	}).then((p) => p.items);
}

/** Every DID the person may see, for pickers */
export async function allDIDs(signal?: AbortSignal): Promise<DID[]> {
	const out: DID[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await api(wrapped(DIDPage), '/api/dids', { query: { limit: 500, offset }, signal });
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

/** Points a DID at an extension, or at nothing with null */
export function setDIDDestination(id: string, extensionId: string | null): Promise<DID> {
	return api(wrapped(DID), `/api/dids/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body: { destination: extensionId ? { kind: 'extension', id: extensionId } : null }
	});
}
