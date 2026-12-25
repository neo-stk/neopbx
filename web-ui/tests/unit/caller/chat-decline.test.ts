/**
 * Decline in the web caller's chat (#523): a chat a queue offers the agent
 * shows Decline beside Take; Decline asks the server to hand it on and the
 * chat leaves the list, as in the console.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallerChatThread from '../../../src/lib/caller/CallerChatThread.svelte';
import { callerChat } from '../../../src/lib/caller/chat.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import type { ChatConversation } from '../../../src/lib/api/chat.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { conv } from '../chat/fixtures.ts';
import { page } from '../chat/page.svelte.ts';

const api = vi.hoisted(() => ({
	declineConversation: vi.fn(),
	listConversations: vi.fn()
}));
vi.mock('#lib/api/chat.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/chat.ts')>()),
	declineConversation: api.declineConversation,
	listConversations: api.listConversations
}));
const nav = vi.hoisted(() => ({ goto: vi.fn() }));
vi.mock('$app/navigation', () => ({ goto: nav.goto }));
vi.mock('$app/state', () => import('../chat/page.svelte.ts'));

type Strings = Parameters<typeof setStrings>[2];

function waiting(offered: boolean): ChatConversation {
	const base = conv();
	return conv({
		kind: 'external',
		title: 'Visitor',
		state: 'waiting',
		channel: 'web',
		destination_name: 'Support',
		member_count: 0,
		role: '',
		offered_to_me: offered,
		// As the server answers an agent who may take it: answering takes it too
		can: { ...base.can, write: true, leave: false, take: true, decline: offered }
	});
}

function open(c: ChatConversation) {
	page.url = new URL(`http://localhost/phone/chat?c=${c.id}`);
	const s = callerChat.state;
	s.conversations = [c];
	s.selectedId = c.id;
	s.current = c;
	s.messages = [];
	s.threadLoading = false;
	s.threadError = null;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	ui.notice = '';
	api.declineConversation.mockReset();
	api.listConversations.mockReset();
	nav.goto.mockReset();
});

test('a waiting chat the agent may take but is not offered shows Take without Decline', () => {
	open(waiting(false));
	render(CallerChatThread, { side: true });
	expect(screen.getByRole('button', { name: en.chat.take })).toBeInTheDocument();
	expect(screen.queryByRole('button', { name: en.chat.decline })).toBeNull();
	// The composer stays: answering takes the chat
	expect(screen.getByRole('textbox')).toBeInTheDocument();
});

test('Decline on an offered chat hands it on and the chat leaves the list', async () => {
	const c = waiting(true);
	open(c);
	api.declineConversation.mockResolvedValue({
		...c,
		offered_to_me: false,
		can: { ...c.can, write: false, take: false, decline: false }
	});
	api.listConversations.mockResolvedValue({ items: [], total: 0 });
	render(CallerChatThread, { side: true });
	expect(screen.getByText(/offered to you/)).toBeInTheDocument();
	expect(screen.getByRole('button', { name: en.chat.take })).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: en.chat.decline }));
	expect(api.declineConversation).toHaveBeenCalledExactlyOnceWith('7');
	await waitFor(() => expect(ui.notice).toBe(en.chat.declined));
	await waitFor(() => expect(callerChat.state.conversations).toEqual([]));
	expect(nav.goto).toHaveBeenCalledOnce();
	expect(String(nav.goto.mock.calls[0]?.[0])).not.toContain('c=7');
});
