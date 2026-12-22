/**
 * The preview of Add several: what the server's check
 * (POST /api/extensions/bulk/check) said about each extension. Pure, unit
 * tested.
 */

import type { BulkVerdict, NewExtension } from '#lib/api/extensions.ts';

export interface PreviewRow {
	key: string;
	number: string;
	name: string;
	/** Will be made */
	ok: boolean;
	/** Why not, '' when it will */
	note: string;
}

/** The items in order, each with the server's verdict */
export function previewRows(items: readonly NewExtension[], verdicts: readonly BulkVerdict[]): PreviewRow[] {
	return items.map((item, i) => ({
		key: `${i}`,
		number: item.number,
		name: item.name,
		ok: !!verdicts[i]?.ok,
		note: verdicts[i]?.ok ? '' : (verdicts[i]?.error ?? '')
	}));
}

/** The items the server would make, in order */
export function itemsToMake(
	items: readonly NewExtension[],
	verdicts: readonly BulkVerdict[]
): NewExtension[] {
	return items.filter((_, i) => verdicts[i]?.ok);
}
