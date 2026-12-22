import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import { setCsrfToken, setUnauthorizedHandler } from '../../../src/lib/api/client.ts';
import {
	POLL_MS,
	markAllRead,
	markRead,
	notifications,
	onConsoleEvent,
	resetNotifications,
	safeLink,
	startNotifications
} from '../../../src/lib/shell/notifications.svelte.ts';

let hidden = false;
let status = 200;
const fetchMock = vi.fn();

function json(body: unknown, code = 200): Response {
	return new Response(JSON.stringify(body), {
		status: code,
		headers: { 'Content-Type': 'application/json' }
	});
}

const ITEMS = [
	{
		id: 'n2',
		kind: 'voicemail',
		icon: 'email',
		title: 'New voicemail from +49 30 23125100',
		detail: '38 seconds',
		link: '/voicemail',
		read: false,
		created_at: '2026-12-05T09:41:12.000Z'
	},
	{
		id: 'n1',
		kind: 'missed_call',
		icon: 'history',
		title: 'Missed call from +49 30 23125199',
		detail: '',
		link: '/calls',
		read: true,
		created_at: '2026-12-05T08:02:55.000Z'
	}
];

const listCalls = () =>
	fetchMock.mock.calls.filter(([url]) => String(url).startsWith('/api/notifications?')).length;

beforeEach(() => {
	hidden = false;
	status = 200;
	Object.defineProperty(document, 'visibilityState', {
		configurable: true,
		get: () => (hidden ? 'hidden' : 'visible')
	});
	vi.useFakeTimers();
	fetchMock.mockReset();
	fetchMock.mockImplementation(async (url: string) => {
		if (status !== 200)
			return json({ success: false, error: 'Unauthorized', code: 'session_required' }, status);
		if (url.startsWith('/api/notifications?'))
			return json({ success: true, data: { items: ITEMS, total: 2, limit: 10, offset: 0, unread: 7 } });
		return json({ success: true });
	});
	vi.stubGlobal('fetch', fetchMock);
	setUnauthorizedHandler(() => {});
	resetNotifications();
});

afterEach(() => {
	resetNotifications();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

function setHidden(h: boolean) {
	hidden = h;
	document.dispatchEvent(new Event('visibilitychange'));
}

describe('polling', () => {
	test('loads at start and every 30 s; the count is the server’s', async () => {
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		expect(listCalls()).toBe(1);
		expect(fetchMock.mock.calls[0]![0]).toBe('/api/notifications?limit=10&offset=0');
		expect(notifications.unread).toBe(7);
		expect(notifications.items.map((i) => i.id)).toEqual(['n2', 'n1']);
		expect(notifications.items[1]!.read).toBe(true);
		await vi.advanceTimersByTimeAsync(POLL_MS * 2);
		expect(listCalls()).toBe(3);
	});

	test('makes no requests while the tab is hidden, and loads when it is shown', async () => {
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		setHidden(true);
		await vi.advanceTimersByTimeAsync(POLL_MS * 5);
		expect(listCalls()).toBe(1);
		setHidden(false);
		await vi.advanceTimersByTimeAsync(0);
		expect(listCalls()).toBe(2);
	});

	test('stops after a 401 (the sign-in page takes over)', async () => {
		const signedOut = vi.fn();
		setUnauthorizedHandler(signedOut);
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		status = 401;
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(listCalls()).toBe(2);
		expect(signedOut).toHaveBeenCalledWith('session_required');
		expect(notifications.failed).toBe(true);
		await vi.advanceTimersByTimeAsync(POLL_MS * 20);
		setHidden(true);
		setHidden(false);
		await vi.advanceTimersByTimeAsync(POLL_MS * 2);
		expect(listCalls()).toBe(2);
	});
});

describe('read state', () => {
	test('mark one read: POST with the CSRF token, one fewer unread', async () => {
		setCsrfToken('tok-123');
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		await markRead('n2');
		const call = fetchMock.mock.calls.find(([url]) => String(url).includes('/read'))!;
		expect(call[0]).toBe('/api/notifications/n2/read');
		expect(call[1]).toMatchObject({
			method: 'POST',
			headers: expect.objectContaining({ 'X-CSRF-Token': 'tok-123' })
		});
		expect(notifications.unread).toBe(6);
		expect(notifications.items[0]!.read).toBe(true);
		// Already read: no request
		fetchMock.mockClear();
		await markRead('n2');
		expect(fetchMock).not.toHaveBeenCalled();
	});

	test('mark all read', async () => {
		setCsrfToken('tok-123');
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		await markAllRead();
		const call = fetchMock.mock.calls.find(([url]) => String(url) === '/api/notifications/read-all')!;
		expect(call[1]).toMatchObject({
			method: 'POST',
			headers: expect.objectContaining({ 'X-CSRF-Token': 'tok-123' })
		});
		expect(notifications.unread).toBe(0);
		expect(notifications.items.every((i) => i.read)).toBe(true);
	});
});

describe('console events', () => {
	test('a notification event loads the list again; other events do not', async () => {
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		const before = listCalls();
		onConsoleEvent({ type: 'call_state', id: 'c1' });
		await vi.advanceTimersByTimeAsync(0);
		expect(listCalls()).toBe(before);
		onConsoleEvent({ type: 'notification', id: 'n3' });
		await vi.advanceTimersByTimeAsync(0);
		expect(listCalls()).toBe(before + 1);
	});
});

describe('answers', () => {
	test('an answer in another shape keeps what was shown and says the list failed', async () => {
		startNotifications();
		await vi.advanceTimersByTimeAsync(0);
		fetchMock.mockImplementation(async () => json({ success: true, items: ITEMS, unread_count: 7 }));
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(notifications.failed).toBe(true);
		expect(notifications.items.map((i) => i.id)).toEqual(['n2', 'n1']);
	});
});

describe('links', () => {
	test('links from the server stay inside the console', () => {
		expect(safeLink('javascript:alert(1)')).toBe('/');
		expect(safeLink('//evil.example/x')).toBe('/');
		expect(safeLink('/\\evil.example')).toBe('/');
		expect(safeLink('https://evil.example/x')).toBe('/');
		expect(safeLink('/\t/evil.example')).toBe('/');
		expect(safeLink('/\n/evil.example')).toBe('/');
		expect(safeLink('')).toBe('/');
		expect(safeLink('/voicemail?id=3')).toBe('/voicemail?id=3');
	});
});
