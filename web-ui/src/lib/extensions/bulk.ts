/**
 * The preview of a bulk change (Add several, Import CSV): what the server's
 * check (POST /api/extensions/bulk/check) said about each row, next to what
 * the console found itself. Pure, unit tested.
 */

import type { BulkVerdict, NewExtension } from '#lib/api/extensions.ts';
import type { RowProblem } from './csv.ts';

export interface PreviewRow {
	key: string;
	/** The line in the file, 0 for rows of Add several */
	line: number;
	number: string;
	name: string;
	department: string;
	person: string;
	dids: string[];
	/** Will be made */
	ok: boolean;
	/** Why not, or what is left out of a row that is made; '' when nothing */
	note: string;
}

export interface PlannedRow {
	line: number;
	item: NewExtension;
	department: string;
	person: string;
	dids: { number: string }[];
	problems: RowProblem[];
	usable: boolean;
}

type Translate = (key: string, params?: Record<string, string | number>) => string;

/** A problem the console found, in words */
export function problemText(p: RowProblem, t: Translate): string {
	switch (p.code) {
		case 'no_number':
			return t('extensions.problem_no_number');
		case 'no_name':
			return t('extensions.problem_no_name');
		case 'department_unknown':
			return t('extensions.problem_department', { name: p.name });
		case 'did_unknown':
			return t('extensions.problem_did', { number: p.entry });
		case 'outbound_calls_unknown':
			return t('extensions.problem_outbound', { value: p.value });
		case 'show_number_unknown':
			return t('extensions.problem_show_number', { value: p.value });
	}
}

/**
 * The preview rows: the planned rows in order, the usable ones with the
 * server's verdict (verdicts come in the order the usable rows were sent).
 */
export function previewRows(
	rows: readonly PlannedRow[],
	verdicts: readonly BulkVerdict[],
	t: Translate
): PreviewRow[] {
	let next = 0;
	return rows.map((r, i) => {
		const notes = r.problems.map((p) => problemText(p, t));
		let ok = false;
		if (r.usable) {
			const v = verdicts[next++];
			ok = !!v?.ok;
			if (v && !v.ok) notes.unshift(v.error);
		}
		return {
			key: `${i}`,
			line: r.line,
			number: r.item.number,
			name: r.item.name,
			department: r.department,
			person: r.person,
			dids: r.dids.map((d) => d.number),
			ok,
			note: notes.join(' ')
		};
	});
}

/** The items to make: the usable rows the server would make, in order */
export function itemsToMake<R extends PlannedRow>(rows: readonly R[], verdicts: readonly BulkVerdict[]): R[] {
	const usable = rows.filter((r) => r.usable);
	return usable.filter((_, i) => verdicts[i]?.ok);
}
