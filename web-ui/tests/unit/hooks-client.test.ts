import { beforeEach, describe, expect, test, vi } from 'vitest';
import type { HandleClientError } from '@sveltejs/kit/hooks';

let handleError: HandleClientError;
let logged: unknown[][];

beforeEach(async () => {
	// A fresh module each time: whether the page is being left is its own
	vi.resetModules();
	sessionStorage.clear();
	({ handleError } = await import('../../src/hooks.client.ts'));
	logged = [];
	vi.spyOn(console, 'error').mockImplementation((...args) => {
		logged.push(args);
	});
});

const event = { params: {}, route: { id: '/(console)/users' }, url: new URL('http://localhost/users') };
const unknown = (error: unknown) =>
	handleError({ kind: 'unknown', error, event } as Parameters<HandleClientError>[0]);

const notLoaded = [
	new TypeError(
		'error loading dynamically imported module: http://localhost/_ui/immutable/nodes/50.mRu3I1nA.js'
	),
	new TypeError(
		'Failed to fetch dynamically imported module: http://localhost/_ui/immutable/chunks/DFyL9aUm.js'
	),
	new Error('Unable to preload CSS for http://localhost/_ui/immutable/assets/50.Bi9Zg_57.css')
];

/** The browser starts to leave; with keep, a listener keeps the page, as SvelteKit's does for a cancelled navigation */
function leave(keep = false) {
	const cancel = (e: Event) => e.preventDefault();
	if (keep) addEventListener('beforeunload', cancel);
	dispatchEvent(new Event('beforeunload', { cancelable: true }));
	removeEventListener('beforeunload', cancel);
}

describe('the client error hook', () => {
	test('logs what goes wrong on a page that stays', async () => {
		for (const error of [...notLoaded, new Error('boom')]) await unknown(error);
		expect(logged).toEqual([...notLoaded, new Error('boom')].map((e) => [e]));
	});

	test('says nothing of code that did not arrive because the browser leaves the page', async () => {
		leave();
		for (const error of notLoaded) await unknown(error);
		expect(logged).toEqual([]);
	});

	test('still logs other errors while the page is left', async () => {
		leave();
		const boom = new Error('boom');
		await unknown(boom);
		expect(logged).toEqual([[boom]]);
	});

	test('logs again once the page stays after all', async () => {
		leave(true);
		await new Promise((r) => setTimeout(r));
		await unknown(notLoaded[0]);
		leave();
		dispatchEvent(new Event('pageshow'));
		await unknown(notLoaded[1]);
		expect(logged).toEqual([[notLoaded[0]], [notLoaded[1]]]);
	});

	test('loads a page whose code did not arrive once more, then says the connection dropped (#1908)', async () => {
		const [nodeMissing, chunkMissing, cssMissing] = notLoaded as [TypeError, TypeError, Error];
		expect(await unknown(cssMissing)).toEqual({ message: cssMissing.message, connection: 'retrying' });
		// Back within the window: no loop, the page says so
		expect(await unknown(nodeMissing)).toEqual({ message: nodeMissing.message, connection: 'dropped' });
		// Another page loads once more by itself
		const other = { ...event, url: new URL('http://localhost/phone') };
		const answer = await handleError({ kind: 'unknown', error: chunkMissing, event: other } as Parameters<
			typeof handleError
		>[0]);
		expect(answer).toEqual({ message: chunkMissing.message, connection: 'retrying' });
	});

	test('never loads the page again by itself while a call is up or changes are unsaved', async () => {
		const { keepPage } = await import('../../src/lib/state/keep-page.ts');
		const [, , cssMissing] = notLoaded as [TypeError, TypeError, Error];
		const release = keepPage();
		expect(await unknown(cssMissing)).toEqual({ message: cssMissing.message, connection: 'dropped' });
		expect(await unknown(cssMissing)).toEqual({ message: cssMissing.message, connection: 'dropped' });
		// Once nothing keeps it, the page loads once more by itself: the kept page used no retry
		release();
		expect(await unknown(cssMissing)).toEqual({ message: cssMissing.message, connection: 'retrying' });
	});

	test('answers nothing of its own for other errors', async () => {
		expect(await unknown(new Error('boom'))).toBeUndefined();
	});

	test('leaves app and framework errors to SvelteKit, as before', async () => {
		await handleError({
			kind: 'app',
			error: { message: 'Not found' },
			event
		} as Parameters<HandleClientError>[0]);
		expect(logged).toEqual([]);
	});
});
