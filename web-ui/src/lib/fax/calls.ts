/**
 * Fax calls in the console's call views, without DOM (unit tested in
 * tests/unit/fax/calls.test.ts): a call that is a fax says "Fax", its box
 * and direction and, while it runs, how far it got (docs/fax.md, "A fax
 * call in the call data"); a call the detection took from ringing phones
 * that brought no page is a missed call that sounded like a fax machine.
 * A fax call offers no hold, transfer, park or listening in: the server
 * refuses them (call_is_fax), so only ending it stays.
 */

import type { CallFax } from '#lib/api/calls.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import { PROGRESS_KEY, STAGE_KEY } from './fax.ts';
import { paceOf, type Pace } from './pace.ts';

type T = (key: string, vars?: Record<string, string>) => string;

/** A call that became a fax */
export function isFaxCall(c: { kind?: string | undefined }): boolean {
	return c.kind === 'fax';
}

/** The text keys of a fax call's words, named literally for the language check */
export const FAX_CALL_KEY = {
	fax: 'fax.call_fax',
	into: 'fax.call_into',
	from: 'fax.call_from',
	in: 'fax.call_in',
	out: 'fax.call_out',
	missed: 'caller.recent.missed_fax'
} as const;

/** Where a fax call goes: into a box or from one; the direction alone when the box is out of sight */
export function faxCallBox(direction: string, boxName: string, t: T): string {
	const inbound = direction === 'in' || direction === 'inbound';
	if (boxName) return t(inbound ? FAX_CALL_KEY.into : FAX_CALL_KEY.from, { box: boxName });
	return t(inbound ? FAX_CALL_KEY.in : FAX_CALL_KEY.out);
}

/**
 * How far a running fax call got: dialling, connected, the page (of how
 * many, for a fax sent); '' once it ended.
 */
export function faxCallProgress(f: CallFax | null | undefined, t: T): string {
	if (!f || f.stage === 'ended') return '';
	if (f.stage === 'dialling') return t(STAGE_KEY.dialling);
	if (f.page > 0) {
		return f.page_count > 0
			? t(PROGRESS_KEY.pageOf, { page: String(f.page), pages: String(f.page_count) })
			: t(PROGRESS_KEY.page, { page: String(f.page) });
	}
	return t(STAGE_KEY.connected);
}

/** How far the page of a fax call is, for its bar; null while no page goes over */
export function faxCallPace(f: CallFax | null | undefined): Pace | null {
	return f && f.stage === 'transferring' && f.page > 0 ? paceOf(f) : null;
}

/** The line under a fax call on the live board: its box and direction, then how far it got */
export function faxCallLine(f: CallFax | null | undefined, boxName: string, t: T): string {
	if (!f) return t(FAX_CALL_KEY.fax);
	return joinParts([faxCallBox(f.direction, boxName, t), faxCallProgress(f, t)]);
}

/** The call actions a fax call keeps: only ending it */
export function faxCallAllows(
	c: { kind?: string | undefined },
	action: 'end' | 'transfer' | 'park' | 'listen' | 'pickup' | 'hold' | 'record'
): boolean {
	return !isFaxCall(c) || action === 'end';
}
