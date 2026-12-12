/**
 * Where numbers and lines take faxes, without DOM (unit tested in
 * tests/unit/fax/listen.test.ts): the one line the switch adds when a
 * line's last calls say it cannot work as meant (docs/fax.md, "The
 * detection lists answer..."), the box a line's switch takes, a person's
 * own numbers, the numbers that deliver into each box, and how a box reads
 * in the list.
 */

import type { FaxBox, FaxDetection, FaxLineDetection } from '#lib/api/fax.ts';
import type { DID } from '#lib/api/schedules.ts';

/** A text key and its values, for t() */
export interface Line {
	key: string;
	values: Record<string, string>;
}

/**
 * A number that listens but none of the line's last calls reached it while
 * some were for no entered number: the called number arrives somewhere the
 * line does not read. null when there is nothing to say.
 */
export function numberNote(
	d: Pick<FaxDetection, 'last_calls' | 'last_calls_matched' | 'last_calls_unmatched'> | null | undefined
): Line | null {
	if (!d || d.last_calls === 0 || d.last_calls_matched > 0 || d.last_calls_unmatched === 0) return null;
	return {
		key: 'fax.detection_missed_number',
		values: { count: String(d.last_calls), unmatched: String(d.last_calls_unmatched) }
	};
}

/**
 * A line that listens but whose last calls were all for entered numbers,
 * so it never listened. null when there is nothing to say.
 */
export function lineNote(
	l: Pick<FaxLineDetection, 'last_calls' | 'last_calls_unmatched'> | null | undefined
): Line | null {
	if (!l || l.last_calls === 0 || l.last_calls_unmatched > 0) return null;
	return { key: 'fax.detection_missed_line', values: { count: String(l.last_calls) } };
}

/**
 * The box a line's switch takes when it is turned on: the line's calls
 * belong to its departments, so the own box of its first department, else
 * any box of that department, else the default department's own box.
 * '' when no box fits (the server then says why).
 */
export function lineBox(
	boxes: readonly FaxBox[],
	lineDepartments: readonly string[],
	defaultDepartment: string
): string {
	const own = (dept: string) =>
		boxes.find((b) => b.kind === 'department' && b.automatic && b.department_id === dept) ??
		boxes.find((b) => b.kind === 'department' && b.department_id === dept);
	for (const dept of lineDepartments) {
		const b = own(dept);
		if (b) return b.id;
	}
	return own(defaultDepartment)?.id ?? '';
}

/** The entered numbers that lead straight to an extension: a person's own numbers */
export function directNumbers(dids: readonly DID[], extensionId: string | null | undefined): DID[] {
	if (!extensionId) return [];
	return dids.filter((d) => d.destination?.kind === 'extension' && d.destination.id === extensionId);
}

/** The person's switch is on when every one of their numbers takes faxes */
export function personTakesFaxes(numbers: readonly Pick<DID, 'fax_detection'>[]): boolean {
	return numbers.length > 0 && numbers.every((d) => !!d.fax_detection);
}

/** What delivers into a box: its numbers, then its lines, by box id */
export interface Deliveries {
	numbers: string[];
	lines: string[];
}

export function deliveriesByBox(
	numbers: readonly FaxDetection[],
	lines: readonly FaxLineDetection[]
): Map<string, Deliveries> {
	const out = new Map<string, Deliveries>();
	const at = (id: string) => {
		let d = out.get(id);
		if (!d) out.set(id, (d = { numbers: [], lines: [] }));
		return d;
	};
	for (const n of numbers) at(n.box_id).numbers.push(n.did_number);
	for (const l of lines) at(l.box_id).lines.push(l.trunk_name);
	return out;
}

/** The text keys of how a box reads in the list, named literally for the language check */
export const BOX_KIND_KEY = {
	own_user: 'fax.kind_own_user',
	own_department: 'fax.kind_own_department',
	user: 'fax.kind_user',
	department: 'fax.kind_department',
	shared: 'fax.kind_shared'
} as const;

/** Who reads a box, in the list: a person's or department's own box says so */
export function boxKindKey(b: Pick<FaxBox, 'kind' | 'automatic'>): string {
	if (b.automatic && b.kind === 'user') return BOX_KIND_KEY.own_user;
	if (b.automatic && b.kind === 'department') return BOX_KIND_KEY.own_department;
	return BOX_KIND_KEY[b.kind];
}
