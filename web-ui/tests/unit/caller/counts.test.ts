import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const { getUnread, listMyBoxes } = vi.hoisted(() => ({ getUnread: vi.fn(), listMyBoxes: vi.fn() }));
vi.mock('#lib/api/chat.ts', async (original) => ({ ...(await original<object>()), getUnread }));
vi.mock('#lib/api/voicemail.ts', async (original) => ({ ...(await original<object>()), listMyBoxes }));

import { counts } from '#lib/caller/counts.svelte.ts';
import { dispatch } from '#lib/shell/live-events.svelte.ts';

beforeEach(() => {
	vi.useFakeTimers();
	getUnread.mockResolvedValue({ messages: 3 });
	listMyBoxes.mockResolvedValue({ items: [{ id: '1', new_messages: 2 }] });
});
afterEach(() => {
	vi.useRealTimers();
});

// #3098: an idle page asked for both whenever somebody came online or typed
it('asks only for the count an event changes, once for a burst', async () => {
	const stop = counts.follow();
	await vi.advanceTimersByTimeAsync(1000);
	const asked = async (...types: string[]) => {
		getUnread.mockClear();
		listMyBoxes.mockClear();
		for (const type of types) dispatch({ type });
		await vi.advanceTimersByTimeAsync(1000);
		return [getUnread.mock.calls.length, listMyBoxes.mock.calls.length];
	};
	expect(await asked('chat.online', 'chat.typing', 'trunk.status')).toEqual([0, 0]);
	expect(await asked('chat.message', 'chat.message', 'chat.typing')).toEqual([1, 0]);
	expect(await asked('chat.read')).toEqual([1, 0]);
	expect(await asked('voicemail.message_created', 'voicemail.box_updated')).toEqual([0, 1]);
	expect(await asked('chat.conversation', 'voicemail.message_deleted')).toEqual([1, 1]);
	expect(await asked('resync')).toEqual([1, 1]);
	expect([counts.chats, counts.voicemails]).toEqual([3, 2]);
	stop();
	expect(await asked('resync')).toEqual([0, 0]);
});
