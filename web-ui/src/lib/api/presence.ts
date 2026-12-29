/**
 * BLF and presence: /api/presence (what extensions are doing),
 * /api/devices/{id}/keys (a device's programmable keys and the extensions
 * they may show), /api/me/favourites (one's own favourite colleagues) and /api/departments/{id}/presence (who may pick up a
 * department's calls and who else sees its presence). Shapes as in
 * openapi.json (PresenceEntry, DeviceKeys, DeviceKey, KeyTargetPage,
 * Favourites, PresenceRules); docs/presence.md describes the model.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const KEY_KINDS = [
	'blf',
	'bridge',
	'speed_dial',
	'line',
	'intercom',
	'park',
	'queue_login',
	'status',
	'voicemail',
	'dtmf',
	'none'
] as const;
export type KeyKind = (typeof KEY_KINDS)[number];

export const DeviceKey = v.object({
	/** From 1: the phone's own keys, then its expansion modules */
	position: v.number(),
	kind: v.picklist(KEY_KINDS),
	label: v.string(),
	/** The target of blf and intercom keys; null when it was deleted */
	extension_id: v.nullable(v.string()),
	number: v.string(),
	name: v.string(),
	value: v.string(),
	line: v.number()
});
export type DeviceKey = v.InferOutput<typeof DeviceKey>;

export const DeviceKeys = v.object({
	device_id: v.string(),
	device_name: v.string(),
	device_kind: v.string(),
	extension_id: v.string(),
	extension_number: v.string(),
	extension_name: v.string(),
	/** The person may change the keys: their own device, or device.edit */
	can_edit: v.boolean(),
	max_keys: v.number(),
	/** Names this list, for setDeviceKeys */
	revision: v.string(),
	keys: v.array(DeviceKey)
});
export type DeviceKeys = v.InferOutput<typeof DeviceKeys>;

export const KeyTarget = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string()
});
export type KeyTarget = v.InferOutput<typeof KeyTarget>;
export const KeyTargetPage = pageOf(KeyTarget);

/** A key as PUT /api/devices/{id}/keys takes it; the order sets the positions */
export interface KeyInput {
	kind: KeyKind;
	label: string;
	extension_id: string | null;
	value: string;
	line: number;
}

export const PICKUP_RULES = ['department', 'permission'] as const;

export const PresenceRules = v.object({
	department_id: v.string(),
	pickup: v.picklist(PICKUP_RULES),
	shared_with: v.array(v.string())
});
export type PresenceRules = v.InferOutput<typeof PresenceRules>;

export const LINE_STATES = ['offline', 'idle', 'ringing', 'calling', 'in_call', 'on_hold'] as const;

export const PresenceEntry = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	department_name: v.string(),
	/** Further numbers of the extension the reader may see: its own outside numbers, the mobile number, the phonebook's */
	numbers: v.array(
		v.object({ kind: v.picklist(['did', 'work', 'mobile', 'home', 'fax', 'other']), number: v.string() })
	),
	status: v.string(),
	status_message: v.string(),
	line: v.picklist(LINE_STATES),
	ringing: v.boolean(),
	devices_online: v.number(),
	changed_at: v.string()
});
export type PresenceEntry = v.InferOutput<typeof PresenceEntry>;
export const PresenceEntryPage = pageOf(PresenceEntry);

const enc = encodeURIComponent;

export function getDeviceKeys(deviceId: string, signal?: AbortSignal): Promise<DeviceKeys> {
	return api(wrapped(DeviceKeys), `/api/devices/${enc(deviceId)}/keys`, { signal });
}

/** The body is the whole list: one made on an older list than `revision` names is refused with 412 changed_meanwhile */
export function setDeviceKeys(deviceId: string, keys: KeyInput[], revision: string): Promise<DeviceKeys> {
	return api(wrapped(DeviceKeys), `/api/devices/${enc(deviceId)}/keys`, {
		method: 'PUT',
		body: { keys },
		headers: { 'If-Match': `"${revision}"` }
	});
}

/** One favourite colleague of the signed-in account, in order */
export const Favourite = v.object({
	position: v.number(),
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	label: v.string()
});
export type Favourite = v.InferOutput<typeof Favourite>;

export const Favourites = v.object({ max: v.number(), items: v.array(Favourite) });
export type Favourites = v.InferOutput<typeof Favourites>;

export type FavouriteInput = { extension_id: string; label: string };

/** The account's favourites: they belong to the person, not to a browser, and need no web device */
export function getMyFavourites(signal?: AbortSignal): Promise<Favourites> {
	return api(wrapped(Favourites), '/api/me/favourites', { signal });
}

/** Replaces the account's favourites; the server keeps the web devices' keys in step */
export function setMyFavourites(items: FavouriteInput[]): Promise<Favourites> {
	return api(wrapped(Favourites), '/api/me/favourites', { method: 'PUT', body: { items } });
}

/** Every extension a key of the device may show (the server caps a page at 500) */
export async function allKeyTargets(deviceId: string, signal?: AbortSignal): Promise<KeyTarget[]> {
	const out: KeyTarget[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await api(wrapped(KeyTargetPage), `/api/devices/${enc(deviceId)}/keys/targets`, {
			query: { limit: 500, offset },
			signal
		});
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export function getPresenceRules(departmentId: string, signal?: AbortSignal): Promise<PresenceRules> {
	return api(wrapped(PresenceRules), `/api/departments/${enc(departmentId)}/presence`, { signal });
}

export function updatePresenceRules(
	departmentId: string,
	body: { pickup?: string; shared_with?: string[] }
): Promise<PresenceRules> {
	return api(wrapped(PresenceRules), `/api/departments/${enc(departmentId)}/presence`, {
		method: 'PATCH',
		body
	});
}

export function listPresence(
	query: { limit: number; offset: number; search?: string; department_id?: string },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof PresenceEntryPage>> {
	return api(wrapped(PresenceEntryPage), '/api/presence', { query: { ...query }, signal });
}
