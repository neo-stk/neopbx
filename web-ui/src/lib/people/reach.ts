/**
 * The People page without DOM: the list's view in the address, the words
 * and tone of a person's reach, the line under a name, and how a live
 * event changes a person (docs/people.md). The reach rule is the server's
 * (console/routes/people): a person is reachable when a device of their
 * extension that is on is registered.
 */

import {
	FLAGS,
	type Engine,
	type PeopleFlag,
	type Person,
	type PersonDevice,
	type Reach,
	type ReachCounts
} from '#lib/api/people.ts';
import { STATUS_KEY } from '#lib/forwarding/forwarding.ts';
import { kindKey } from '#lib/webcaller/owndevices.ts';

export type ReachFilter = '' | 'unreachable' | 'no_device';

/** The list's view in the address: ?q= ?department= ?reach= ?flag= ?page= */
/** The orders of the list; '' is by name */
export const PEOPLE_SORTS = ['', 'extension', '-last_sign_in'] as const;
export type PeopleSort = (typeof PEOPLE_SORTS)[number];

export interface PeopleView {
	q: string;
	department: string;
	reach: ReachFilter;
	flag: '' | PeopleFlag;
	sort: PeopleSort;
	page: number;
}

export function peopleViewFromParams(p: Pick<URLSearchParams, 'get'>): PeopleView {
	const reach = p.get('reach');
	const page = Number(p.get('page'));
	return {
		q: (p.get('q') ?? '').trim(),
		department: /^\d+$/.test(p.get('department') ?? '') ? (p.get('department') ?? '') : '',
		reach: reach === 'unreachable' || reach === 'no_device' ? reach : '',
		flag: (FLAGS as readonly string[]).includes(p.get('flag') ?? '') ? (p.get('flag') as PeopleFlag) : '',
		sort: PEOPLE_SORTS.find((s) => s === p.get('sort')) ?? '',
		page: Number.isInteger(page) && page > 1 ? page : 1
	};
}

export function peopleViewSearch(view: PeopleView): string {
	const p = new URLSearchParams();
	if (view.q) p.set('q', view.q);
	if (view.department) p.set('department', view.department);
	if (view.reach) p.set('reach', view.reach);
	if (view.flag) p.set('flag', view.flag);
	if (view.sort) p.set('sort', view.sort);
	if (view.page > 1) p.set('page', String(view.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

type Tone = 'good' | 'warning' | 'neutral';

/** The words of a reach and its tone; the label keys are literal for the language test */
export const REACH: Readonly<Record<Reach, { key: string; tone: Tone }>> = {
	reachable: { key: 'people.reach_reachable', tone: 'good' },
	unreachable: { key: 'people.reach_unreachable', tone: 'warning' },
	no_device: { key: 'people.reach_no_device', tone: 'warning' },
	no_extension: { key: 'people.reach_no_extension', tone: 'neutral' },
	extension_off: { key: 'people.reach_extension_off', tone: 'warning' },
	disabled: { key: 'people.reach_disabled', tone: 'neutral' },
	unknown: { key: 'people.reach_unknown', tone: 'neutral' }
};

/** The person's state at the end of a row: what a caller meets now */
export function personState(p: Person): { key: string; tone: Tone } {
	if (p.reach === 'reachable' || p.reach === 'unknown') {
		const line = p.presence?.line ?? '';
		if (line === 'on_call' || line === 'calling' || line === 'on_hold')
			return { key: 'people.state_on_call', tone: 'neutral' };
		if (line === 'ringing') return { key: 'people.state_ringing', tone: 'neutral' };
		const status = p.presence?.status ?? '';
		if (p.reach === 'reachable' && status && status !== 'available' && status in STATUS_KEY)
			return { key: STATUS_KEY[status as keyof typeof STATUS_KEY], tone: 'neutral' };
	}
	return REACH[p.reach];
}

/** The word of a device (a key): its kind, or the kind of the person's own client */
export function deviceWord(d: Pick<PersonDevice, 'kind' | 'client_kind'>): string {
	return kindKey(d as Parameters<typeof kindKey>[0]);
}

/** The kinds of the devices that are on, once each, for the line under a name */
export function deviceWords(devices: readonly PersonDevice[]): string[] {
	const out: string[] = [];
	for (const d of devices) {
		if (!d.enabled) continue;
		const w = deviceWord(d);
		if (!out.includes(w)) out.push(w);
	}
	return out;
}

/** The reach of a person after their devices changed, by the server's rule */
export function reachOf(p: Person, engine: Engine): Reach {
	if (p.user.status === 'disabled') return 'disabled';
	if (!p.extension) return p.reach === 'unknown' ? 'unknown' : 'no_extension';
	if (!p.devices) return 'unknown';
	if (!p.extension.enabled) return 'extension_off';
	const on = p.devices.filter((d) => d.enabled);
	if (!on.length) return 'no_device';
	if (engine !== 'connected') return 'unknown';
	return on.some((d) => d.state === 'online') ? 'reachable' : 'unreachable';
}

/** The counts after one person's reach changed */
export function recount(counts: ReachCounts, from: Reach, to: Reach): ReachCounts {
	if (from === to) return counts;
	const next = { ...counts };
	if (from === 'reachable' || from === 'unreachable' || from === 'no_device')
		next[from] = Math.max(0, next[from] - 1);
	if (to === 'reachable' || to === 'unreachable' || to === 'no_device') next[to] += 1;
	return next;
}

/**
 * A console event applied to one person: a device registered or not, the
 * extension's line, its status. Answers the changed person, or null when
 * the event is not about them.
 */
export function applyEvent(p: Person, event: Record<string, unknown>, engine: Engine): Person | null {
	const x = p.extension;
	if (!x) return null;
	if (event.type === 'device.registration') {
		const d = event.device as { id?: string; extension_id?: string; registered?: boolean } | undefined;
		if (!d || d.extension_id !== x.id || !p.devices) return null;
		const state = d.registered ? 'online' : 'offline';
		if (!p.devices.some((dev) => dev.id === d.id && dev.state !== state)) return null;
		const devices = p.devices.map((dev) => (dev.id === d.id ? { ...dev, state } : dev)) as PersonDevice[];
		const next = { ...p, devices };
		return { ...next, reach: reachOf(next, engine) };
	}
	if (event.type === 'extension.presence') {
		const e = event.extension as { id?: string; state?: string } | undefined;
		if (!e || e.id !== x.id || !p.presence || p.presence.line === e.state) return null;
		return { ...p, presence: { ...p.presence, line: e.state ?? '' } };
	}
	if (event.type === 'extension.status') {
		const s = event.status as { extension_id?: string; status?: string; message?: string } | undefined;
		if (!s || s.extension_id !== x.id || !p.presence) return null;
		return { ...p, presence: { ...p.presence, status: s.status ?? '', status_message: s.message ?? '' } };
	}
	return null;
}

/** The list's rows and its counts, and whether the server must count again */
export interface ListUpdate {
	/** Set when a row on the page changed; rows and counts are new then */
	changed: boolean;
	rows: Person[];
	counts: ReachCounts;
	/** The page cannot say what the event changed: ask the server again */
	reload: boolean;
}

/**
 * A console event applied to the list: the rows on the page change in
 * place, and the counts with them when the page holds everyone they count.
 * The counts cover every person of the search and department, the page
 * only some of them, so a registration of someone not on the page, or a
 * reach that changes under a reach filter (the row may leave or join the
 * list), needs the server's answer: reload is set then.
 */
export function applyListEvent(
	rows: readonly Person[],
	counts: ReachCounts,
	event: Record<string, unknown>,
	engine: Engine,
	reachFilter: ReachFilter
): ListUpdate {
	let changed = false;
	let reachChanged = false;
	let next = counts;
	const out = rows.map((p) => {
		const q = applyEvent(p, event, engine);
		if (!q) return p;
		changed = true;
		if (q.reach !== p.reach) reachChanged = true;
		next = recount(next, p.reach, q.reach);
		return q;
	});
	let reload = false;
	if (event.type === 'device.registration') {
		const ext = (event.device as { extension_id?: unknown } | undefined)?.extension_id;
		const onPage = rows.some((p) => p.extension?.id === ext);
		const pageHoldsEveryone = !reachFilter && rows.length === counts.everyone;
		reload = (!onPage && !pageHoldsEveryone) || (reachChanged && !!reachFilter);
	}
	return { changed, rows: out, counts: next, reload };
}

export type Mark = 'good' | 'live' | 'away' | 'warn' | 'warn-ring' | 'off';

/** The mark on a person's initials: on a call, available, another status, or why calls do not reach them */
export function markOf(p: Person): Mark {
	const key = personState(p).key;
	if (key === 'people.state_on_call' || key === 'people.state_ringing') return 'live';
	if (p.reach === 'reachable') return p.presence && p.presence.status !== 'available' ? 'away' : 'good';
	if (p.reach === 'unreachable') return 'warn';
	if (p.reach === 'no_device' || p.reach === 'extension_off') return 'warn-ring';
	return 'off';
}
