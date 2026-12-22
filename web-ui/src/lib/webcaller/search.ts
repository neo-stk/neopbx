/**
 * Search as people type in the web caller: colleagues (extensions with
 * their presence) and phonebook entries, one list, best matches first.
 */

import type { PhonebookEntry } from '#lib/api/phonebook.ts';
import type { PresenceEntry } from '#lib/api/presence.ts';
import { matchDigits } from './dial.ts';

export interface SearchResult {
	/** Unique in the list */
	key: string;
	kind: 'colleague' | 'personal' | 'company';
	name: string;
	/** What a call dials */
	number: string;
	/** The number kind for phonebook numbers, '' for an extension */
	numberKind: string;
	presence: PresenceEntry | null;
	rank: number;
}

function nameRank(name: string, q: string): number {
	const n = name.toLowerCase();
	if (!q) return -1;
	if (n.startsWith(q)) return 0;
	if (n.split(/\s+/).some((w) => w.startsWith(q))) return 1;
	if (n.includes(q)) return 2;
	return -1;
}

function numberRank(number: string, digits: string): number {
	if (digits.length < 2) return -1;
	const d = number.replace(/[^0-9]/g, '');
	if (d.startsWith(digits)) return 0;
	// Inside a number only from three digits on: two match almost anything
	return digits.length >= 3 && d.includes(digits) ? 2 : -1;
}

/**
 * The matches of a query among colleagues and phonebook entries: by name
 * (start of the name, then the start of a word, then anywhere) and by the
 * digits of a number. Colleagues come before the books when they match as
 * well; each phonebook number is its own result.
 */
export function searchResults(
	query: string,
	colleagues: readonly PresenceEntry[],
	entries: readonly PhonebookEntry[],
	limit = 8
): SearchResult[] {
	const q = query.trim().toLowerCase();
	// The digits of a name are no number
	const typed = /\p{L}/u.test(q) ? '' : q;
	const digits = matchDigits(typed);
	const rawDigits = typed.replace(/[^0-9]/g, '');
	if (!q) return [];
	const out: SearchResult[] = [];
	for (const c of colleagues) {
		const byName = nameRank(c.name, q);
		const byNumber = rawDigits && c.number.startsWith(rawDigits) ? 0 : -1;
		const r = [byName, byNumber].filter((x) => x >= 0);
		if (!r.length) continue;
		out.push({
			key: 'x' + c.extension_id,
			kind: 'colleague',
			name: c.name,
			number: c.number,
			numberKind: '',
			presence: c,
			rank: Math.min(...r) * 2
		});
	}
	for (const e of entries) {
		const byName = Math.max(nameRank(e.display_name, q), -1);
		const byCompany = nameRank(e.company, q);
		// A fax number takes no voice call
		for (const n of e.numbers.filter((x) => x.kind !== 'fax')) {
			const byNumber = numberRank(n.number, digits);
			const r = [byName, byCompany, byNumber].filter((x) => x >= 0);
			if (!r.length) continue;
			out.push({
				key: 'p' + e.id + n.kind,
				kind: e.scope,
				name: e.display_name,
				number: n.number,
				numberKind: n.kind,
				presence: null,
				rank: Math.min(...r) * 2 + 1
			});
		}
	}
	out.sort((a, b) => a.rank - b.rank || a.name.localeCompare(b.name));
	return out.slice(0, limit);
}
