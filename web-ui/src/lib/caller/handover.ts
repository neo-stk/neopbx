/**
 * The running call as one that can be handed on: the team list, the
 * contacts and the person page offer Transfer with it instead of Call.
 */

import type { PresenceEntry } from '#lib/api/presence.ts';
import type { CallSnapshot } from '#lib/softphone/types.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';
import { presenceOf } from './people.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { formatPhone } from '#lib/i18n/format.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { ui, upCalls } from './ui.svelte.ts';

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

/** The call a row's Transfer was asked about already */
let asked = '';

/**
 * Transfer from a row of a list. It stands where Call stood a moment
 * before, so the first one of a call asks: nobody gives a caller away by
 * habit. What happened then says the note (ui.sendNow).
 */
export async function transferFromRow(call: CallSnapshot, number: string, name: string): Promise<void> {
	if (asked !== call.id) {
		const who = caller.nameOf(call.remote.number, call.remote.name) || formatPhone(call.remote.number);
		const yes = await confirm({
			title: t('caller.person.transfer_to', { name }),
			message: who,
			confirmLabel: t('caller.call.transfer')
		});
		if (!yes) return;
		asked = call.id;
	}
	// The call may have ended while the question stood
	if (transferable()?.id === call.id) ui.sendNow(call, number, name);
}
