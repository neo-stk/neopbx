/**
 * Handing the running call on from the team list: Transfer asks how in a
 * small menu, stands beside the place of Call and never in it, and is not
 * there for an emergency call or for whoever is on the call already.
 */
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { PresenceEntry } from '../../../src/lib/api/presence.ts';
import ContactList from '../../../src/lib/caller/ContactList.svelte';
import { contacts } from '../../../src/lib/caller/contacts.svelte.ts';
import { canCall } from '../../../src/lib/caller/handover.ts';
import { numberParty } from '../../../src/lib/caller/party.ts';
import PersonPage from '../../../src/lib/caller/PersonPage.svelte';
import SheetHost from '../../../src/lib/caller/SheetHost.svelte';
import TeamList from '../../../src/lib/caller/TeamList.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import type { CallSnapshot } from '../../../src/lib/softphone/types.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('../../../src/lib/api/history.ts', () => ({
	listHistory: vi.fn(async () => ({ items: [], total: 0 }))
}));
vi.mock('../../../src/lib/caller/chat-peer.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/caller/chat-peer.ts')>()),
	phonebookEntryOf: vi.fn(async () => null)
}));

const person = (id: string, name: string, number: string, over = {}) =>
	({
		extension_id: id,
		name,
		number,
		numbers: [],
		status: 'available',
		status_message: '',
		line: 'idle',
		ringing: false,
		devices_online: 1,
		changed_at: '2026-12-07T09:00:00.000Z',
		...over
	}) as unknown as PresenceEntry;

const running = (number: string, direction = 'incoming') =>
	({
		id: 'c1',
		state: 'active',
		direction,
		remote: { number, name: '' },
		answered_at: 1
	}) as unknown as CallSnapshot;

function phone(...calls: CallSnapshot[]) {
	caller.phone = {
		snapshot: { registration: 'registered', device_id: 'd1', muted: false, calls },
		currentCall: calls[0] ?? null,
		phone: { emergencyNumberOf: (n: string) => (n === '112' ? '112' : null) }
	} as unknown as SoftphoneState;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	caller.colleagues = [
		person('1', 'Lea Brandt', '202'),
		person('2', 'Ben Schulz', '301'),
		person('3', 'Mira Novak', '300', { status: 'dnd' })
	];
	caller.colleaguesState = 'ready';
});
afterEach(() => {
	cleanup();
	caller.phone = null;
	caller.colleagues = [];
	vi.restoreAllMocks();
});

test('Transfer opens a menu; only a choice in it hands the call on', async () => {
	const send = vi.spyOn(ui, 'sendNow').mockReturnValue(undefined);
	const ask = vi.spyOn(ui, 'askFirst').mockResolvedValue(undefined);
	phone(running('+493023125417'));
	render(TeamList);
	expect(screen.queryByRole('button', { name: 'Call Lea Brandt' })).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Transfer Lea Brandt' }));
	expect(send).not.toHaveBeenCalled();
	const menu = screen.getByRole('menu', { name: 'Transfer' });
	await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Transfer now' }));
	expect(send).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: 'c1' }), '202', 'Lea Brandt');
	await fireEvent.click(screen.getByRole('button', { name: 'Transfer Lea Brandt' }));
	await fireEvent.click(screen.getByRole('menuitem', { name: 'Ask first' }));
	expect(ask).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: 'c1' }), '202');
	// Do not disturb takes neither
	expect(screen.getByRole('button', { name: 'Transfer Mira Novak' })).toBeDisabled();
});

test('a choice made after the call ended does nothing', async () => {
	const send = vi.spyOn(ui, 'sendNow').mockReturnValue(undefined);
	phone(running('+493023125417'));
	render(TeamList);
	await fireEvent.click(screen.getByRole('button', { name: 'Transfer Lea Brandt' }));
	const now = screen.getByRole('menuitem', { name: 'Transfer now' });
	(caller.phone as unknown as { snapshot: { calls: unknown[] } }).snapshot.calls = [];
	await fireEvent.click(now);
	expect(send).not.toHaveBeenCalled();
});

test('whoever is on the call has neither Transfer nor Call; an emergency call goes to nobody', () => {
	phone(running('202'));
	const { unmount } = render(TeamList);
	expect(screen.queryByRole('button', { name: /(Transfer|Call) Lea Brandt/ })).toBeNull();
	expect(screen.getByRole('button', { name: 'Transfer Ben Schulz' })).toBeEnabled();
	unmount();
	phone(running('112', 'outgoing'));
	render(TeamList);
	expect(screen.queryByRole('button', { name: /^Transfer/ })).toBeNull();
});

test('while the emergency service is on the line no row calls anybody, which would put it on hold', () => {
	phone(running('112', 'outgoing'));
	const { unmount } = render(TeamList);
	expect(screen.getByRole('button', { name: /^Lea Brandt/ })).toBeVisible();
	expect(screen.queryByRole('button', { name: /^(Call|Pick up)/ })).toBeNull();
	unmount();
	contacts.state = 'ready';
	contacts.entries = [
		{
			id: '9',
			display_name: 'Praxis Dr. Albrecht',
			company: '',
			numbers: [{ kind: 'work', number: '+493023125234' }]
		}
	] as unknown as typeof contacts.entries;
	vi.spyOn(contacts, 'load').mockResolvedValue(undefined);
	const list = render(ContactList, { scope: '' });
	expect(screen.queryByRole('button', { name: 'Call Praxis Dr. Albrecht' })).toBeNull();
	list.unmount();
	// And the contact has Call again without such a call
	phone();
	render(ContactList, { scope: '' });
	expect(screen.getByRole('button', { name: 'Call Praxis Dr. Albrecht' })).toBeEnabled();
});

test('the person page offers no Call either while the emergency service is on the line', () => {
	phone(running('112', 'outgoing'));
	render(PersonPage, { party: numberParty('+493023125234', 'Praxis Dr. Albrecht'), onback: () => undefined });
	expect(screen.getByRole('button', { name: 'Call' })).toBeDisabled();
	expect(canCall()).toBe(false);
});

test('a sheet of a call closes when another call takes its place', () => {
	phone(running('+493023125417'));
	const state = $state({ call: running('+493023125417') });
	caller.phone = {
		get snapshot() {
			return { registration: 'registered', calls: [state.call], speakers: [], microphones: [] };
		},
		get currentCall() {
			return state.call;
		},
		phone: { emergencyNumberOf: () => null }
	} as unknown as SoftphoneState;
	render(SheetHost, { onhelp: () => undefined });
	ui.openSheet('transfer', null);
	flushSync();
	expect(ui.sheet?.kind).toBe('transfer');
	state.call = { ...running('112', 'outgoing'), id: 'c2' } as CallSnapshot;
	flushSync();
	expect(ui.sheet).toBeNull();
});
