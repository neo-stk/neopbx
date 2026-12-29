/**
 * The running call as one that can be handed on: the team list, the
 * contacts and the person page offer Transfer with it instead of Call.
 */

import type { PresenceEntry } from '#lib/api/presence.ts';
import type { CallSnapshot } from '#lib/softphone/types.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { presenceOf } from './people.ts';
import { upCalls } from './ui.svelte.ts';

/** The call Transfer would send on now: it talks, it is alone, and it is no fax; else null */
export function transferable(): CallSnapshot | null {
	const up = upCalls(caller.phone?.snapshot ?? null);
	const c = up[0];
	if (up.length !== 1 || !c || !['active', 'held', 'remote_held'].includes(c.state)) return null;
	return caller.ownCallOf(c)?.kind === 'fax' ? null : c;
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
