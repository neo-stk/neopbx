/**
 * Somebody one met: in a call, in the team, in a phonebook, in the search.
 * The person page (PersonPage) shows a party the same way wherever it was
 * picked. Also the calls of the list, those in a row with the same party
 * as one.
 */

import type { LookupContact } from '#lib/api/lookup.ts';
import type { PhonebookEntry } from '#lib/api/phonebook.ts';
import type { PresenceEntry } from '#lib/api/presence.ts';
import { matchDigits } from '#lib/webcaller/dial.ts';
import { firstNumber } from '#lib/webcaller/contacts.ts';
import type { HistoryRow } from '#lib/webcaller/history.ts';
import { samePhoneNumber } from './chat-peer.ts';

export interface Party {
	/** Tells one party from another: a colleague, an entry of a phonebook, a number, or one call of a hidden number */
	key: string;
	/** The name where the party was met, '' for a number alone */
	name: string;
	/** The number they were met with, '' for a hidden one */
	number: string;
	/** The colleague's extension, '' for anybody else */
	extensionId: string;
	entry?: PhonebookEntry;
	/** A lookup provider's contact they were found as */
	contact?: LookupContact;
	/** The calls they were picked by: all there is to show about a hidden number */
	calls?: readonly HistoryRow[];
}

export function colleagueParty(c: Pick<PresenceEntry, 'extension_id' | 'name' | 'number'>): Party {
	return { key: 'x' + c.extension_id, name: c.name, number: c.number, extensionId: c.extension_id };
}

export function entryParty(e: PhonebookEntry): Party {
	return {
		key: 'p' + e.id,
		name: e.display_name || e.company,
		number: firstNumber(e) || (e.numbers[0]?.number ?? ''),
		extensionId: '',
		entry: e
	};
}

export function numberParty(number: string, name = ''): Party {
	return { key: 'n' + (matchDigits(number) || number), name, number, extensionId: '' };
}

/** The colleague a number or an extension id belongs to */
export function colleagueOf(
	p: Pick<Party, 'extensionId' | 'number'>,
	colleagues: readonly PresenceEntry[]
): PresenceEntry | null {
	return (
		(p.extensionId ? colleagues.find((c) => c.extension_id === p.extensionId) : undefined) ??
		(p.number
			? colleagues.find(
					(c) => c.number === p.number || c.numbers.some((n) => samePhoneNumber(n.number, p.number))
				)
			: undefined) ??
		null
	);
}

/**
 * Whether two numbers are one, also when one is written with the country
 * code and the other in the country ("+49 30 23125 418", "030 23125 418").
 */
export function sameOutside(a: string, b: string): boolean {
	const [da, db] = [matchDigits(a), matchDigits(b)];
	if (!da || !db) return false;
	if (da === db) return true;
	const abroad = (n: string) => /^\s*(\+|00)/.test(n);
	const inland = (n: string) => /^\s*0[1-9]/.test(n);
	const whole = abroad(a) && inland(b) ? [da, db] : abroad(b) && inland(a) ? [db, da] : null;
	if (!whole) return false;
	const [long = '', short = ''] = whole;
	return long.endsWith(short) && long.length - short.length <= 3;
}

/** Whether two calls were with the same party; two hidden numbers may be two people */
export function sameParty(
	a: Pick<HistoryRow, 'extension_id' | 'callback'>,
	b: Pick<HistoryRow, 'extension_id' | 'callback'>
): boolean {
	if (a.extension_id || b.extension_id) return a.extension_id === b.extension_id;
	return sameOutside(a.callback, b.callback);
}

/** Calls in a row with the same party: one row of the list, the newest first */
export interface CallGroup {
	key: string;
	rows: HistoryRow[];
}

/** Who a call was with; '' for a hidden number, since two of those may be two people */
export function callParty(r: Pick<HistoryRow, 'extension_id' | 'callback'>): string {
	if (r.extension_id) return 'x' + r.extension_id;
	return r.callback ? 'n' + (matchDigits(r.callback) || r.callback) : '';
}

/**
 * The calls as the list shows them: those that follow one another with the
 * same party are one row. A missed call never hides in a row of answered
 * ones, and a day ends a row, because the list is grouped by day.
 */
export function groupCalls(rows: readonly HistoryRow[], dayOf: (at: string) => string): CallGroup[] {
	const out: CallGroup[] = [];
	for (const r of rows) {
		const last = out.at(-1);
		const before = last?.rows[0];
		if (
			last &&
			before &&
			sameParty(r, before) &&
			(r.kind === 'missed') === (before.kind === 'missed') &&
			dayOf(r.at) === dayOf(before.at)
		)
			last.rows.push(r);
		else out.push({ key: r.id, rows: [r] });
	}
	return out;
}

/** The party of a row of calls */
export function groupParty(g: CallGroup): Party {
	const r = g.rows[0];
	if (!r) return numberParty('');
	const party = callParty(r);
	return {
		key: party || 'c' + r.id,
		name: r.name,
		number: r.callback,
		extensionId: r.extension_id,
		calls: g.rows
	};
}
