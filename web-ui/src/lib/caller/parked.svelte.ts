/**
 * The parked calls the person may take back (GET /api/me/parked: the
 * slots their extension reaches, the same rule as the retrieve code), as
 * rows above the caller with Take back. Read when the caller starts,
 * after each call event of one's own and every 15 seconds while the page
 * shows, because a colleague's parked call sends no event to the person.
 */

import { listMyParked, retrieveCall, type MyParkedCall } from '#lib/api/parking.ts';

export const PARKED_POLL_MS = 15_000;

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
