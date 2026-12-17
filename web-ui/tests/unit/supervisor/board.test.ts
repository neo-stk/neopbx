/**
 * The wallboard component with the real English strings: the headline,
 * the longest wait, the service level, the day, a row per queue on a board
 * of several, the agents by state, and the notice while the call engine
 * does not run.
 */
import { render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { WallboardBoard, WallboardNumbers } from '../../../src/lib/api/supervisor.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import Board from '../../../src/lib/supervisor/Board.svelte';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
});

const NOW = Date.parse('2026-12-07T10:00:00.000Z');

const noChats = {
	waiting: 0,
	longest_waiting_since: null,
	taken: 0,
	taken_in_sla: 0,
	service_level_percent: null
};

const n = (over: Partial<WallboardNumbers> = {}): WallboardNumbers => ({
	waiting: 0,
	longest_waiting_since: null,
	agents: { available: 0, ringing: 0, busy: 0, wrap_up: 0, on_break: 0, logged_out: 0 },
	calls: 0,
	answered: 0,
	abandoned: 0,
	answered_in_sla: 0,
	service_level_percent: null,
	average_wait_ms: 0,
	sla_breached_waiting: 0,
	chats: noChats,
	...over
});

function board(over: Partial<WallboardBoard> = {}): WallboardBoard {
	return {
		id: '1',
		name: 'Support floor',
		live: true,
		queues: [
			{
				id: '1',
				number: '801',
				name: 'Support',
				sla_seconds: 30,
				counters_since: '2026-12-07T00:00:00.000Z',
				numbers: n({
					waiting: 3,
					longest_waiting_since: '2026-12-07T09:58:00.000Z',
					answered: 42,
					abandoned: 1,
					service_level_percent: 88
				})
			}
		],
		totals: n(),
		agents: [
			{ extension_id: '1', number: '201', name: 'Anna Weber', state: 'busy' },
			{ extension_id: '2', number: '202', name: 'Ben Schulz', state: 'available' },
			{ extension_id: '3', number: '203', name: 'Cem Aydin', state: 'available' }
		],
		at: '2026-12-07T10:00:00.000Z',
		...over
	};
}

describe('Board', () => {
	test('says who waits, the longest wait, the service level and the day in sentences', () => {
		render(Board, { board: board(), now: NOW, headingLevel: 1 });
		expect(screen.getByRole('heading', { level: 1, name: 'Support floor' })).toBeTruthy();
		expect(screen.getByText('3 callers waiting')).toBeTruthy();
		expect(screen.getByText(/^Longest wait 2/)).toBeTruthy();
		expect(screen.getByText(/^88 % answered within/)).toBeTruthy();
		expect(screen.getByText('42 calls answered')).toBeTruthy();
		expect(screen.getByText('1 caller hung up while waiting')).toBeTruthy();
		// One queue: no table of queues
		expect(screen.queryByRole('table')).toBeNull();
	});

	test('lists the agents by state, those on a call first', () => {
		render(Board, { board: board(), now: NOW });
		const groups = within(screen.getByRole('list')).getAllByRole('listitem');
		expect(groups.map((g) => g.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'On a call Anna Weber',
			'Free Ben Schulz and Cem Aydin'
		]);
	});

	test('a board of several queues has a row for each, and leads with the totals', () => {
		const b = board({
			queues: [
				{ ...board().queues[0]!, id: '1', name: 'Support' },
				{ ...board().queues[0]!, id: '2', number: '802', name: 'Sales', numbers: n({ waiting: 0 }) }
			],
			totals: n({ waiting: 3, answered: 50 })
		});
		render(Board, { board: b, now: NOW });
		const table = screen.getByRole('table');
		expect(within(table).getAllByRole('row')).toHaveLength(3);
		expect(within(table).getByText('Sales')).toBeTruthy();
		expect(screen.getByText('50 calls answered')).toBeTruthy();
	});

	test('nobody waiting says so', () => {
		render(Board, { board: board({ queues: [{ ...board().queues[0]!, numbers: n() }] }), now: NOW });
		expect(screen.getByText('Nobody is waiting')).toBeTruthy();
		expect(screen.queryByText(/Longest wait/)).toBeNull();
	});

	test('a queue without chats shows nothing of them (#523)', () => {
		render(Board, { board: board(), now: NOW });
		expect(screen.queryByRole('heading', { name: 'Chats' })).toBeNull();
		expect(screen.queryByText(/chat/i)).toBeNull();
	});

	test('the chats stand as their own group beside the calls (#523)', () => {
		const numbers = n({
			...board().queues[0]!.numbers,
			chats: {
				waiting: 2,
				longest_waiting_since: '2026-12-07T09:59:00.000Z',
				taken: 7,
				taken_in_sla: 6,
				service_level_percent: 85
			}
		});
		render(Board, { board: board({ queues: [{ ...board().queues[0]!, numbers }] }), now: NOW });
		const group = screen.getByRole('region', { name: 'Chats' });
		const lines = within(group)
			.getAllByText(/./, { selector: 'p' })
			.map((p) => p.textContent);
		expect(lines).toEqual([
			'2 chats waiting',
			'Longest wait 1 min',
			'7 chats taken',
			'85 % taken within 30 sec'
		]);
		// The call numbers stay as they were
		expect(screen.getByText('3 callers waiting')).toBeTruthy();
		expect(screen.getByText('42 calls answered')).toBeTruthy();
	});

	test('chats taken and none waiting still show, without a longest wait (#523)', () => {
		const numbers = n({ chats: { ...noChats, taken: 1 } });
		render(Board, { board: board({ queues: [{ ...board().queues[0]!, numbers }] }), now: NOW });
		const group = screen.getByRole('region', { name: 'Chats' });
		expect(within(group).getByText('No chat is waiting')).toBeTruthy();
		expect(within(group).getByText('1 chat taken')).toBeTruthy();
		expect(within(group).queryByText(/Longest wait/)).toBeNull();
	});

	test('with chats waiting and no caller the headline says no caller waits; with neither, nobody (#523)', () => {
		const chatsWaiting = n({
			chats: { ...noChats, waiting: 2, longest_waiting_since: '2026-12-07T09:59:00.000Z' }
		});
		const { unmount } = render(Board, {
			board: board({ queues: [{ ...board().queues[0]!, numbers: chatsWaiting }] }),
			now: NOW
		});
		expect(screen.getByText('No caller is waiting')).toBeTruthy();
		expect(screen.queryByText('Nobody is waiting')).toBeNull();
		unmount();
		render(Board, { board: board({ queues: [{ ...board().queues[0]!, numbers: n() }] }), now: NOW });
		expect(screen.getByText('Nobody is waiting')).toBeTruthy();
		expect(screen.queryByText('No caller is waiting')).toBeNull();
	});

	test('a board of several queues adds a column of waiting chats only when a queue has chats (#523)', () => {
		const two = (chats: WallboardNumbers['chats']) =>
			board({
				queues: [
					{ ...board().queues[0]!, id: '1', name: 'Support' },
					{ ...board().queues[0]!, id: '2', number: '802', name: 'Sales', numbers: n({ chats }) }
				]
			});
		const { unmount } = render(Board, { board: two(noChats), now: NOW });
		expect(screen.queryByRole('columnheader', { name: 'Chats waiting' })).toBeNull();
		unmount();
		render(Board, { board: two({ ...noChats, waiting: 4 }), now: NOW });
		expect(screen.getByRole('columnheader', { name: 'Chats waiting' })).toBeTruthy();
	});

	test('while the call engine does not run it shows no numbers and says why', () => {
		render(Board, { board: board({ live: false }), now: NOW });
		expect(screen.getByText(en.wallboard.off)).toBeTruthy();
		expect(screen.queryByText('3 callers waiting')).toBeNull();
	});
});
