/**
 * The abandoned calls of one's queues to follow up (GET /api/me/queue-missed,
 * #309): Recent, Queues. Read when the caller starts, when a queue changes
 * or someone handles an entry (queue.changed, queue.missed_handled), and
 * once a minute as a fallback; never while the page is hidden.
 */

import { handleQueueMissed, listQueueMissed, type QueueMissedCall } from '#lib/api/queues.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

export const QUEUE_MISSED_POLL_MS = 60_000;

class QueueMissed {
	items = $state.raw<QueueMissedCall[]>([]);
	private gen = 0;

	async load(): Promise<void> {
		const my = ++this.gen;
		try {
			const items = await listQueueMissed();
			if (my === this.gen) this.items = items;
		} catch {
			// The list stays as it was; the next event or the fallback reads it again
		}
	}

	/** Takes an entry off the team's list; it leaves this list at once */
	async handle(m: QueueMissedCall, calledBack: boolean): Promise<void> {
		++this.gen;
		this.items = this.items.filter((x) => x.call_id !== m.call_id);
		try {
			await handleQueueMissed(m.call_id, calledBack);
		} finally {
			void this.load();
		}
	}

	/** Whether an event of the console's socket may have changed the list */
	changes(ev: ConsoleEvent): boolean {
		return ev.type === 'queue.missed_handled' || ev.type === 'queue.changed' || ev.type === 'resync';
	}

	reset(): void {
		++this.gen;
		this.items = [];
	}
}

export { QueueMissed };
export const queueMissed = new QueueMissed();
