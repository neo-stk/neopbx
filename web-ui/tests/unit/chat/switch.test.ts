/**
 * Going from one conversation to the next, in the console's chat and in the
 * web caller's: what was typed, attached or begun stays with the
 * conversation it was made in.
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { ChatFile } from '../../../src/lib/api/chat.ts';
import { callerChat } from '../../../src/lib/caller/chat.svelte.ts';
import CallerChat from '../../../src/routes/(caller)/phone/chat/+page.svelte';
import ChatView from '../../../src/lib/chat/ChatView.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { conv, msg } from './fixtures.ts';
import { goto, page } from './page.svelte.ts';

vi.mock('$app/state', () => import('./page.svelte.ts'));
vi.mock('$app/navigation', () => import('./page.svelte.ts'));
const api = vi.hoisted(() => ({
	getConversation: vi.fn(),
	listConversations: vi.fn(),
	listMessages: vi.fn(),
	getPreferences: vi.fn(),
	sendMessage: vi.fn(),
	sendTyping: vi.fn(),
	uploadFile: vi.fn(),
	deleteConversation: vi.fn(),
	declineConversation: vi.fn()
}));
vi.mock('#lib/api/chat.ts', async (orig) => ({
	...(await orig<typeof import('#lib/api/chat.ts')>()),
	...api
}));
const dialogs = vi.hoisted(() => ({ confirm: vi.fn() }));
vi.mock('#lib/ui/dialogs.svelte.ts', async (orig) => ({
	...(await orig<typeof import('#lib/ui/dialogs.svelte.ts')>()),
	...dialogs
}));

const elbe = conv({ id: '7', title: 'Project Elbe', can: { ...conv().can, delete: true } });
const havel = conv({ id: '8', title: 'Project Havel' });
const plan: ChatFile = {
	id: 'f1',
	name: 'plan.pdf',
	media_type: 'application/pdf',
	size_bytes: 1024
} as ChatFile;

/** Lets a promise be answered later */
function later<T>() {
	let resolve!: (v: T) => void;
	const promise = new Promise<T>((done) => (resolve = done));
	return { promise, resolve };
}

beforeEach(async () => {
	// jsdom scrolls nothing
	Element.prototype.scrollTo = () => undefined;
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	for (const f of Object.values(api)) f.mockReset();
	dialogs.confirm.mockReset();
	api.getConversation.mockImplementation(async (id: string) => (id === '7' ? elbe : havel));
	api.listConversations.mockResolvedValue({ items: [elbe, havel], total: 2 });
	api.listMessages.mockImplementation(async (id: string) => ({
		items: [msg(id + '1', { conversation_id: id, body: `Hello ${id}` })],
		has_more: false,
		total: 1
	}));
	api.getPreferences.mockResolvedValue({ digest_mail: false, digest_minutes: 0, file_types: ['.pdf'] });
	api.sendTyping.mockResolvedValue(undefined);
	api.sendMessage.mockImplementation(async (id: string) => msg(id + '9', { conversation_id: id }));
	await goto('/chat');
});
afterEach(() => cleanup());

const field = (title: string) =>
	screen.findByRole('textbox', { name: `Message to ${title}` }) as Promise<HTMLTextAreaElement>;

function pick(container: HTMLElement) {
	const input = container.querySelector('input[type=file]') as HTMLInputElement;
	Object.defineProperty(input, 'files', { value: [new File(['x'], 'plan.pdf')], configurable: true });
	return fireEvent.change(input);
}

describe('the console’s chat', () => {
	test('keeps a draft per conversation', async () => {
		await goto('/chat?c=7');
		render(ChatView, { base: '/chat' });
		await fireEvent.input(await field('Project Elbe'), { target: { value: 'Only for us' } });
		await goto('/chat?c=8');
		const other = await field('Project Havel');
		expect(other.value).toBe('');
		await fireEvent.keyDown(other, { key: 'Enter' });
		expect(api.sendMessage).not.toHaveBeenCalled();
		await goto('/chat?c=7');
		expect((await field('Project Elbe')).value).toBe('Only for us');
	});

	test('keeps a file that arrives late in the conversation it was picked in', async () => {
		const upload = later<ChatFile>();
		api.uploadFile.mockReturnValue(upload.promise);
		await goto('/chat?c=7');
		const { container } = render(ChatView, { base: '/chat' });
		await field('Project Elbe');
		await pick(container);
		await goto('/chat?c=8');
		const other = await field('Project Havel');
		upload.resolve(plan);
		await fireEvent.input(other, { target: { value: 'Hi' } });
		await fireEvent.keyDown(other, { key: 'Enter' });
		await waitFor(() => expect(api.sendMessage).toHaveBeenCalledOnce());
		expect(api.sendMessage.mock.calls[0]).toMatchObject(['8', { body: 'Hi', file_ids: undefined }]);
		await goto('/chat?c=7');
		await field('Project Elbe');
		expect(screen.getByText('plan.pdf')).toBeInTheDocument();
	});

	test('a confirmed delete is for the conversation the question was about', async () => {
		const answer = later<boolean>();
		dialogs.confirm.mockReturnValue(answer.promise);
		api.deleteConversation.mockResolvedValue({});
		await goto('/chat?c=7');
		render(ChatView, { base: '/chat' });
		await field('Project Elbe');
		await fireEvent.click(screen.getByRole('button', { name: en.chat.conversation_actions }));
		await fireEvent.click(screen.getByRole('menuitem', { name: new RegExp(en.chat.delete_ellipsis) }));
		await goto('/chat?c=8');
		await field('Project Havel');
		api.listConversations.mockClear();
		answer.resolve(true);
		await waitFor(() => expect(api.deleteConversation).toHaveBeenCalledExactlyOnceWith('7'));
		await waitFor(() => expect(api.listConversations).toHaveBeenCalled());
		expect(page.url.search).toBe('?c=8');
	});

	test('closes the conversation that was deleted', async () => {
		dialogs.confirm.mockResolvedValue(true);
		api.deleteConversation.mockResolvedValue({});
		await goto('/chat?c=7');
		render(ChatView, { base: '/chat' });
		await field('Project Elbe');
		await fireEvent.click(screen.getByRole('button', { name: en.chat.conversation_actions }));
		await fireEvent.click(screen.getByRole('menuitem', { name: new RegExp(en.chat.delete_ellipsis) }));
		await waitFor(() => expect(page.url.search).toBe(''));
	});
});

describe('the web caller’s chat', () => {
	async function open(id: string) {
		await goto(`/phone/chat?c=${id}`);
		await callerChat.state.select(id, '');
	}

	test('keeps a file that arrives late out of the next chat', async () => {
		const upload = later<ChatFile>();
		api.uploadFile.mockReturnValue(upload.promise);
		callerChat.accept = '.pdf';
		callerChat.state.conversations = [elbe, havel];
		await open('7');
		const { container } = render(CallerChat);
		await fireEvent.input(await field('Project Elbe'), { target: { value: 'Only for us' } });
		await pick(container);
		await open('8');
		const other = await field('Project Havel');
		upload.resolve(plan);
		await fireEvent.input(other, { target: { value: 'Hi' } });
		await fireEvent.keyDown(other, { key: 'Enter' });
		await waitFor(() => expect(api.sendMessage).toHaveBeenCalledOnce());
		expect(api.sendMessage.mock.calls[0]).toMatchObject(['8', { body: 'Hi', file_ids: undefined }]);
		expect(screen.queryByText('plan.pdf')).toBeNull();
	});

	test.each(['delete', 'decline'] as const)('a slow %s leaves the next chat open', async (what) => {
		const answer = later<object>();
		const call = what === 'delete' ? api.deleteConversation : api.declineConversation;
		call.mockReturnValue(answer.promise);
		callerChat.state.conversations = [{ ...elbe, can: { ...elbe.can, [what]: true } }, havel];
		api.getConversation.mockImplementation(async (id: string) =>
			callerChat.state.conversations.find((c) => c.id === id)
		);
		await open('7');
		render(CallerChat);
		await field('Project Elbe');
		await fireEvent.click(screen.getByRole('button', { name: en.chat.conversation_actions }));
		if (what === 'delete') {
			await fireEvent.click(screen.getByRole('button', { name: en.chat.delete_ellipsis }));
			await fireEvent.click(screen.getByRole('button', { name: en.chat.delete }));
		} else await fireEvent.click(screen.getByRole('button', { name: en.chat.decline }));
		await waitFor(() => expect(call).toHaveBeenCalledExactlyOnceWith('7'));
		await open('8');
		const other = await field('Project Havel');
		await fireEvent.input(other, { target: { value: 'Hi' } });
		api.listConversations.mockClear();
		answer.resolve({ ...elbe, can: { ...elbe.can, write: false } });
		await waitFor(() => expect(api.listConversations).toHaveBeenCalled());
		expect(page.url.search).toBe('?c=8');
		expect(other.value).toBe('Hi');
	});

	test('keeps the draft when the open chat changes on the server', async () => {
		callerChat.state.conversations = [elbe, havel];
		await open('7');
		render(CallerChat);
		const mine = await field('Project Elbe');
		await fireEvent.input(mine, { target: { value: 'Half a sentence' } });
		callerChat.state.replace({ ...elbe, unread_count: 1 });
		await new Promise((done) => setTimeout(done, 0));
		expect(mine.value).toBe('Half a sentence');
	});
});
