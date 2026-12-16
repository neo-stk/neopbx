import type { HandleClientError } from '@sveltejs/kit/hooks';
import { pageKept } from '#lib/state/keep-page.ts';

/**
 * Whether the browser has started to leave the page: from beforeunload
 * until the page shows again. A beforeunload listener that keeps the page
 * (SvelteKit's, when a beforeNavigate callback cancels) calls it off.
 */
let leaving = false;
addEventListener('beforeunload', (e) => {
	leaving = true;
	setTimeout(() => {
		if (e.defaultPrevented) leaving = false;
	});
});
addEventListener('pageshow', () => {
	leaving = false;
});

/** The messages of a page's code that did not arrive, in Firefox, Chromium, Safari and Vite's CSS preload */
const codeDidNotLoad = /dynamically imported module|Importing a module script failed|Unable to preload CSS/;

/** How long a page that loaded once more by itself is not loaded again by itself */
const RETRY_WINDOW_MS = 30_000;
const RETRY_KEY = 'neopbx.loadRetry';

/**
 * Whether the page at href may load once more by itself: not when it did
 * within the last RETRY_WINDOW_MS, so a connection that stays down ends in
 * the page that says so instead of a loop. Session storage that does not
 * work allows no retry.
 */
function mayRetry(href: string): boolean {
	try {
		const last = JSON.parse(sessionStorage.getItem(RETRY_KEY) ?? 'null') as {
			href: string;
			at: number;
		} | null;
		if (last && last.href === href && Date.now() - last.at < RETRY_WINDOW_MS) return false;
		sessionStorage.setItem(RETRY_KEY, JSON.stringify({ href, at: Date.now() }));
		return true;
	} catch {
		return false;
	}
}

/**
 * Logs what went wrong, as SvelteKit does without this hook, except the
 * code that did not arrive because the browser is leaving the page:
 * Firefox cancels the downloads of a page it leaves, and the page still
 * hears of the failed imports before it goes. Nothing is wrong then.
 *
 * A page whose own code (a script or stylesheet of the page) did not
 * arrive otherwise, as when the network changes while it loads (Chromium's
 * ERR_NETWORK_CHANGED, #1908), loads once more by itself, as SvelteKit
 * does after a new version; when that fails too, the page says that the
 * connection dropped and offers to try again. The server is fine then.
 * It never loads again by itself while a call is up in this tab or a page
 * has unsaved changes (keep-page.ts): it says that the connection dropped
 * at once, and the call stays up under that page.
 */
export const handleError: HandleClientError = ({ kind, error, event }) => {
	if (kind !== 'unknown') return;
	if (error instanceof Error && codeDidNotLoad.test(error.message)) {
		if (leaving) return;
		console.error(error);
		const href = event.url.href;
		if (!pageKept() && mayRetry(href)) {
			location.assign(href);
			return { message: error.message, connection: 'retrying' };
		}
		return { message: error.message, connection: 'dropped' };
	}
	console.error(error);
};
