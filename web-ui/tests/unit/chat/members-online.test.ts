/**
 * The members sheet follows chat.online (#524): a member whose first tab
 * opens shows as online without a reload, and offline when the last closes.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import MembersSheet from '../../../src/lib/chat/MembersSheet.svelte';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { dispatch } from '#lib/shell/live-events.svelte.ts';
import { conv } from './fixtures.ts';

const person = vi.hoisted(() => ({ username: '', online: false, last_read_id: '0', joined_at: null }));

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
	]),
	setMemberRole: vi.fn(async () => [
		{ ...person, id: '1', name: 'Clara Fernhill', role: 'admin' },
		{ ...person, id: '5', name: 'Ben Schulz', role: 'owner' },
		{ ...person, id: '6', name: 'Mira Novak', role: 'member' }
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

test('whoever hands the group on has only an admin’s actions left', async () => {
	render(MembersSheet, {
		conversation: conv({ id: '2', kind: 'group', title: 'Support team', role: 'owner' }),
		me: '1',
		onclose: () => {}
	});
	await fireEvent.click(await screen.findByRole('button', { name: /Ben Schulz/ }));
	await fireEvent.click(await screen.findByRole('menuitem', { name: en.chat.make_owner }));
	await fireEvent.click(await screen.findByRole('button', { name: /Mira Novak/ }));
	expect(await screen.findByRole('menuitem', { name: en.chat.remove_member_ellipsis })).toBeInTheDocument();
	expect(screen.queryByRole('menuitem', { name: en.chat.make_owner })).toBeNull();
	expect(screen.queryByRole('button', { name: /Ben Schulz/ })).toBeNull();
});
