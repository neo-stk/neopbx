/**
 * Sign out after asking, from the account menu or the search: this tab
 * forgets everything and goes to the sign-in page, and the other tabs
 * leave too.
 */

import { ApiError } from '#lib/api/client.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { emergencyHere } from '#lib/state/keep-page.ts';
import { clearSession } from '#lib/state/session.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { toast } from '#lib/ui/toasts.svelte.ts';
import { browserPushSubscription, forgetPush } from '#lib/webcaller/push.ts';
import { logout } from './api.ts';
import { resetLiveEvents } from './live-events.svelte.ts';
import { resetNotifications } from './notifications.svelte.ts';
import { broadcastExpired, stopGuard } from './session-guard.svelte.ts';
import { leaveForGood } from './session-over.svelte.ts';

/** What runs before the session ends: the web caller ends its calls (#1834). */
const beforeSignOut = new Set<() => Promise<void>>();

/**
 * Runs fn after the person confirmed the sign-out and before the session
 * ends, and waits for it. Returns the function that takes it out again.
 */
export function onSignOut(fn: () => Promise<void>): () => void {
	beforeSignOut.add(fn);
	return () => beforeSignOut.delete(fn);
}

export async function signOut(): Promise<void> {
	const label = t('user_menu.sign_out');
	const ok = await confirm({ title: label, message: t('auth.logout_confirm'), confirmLabel: label });
	if (!ok) return;
	// The server closes the web caller's socket with the session: its
	// calls end first, while their hang-ups can still go out
	await Promise.allSettled([...beforeSignOut].map((fn) => fn()));
	if (emergencyHere()) {
		signOutAfterCall();
		return;
	}
	let next: string;
	try {
		// A session from a provider that signs out there too continues at the provider
		next = (await logout())?.provider_sign_out_url || link('/login');
	} catch {
		toast.error(t('errors.logout_failed'));
		return;
	}
	await leave(next);
}

async function leave(next: string): Promise<void> {
	// This browser gets no more calls of the person who left it (#464)
	await forgetPush(browserPushSubscription);
	stopGuard();
	resetLiveEvents();
	resetNotifications();
	broadcastExpired('logout');
	clearSession();
	location.assign(next);
}

/** How often, and how far apart, the sign-out after an emergency call is tried */
const LOGOUT_TRIES = 5;
const LOGOUT_WAIT_MS = 2000;

/**
 * The sign-out during an emergency call (#2598): the page shows that call
 * alone at once. The session ends on the server when the call is over or the
 * page goes: until then the call can change from Wi-Fi to mobile data, and
 * its hang-up still arrives.
 */
function signOutAfterCall(): void {
	const gone = () => void logout(true).catch(() => undefined);
	window.addEventListener('pagehide', gone);
	leaveForGood(() => {
		void (async () => {
			let next = link('/login');
			for (let i = 1; i <= LOGOUT_TRIES; i++) {
				try {
					next = (await logout())?.provider_sign_out_url || next;
					break;
				} catch (err) {
					// Over already: the server ended it meanwhile
					if (err instanceof ApiError && err.status === 401) break;
					if (i < LOGOUT_TRIES) await new Promise((r) => setTimeout(r, LOGOUT_WAIT_MS));
				}
			}
			window.removeEventListener('pagehide', gone);
			await leave(next);
		})();
	}, true);
}
