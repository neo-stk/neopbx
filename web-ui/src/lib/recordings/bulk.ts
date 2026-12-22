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
}

export async function deleteAll(
	choice: RecordingsChoice,
	send: (choice: RecordingsChoice) => Promise<RecordingsDeleted> = deleteRecordings
): Promise<BulkResult> {
	let next = choice;
	let matched = -1;
	let deleted = 0;
	for (;;) {
		const r = await send(next);
		if (matched < 0) matched = r.matched;
		deleted += r.deleted;
		// A round that deletes nothing never will: what is left stays
		if (r.remaining === 0 || r.deleted === 0) return { deleted, left: Math.max(0, matched - deleted) };
		if ('ids' in next) next = { ids: r.items.filter((x) => x.result === 'pending').map((x) => x.id) };
	}
}

/** The most audio one ZIP file holds, as the server has it (2 GiB) */
export const ZIP_MAX_BYTES = 2 * 1024 ** 3;
