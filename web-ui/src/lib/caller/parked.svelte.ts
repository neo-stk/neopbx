/**
 * The parked calls the person may take back (GET /api/me/parked: the
 * slots their extension reaches, the same rule as the retrieve code), as
 * rows above the caller with Take back. Read when the caller starts, when
 * a slot changes (parking.changed reaches everyone who may take a call
 * back from it), after events of calls one is part of, and once a minute
 * as a fallback; never while the page is hidden.
 */

import { listMyParked, retrieveCall, type MyParkedCall } from '#lib/api/parking.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

export const PARKED_POLL_MS = 60_000;

/** The extensions a call event names: its parties, who called, who was called and who answered */
function extensionsOf(call: unknown): string[] {
	if (!call || typeof call !== 'object') return [];
	const c = call as { from?: unknown; to?: unknown; answered_by?: unknown; parties?: unknown };
	const parties = [c.from, c.to, c.answered_by, ...(Array.isArray(c.parties) ? c.parties : [])];
	return parties
		.map((p) => (p && typeof p === 'object' ? (p as { extension_id?: unknown }).extension_id : undefined))
		.filter((id): id is string => typeof id === 'string' && id !== '');
}

/**
 * Whether an event of the console's socket may have changed one's parked
 * calls: a slot changed, the socket came back, or a call one's own
 * extension is part of changed (a park or a take back of one's own).
 * Calls of colleagues that a manager sees go by.
 */
export function changesParked(ev: ConsoleEvent, ownExtension: string): boolean {
	if (ev.type === 'parking.changed' || ev.type === 'resync') return true;
	if (!ev.type.startsWith('call.') || !ownExtension) return false;
	return extensionsOf(ev.call).includes(ownExtension);
}

class Parked {
	items = $state.raw<MyParkedCall[]>([]);
	/** The call being taken back now */
	taking = $state('');
	private gen = 0;

	/** Reads the list; a failure (no extension, no Asterisk) shows none */
	async load(): Promise<void> {
		const my = ++this.gen;
		try {
			const items = await listMyParked();
			if (my === this.gen) this.items = items;
		} catch {
			if (my === this.gen) this.items = [];
		}
	}

	/** The slot a call waits on, as people say it: "701 Front desk" */
	slotOf(p: Pick<MyParkedCall, 'slot_number' | 'slot_name'>): string {
		return [p.slot_number, p.slot_name].filter(Boolean).join(' ');
	}

	/** Rings one's own extension with the parked call; throws the server's refusal */
	async take(p: MyParkedCall): Promise<void> {
		this.taking = p.call_id;
		try {
			await retrieveCall(p.slot_id, p.call_id);
		} finally {
			this.taking = '';
			void this.load();
		}
	}

	reset(): void {
		++this.gen;
		this.items = [];
	}
}

export { Parked };
export const parked = new Parked();
