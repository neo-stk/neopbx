// @vitest-environment node
/**
 * ChatState with the API on fakes: opening a conversation, sending with a
 * pending message, and what the live events change (a message of the open
 * conversation, one of another, typing, a conversation the reader lost).
 */
import { beforeEach, describe, expect, test, vi } from 'vitest';
import { conv, msg } from './fixtures.ts';

const api = vi.hoisted(() => ({
	listConversations: vi.fn(),
	getConversation: vi.fn(),
	listMessages: vi.fn(),
	markRead: vi.fn(),
	sendMessage: vi.fn(),
	sendTyping: vi.fn()
}));
vi.mock('../../../src/lib/api/chat.ts', () => api);

import { ApiError } from '../../../src/lib/api/client.ts';
import { ChatState } from '../../../src/lib/chat/chat.svelte.ts';

function page<T>(items: T[]) {
	return { items, total: items.length, limit: 50, offset: 0, has_more: false };
}

let looking = true;
const incoming = vi.fn();
const lost = vi.fn();

function state() {
	return new ChatState({ me: () => '1', looking: () => looking, onIncoming: incoming, onLost: lost });
}

beforeEach(() => {
	vi.clearAllMocks();
	looking = true;
	api.listConversations.mockResolvedValue(page([conv({ id: '7' }), conv({ id: '8', title: 'Support' })]));
	api.getConversation.mockImplementation(async (id: string) =>
		conv({ id, unread_count: 2, last_read_id: '0' })
	);
	api.listMessages.mockResolvedValue(page([msg('10'), msg('11')]));
	api.markRead.mockResolvedValue('11');
	api.sendTyping.mockResolvedValue(undefined);
});

describe('ChatState', () => {
	test('a flow post counts live just as on reload, but a system line does not', async () => {
		const chat = state();
		await chat.loadList('failed');
		const author = { kind: 'system', id: '', name: 'Orders' } as const;
		const post = msg('20', { author, body: 'Ready for collection' });
		const line = msg('21', { author, system: { code: 'joined', vars: {} } });
		for (const message of [post, line]) {
			chat.onEvent({ type: 'chat.message', chat: { conversation_id: '7', message_id: message.id, message } });
		}
		const live = chat.conversations.find((row) => row.id === '7')?.unread_count;
		api.listConversations.mockResolvedValueOnce(page([conv({ id: '7', unread_count: 1 })]));
		await chat.loadList('failed');
		expect(live).toBe(chat.conversations[0]?.unread_count);
		expect(incoming).toHaveBeenCalledTimes(1);
		expect(incoming.mock.calls[0]?.[0]).toEqual(post);
	});

	test('opening a conversation loads its messages and marks them read while the reader looks', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		expect(s.messages.map((m) => m.id)).toEqual(['10', '11']);
		expect(api.markRead).toHaveBeenCalledWith('7', '11');
		await vi.waitFor(() => expect(s.conversations.find((c) => c.id === '7')?.unread_count).toBe(0));
	});

	test('after a lost socket every message missed is read, also more than one answer holds', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		const all = Array.from({ length: 401 }, (_, i) => msg(String(12 + i)));
		api.listMessages.mockImplementation(async (_: string, q: { after_id?: string; limit: number }) =>
			page(all.filter((m) => Number(m.id) > Number(q.after_id)).slice(0, q.limit))
		);
		s.onEvent({ type: 'resync' });
		await vi.waitFor(() => expect(s.messages.at(-1)?.id).toBe('412'));
		expect(s.messages).toHaveLength(403);
		// A server that gives the same messages again is not asked forever
		let asked = 0;
		api.listMessages.mockImplementation(async (_: string, q: { after_id?: string; limit: number }) => {
			if (q.after_id && ++asked > 5) throw new Error('asked forever');
			return page(all.slice(-q.limit));
		});
		s.onEvent({ type: 'resync' });
		await vi.waitFor(() => expect(asked).toBeGreaterThan(0));
		await new Promise((r) => setTimeout(r, 20));
		expect(asked).toBe(1);
	});

	test('nothing is marked read while the tab is hidden', async () => {
		looking = false;
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		expect(api.markRead).not.toHaveBeenCalled();
	});

	test('older messages that fail to load say nothing in the conversation opened meanwhile', async () => {
		const s = state();
		await s.loadList('failed');
		api.listMessages.mockResolvedValue({ ...page([msg('10'), msg('11')]), has_more: true });
		await s.select('7', 'failed');
		let fail: (e: Error) => void = () => {};
		api.listMessages.mockReturnValueOnce(new Promise((_, reject) => (fail = reject)));
		const older = s.loadOlder('failed');
		await s.select('8', 'failed');
		fail(new Error('No connection'));
		await older;
		expect(s.threadError).toBeNull();
	});

	test('a sent message shows at once and the answer replaces it', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		let resolve: (m: unknown) => void = () => {};
		api.sendMessage.mockReturnValue(new Promise((r) => (resolve = r)));
		const sending = s.send({ body: 'On my way' });
		expect(s.messages.at(-1)?.id.startsWith('pending-')).toBe(true);
		const clientId = api.sendMessage.mock.calls[0]?.[1]?.client_id as string;
		expect(clientId).toMatch(/^c-/);
		resolve(
			msg('12', {
				body: 'On my way',
				author: { kind: 'account', id: '1', name: 'Clara' },
				client_id: clientId
			})
		);
		await sending;
		expect(s.messages.map((m) => m.id)).toEqual(['10', '11', '12']);
	});

	test('a message that went out before its answer came keeps saying so', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		let resolve: (m: unknown) => void = () => {};
		api.sendMessage.mockReturnValue(new Promise((r) => (resolve = r)));
		const sending = s.send({ body: 'On my way' });
		const queued = msg('12', {
			body: 'On my way',
			author: { kind: 'account', id: '1', name: 'Clara' },
			client_id: api.sendMessage.mock.calls[0]?.[1]?.client_id as string,
			direction: 'out',
			delivery: 'queued'
		});
		const sent = { ...queued, delivery: 'sent' };
		s.onEvent({ type: 'chat.message', chat: { conversation_id: '7', message_id: '12', message: sent } });
		resolve(queued);
		await sending;
		expect(s.messages.map((m) => [m.id, m.delivery]).at(-1)).toEqual(['12', 'sent']);
		expect(s.messages).toHaveLength(3);
	});

	test('a failed send takes the pending message away again', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		api.sendMessage.mockRejectedValue(new Error('refused'));
		await expect(s.send({ body: 'x' })).rejects.toThrow('refused');
		expect(s.messages.map((m) => m.id)).toEqual(['10', '11']);
	});

	test('a message of another conversation counts as unread and tells the reader', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		s.onEvent({
			type: 'chat.message',
			chat: {
				conversation_id: '8',
				message_id: '20',
				message: msg('20', { conversation_id: '8', body: 'Lunch?' })
			}
		});
		expect(s.conversations.find((c) => c.id === '8')?.unread_count).toBe(1);
		expect(s.conversations[0]?.id).toBe('8');
		expect(incoming).toHaveBeenCalledTimes(1);
		expect(s.messages.map((m) => m.id)).toEqual(['10', '11']);
		// The reader's own message elsewhere tells nobody
		s.onEvent({
			type: 'chat.message',
			chat: {
				conversation_id: '8',
				message: msg('21', { conversation_id: '8', author: { kind: 'account', id: '1', name: 'Clara' } })
			}
		});
		expect(incoming).toHaveBeenCalledTimes(1);
	});

	test('a message of the open conversation joins the thread, ends its typing and is read', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		s.onEvent({ type: 'chat.typing', chat: { conversation_id: '7', account_id: '2', name: 'Ben Schulz' } });
		expect(s.typing.get('2')?.name).toBe('Ben Schulz');
		api.markRead.mockClear();
		s.onEvent({ type: 'chat.message', chat: { conversation_id: '7', message: msg('12') } });
		expect(s.messages.map((m) => m.id)).toEqual(['10', '11', '12']);
		expect(s.typing.has('2')).toBe(false);
		expect(incoming).not.toHaveBeenCalled();
		await vi.waitFor(() => expect(api.markRead).toHaveBeenCalledWith('7', '12'));
	});

	test('typing of the reader itself and of other conversations is ignored', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		s.onEvent({ type: 'chat.typing', chat: { conversation_id: '7', account_id: '1', name: 'Clara' } });
		s.onEvent({ type: 'chat.typing', chat: { conversation_id: '8', account_id: '2', name: 'Ben' } });
		expect(s.typing.size).toBe(0);
	});

	test('a conversation the reader lost leaves the list and closes', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		api.getConversation.mockRejectedValue(new ApiError('gone', 404, { code: 'chat_conversation_not_found' }));
		s.onEvent({ type: 'chat.conversation', chat: { conversation_id: '7' } });
		await vi.waitFor(() => expect(s.current).toBeNull());
		expect(s.conversations.map((c) => c.id)).toEqual(['8']);
		expect(lost).toHaveBeenCalledTimes(1);
	});

	test('typing goes out at most every few seconds', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('7', 'failed');
		s.typed();
		s.typed();
		expect(api.sendTyping).toHaveBeenCalledTimes(1);
	});
});

describe('a conversation the reader lost', () => {
	test('goes from the list without asking the server', async () => {
		const s = state();
		await s.loadList('failed');
		await s.select('8', 'failed');
		api.getConversation.mockClear();
		s.onEvent({ type: 'chat.conversation', chat: { conversation_id: '8', gone: true } });
		expect(api.getConversation).not.toHaveBeenCalled();
		expect(s.conversations.map((c) => c.id)).toEqual(['7']);
		expect(s.current).toBeNull();
		expect(lost).toHaveBeenCalledTimes(1);
	});
});
