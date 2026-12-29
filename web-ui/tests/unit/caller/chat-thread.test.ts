/**
 * An open conversation in the web caller while messages arrive, and what
 * the chat loads once for every conversation.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import CallerChatThread from '../../../src/lib/caller/CallerChatThread.svelte';
import { callerChat } from '../../../src/lib/caller/chat.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { conv, msg } from '../chat/fixtures.ts';

const api = vi.hoisted(() => ({ listPeople: vi.fn(), getPreferences: vi.fn(), sendMessage: vi.fn() }));
vi.mock('#lib/api/chat.ts', async (importOriginal) => ({
	...(await importOriginal<typeof import('#lib/api/chat.ts')>()),
	...api
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => import('../chat/page.svelte.ts'));

beforeEach(() => setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]));

test('a message that arrives leaves the draft, and the extension of the other side is not asked for again', async () => {
	const peer = { id: '3', name: 'Lea Brandt', username: 'lea' };
	api.listPeople.mockResolvedValue({ items: [{ ...peer, extension: '201' }], total: 1 });
	const c = conv({ kind: 'direct', peer });
	const s = callerChat.state;
	s.conversations = [c];
	s.selectedId = c.id;
	s.current = c;
	s.messages = [];
	s.threadLoading = false;
	s.threadError = null;
	render(CallerChatThread);
	const field = screen.getByRole('textbox');
	await fireEvent.input(field, { target: { value: 'On my way' } });
	s.replace({ ...c, peer: { ...peer }, unread_count: 1 });
	await tick();
	expect(field).toHaveValue('On my way');
	expect(api.listPeople).toHaveBeenCalledOnce();
});

test('the accepted files are asked for again after a failure', async () => {
	api.getPreferences.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ file_types: ['pdf'] });
	const leave = callerChat.acquire();
	await waitFor(() => expect(api.getPreferences).toHaveBeenCalledOnce());
	await tick();
	leave();
	const again = callerChat.acquire();
	await waitFor(() => expect(callerChat.accept).toContain('pdf'));
	again();
	callerChat.acquire()();
	expect(api.getPreferences).toHaveBeenCalledTimes(2);
});

test('what is typed while a message is being sent stays in the field', async () => {
	const c = conv({ kind: 'group' });
	const s = callerChat.state;
	s.conversations = [c];
	s.selectedId = c.id;
	s.current = c;
	s.messages = [];
	let answer: (m: unknown) => void = () => undefined;
	api.sendMessage.mockReturnValue(new Promise((r) => (answer = r)));
	render(CallerChatThread);
	const field = screen.getByRole('textbox');
	await fireEvent.input(field, { target: { value: 'On my way' } });
	await fireEvent.keyDown(field, { key: 'Enter' });
	await fireEvent.input(field, { target: { value: 'On my way, five minutes' } });
	answer(msg('9', { body: 'On my way' }));
	await waitFor(() => expect(field).toHaveValue(', five minutes'));
	expect(api.sendMessage.mock.calls[0]?.[1]).toMatchObject({ body: 'On my way' });
});
