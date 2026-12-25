/**
 * The preview of a CSV import: what the server said about the rows and
 * cells of the file, put together per row. Pure, unit tested.
 */

import type { ImportAnswer, ImportRow } from '#lib/api/imports.ts';

/** The most rows one import takes (csvfile.MaxRows on the server) */
export const MAX_IMPORT_ROWS = 1000;

/** What the server said about a row's cells, each with its column, in the file's order */
export function rowNotes<T extends ImportRow>(answer: ImportAnswer<T>): Map<number, string[]> {
	const notes = new Map<number, string[]>();
	for (const c of [...answer.refused, ...answer.left_out]) {
		const list = notes.get(c.row) ?? [];
		list.push(`${c.column}: ${c.error}`);
		notes.set(c.row, list);
	}
	return notes;
}

/** The name for the file of the rows left out: "people.csv" gives "people-left-out.csv" */
export function refusedName(file: string): string {
	const base = file.replace(/\.[^.]*$/, '') || 'import';
	return `${base}-left-out.csv`;
}
