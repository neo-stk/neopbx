/**
 * The count of one's own missed calls not seen yet, as the server keeps it
 * for the account (GET /api/me/missed-calls): the Recent tab's count and
 * the desktop app's badge. Opening Recent marks them seen
 * (POST /api/me/missed-calls/seen), and every other browser and phone app
 * of the account hears calls.missed_seen and clears its count too.
 */

import { getMyMissedCalls, markMyMissedCallsSeen } from '#lib/api/calls.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

/** How long after call.ended the journal holds the call */
export const JOURNAL_DELAY_MS = 1500;

class Missed {
	unseen = $state(0);
	private on = false;
	private marking = false;
	/** Each answer that sets the count takes a number; an older answer that comes later is dropped */
	private gen = 0;

	/** Reads the count; without an extension it stays 0 */
	async load(): Promise<void> {
		this.on = true;
		const my = ++this.gen;
		try {
			const s = await getMyMissedCalls();
			if (my === this.gen) this.unseen = s.unseen;
		} catch {
			// The count stays as it was; the next call or resync reads it again
		}
	}

	/** Marks every missed call up to now seen, when there is one to mark */
	async seen(): Promise<void> {
		if (!this.on || this.marking || this.unseen === 0) return;
		this.marking = true;
		const my = ++this.gen;
		try {
			const s = await markMyMissedCallsSeen();
			if (my === this.gen) this.unseen = s.unseen;
		} catch {
			// Stays unseen: the next visit to Recent tries again
		} finally {
			this.marking = false;
		}
	}

	/** A live event: another device marked them seen, a call ended, or the socket came back */
	event(ev: ConsoleEvent): boolean {
		if (!this.on) return false;
		if (ev.type === 'calls.missed_seen') {
			const mc = ev.missed_calls as { unseen?: unknown } | undefined;
			if (typeof mc?.unseen === 'number') {
				++this.gen;
				this.unseen = mc.unseen;
				return true;
			}
			return false;
		}
		if (ev.type === 'resync') {
			void this.load();
			return true;
		}
		if (ev.type === 'call.ended') {
			// The journal writes the ended call a moment after the event
			setTimeout(() => void this.load(), JOURNAL_DELAY_MS);
			return true;
		}
		return false;
	}

	/** Signed out or no extension: nothing to count */
	reset(): void {
		this.on = false;
		++this.gen;
		this.unseen = 0;
	}
}

export { Missed };
export const missed = new Missed();
