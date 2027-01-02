/**
 * What the one field finds while people type, and what Enter does then.
 * It looks through the colleagues, the phonebooks (searched on the server),
 * the recent calls and the lookup providers' contacts. Digits match
 * numbers, extensions and names spelled on the keys (T9: "5327" finds
 * Lea); letters match names. Somebody found in several places counts once.
 *
 * Enter calls only a number that was typed, or a hit whose Call was chosen
 * with the arrow keys; on a name it opens the person.
 */

import type { LookupContact } from '#lib/api/lookup.ts';
import type { PhonebookEntry } from '#lib/api/phonebook.ts';
import type { PresenceEntry } from '#lib/api/presence.ts';
import { firstNumber } from '#lib/webcaller/contacts.ts';
import { matchDigits } from '#lib/webcaller/dial.ts';
import { colleagueParty, entryParty, numberParty, sameOutside, type Party } from './party.ts';

export interface RecentParty {
	name: string;
	number: string;
	extensionId?: string;
}

export interface Hit {
	key: string;
	/** The name, or '' for a recent number nobody has named */
	name: string;
	/** What Call dials; '' when there is nothing to call */
	number: string;
	/** The colleague, for the presence mark */
	colleague: PresenceEntry | null;
	/** The person page this hit opens; null for a provider's contact without a number */
	party: Party | null;
	/** A lookup provider's contact */
	contact?: LookupContact;
	score: number;
}

export interface FindSources {
	colleagues: readonly PresenceEntry[];
	favourites: readonly PresenceEntry[];
	entries: readonly PhonebookEntry[];
	recents: readonly RecentParty[];
	contacts?: readonly LookupContact[];
}

const T9: Record<string, string> = {};
for (const [digit, letters] of Object.entries({
	'2': 'abcäà',
	'3': 'defé',
	'4': 'ghi',
	'5': 'jkl',
	'6': 'mnoö',
	'7': 'pqrsß',
	'8': 'tuvü',
	'9': 'wxyz'
}))
	for (const l of letters) T9[l] = digit;

/** A word as its keys on the pad: "Lea" is "532" */
export function t9(word: string): string {
	return [...word.toLowerCase()].map((c) => T9[c] ?? '').join('');
}

function nameScore(name: string, q: string): number {
	const n = name.toLowerCase();
	if (n.startsWith(q)) return 90;
	if (n.split(/\s+/).some((w) => w.startsWith(q))) return 80;
	if (q.length > 1 && n.includes(q)) return 50;
	return 0;
}

function numberScore(number: string, typed: string, extension: boolean): number {
	const raw = typed.replace(/[^0-9]/g, '');
	const d = matchDigits(typed);
	if (!raw) return 0;
	const n = number.replace(/[^0-9]/g, '');
	const nat = matchDigits(number);
	if (n === raw || (d.length > 4 && nat === d)) return 100;
	if (extension && n.startsWith(raw)) return 85;
	if (d.length > 1 && nat.startsWith(d)) return 70;
	if (raw.length > 2 && nat.includes(d)) return 40;
	return 0;
}

function t9Score(name: string, typed: string): number {
	if (!/^[0-9]{2,}$/.test(typed)) return 0;
	return name.split(/\s+/).some((w) => t9(w).startsWith(typed)) ? 60 : 0;
}

/** With nothing typed: the favourites, then the last numbers */
function suggestions(s: FindSources): Hit[] {
	const out: Hit[] = s.favourites.slice(0, 4).map((c) => ({
		key: 'x' + c.extension_id,
		name: c.name,
		number: c.number,
		colleague: c,
		party: colleagueParty(c),
		score: 0
	}));
	for (const r of s.recents) {
		if (!r.number || out.some((h) => h.number === r.number || sameOutside(h.number, r.number))) continue;
		out.push(recentHit(r, 0));
		if (out.length >= 8) break;
	}
	return out;
}

function recentHit(r: RecentParty, score: number): Hit {
	const party = numberParty(r.number, r.name);
	return {
		key: 'r' + party.key,
		name: r.name,
		number: r.number,
		colleague: null,
		party: { ...party, extensionId: r.extensionId ?? '' },
		score
	};
}

/** The hits of what was typed, best first, at most `limit`; the providers' contacts come last */
export function findHits(query: string, s: FindSources, limit = 8): Hit[] {
	const q = query.trim().toLowerCase();
	if (!q) return suggestions(s).slice(0, limit);
	const letters = /\p{L}/u.test(q);
	const recentBonus = (number: string) => {
		const i = s.recents.findIndex((r) => r.number && matchDigits(r.number) === matchDigits(number));
		return i < 0 ? 0 : Math.max(0, 6 - i * 0.5);
	};
	const score = (name: string, number: string, extension: boolean) => {
		if (letters) return nameScore(name, q);
		return Math.max(numberScore(number, q, extension), t9Score(name, q));
	};
	const found = new Map<string, Hit>();
	const add = (h: Hit) => {
		const id = matchDigits(h.number) || h.key;
		const had = found.get(id);
		if (!had || had.score < h.score) found.set(id, h);
	};
	for (const c of s.colleagues) {
		const own = Math.max(0, ...c.numbers.map((n) => (letters ? 0 : numberScore(n.number, q, false))));
		const n = Math.max(score(c.name, c.number, true), own);
		if (n)
			add({
				key: 'x' + c.extension_id,
				name: c.name,
				number: c.number,
				colleague: c,
				party: colleagueParty(c),
				score: n + recentBonus(c.number)
			});
	}
	for (const e of s.entries) {
		// One hit for an entry: the number that was typed, else the one a call dials first
		const byNumber = letters
			? []
			: e.numbers
					.filter((n) => n.kind !== 'fax')
					.map((n) => ({ number: n.number, score: numberScore(n.number, q, false) }))
					.sort((a, b) => b.score - a.score);
		const byName = Math.max(
			score(e.display_name, '', false),
			letters ? nameScore(e.company, q) : t9Score(e.company, q)
		);
		const top = byNumber[0];
		const number = top && top.score > byName ? top.number : firstNumber(e);
		const n = Math.max(byName, top?.score ?? 0);
		if (n)
			add({
				key: 'p' + e.id,
				name: e.display_name || e.company,
				number,
				colleague: null,
				party: entryParty(e),
				score: n + recentBonus(number) - 1
			});
	}
	for (const r of s.recents) {
		if (!r.number) continue;
		const n = r.name ? score(r.name, r.number, false) : letters ? 0 : numberScore(r.number, q, false);
		if (n) add(recentHit(r, n + recentBonus(r.number) - 2));
	}
	const best = [...found.values()]
		.sort((a, b) => b.score - a.score || a.name.localeCompare(b.name))
		.slice(0, limit);
	const known = new Set(best.map((h) => matchDigits(h.number)).filter(Boolean));
	// One without a number or a page to open is nothing to choose
	const others = (s.contacts ?? []).filter((c) => c.numbers.length || c.open_url);
	for (const c of others.slice(0, 12)) {
		const number = c.numbers[0] ?? '';
		if (number && known.has(matchDigits(number))) continue;
		const name = c.name || c.company;
		best.push({
			key: `l${c.provider_id} ${c.id}`,
			name,
			number,
			colleague: null,
			party: number ? { ...numberParty(number, name), key: `l${c.provider_id} ${c.id}`, contact: c } : null,
			contact: c,
			score: 0
		});
	}
	return best;
}

/** The hit a typed number belongs to exactly, so Call can name who it calls */
export function namedNumber(number: string, hits: readonly Hit[]): Hit | null {
	const digits = matchDigits(number);
	return hits.find((h) => h.name && digits && matchDigits(h.number) === digits) ?? null;
}

/** A hit chosen with the arrow keys, and whether its Call is the chosen part */
export interface Chosen {
	index: number;
	call: boolean;
}

/**
 * Where a chosen hit stands among `hits`, -1 when it is gone: answers that
 * come later sort in before it. Somebody in several sources is one hit, of
 * the one that fits best by then, so a hit with the same number is them when
 * it has the same name, or when the number had none. Another name is another
 * person who shares the number.
 */
export function placeOfHit(chosen: Hit, hits: readonly Hit[]): number {
	const same = hits.findIndex((h) => h.key === chosen.key);
	const digits = matchDigits(chosen.number);
	if (same >= 0 || !digits) return same;
	const name = chosen.name.trim().toLowerCase();
	return hits.findIndex(
		(h) => matchDigits(h.number) === digits && (!name || h.name.trim().toLowerCase() === name)
	);
}

export type EnterDoes = { do: 'call'; number: string } | { do: 'open'; hit: Hit } | { do: 'none' };

/**
 * What Enter does in the field: calls the number that was typed (`number`,
 * '' for a name), or the chosen hit's Call; else it opens the person.
 */
export function enterDoes(
	query: string,
	number: string,
	hits: readonly Hit[],
	chosen: Chosen | null
): EnterDoes {
	const hit = chosen ? hits[chosen.index] : undefined;
	if (hit) return chosen?.call && hit.number ? { do: 'call', number: hit.number } : { do: 'open', hit };
	if (number) return { do: 'call', number };
	const best = query.trim() ? hits[0] : undefined;
	return best ? { do: 'open', hit: best } : { do: 'none' };
}
