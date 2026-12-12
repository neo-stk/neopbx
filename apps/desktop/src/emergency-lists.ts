/**
 * Each phone system's emergency numbers (GET /api/emergency/numbers, which
 * every signed-in person may read), kept in a file so that a link asks the
 * right way while the server cannot be reached (#1258).
 */

import fs from 'node:fs';
import path from 'node:path';
import { parseEmergencyList, type EmergencyList } from './numbers.ts';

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

/** A phone system's list from its server, or null when it gives none. */
export async function fetchEmergencyList(
	origin: string,
	fetchFn: (url: string, init: RequestInit) => Promise<Response>,
	timeoutMs = 8_000
): Promise<EmergencyList | null> {
	try {
		const res = await fetchFn(`${origin}/api/emergency/numbers`, {
			redirect: 'error',
			signal: AbortSignal.timeout(timeoutMs)
		});
		if (!res.ok) return null;
		const body = (await res.json()) as { data?: unknown };
		return parseEmergencyList(body.data);
	} catch {
		return null;
	}
}
