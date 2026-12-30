/**
 * When the last item on page 2 of live chat widgets, visitors or blocks
 * disappears, the page moves back to the last page that still has rows
 * instead of stranding the admin on an empty page 2.
 */
import { cleanup, render, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import LiveChatPage from '../../../src/routes/(console)/admin/messaging/live-chat/+page.svelte';

const nav = vi.hoisted(() => ({
	url: new URL('http://pbx.example.org/admin/messaging/live-chat?page=2'),
	goto: vi.fn()
}));

vi.mock('$app/state', () => ({
	page: {
		get url() {
			return nav.url;
		}
	}
}));

vi.mock('$app/navigation', () => ({
	goto: (...args: unknown[]) => nav.goto(...args)
}));

vi.mock('#lib/state/session.svelte.ts', () => ({
	can: () => true,
	canWrite: () => true,
	session: { raw: null, nav: [], impersonation: null }
}));

const livechatApi = vi.hoisted(() => ({
	listWidgets: vi.fn(async () => ({ items: [], total: 50 })),
	listVisitors: vi.fn(async () => ({ items: [], total: 50, blocked_missed: 0 })),
	listBlocks: vi.fn(async () => ({ items: [], total: 50 })),
	listBusyWidgets: vi.fn(async () => ({ items: [], total: 0 })),
	deleteWidget: vi.fn(),
	deleteBlock: vi.fn(),
	renewWidgetKey: vi.fn()
}));
vi.mock('#lib/api/livechat.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/livechat.ts')>()),
	...livechatApi
}));

vi.mock('#lib/api/departments.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/departments.ts')>()),
	allDepartments: vi.fn(async () => [])
}));

vi.mock('#lib/api/trunks.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/trunks.ts')>()),
	listDestinations: vi.fn(async () => [])
}));

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	nav.goto.mockReset();
	livechatApi.listWidgets.mockReset().mockResolvedValue({ items: [], total: 50 });
	livechatApi.listVisitors.mockReset().mockResolvedValue({ items: [], total: 50, blocked_missed: 0 });
	livechatApi.listBlocks.mockReset().mockResolvedValue({ items: [], total: 50 });
});

afterEach(() => {
	cleanup();
});

test('clamps back to page 1 when widgets page 2 is empty after deletion', async () => {
	nav.url = new URL('http://pbx.example.org/admin/messaging/live-chat?page=2');
	render(LiveChatPage);
	await waitFor(() => expect(livechatApi.listWidgets).toHaveBeenCalledOnce());
	await waitFor(() =>
		expect(nav.goto).toHaveBeenCalledWith('/admin/messaging/live-chat', { replace: true, reset: false })
	);
});

test('clamps back to page 1 when blocks page 2 is empty after lifting a block', async () => {
	nav.url = new URL('http://pbx.example.org/admin/messaging/live-chat?tab=blocks&page=2');
	render(LiveChatPage);
	await waitFor(() => expect(livechatApi.listBlocks).toHaveBeenCalledOnce());
	await waitFor(() =>
		expect(nav.goto).toHaveBeenCalledWith('/admin/messaging/live-chat?tab=blocks', {
			replace: true,
			reset: false
		})
	);
});

test('clamps back to page 1 when visitors page 2 is empty', async () => {
	nav.url = new URL('http://pbx.example.org/admin/messaging/live-chat?tab=visitors&page=2');
	render(LiveChatPage);
	await waitFor(() => expect(livechatApi.listVisitors).toHaveBeenCalledOnce());
	await waitFor(() =>
		expect(nav.goto).toHaveBeenCalledWith('/admin/messaging/live-chat?tab=visitors', {
			replace: true,
			reset: false
		})
	);
});
