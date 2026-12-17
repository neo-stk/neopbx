/**
 * The members sheet follows chat.online (#524): a member whose first tab
 * opens shows as online without a reload, and offline when the last closes.
 */
import { render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import MembersSheet from '../../../src/lib/chat/MembersSheet.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { dispatch } from '#lib/shell/live-events.svelte.ts';
import { conv } from './fixtures.ts';

vi.mock('#lib/api/chat.ts', async (original) => ({
	...(await original<typeof import('#lib/api/chat.ts')>()),
	listMembers: vi.fn(async () => [
		{
			id: '1',
			username: 'e2e_owner',
			name: 'Clara Fernhill',
			role: 'owner',
			online: true,
			last_read_id: '0',
			joined_at: null
		},
		{
			id: '5',
			username: 'ben',
			name: 'Ben Schulz',
			role: 'member',
			online: false,
			last_read_id: '0',
			joined_at: null
		}
	])
}));

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

test("a member's tab opening and closing shows at once", async () => {
	render(MembersSheet, {
		conversation: conv({ id: '2', kind: 'group', title: 'Support team' }),
		me: '1',
		onclose: () => {}
	});
	await screen.findByText('Ben Schulz');
	// Clara's tab is open, Ben's is not
	const marks = () => screen.getAllByRole('img').map((e) => e.getAttribute('aria-label'));
	expect(marks()).toEqual(['A tab is open', 'No tab open']);
	dispatch({ type: 'chat.online', chat: { account_id: '5', online: true } });
	await waitFor(() => expect(marks()).toEqual(['A tab is open', 'A tab is open']));
	dispatch({ type: 'chat.online', chat: { account_id: '5', online: false } });
	await waitFor(() => expect(marks()).toEqual(['A tab is open', 'No tab open']));
});
