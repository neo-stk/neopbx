/**
 * Deleting several recordings without a DOM: the server deletes a part of
 * a long list per request and says how many remain, so the same choice is
 * sent until nothing does.
 */

import { deleteRecordings, type RecordingsChoice, type RecordingsDeleted } from '#lib/api/recordings.ts';

export interface BulkResult {
	deleted: number;
	/** Not deleted: gone already, still being recorded, or not the person's to delete */
	left: number;
	/** Not deleted either: its copy or its file could not be removed, and the server tries again */
	failed: number;
}

export async function deleteAll(
	choice: RecordingsChoice,
	send: (choice: RecordingsChoice) => Promise<RecordingsDeleted> = deleteRecordings
): Promise<BulkResult> {
	let next = choice;
	let matched = -1;
	let deleted = 0;
	const failed = new Set<string>();
	for (;;) {
		const r = await send(next);
		if (matched < 0) matched = r.matched;
		deleted += r.deleted;
		const before = failed.size;
		for (const x of r.items) if (x.result === 'failed') failed.add(x.id);
		// Those that failed match again, behind the others: a round that
		// deletes nothing and fails with no other one has tried them all
		if (r.remaining === 0 || (r.deleted === 0 && failed.size === before)) {
			return { deleted, failed: failed.size, left: Math.max(0, matched - deleted - failed.size) };
		}
		if ('ids' in next) next = { ids: r.items.filter((x) => x.result === 'pending').map((x) => x.id) };
	}
}

/** The most audio one ZIP file holds, as the server has it (2 GiB) */
export const ZIP_MAX_BYTES = 2 * 1024 ** 3;
