/**
 * Each phone system's emergency numbers (GET /api/emergency/numbers, which
 * every signed-in person may read), kept in a file so that a link asks the
 * right way while the server cannot be reached (#1258).
 */

import fs from 'node:fs';
import path from 'node:path';
import { NO_LIST, parseEmergencyList, readEmergencyAnswer, type EmergencyList } from './numbers.ts';

export class EmergencyLists {
	private readonly lists = new Map<string, EmergencyList>();

	constructor(private readonly file: string) {
		try {
			const raw = JSON.parse(fs.readFileSync(file, 'utf8')) as Record<string, unknown>;
			for (const [id, v] of Object.entries(raw)) {
				const l = parseEmergencyList(v);
				if (l) this.lists.set(id, l);
			}
		} catch {
			// No file yet, or a broken one: the servers' answers replace it
		}
	}

	/** The system's list, null before the app has read one. */
	get(systemId: string): EmergencyList | null {
		return this.lists.get(systemId) ?? null;
	}

	set(systemId: string, list: EmergencyList): void {
		this.lists.set(systemId, list);
		this.save();
	}

	remove(systemId: string): void {
		if (this.lists.delete(systemId)) this.save();
	}

	private save(): void {
		try {
			fs.mkdirSync(path.dirname(this.file), { recursive: true });
			fs.writeFileSync(this.file, JSON.stringify(Object.fromEntries(this.lists)));
		} catch {
			// Kept in memory for this run
		}
	}
}

/**
 * A phone system's list from its server: NO_LIST when it answers with a
 * list that counts as none (#1444), null when it gives no answer.
 */
export async function fetchEmergencyList(
	origin: string,
	fetchFn: (url: string, init: RequestInit) => Promise<Response>,
	timeoutMs = 8_000
): Promise<EmergencyList | typeof NO_LIST | null> {
	try {
		const res = await fetchFn(`${origin}/api/emergency/numbers`, {
			redirect: 'error',
			signal: AbortSignal.timeout(timeoutMs)
		});
		if (!res.ok) return null;
		const body = (await res.json()) as { data?: unknown };
		return readEmergencyAnswer(body.data);
	} catch {
		return null;
	}
}

/**
 * Whether the server places a number as an emergency call for the signed-in
 * person (POST /api/emergency/check): it reads the number with the outside
 * lines of their department and their site's country, which the list does
 * not hold (9112 behind an outside line 9). True or false, or null when it
 * gives no answer in time (#1916).
 */
export async function checkEmergency(
	origin: string,
	fetchFn: (url: string, init: RequestInit) => Promise<Response>,
	number: string,
	timeoutMs = 1_500
): Promise<boolean | null> {
	try {
		const signal = AbortSignal.timeout(timeoutMs);
		const stateRes = await fetchFn(`${origin}/api/auth/state`, { redirect: 'error', signal });
		if (!stateRes.ok) return null;
		const state = (await stateRes.json()) as { data?: { csrf_token?: unknown } };
		const csrf = typeof state.data?.csrf_token === 'string' ? state.data.csrf_token : '';
		if (!csrf || csrf.length > 256 || /[\r\n\0]/.test(csrf)) return null;
		const res = await fetchFn(`${origin}/api/emergency/check`, {
			method: 'POST',
			redirect: 'error',
			headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
			body: JSON.stringify({ number }),
			signal
		});
		if (!res.ok) return null;
		const body = (await res.json()) as { data?: { emergency?: unknown } };
		return typeof body.data?.emergency === 'boolean' ? body.data.emergency : null;
	} catch {
		return null;
	}
}
