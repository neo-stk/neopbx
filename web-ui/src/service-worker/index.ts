/// <reference no-default-lib="true"/>
/// <reference lib="esnext" />
/// <reference lib="webworker" />
/**
 * The web caller's service worker (docs/web-push.md):
 *
 * - caches the app's shell (its built files, the static files and the
 *   phone page) and answers them from the cache; a page of the web caller
 *   opens from the cache when the network is gone. Nothing from the API is
 *   ever cached.
 * - shows a push message from the server as a notification: "a call is
 *   coming", "missed" (same tag, so it replaces the first) or a test.
 * - on a click on a call, brings back an open tab of the app and tells it
 *   which call to take, or opens /phone?answer=<call id>.
 *
 * The decisions are in lib/webcaller/sw-logic.ts, where the unit tests
 * run them.
 */
import { version } from '$app/env';
import { assets, immutable } from '$app/manifest';
import {
	cacheable,
	ENGLISH_TEXTS,
	shownInPage,
	isAppPage,
	notificationFor,
	readPush,
	type SwTexts
} from '../lib/webcaller/sw-logic.ts';

const sw = self as unknown as ServiceWorkerGlobalScope;
const CACHE = 'neopbx-shell-' + version;
const TEXTS = 'neopbx-texts';
const scope = new URL(sw.registration.scope);
const SHELL_PAGE = scope.pathname + 'phone';
// The manifest's paths are relative to the base: under the scope here
const ASSETS = new Set(
	[...immutable, ...assets]
		.map((f) => scope.pathname + f.path.replace(/^\//, ''))
		.filter((f) => !f.endsWith('.gz') && !f.endsWith('.br'))
);

sw.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			const cache = await caches.open(CACHE);
			await cache.addAll([...ASSETS]);
			// The page: the server answers every page of the app with it
			const page = await fetch(SHELL_PAGE, { credentials: 'omit', cache: 'no-store' });
			if (page.ok) await cache.put(SHELL_PAGE, page);
			await sw.skipWaiting();
		})()
	);
});

sw.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			for (const key of await caches.keys()) if (key !== CACHE && key !== TEXTS) await caches.delete(key);
			await sw.clients.claim();
		})()
	);
});

sw.addEventListener('fetch', (event) => {
	const req = event.request;
	const url = new URL(req.url);
	if (cacheable(url, scope.origin, ASSETS, req.method)) {
		event.respondWith((async () => (await caches.match(url.pathname, { cacheName: CACHE })) ?? fetch(req))());
		return;
	}
	if (req.mode === 'navigate' && isAppPage(url, scope.origin, scope.pathname)) {
		event.respondWith(
			(async () => {
				try {
					return await fetch(req);
				} catch (err) {
					const shell = await caches.match(SHELL_PAGE, { cacheName: CACHE });
					if (shell) return shell;
					throw err;
				}
			})()
		);
	}
});

async function texts(): Promise<SwTexts> {
	try {
		const res = await (await caches.open(TEXTS)).match('texts');
		if (res) return { ...ENGLISH_TEXTS, ...((await res.json()) as Partial<SwTexts>) };
	} catch {
		/* the English ones */
	}
	return ENGLISH_TEXTS;
}

sw.addEventListener('message', (event) => {
	const data = event.data as { type?: string; texts?: Partial<SwTexts> } | null;
	if (data?.type !== 'texts' || !data.texts) return;
	event.waitUntil(
		caches
			.open(TEXTS)
			.then((c) =>
				c.put(
					'texts',
					new Response(JSON.stringify(data.texts), { headers: { 'Content-Type': 'application/json' } })
				)
			)
	);
});

sw.addEventListener('push', (event) => {
	let data: unknown;
	try {
		data = event.data?.json();
	} catch {
		data = null;
	}
	const m = readPush(data) ?? { type: 'call' as const };
	event.waitUntil(
		(async () => {
			const spec = notificationFor(
				m,
				await texts(),
				scope.pathname,
				scope.pathname + 'img/brand/app-icon-192.png'
			);
			await sw.registration.showNotification(spec.title, spec.options);
			// A visible web caller tab says it in the page already (#1564)
			const windows = await sw.clients.matchAll({ type: 'window', includeUncontrolled: true });
			if (shownInPage(m, windows, scope.pathname)) {
				for (const n of await sw.registration.getNotifications({ tag: spec.options.tag })) n.close();
			}
		})()
	);
});

sw.addEventListener('notificationclick', (event) => {
	event.notification.close();
	const data = (event.notification.data ?? {}) as { url?: string; call_id?: string | null };
	const target = new URL(data.url ?? scope.pathname + 'phone', scope.origin);
	event.waitUntil(
		(async () => {
			const windows = await sw.clients.matchAll({ type: 'window', includeUncontrolled: true });
			// Only a tab of the web caller takes the call by message; a
			// console tab goes to the address, which takes it from there
			const isPhone = (w: WindowClient) => new URL(w.url).pathname.startsWith(scope.pathname + 'phone');
			const phone = windows.find(isPhone);
			if (phone && data.call_id) {
				await phone.focus();
				phone.postMessage({ type: 'answer', call_id: data.call_id });
				return;
			}
			// The browser refuses to send a tab elsewhere that this worker does
			// not control, as one loaded with shift and reload: a new one opens
			const controlled = await sw.clients.matchAll({ type: 'window' });
			const open = controlled.find(isPhone) ?? controlled[0];
			if (open) {
				await open.focus();
				if ('navigate' in open) await open.navigate(target.href);
				return;
			}
			await sw.clients.openWindow(target.href);
		})()
	);
});
