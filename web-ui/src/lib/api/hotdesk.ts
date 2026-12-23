/**
 * Hot desking: /api/hotdesk/devices (shared desk phones and who is logged
 * in), logging in and out, /api/hotdesk/settings (the dial code) and
 * /api/extensions/{id}/hotdesk (who may log in, and the PIN). Also the
 * small lists the pages pick extensions and devices from. Shapes as in
 * openapi.json (HotDeskDevice, HotDeskDevicePage, HotDeskSettings,
 * HotDeskUser, Extension, Device); docs/hot-desking.md describes the
 * feature.
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const HotDeskDevice = v.object({
	device_id: v.string(),
	name: v.string(),
	home_extension_id: v.string(),
	home_extension: v.string(),
	department_id: v.string(),
	logout_time: v.string(),
	idle_calls: v.picklist(['emergency', 'all']),
	extension_id: v.nullable(v.string()),
	extension: v.string(),
	extension_name: v.string(),
	logged_in_at: v.nullable(v.string()),
	created_at: v.string(),
	updated_at: v.string()
});
export type HotDeskDevice = v.InferOutput<typeof HotDeskDevice>;
/** What a shared phone calls while nobody is logged in */
export type IdleCalls = HotDeskDevice['idle_calls'];
export const HotDeskDevicePage = pageOf(HotDeskDevice);
export type HotDeskDevicePage = v.InferOutput<typeof HotDeskDevicePage>;

export const HotDeskSettings = v.object({ dial_code: v.string() });
export type HotDeskSettings = v.InferOutput<typeof HotDeskSettings>;

export const HotDeskUser = v.object({
	extension_id: v.string(),
	allowed: v.boolean(),
	has_pin: v.boolean(),
	locked_until: v.nullable(v.string())
});
export type HotDeskUser = v.InferOutput<typeof HotDeskUser>;

/** An extension as the pickers of these pages need it (openapi.json Extension, looser) */
export const ExtensionChoice = v.looseObject({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	account_name: v.string()
});
export type ExtensionChoice = v.InferOutput<typeof ExtensionChoice>;

/** A device as the share dialog needs it (openapi.json Device, looser) */
export const DeviceChoice = v.looseObject({
	id: v.string(),
	name: v.string(),
	kind: v.string(),
	extension_id: v.string()
});
export type DeviceChoice = v.InferOutput<typeof DeviceChoice>;

const device = (id: string) => `/api/hotdesk/devices/${encodeURIComponent(id)}`;

export function listDesks(
	query: { limit?: number; offset?: number } = {},
	signal?: AbortSignal
): Promise<HotDeskDevicePage> {
	return api(wrapped(HotDeskDevicePage), '/api/hotdesk/devices', { query: { ...query }, signal });
}

export function shareDevice(id: string, logoutTime: string, idleCalls: IdleCalls): Promise<HotDeskDevice> {
	return api(wrapped(HotDeskDevice), device(id), {
		method: 'PUT',
		body: { logout_time: logoutTime, idle_calls: idleCalls }
	});
}

export function unshareDevice(id: string): Promise<unknown> {
	return api(v.unknown(), device(id), { method: 'DELETE' });
}

export function loginDesk(id: string, extensionId: string): Promise<HotDeskDevice> {
	return api(wrapped(HotDeskDevice), `${device(id)}/login`, {
		method: 'POST',
		body: { extension_id: extensionId }
	});
}

export function logoutDesk(id: string): Promise<HotDeskDevice> {
	return api(wrapped(HotDeskDevice), `${device(id)}/logout`, { method: 'POST' });
}

export function getDeskSettings(signal?: AbortSignal): Promise<HotDeskSettings> {
	return api(wrapped(HotDeskSettings), '/api/hotdesk/settings', { signal });
}

export function updateDeskSettings(dialCode: string): Promise<HotDeskSettings> {
	return api(wrapped(HotDeskSettings), '/api/hotdesk/settings', {
		method: 'PATCH',
		body: { dial_code: dialCode }
	});
}

export function getDeskUser(extensionId: string, signal?: AbortSignal): Promise<HotDeskUser> {
	return api(wrapped(HotDeskUser), `/api/extensions/${encodeURIComponent(extensionId)}/hotdesk`, { signal });
}

export function updateDeskUser(
	extensionId: string,
	body: { allowed?: boolean; pin?: string }
): Promise<HotDeskUser> {
	return api(wrapped(HotDeskUser), `/api/extensions/${encodeURIComponent(extensionId)}/hotdesk`, {
		method: 'PATCH',
		body
	});
}

/** The extensions the person may see, by number (up to 500, enough for a picker) */
export async function extensionChoices(signal?: AbortSignal): Promise<ExtensionChoice[]> {
	const page = await api(wrapped(pageOf(ExtensionChoice)), '/api/extensions', {
		query: { limit: 500 },
		signal
	});
	return page.items;
}

/** The devices the person may see (up to 500) */
export async function deviceChoices(signal?: AbortSignal): Promise<DeviceChoice[]> {
	const page = await api(wrapped(pageOf(DeviceChoice)), '/api/devices', { query: { limit: 500 }, signal });
	return page.items;
}
