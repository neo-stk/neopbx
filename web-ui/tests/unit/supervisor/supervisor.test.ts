// @vitest-environment node
/**
 * The supervisor pages' logic without DOM: the wallboard's sentences and
 * agent groups, the kiosk token in the address, the switchboard's search
 * and drops, the events the pages follow, and the wallboard dialog's
 * department and queue choices.
 */
import { describe, expect, test } from 'vitest';
import type { QueueListItem } from '../../../src/lib/api/queues.ts';
import type {
	SwitchboardCall,
	SwitchboardExtension,
	SwitchboardWaiting,
	WallboardBoard,
	WallboardNumbers
} from '../../../src/lib/api/supervisor.ts';
import {
	agentGroups,
	boardSLA,
	dayLines,
	headNumbers,
	kioskURL,
	longestWaitSeconds,
	serviceLevelLine,
	tokenFromHash,
	waitingLine
} from '../../../src/lib/supervisor/board.ts';
import { isQueueEvent, isSwitchboardEvent } from '../../../src/lib/supervisor/events.ts';
import { boardDepartments, queuesOf } from '../../../src/lib/supervisor/forms.ts';
import {
	callLine,
	decodePicked,
	dropOn,
	encodePicked,
	filterExtensions,
	pickTalking,
	pickWaiting
} from '../../../src/lib/supervisor/switchboard.ts';

const NOW = Date.parse('2026-12-07T10:00:00.000Z');

function numbers(over: Partial<WallboardNumbers> = {}): WallboardNumbers {
	return {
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
		chats: {
			waiting: 0,
			longest_waiting_since: null,
			taken: 0,
			taken_in_sla: 0,
			service_level_percent: null
		},
		...over
	};
}

function board(
	queues: { id: string; sla: number; n: WallboardNumbers }[],
	totals = numbers()
): WallboardBoard {
	return {
		id: '1',
		name: 'Support floor',
		live: true,
		queues: queues.map((q) => ({
			id: q.id,
			number: '80' + q.id,
			name: 'Queue ' + q.id,
			sla_seconds: q.sla,
			counters_since: '2026-12-07T00:00:00.000Z',
			numbers: q.n
		})),
		totals,
		agents: [
			{ extension_id: '1', number: '201', name: 'Anna Weber', state: 'available' },
			{ extension_id: '2', number: '202', name: 'Ben Schulz', state: 'busy' },
			{ extension_id: '3', number: '203', name: '', state: 'available' },
			{ extension_id: '4', number: '204', name: 'Cem Aydin', state: 'logged_out' }
		],
		at: '2026-12-07T10:00:00.000Z'
	};
}

describe('wallboard sentences', () => {
	test('nobody waiting reads as good, one and many pick their plural key', () => {
		expect(waitingLine(numbers())).toEqual({ key: 'wallboard.nobody_waiting', values: {}, tone: 'good' });
		expect(waitingLine(numbers({ waiting: 1 })).key).toBe('wallboard.waiting_one');
		const many = waitingLine(numbers({ waiting: 4 }));
		expect(many).toEqual({ key: 'wallboard.waiting_other', values: { count: 4 }, tone: 'waiting' });
	});

	test('chats waiting without a caller say no caller waits, not nobody (#523)', () => {
		const chats = {
			waiting: 1,
			longest_waiting_since: null,
			taken: 0,
			taken_in_sla: 0,
			service_level_percent: null
		};
		expect(waitingLine(numbers({ chats }))).toEqual({
			key: 'wallboard.no_caller_waiting',
			values: {},
			tone: 'good'
		});
		expect(waitingLine(numbers({ chats: { ...chats, waiting: 0, taken: 3 } })).key).toBe(
			'wallboard.nobody_waiting'
		);
		expect(waitingLine(numbers({ waiting: 2, chats })).key).toBe('wallboard.waiting_other');
	});

	test('a caller past the SLA time turns the headline to danger', () => {
		expect(waitingLine(numbers({ waiting: 2, sla_breached_waiting: 1 })).tone).toBe('danger');
	});

	test('the longest wait counts from the oldest caller, and is null when nobody waits', () => {
		const n = numbers({ waiting: 2, longest_waiting_since: '2026-12-07T09:57:30.000Z' });
		expect(longestWaitSeconds(n, NOW)).toBe(150);
		expect(
			longestWaitSeconds(numbers({ longest_waiting_since: '2026-12-07T09:57:30.000Z' }), NOW)
		).toBeNull();
	});

	test('the service level names the SLA time when the board has one, and its tone follows the share', () => {
		expect(serviceLevelLine(numbers(), 30)).toBeNull();
		expect(serviceLevelLine(numbers({ service_level_percent: 92 }), 30)).toEqual({
			key: 'wallboard.service_level',
			values: { percent: 92, seconds: 30 },
			tone: 'good'
		});
		expect(serviceLevelLine(numbers({ service_level_percent: 70 }), 0)).toEqual({
			key: 'wallboard.service_level_mixed',
			values: { percent: 70 },
			tone: 'warning'
		});
		expect(serviceLevelLine(numbers({ service_level_percent: 40 }), 20)?.tone).toBe('danger');
	});

	test('the day reads as answered and abandoned, abandoned calls warn', () => {
		const lines = dayLines(numbers({ answered: 1, abandoned: 3 }));
		expect(lines.map((l) => l.key)).toEqual(['wallboard.answered_one', 'wallboard.abandoned_other']);
		expect(lines[1]?.tone).toBe('warning');
		expect(dayLines(numbers())[1]?.tone).toBe('neutral');
	});

	test('a board of one queue leads with it, a board of several with the totals', () => {
		const one = board([{ id: '1', sla: 30, n: numbers({ waiting: 3 }) }], numbers({ waiting: 99 }));
		expect(headNumbers(one).waiting).toBe(3);
		const two = board(
			[
				{ id: '1', sla: 30, n: numbers({ waiting: 1 }) },
				{ id: '2', sla: 30, n: numbers({ waiting: 2 }) }
			],
			numbers({ waiting: 3 })
		);
		expect(headNumbers(two).waiting).toBe(3);
	});

	test('the SLA time of a board is its queues’ one time, 0 when they differ', () => {
		expect(
			boardSLA(
				board([
					{ id: '1', sla: 30, n: numbers() },
					{ id: '2', sla: 30, n: numbers() }
				])
			)
		).toBe(30);
		expect(
			boardSLA(
				board([
					{ id: '1', sla: 30, n: numbers() },
					{ id: '2', sla: 60, n: numbers() }
				])
			)
		).toBe(0);
		expect(boardSLA(board([{ id: '1', sla: 0, n: numbers() }]))).toBe(0);
	});

	test('agents group by state, those who work first, empty groups left out, a missing name by number', () => {
		const groups = agentGroups(board([{ id: '1', sla: 0, n: numbers() }]));
		expect(groups.map((g) => g.state)).toEqual(['busy', 'available', 'logged_out']);
		expect(groups[1]?.names).toEqual(['Anna Weber', '203']);
		expect(groups[0]?.key).toBe('queues.state_busy');
	});
});

describe('kiosk link', () => {
	const token = 'npk_' + '0'.repeat(12) + '_' + 'c'.repeat(40);

	test('reads the token from the address fragment and nothing else', () => {
		expect(tokenFromHash('#' + token)).toBe(token);
		expect(tokenFromHash(token)).toBe(token);
		expect(tokenFromHash('#npk_short_x')).toBe('');
		expect(tokenFromHash('#npt_0123456789ab_' + 'c'.repeat(40))).toBe('');
		expect(tokenFromHash('')).toBe('');
	});

	test('builds the address from the origin and the path the server gives', () => {
		expect(kioskURL('https://pbx.example', '/kiosk#' + token)).toBe('https://pbx.example/kiosk#' + token);
		expect(kioskURL('https://pbx.example/', '/console/kiosk#x')).toBe('https://pbx.example/console/kiosk#x');
	});
});

const ext = (
	id: string,
	number: string,
	name: string,
	calls: SwitchboardCall[] = []
): SwitchboardExtension => ({
	extension_id: id,
	number,
	name,
	department_id: '1',
	status: 'available',
	status_message: '',
	line: calls.length ? 'in_call' : 'idle',
	devices_online: 1,
	calls
});

const call = (over: Partial<SwitchboardCall> = {}): SwitchboardCall => ({
	call_id: 'c1',
	state: 'talking',
	direction: 'inbound',
	on_hold: false,
	emergency: false,
	help_line: false,
	peer: { extension_id: '', number: '+493023125077', name: '' },
	since: '2026-12-07T09:58:00.000Z',
	...over
});

const waiting: SwitchboardWaiting = {
	call_id: 'c9',
	kind: 'queue',
	from: { extension_id: '', number: '+493023125088', name: 'Dora Klein' },
	to: { extension_id: '', number: '801', name: 'Support' },
	queue: { id: '1', number: '801', name: 'Support' },
	department_id: '1',
	since: '2026-12-07T09:59:00.000Z',
	may_divert: true
};

describe('switchboard', () => {
	test('extensions sort by number and a search keeps names and numbers that contain it', () => {
		const list = [ext('3', '1000', 'Zoe'), ext('1', '201', 'Anna Weber'), ext('2', '202', 'Ben Schulz')];
		expect(filterExtensions(list, '').map((x) => x.number)).toEqual(['201', '202', '1000']);
		expect(filterExtensions(list, 'ben').map((x) => x.number)).toEqual(['202']);
		expect(filterExtensions(list, '20').map((x) => x.number)).toEqual(['201', '202']);
		expect(filterExtensions(list, 'nobody')).toEqual([]);
	});

	test('a call reads as talking, ringing or held with the other side and how long', () => {
		expect(callLine(call(), NOW)).toEqual({
			key: 'switchboard.call_talking',
			values: { name: '+493023125077', seconds: 120 }
		});
		expect(callLine(call({ state: 'ringing' }), NOW).key).toBe('switchboard.call_ringing');
		expect(callLine(call({ on_hold: true }), NOW).key).toBe('switchboard.call_held');
	});

	test('a waiting call dropped on an extension is diverted to its number', () => {
		expect(dropOn(pickWaiting(waiting), ext('2', '202', 'Ben Schulz'))).toEqual({
			action: 'divert',
			callId: 'c9',
			number: '202'
		});
	});

	test('a call an extension talks in is transferred by that extension, never onto itself', () => {
		const anna = ext('1', '201', 'Anna Weber', [call()]);
		const picked = pickTalking(anna, anna.calls[0]!);
		expect(dropOn(picked, ext('2', '202', 'Ben Schulz'))).toEqual({
			action: 'transfer',
			callId: 'c1',
			extensionId: '1',
			number: '202'
		});
		expect(dropOn(picked, anna)).toEqual({ action: 'none' });
		expect(dropOn(null, anna)).toEqual({ action: 'none' });
	});

	test('the drag data reads back, and foreign drag data is ignored', () => {
		const p = pickWaiting(waiting);
		expect(decodePicked(encodePicked(p))).toEqual(p);
		expect(decodePicked('{"kind":"file"}')).toBeNull();
		expect(decodePicked('not json')).toBeNull();
	});
});

describe('events', () => {
	test('a queue event counts only for the queues of the page', () => {
		const e = { type: 'queue.changed', queue: { id: '3' } };
		expect(isQueueEvent(e, ['3', '4'])).toBe(true);
		expect(isQueueEvent(e, ['4'])).toBe(false);
		expect(isQueueEvent({ type: 'call.ended', queue: { id: '3' } }, ['3'])).toBe(false);
	});

	test('the switchboard follows calls, presence, queues and resyncs', () => {
		for (const type of ['call.answered', 'extension.presence', 'queue.changed', 'resync', 'pbx.link']) {
			expect(isSwitchboardEvent({ type })).toBe(true);
		}
		expect(isSwitchboardEvent({ type: 'device.registration' })).toBe(false);
	});
});

describe('wallboard dialog choices', () => {
	const q = (id: string, number: string, dept: string): QueueListItem =>
		({ id, number, name: 'Queue ' + number, department_id: dept }) as QueueListItem;
	const queues = [q('1', '801', '1'), q('2', '1000', '2'), q('3', '80', '1')];

	test('offers the departments that have queues, named when the name is known', () => {
		expect(
			boardDepartments(queues, [{ id: '1', name: 'Head office' }] as unknown as Parameters<
				typeof boardDepartments
			>[1])
		).toEqual([
			{ value: '2', label: '2' },
			{ value: '1', label: 'Head office' }
		]);
	});

	test('lists a department’s queues by number', () => {
		expect(queuesOf(queues, '1').map((x) => x.number)).toEqual(['80', '801']);
		expect(queuesOf(queues, '9')).toEqual([]);
	});
});
