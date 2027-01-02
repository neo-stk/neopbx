/**
 * When loading the caller profile or chat people list fails, CallList,
 * Settings > Status and NewChatSheet show an error (and retry where
 * applicable) instead of an infinite spinner or "No people found".
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import CallList from '../../../src/lib/caller/CallList.svelte';
import NewChatSheet from '../../../src/lib/caller/NewChatSheet.svelte';
import Status from '../../../src/lib/caller/settings/Status.svelte';
import { recent } from '../../../src/lib/caller/recent.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';

vi.mock('$app/state', () => ({ page: { url: new URL('http://pbx.example.org/phone/recent') } }));
vi.mock('#lib/state/session.svelte.ts', () => ({
	can: () => false,
	session: { raw: null, nav: [] }
}));

const chatApi = vi.hoisted(() => ({
	listPeople: vi.fn(),
	listSMSNumbers: vi.fn(async () => []),
	startConversation: vi.fn()
}));
vi.mock('#lib/api/chat.ts', () => chatApi);

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	caller.profile = null;
	caller.profileFailed = false;
	recent.state = 'loading';
	chatApi.listPeople.mockReset();
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	caller.profile = null;
	caller.profileFailed = false;
	recent.state = 'loading';
});

test('CallList shows an error with Retry instead of infinite loading when profile load fails', async () => {
	caller.profileFailed = true;
	const retry = vi.spyOn(caller, 'loadProfile').mockResolvedValue(undefined);
	render(CallList);
	expect(screen.getByText(en.forwarding.load_failed)).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: en.errors.try_again }));
	expect(retry).toHaveBeenCalledOnce();
});

test('Settings > Status shows an error with Retry instead of infinite loading when profile load fails', async () => {
	caller.profileFailed = true;
	const retry = vi.spyOn(caller, 'loadProfile').mockResolvedValue(undefined);
	render(Status);
	expect(screen.getByText(en.forwarding.load_failed)).toBeVisible();
	await fireEvent.click(screen.getByRole('button', { name: en.errors.try_again }));
	expect(retry).toHaveBeenCalledOnce();
});

test('NewChatSheet shows an error instead of No people found when listPeople fails', async () => {
	chatApi.listPeople.mockRejectedValue(new Error('network down'));
	render(NewChatSheet, { open: true, onclose: vi.fn(), onstarted: vi.fn() });
	await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent(en.chat.people_failed));
	expect(screen.queryByText(en.chat.no_people)).toBeNull();
	expect(screen.queryByText(en.chat.no_people_found)).toBeNull();
});
