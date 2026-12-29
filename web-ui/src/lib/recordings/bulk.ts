/** Deleting several recordings without a DOM. */

import { RECORDINGS_AT_ONCE, deleteRecordings, type RecordingsDeleted } from '#lib/api/recordings.ts';

export interface BulkResult {
	deleted: number;
	/** Not deleted: gone already, still being recorded, or not the person's to delete */
	left: number;
	/** Not deleted either: its copy or its file could not be removed, and the server tries again */
	failed: number;
	/** What ended it before every part was sent. The part under way may be deleted too, uncounted */
	stopped?: unknown;
}

/**
 * Deletes the recordings the person confirmed and no others, in parts. The
 * server leaves those pending it had no time for, so they are sent again
 * until none is left or none of them moves. An error after some are deleted
 * comes back in `stopped`, so the page can say how many.
 */
export async function deleteAll(
	ids: string[],
	send: (choice: { ids: string[] }) => Promise<RecordingsDeleted> = deleteRecordings
): Promise<BulkResult> {
	let deleted = 0;
	let failed = 0;
	for (let i = 0; i < ids.length; i += RECORDINGS_AT_ONCE) {
		let batch = ids.slice(i, i + RECORDINGS_AT_ONCE);
		while (batch.length) {
			let r: RecordingsDeleted;
			try {
				r = await send({ ids: batch });
			} catch (err) {
				if (!deleted) throw err;
				return { deleted, failed, left: ids.length - deleted - failed, stopped: err };
			}
			deleted += r.deleted;
			failed += r.items.filter((x) => x.result === 'failed').length;
			const pending = r.items.filter((x) => x.result === 'pending').map((x) => x.id);
			if (pending.length >= batch.length) break;
			batch = pending;
		}
	}
	return { deleted, failed, left: ids.length - deleted - failed };
}

/** The most audio one ZIP file holds, as the server has it (2 GiB) */
export const ZIP_MAX_BYTES = 2 * 1024 ** 3;
