/**
 * Who rings now in each ring group, from the console's ring_group.call
 * events (#319, docs/live-events.md): by group, by call, the member
 * extension ids that ring. A call drops out once it is answered or over;
 * after a resync nothing is known, so nothing shows until the next event.
 */

import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

export type RingingNow = Readonly<Record<string, Readonly<Record<string, readonly string[]>>>>;

/** The state after an event; the same object when the event changes nothing */
export function applyRingGroupCall(now: RingingNow, e: ConsoleEvent): RingingNow {
	if (e.type === 'resync') return Object.keys(now).length ? {} : now;
	if (e.type !== 'ring_group.call') return now;
	const c = e.ring_group_call as
		{ ring_group_id?: unknown; call_id?: unknown; state?: unknown; ringing?: unknown } | undefined;
	if (!c || typeof c.ring_group_id !== 'string' || typeof c.call_id !== 'string') return now;
	const group = c.ring_group_id;
	const call = c.call_id;
	const ringing = Array.isArray(c.ringing) ? c.ringing.filter((x): x is string => typeof x === 'string') : [];
	const calls: Record<string, readonly string[]> = Object.fromEntries(
		Object.entries(now[group] ?? {}).filter(([id]) => id !== call)
	);
	if (c.state === 'ringing' && ringing.length) calls[call] = ringing;
	const next: Record<string, Readonly<Record<string, readonly string[]>>> = Object.fromEntries(
		Object.entries(now).filter(([id]) => id !== group)
	);
	if (Object.keys(calls).length) next[group] = calls;
	return next;
}

/** The members that ring now in a group, each once, in the order they first ring */
export function ringingIn(now: RingingNow, groupId: string): string[] {
	const out: string[] = [];
	for (const ids of Object.values(now[groupId] ?? {})) {
		for (const id of ids) if (!out.includes(id)) out.push(id);
	}
	return out;
}
