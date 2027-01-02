/**
 * Calls with the emergency service. The person stays on such a call:
 * nothing here hands it on, joins it with somebody by a transfer or parks
 * it, and only their own Hold puts it on hold. Another call beside it asks
 * first (Softphone.askBeside). A call back from the
 * service is a call like any other here (may_be_callback, docs/forwarding.md).
 */

import type { CallSnapshot } from '#lib/softphone/types.ts';
import { caller } from '#lib/webcaller/caller.svelte.ts';

/** The call went to the emergency service, as the server says or, before it did, as its number does */
export function isEmergency(c: CallSnapshot): boolean {
	if (caller.ownCallOf(c)?.emergency) return true;
	return c.direction === 'outgoing' && !!caller.phone?.phone.emergencyNumberOf?.(c.remote.number);
}

/** One of the calls here is with the emergency service */
export function emergencyUp(): boolean {
	return !!caller.phone?.snapshot.calls.some(
		(c) => c.state !== 'ended' && c.state !== 'ringing_in' && isEmergency(c)
	);
}
