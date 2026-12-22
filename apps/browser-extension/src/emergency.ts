/**
 * The paired server's emergency numbers (GET /api/emergency/numbers, which
 * every signed-in person may read), kept in the extension's storage for
 * when the server cannot be reached (#1258). Without them every country a
 * NeoPBX server can be in counts (P90), as in the desktop app.
 */

import { emergencyNumbers, type Fetch } from './api.ts';
import {
	isEmergencyNumber,
	NO_LIST,
	parseEmergencyList,
	type EmergencyList
} from '../../desktop/src/numbers.ts';
import { load, type Stored } from './storage.ts';

/** The kept list of the server the extension is paired with, null when there is none. */
export function keptList(s: Stored): EmergencyList | null {
	if (!s.emergency_list || !s.server) return null;
	try {
		const kept = JSON.parse(s.emergency_list) as { server?: unknown; list?: unknown };
		return kept.server === s.server ? parseEmergencyList(kept.list) : null;
	} catch {
		return null;
	}
}

/** Reads the server's list and keeps it; keeps the old one when the server does not answer. */
export async function refreshEmergencyList(
	f: Fetch,
	area: chrome.storage.StorageArea = chrome.storage.local,
	timeoutMs?: number
): Promise<void> {
	const s = await load(area);
	if (!s.server || !s.token || s.token_ended) return;
	try {
		const list = await emergencyNumbers(f, s.server, s.token, timeoutMs);
		// A list that counts as none drops the kept one, as in the phone app (#1444)
		if (list === NO_LIST) await area.remove('emergency_list');
		else await area.set({ emergency_list: JSON.stringify({ server: s.server, list }) });
	} catch {
		// Not reachable: the kept list, or every country's numbers
	}
}

/**
 * How long a link or a selection waits for the server's current list before
 * the kept one decides: the country may have changed since (#1362).
 */
export const FRESH_LIST_WAIT_MS = 1_500;

/** Whether a number is an emergency number of the paired server, by its list read just now when it answers in time. */
export async function isEmergencyCallNow(
	number: string,
	f: Fetch,
	area: chrome.storage.StorageArea = chrome.storage.local
): Promise<boolean> {
	await refreshEmergencyList(f, area, FRESH_LIST_WAIT_MS);
	return isEmergencyCall(number, area);
}

/** The paired server's country, null before its list was read. */
export async function serverCountry(
	area: chrome.storage.StorageArea = chrome.storage.local
): Promise<string | null> {
	return keptList(await load(area))?.country ?? null;
}

/** Whether a number is an emergency number of the paired server. */
export async function isEmergencyCall(
	number: string,
	area: chrome.storage.StorageArea = chrome.storage.local
): Promise<boolean> {
	const list = keptList(await load(area));
	return isEmergencyNumber(number, list ? [list] : []);
}
