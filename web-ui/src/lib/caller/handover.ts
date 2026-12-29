/**
 * The running call as one that can be handed on: the team list, the
 * contacts and the person page offer Transfer with it (TransferButton),
 * always beside the place of Call, never in it.
 */

import type { PresenceEntry } from '#lib/api/presence.ts';
import { sameNumber } from '#lib/softphone/owncalls.ts';
import type { CallSnapshot } from '#lib/softphone/types.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { sameOutside } from './party.ts';
import { presenceOf } from './people.ts';
import { ui, upCalls } from './ui.svelte.ts';

/** The call is with the emergency service: the person stays on it, so nothing hands it on */
export function isEmergency(c: CallSnapshot): boolean {
	if (caller.ownCallOf(c)?.emergency) return true;
	return c.direction === 'outgoing' && !!caller.phone?.phone.emergencyNumberOf?.(c.remote.number);
}

/** The call Transfer would send on now: it talks, it is alone, and it is no fax and no emergency call; else null */
export function transferable(): CallSnapshot | null {
	const up = upCalls(caller.phone?.snapshot ?? null);
	const c = up[0];
	if (up.length !== 1 || !c || !['active', 'held', 'remote_held'].includes(c.state)) return null;
	return caller.ownCallOf(c)?.kind === 'fax' || isEmergency(c) ? null : c;
}

/** Whether one of the numbers is that of somebody on a call here: they are neither called nor given the call */
export function onTheLine(numbers: readonly string[]): boolean {
	return upCalls(caller.phone?.snapshot ?? null).some((c) => {
		const far = caller.ownCallOf(c)?.remote;
		return [c.remote.number, far?.extension ?? '', far?.number ?? ''].some(
			(on) => !!on && numbers.some((n) => !!n && (sameNumber(n, on) || sameOutside(n, on)))
		);
	});
}

/**
 * Whether a call can go to a colleague: not in do not disturb, unless the
 * emergency service may be on the call; then only the call itself rings
 * them, no call from this phone (`ask` is false).
 */
export function takesCall(call: CallSnapshot, c: PresenceEntry | null): { now: boolean; ask: boolean } {
	if (!c || presenceOf(c).mark !== 'dnd') return { now: true, ask: true };
	return { now: caller.ownCallOf(call)?.may_be_callback === true, ask: false };
}

/** Calls can go out from here now: registered, and no second call is up yet */
export function canCall(): boolean {
	const snap = caller.phone?.snapshot ?? null;
	return snap?.registration === 'registered' && upCalls(snap).length < 2;
}

/** Sends the call on, unless it ended while the menu stood open */
export function transferNow(call: CallSnapshot, number: string, name: string): void {
	if (transferable()?.id === call.id) ui.sendNow(call, number, name);
}

/** Calls them first, while the caller waits */
export function askFirst(call: CallSnapshot, number: string): void {
	if (transferable()?.id === call.id) void ui.askFirst(call, number);
}
