/**
 * Sign out after asking, from the account menu or the search: this tab
 * forgets everything and goes to the sign-in page, and the other tabs
 * leave too.
 */

import { t } from '#lib/i18n/i18n.svelte.ts';
import { link } from '#lib/nav.ts';
import { whenPageMayLeave } from '#lib/state/keep-page.ts';
import { clearSession } from '#lib/state/session.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { toast } from '#lib/ui/toasts.svelte.ts';
import { browserPushSubscription, forgetPush } from '#lib/webcaller/push.ts';
import { logout } from './api.ts';
import { resetLiveEvents } from './live-events.svelte.ts';
import { resetNotifications } from './notifications.svelte.ts';
import { broadcastExpired, stopGuard } from './session-guard.svelte.ts';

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
	// An emergency call goes on until one of its parties ends it, and the
	// session with it (#2840)
	await new Promise<void>((go) => whenPageMayLeave(go));
	let next: string;
	try {
		// A session from a provider that signs out there too continues at the provider
		next = (await logout())?.provider_sign_out_url || link('/login');
	} catch {
		toast.error(t('errors.logout_failed'));
		return;
	}
	// This browser gets no more calls of the person who left it (#464)
	await forgetPush(browserPushSubscription);
	stopGuard();
	resetLiveEvents();
	resetNotifications();
	broadcastExpired('logout');
	clearSession();
	location.assign(next);
}
