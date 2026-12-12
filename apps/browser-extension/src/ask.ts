/**
 * Asking before a call that a page started. A page decides where its links
 * go and what they say, and it can restyle or move the extension's own
 * links, so the first call to a number from a site waits until the person
 * has seen the number the extension parsed (never the page's text) in the
 * extension's own window (confirm.html) and chosen Call. After that, the
 * same number on the same site calls at once until the browser closes.
 * Emergency numbers always ask, as in the desktop app (apps/desktop/src/numbers.ts).
 */

import { isEmergencyNumber } from '../../desktop/src/numbers.ts';
import type { CallOutcome } from './calling.ts';

export { isEmergencyNumber };

/** A call waiting for the person's answer. */
export interface Pending {
	number: string;
	/** The origin of the page, "" when there is none */
	site: string;
	emergency: boolean;
	/** The tab that asked, for the line on the page afterwards */
	tab: number;
	/** When it was asked, in milliseconds */
	at: number;
}

/** What the extension keeps while the browser runs (chrome.storage.session). */
export interface Session {
	get(keys: string[]): Promise<Record<string, unknown>>;
	set(values: Record<string, unknown>): Promise<void>;
	remove(keys: string[]): Promise<void>;
}

export interface AskDeps {
	session: Session;
	/** Opens the confirmation window for a pending call. */
	open(id: string): Promise<void>;
	call(number: string): Promise<CallOutcome>;
	newId(): string;
	now(): number;
	/** Whether a number is an emergency number of the server; the numbers of every country without it */
	emergency?(number: string): Promise<boolean>;
}

async function emergencyOf(number: string, d: AskDeps): Promise<boolean> {
	return d.emergency ? d.emergency(number) : isEmergencyNumber(number);
}

/** How long the confirmation window can wait for an answer. */
export const ASK_LIFETIME_MS = 5 * 60_000;
/** How many site and number pairs it remembers. */
export const REMEMBER_MAX = 200;
const REMEMBERED = 'asked_ok';
const PREFIX = 'ask:';

function pair(site: string, number: string): string {
	return `${site} ${number}`;
}

async function remembered(s: Session): Promise<string[]> {
	const got = (await s.get([REMEMBERED]))[REMEMBERED];
	return Array.isArray(got) ? got.filter((x): x is string => typeof x === 'string') : [];
}

/**
 * Places a call from a page, or opens the confirmation window first. Answers
 * the outcome of the call, or null when the person is asked.
 */
export async function callFromPage(
	number: string,
	site: string,
	tab: number,
	d: AskDeps
): Promise<CallOutcome | null> {
	const emergency = await emergencyOf(number, d);
	if (!emergency && site && (await remembered(d.session)).includes(pair(site, number))) return d.call(number);
	return ask(number, site, tab, d);
}

/** Opens the confirmation window, whatever was remembered. */
export async function ask(number: string, site: string, tab: number, d: AskDeps): Promise<null> {
	const id = d.newId();
	const p: Pending = { number, site, emergency: await emergencyOf(number, d), tab, at: d.now() };
	await d.session.set({ [PREFIX + id]: p });
	await d.open(id);
	return null;
}

function valid(v: unknown, now: number): v is Pending {
	if (typeof v !== 'object' || v === null) return false;
	const p = v as Partial<Pending>;
	return (
		typeof p.number === 'string' &&
		typeof p.site === 'string' &&
		typeof p.emergency === 'boolean' &&
		typeof p.tab === 'number' &&
		typeof p.at === 'number' &&
		now - p.at < ASK_LIFETIME_MS &&
		now >= p.at
	);
}

/** The pending call the window shows, or null when it is answered or too old. */
export async function pendingCall(id: string, d: Pick<AskDeps, 'session' | 'now'>): Promise<Pending | null> {
	const v = (await d.session.get([PREFIX + id]))[PREFIX + id];
	return valid(v, d.now()) ? v : null;
}

/**
 * The person's answer. A pending call is answered once: Call places it and
 * remembers the site and number (never an emergency number), Cancel drops it.
 */
export async function answer(
	id: string,
	approve: boolean,
	d: AskDeps
): Promise<{ pending: Pending; outcome: CallOutcome | null } | null> {
	const p = await pendingCall(id, d);
	await d.session.remove([PREFIX + id]);
	if (!p) return null;
	if (!approve) return { pending: p, outcome: null };
	if (!p.emergency && p.site) {
		const list = (await remembered(d.session)).filter((x) => x !== pair(p.site, p.number));
		list.push(pair(p.site, p.number));
		await d.session.set({ [REMEMBERED]: list.slice(-REMEMBER_MAX) });
	}
	return { pending: p, outcome: await d.call(p.number) };
}
