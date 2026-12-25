/**
 * The session ended while an emergency call is up in this tab (#2598): the
 * call goes on until somebody hangs up, and everything else of the session
 * ends now. The web caller's layout shows the call alone while `shown`
 * (lib/caller/EmergencyOnly.svelte); the page leaves after the call.
 */

import { emergencyHere, whenPageMayLeave } from '#lib/state/keep-page.ts';

class SessionOver {
	shown = $state(false);
	/** The person signed out during the call (sign-out.ts): the server still takes its phone socket back after a lost connection */
	signedIn = false;
}

export const sessionOver = new SessionOver();

let go: () => void = () => undefined;

/** Leaves for the sign-in page now, or once no emergency call is up here; the last way out given counts. */
export function leaveForGood(leave: () => void, signedIn = false): void {
	if (!emergencyHere()) {
		leave();
		return;
	}
	go = leave;
	if (sessionOver.shown) return;
	sessionOver.signedIn = signedIn;
	sessionOver.shown = true;
	whenPageMayLeave(() => go());
}
