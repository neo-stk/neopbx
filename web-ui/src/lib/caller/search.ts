/**
 * The desktop's search (Ctrl+K): people, numbers, recent calls and the
 * lookup providers' contacts in one list, grouped. With nothing typed it offers the favourites. A typed
 * number of three digits or more can be called as it is.
 */

import type { LookupContact } from '#lib/api/lookup.ts';
import type { PhonebookEntry } from '#lib/api/phonebook.ts';
import type { PresenceEntry } from '#lib/api/presence.ts';
import { cleanNumber, matchDigits } from '#lib/webcaller/dial.ts';
import type { HistoryRow } from '#lib/webcaller/history.ts';

export type SearchHit =
	| { group: 'numbers'; key: string; number: string }
	| { group: 'people'; key: string; name: string; number: string; colleague: PresenceEntry | null }
	| { group: 'recent'; key: string; row: HistoryRow }
	| { group: 'providers'; key: string; contact: LookupContact };

export function searchAll(
	query: string,
	s: {
		colleagues: readonly PresenceEntry[];
		favourites: readonly PresenceEntry[];
		entries: readonly PhonebookEntry[];
		rows: readonly HistoryRow[];
		contacts?: readonly LookupContact[];
	}
): SearchHit[] {
	const q = query.trim().toLowerCase();
	const out: SearchHit[] = [];
	const numberish = /^[\d\s+()./-]+$/.test(q);
	const digits = numberish ? matchDigits(q) : '';
	const typed = numberish ? cleanNumber(q) : null;
	if (typed && typed.replace(/\D/g, '').length > 2) out.push({ group: 'numbers', key: 'n', number: typed });
	const hasNumber = (n: string) => digits.length > 1 && matchDigits(n).includes(digits);
	const people: SearchHit[] = [];
	if (!q) {
		for (const c of s.favourites.slice(0, 4))
			people.push({
				group: 'people',
				key: 'x' + c.extension_id,
				name: c.name,
				number: c.number,
				colleague: c
			});
	} else {
		for (const c of s.colleagues) {
			if (c.name.toLowerCase().includes(q) || (numberish && c.number.startsWith(q.replace(/\D/g, ''))))
				people.push({
					group: 'people',
					key: 'x' + c.extension_id,
					name: c.name,
					number: c.number,
					colleague: c
				});
		}
		for (const e of s.entries) {
			const n = e.numbers.find((x) => x.kind !== 'fax');
			if (!n) continue;
			const text = `${e.display_name} ${e.company}`.toLowerCase();
			if (text.includes(q) || e.numbers.some((x) => hasNumber(x.number)))
				people.push({
					group: 'people',
					key: 'p' + e.id,
					name: e.display_name || e.company,
					number: n.number,
					colleague: null
				});
		}
	}
	out.push(...people.slice(0, 4));
	const recent = s.rows
		.filter((r) => !q || r.name.toLowerCase().includes(q) || hasNumber(r.number))
		.slice(0, 3);
	for (const r of recent) out.push({ group: 'recent', key: 'r' + r.id, row: r });
	// One without a number or a page to open is nothing to choose
	const contacts = q ? (s.contacts ?? []).filter((c) => c.numbers.length || c.open_url) : [];
	for (const c of contacts.slice(0, 4))
		out.push({ group: 'providers', key: `l${c.provider_id} ${c.id}`, contact: c });
	return out;
}
