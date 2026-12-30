/**
 * Typing a multi-word search in the caller's chat list keeps trailing spaces
 * and new letters while the debounced search updates chat.search.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import CallerChatList from '../../../src/lib/caller/CallerChatList.svelte';
import { callerChat } from '../../../src/lib/caller/chat.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://pbx.example.org/phone/chat') } }));
vi.mock('#lib/state/session.svelte.ts', () => ({
	can: () => false,
	session: { raw: null, nav: [] }
}));

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	vi.useFakeTimers();
	setStrings('en', 'ltr', en as unknown as Strings);
	callerChat.state.search = '';
	callerChat.state.conversations = [];
	callerChat.state.listLoading = false;
	callerChat.state.listError = null;
	vi.spyOn(callerChat.state, 'loadList').mockResolvedValue(undefined);
});

afterEach(() => {
	vi.useRealTimers();
	cleanup();
	vi.restoreAllMocks();
	callerChat.state.search = '';
});

test('typing a space between words in chat search does not lose the space after the debounce fires', async () => {
	render(CallerChatList);
	await fireEvent.click(screen.getByRole('button', { name: en.chat.search_conversations }));
	const input = screen.getByRole('searchbox', { name: en.chat.search_conversations }) as HTMLInputElement;
	await fireEvent.input(input, { target: { value: 'Anna ' } });
	vi.advanceTimersByTime(250);
	flushSync();
	expect(input.value).toBe('Anna ');
});
