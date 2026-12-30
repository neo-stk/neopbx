/**
 * The member list and the destination picker of the ring group and paging
 * group sheets, with the real English strings.
 */
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import DestinationPicker from '../../../src/lib/ringgroups/DestinationPicker.svelte';
import type { MemberItem } from '../../../src/lib/ringgroups/groups.ts';
import { announcer } from '#lib/ui/announce.svelte.ts';
import { choose, offered, place, serveDestinations } from '../destination-list.ts';
import MemberListHost from './MemberListHost.svelte';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

const extensions = [
	place('extension', '1', '201', 'Anna Weber'),
	place('extension', '2', '202', 'Ben Schulz'),
	place('extension', '3', '203', 'Cem Aydin')
];
const members: MemberItem[] = [
	{ id: '1', number: '201', name: 'Anna Weber' },
	{ id: '2', number: '202', name: 'Ben Schulz' }
];

const rows = () => within(screen.getByRole('list', { name: 'Members' })).getAllByRole('listitem');
/** The buttons that move the rows, in order */
const grabs = () => rows().map((r) => within(r).getAllByRole('button')[0]!);

function host(initial = members, ordered = true) {
	let last: MemberItem[] = initial;
	const onchange = vi.fn((items: MemberItem[]) => (last = items));
	render(MemberListHost, { initial, ordered, onchange });
	return { ids: () => last.map((m) => m.id) };
}

describe('MemberList', () => {
	test('names each row with its place, and Alt with an arrow key moves it', async () => {
		const list = host();
		expect(grabs().map((b) => b.getAttribute('aria-label'))).toEqual([
			'201 Anna Weber, 1 of 2',
			'202 Ben Schulz, 2 of 2'
		]);
		await fireEvent.keyDown(grabs()[0]!, { key: 'ArrowDown', altKey: true });
		expect(list.ids()).toEqual(['2', '1']);
		expect(grabs()[1]).toHaveAccessibleName('201 Anna Weber, 2 of 2');
		await new Promise((r) => setTimeout(r, 150));
		expect(announcer.polite).toBe('201 Anna Weber is now 2 of 2.');
		// An arrow without Alt moves nothing
		await fireEvent.keyDown(grabs()[0]!, { key: 'ArrowDown' });
		expect(list.ids()).toEqual(['2', '1']);
	});

	test('Space picks a row up, the arrows move it, Escape puts it down', async () => {
		const list = host();
		const first = grabs()[0]!;
		await fireEvent.click(first);
		expect(first).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.keyDown(first, { key: 'ArrowDown' });
		expect(list.ids()).toEqual(['2', '1']);
		const moved = grabs()[1]!;
		await fireEvent.keyDown(moved, { key: 'Escape' });
		expect(moved).toHaveAttribute('aria-pressed', 'false');
		await fireEvent.keyDown(moved, { key: 'ArrowUp' });
		expect(list.ids()).toEqual(['2', '1']);
	});

	test('the row menu moves and removes a member', async () => {
		const list = host();
		const row = rows()[1]!;
		await fireEvent.click(within(row).getByRole('button', { name: 'Actions for 202 Ben Schulz' }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: 'Move up' }));
		expect(list.ids()).toEqual(['2', '1']);
		const first = rows()[0]!;
		await fireEvent.click(within(first).getByRole('button', { name: 'Actions for 202 Ben Schulz' }));
		await fireEvent.click(await screen.findByRole('menuitem', { name: 'Remove' }));
		expect(list.ids()).toEqual(['1']);
	});

	test('adds an extension the list does not hold yet', async () => {
		const list = host();
		serveDestinations(extensions);
		const pick = screen.getByRole('combobox', { name: 'Choose an extension' });
		const add = screen.getByRole('button', { name: 'Add' });
		expect(add).toBeDisabled();
		expect(await offered(pick)).toEqual(['203 Cem Aydin']);
		await fireEvent.click(screen.getByRole('option', { name: '203 Cem Aydin' }));
		await fireEvent.click(add);
		expect(list.ids()).toEqual(['1', '2', '3']);
		expect(pick).toHaveValue('');
		expect(add).toBeDisabled();
	});

	test('a list without order shows no places and no moves', async () => {
		host(members, false);
		const list0 = rows();
		expect(list0[0]).toHaveTextContent('201 Anna Weber');
		expect(within(list0[0]!).getAllByRole('button')).toHaveLength(1);
		await fireEvent.click(within(list0[0]!).getByRole('button', { name: 'Actions for 201 Anna Weber' }));
		expect(await screen.findByRole('menuitem', { name: 'Remove' })).toBeInTheDocument();
		expect(screen.queryByRole('menuitem', { name: 'Move down' })).toBeNull();
	});

	test('says so when the list is empty', () => {
		host([]);
		expect(screen.getByText('Nobody')).toBeInTheDocument();
	});
});

describe('DestinationPicker', () => {
	test('offers the targets of the kind chosen and leaves out the group itself', async () => {
		serveDestinations([
			...extensions,
			place('ring_group', '7', '600', 'Support'),
			place('ring_group', '8', '601', 'Sales'),
			place('voicemail', '3', '200', 'Clara')
		]);
		const { rerender } = render(DestinationPicker, {
			value: { kind: '', id: '' },
			exclude: '7',
			label: 'When nobody answers'
		});
		const kind = screen.getByRole('combobox', { name: 'When nobody answers' });
		expect(screen.queryByRole('combobox', { name: /Ring group/ })).toBeNull();
		await fireEvent.change(kind, { target: { value: 'ring_group' } });
		expect(await offered(screen.getByRole('combobox', { name: /Ring group/ }))).toEqual(['601 Sales']);
		await fireEvent.change(kind, { target: { value: 'voicemail' } });
		const box = screen.getByRole('combobox', { name: /Voicemail/ });
		await choose(box, '200 Clara');
		expect(box).toHaveValue('200 Clara');
		await rerender({ value: { kind: 'extension', id: '99' } });
		await vi.waitFor(() =>
			expect(screen.getByRole('combobox', { name: /Extension/ })).toHaveValue('No longer exists')
		);
	});
});
