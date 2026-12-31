/**
 * What the extension keeps in the browser's extension storage (local to
 * this browser profile, readable by the extension only): the server, the
 * token the pairing gave, the account it calls as, the device that rings,
 * and where numbers become links.
 */

import { serverOrigin } from './api.ts';
import type { Mode } from './sites.ts';

export interface Stored {
	/** The server's origin, "" before a pairing */
	server: string;
	/** The click to call token (npt_...), "" while not paired */
	token: string;
	token_id: string;
	account_name: string;
	extension: string;
	/** The server refused the token: pair again */
	token_ended: boolean;
	/** The device that rings, "" for all of them */
	device_id: string;
	mode: Mode;
	blocked: string[];
	/** The server's emergency numbers as JSON ({server, list}), "" before the first answer (emergency.ts) */
	emergency_list: string;
	/** Cached validated theme JSON from GET /api/theme/active, "" when built-in */
	theme: string;
}

export const DEFAULTS: Stored = {
	server: '',
	token: '',
	token_id: '',
	account_name: '',
	extension: '',
	token_ended: false,
	device_id: '',
	mode: 'allow',
	blocked: [],
	emergency_list: '',
	theme: ''
};

const pairingKey = 'neopbx-pairing';
const prepared = new WeakMap<chrome.storage.StorageArea, Promise<void>>();

async function protect(area: chrome.storage.StorageArea): Promise<void> {
	if (typeof area.setAccessLevel === 'function') {
		await area.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
		return;
	}
	const { server, token } = await area.get(['server', 'token']);
	if (typeof token === 'string') {
		if (token && typeof server === 'string' && !localStorage.getItem(pairingKey)) {
			localStorage.setItem(pairingKey, JSON.stringify({ server, token }));
		}
		await area.remove('token');
	}
}

export async function prepareStorage(area: chrome.storage.StorageArea = chrome.storage.local): Promise<void> {
	if (
		typeof area.setAccessLevel !== 'function' &&
		(location.protocol !== 'moz-extension:' || location.host !== new URL(chrome.runtime.getURL('/')).host)
	)
		throw Error('Pairing storage requires the extension origin');
	let ready = prepared.get(area);
	if (!ready) {
		ready = protect(area);
		prepared.set(area, ready);
	}
	return ready;
}

/** Reads everything, with the defaults for what is missing or of the wrong type. */
export async function load(area: chrome.storage.StorageArea = chrome.storage.local): Promise<Stored> {
	await prepareStorage(area);
	const got = (await area.get(Object.keys(DEFAULTS) as (keyof Stored)[])) as Partial<
		Record<keyof Stored, unknown>
	>;
	const out = { ...DEFAULTS };
	for (const key of Object.keys(DEFAULTS) as (keyof Stored)[]) {
		const v = got[key];
		if (
			v !== undefined &&
			typeof v === typeof DEFAULTS[key] &&
			Array.isArray(v) === Array.isArray(DEFAULTS[key])
		)
			(out as Record<string, unknown>)[key] = v;
	}
	if (out.mode !== 'allow' && out.mode !== 'all') out.mode = 'allow';
	out.blocked = out.blocked.filter((h) => typeof h === 'string');
	if (typeof area.setAccessLevel !== 'function') {
		const pairing = JSON.parse(localStorage.getItem(pairingKey) ?? 'null');
		out.token = pairing?.server === out.server && typeof pairing.token === 'string' ? pairing.token : '';
	}
	// A pairing kept with an address the extension does not take is none
	if (out.server && serverOrigin(out.server) !== out.server) out.server = out.token = '';
	return out;
}

export async function save(
	values: Partial<Stored>,
	area: chrome.storage.StorageArea = chrome.storage.local
): Promise<void> {
	await prepareStorage(area);
	if (typeof area.setAccessLevel === 'function' || !('token' in values)) return area.set(values);
	const { token, ...settings } = values;
	if (token && settings.server)
		localStorage.setItem(pairingKey, JSON.stringify({ server: settings.server, token }));
	else localStorage.removeItem(pairingKey);
	await area.set(settings);
}

/** Forgets the pairing; the sites stay as they were. */
export function forgetPairing(area: chrome.storage.StorageArea = chrome.storage.local): Promise<void> {
	return save(
		{
			token: '',
			token_id: '',
			account_name: '',
			extension: '',
			token_ended: false,
			device_id: '',
			theme: ''
		},
		area
	);
}
