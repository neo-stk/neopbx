// @vitest-environment node
import { describe, expect, test, vi } from 'vitest';
import type {
	SupervisorLiveAgent,
	SupervisorLiveAgentQueue,
	SupervisorLiveBoard,
	SupervisorLiveCall,
	SupervisorLivePerson,
	SupervisorLiveWaiting
} from '#lib/api/supervisor.ts';
import {
	activeCallsForBoard,
	agentAvailability,
	agentPresenceKind,
	agentRowAction,
	applyBoardEvent,
	applyPeopleEvent,
	boardSync,
	boardWaitingCount,
	everyPage,
	filterActiveCalls,
	filterBoardAgents,
	filterBoardPeople,
	formatTimer,
	isLiveBoardEvent,
	longestWaitSeconds,
	partyLabel,
	partyNumber,
	peopleDue,
	PEOPLE_MAX_AGE_MS,
	secondsLeft,
	shouldRefreshBoard,
	transferTargets,
	waitingKey,
	waitingMarks,
	withPeopleCalls,
	wrapUpSecondsLeft,
	callActor,
	joinableCalls
} from '#lib/supervisor/live-board.ts';

function member(over: Partial<SupervisorLiveAgentQueue> = {}): SupervisorLiveAgentQueue {
	return {
		queue_id: '7',
		logged_in: true,
		on_break: false,
		state: 'available',
		wrap_up_until: null,
		answered: 0,
		free: false,
		may_change: true,
		may_break: true,
		by_status: false,
		...over
	};
}

function waiting(over: Partial<SupervisorLiveWaiting> = {}): SupervisorLiveWaiting {
	return {
		call_id: 'w1',
		kind: 'queue',
		from: { extension_id: '', number: '1', name: '' },
		to: { extension_id: '', number: '700', name: '' },
		queue: null,
		department_id: '1',
		since: '2026-12-08T09:59:00.000Z',
		may_divert: true,
		position: 1,
		priority: false,
		sla_breached: false,
		callback: false,
		...over
	};
}

function emptyBoard(): SupervisorLiveBoard {
	return {
		live: true,
		own_extension: { extension_id: '10', number: '200', name: 'Clara Fernhill' },
		own_agent: null,
		sections: {
			calls: true,
			queues: true,
			ring_groups: true,
			agents: true,
			parking: true,
			wallboards: true,
			people: true
		},
		may_edit_parking: true,
		calls: [],
		waiting: [],
		parked: [],
		park_slots: [
			{
				id: '1',
				number: '70',
				name: 'Front desk',
				department_id: '1',
				capacity: 1,
				timeout_seconds: 120,
				may_retrieve: true
			}
		],
		park_codes: { park_code: '*70', retrieve_code: '*71' },
		queues: [
			{
				id: '7',
				number: '700',
				name: 'Support line',
				department_id: '1',
				sla_seconds: 30,
				supervised: false,
				may_change_agents: true,
				may_listen: true,
				may_edit_supervisors: true,
				waiting: 0,
				longest_waiting_since: null,
				answered: 0,
				abandoned: 0,
				service_level_percent: null,
				free_agents: 1,
				total_agents: 2,
				chats: {
					waiting: 0,
					longest_waiting_since: null,
					taken: 0,
					taken_in_sla: 0,
					service_level_percent: null
				}
			}
		],
		ring_groups: [],
		agents: [
			{
				extension_id: '11',
				number: '201',
				name: 'Jonas Weber',
				department_id: '1',
				department_name: 'Support',
				status: 'available',
				status_message: '',
				line: 'idle',
				devices_online: 1,
				calls: [],
				free: true,
				queues: [member({ answered: 2, free: true })],
				may_open_status: true,
				may_set_status: true,
				call_id: null
			},
			{
				extension_id: '12',
				number: '202',
				name: 'Lea Brandt',
				department_id: '1',
				department_name: 'Support',
				status: 'available',
				status_message: '',
				line: 'idle',
				devices_online: 1,
				calls: [],
				free: false,
				queues: [member({ on_break: true, state: 'on_break', answered: 1 })],
				may_open_status: true,
				may_set_status: true,
				call_id: null
			}
		],
		people_calls: {},
		sessions: [],
		at: '2026-12-08T10:00:00.000Z'
	};
}

/** The board's people (GET /api/supervisor/live/people), loaded apart from the snapshot */
function boardPeople(): SupervisorLivePerson[] {
	return [
		{
			extension_id: '11',
			number: '201',
			name: 'Jonas Weber',
			department_id: '1',
			department_name: 'Support',
			status: 'available',
			status_message: '',
			line: 'idle',
			devices_online: 1,
			calls: [],
			may_open_status: true,
			may_set_status: true
		},
		{
			extension_id: '12',
			number: '202',
			name: 'Lea Brandt',
			department_id: '1',
			department_name: 'Support',
			status: 'available',
			status_message: '',
			line: 'idle',
			devices_online: 1,
			calls: [],
			may_open_status: true,
			may_set_status: true
		},
		{
			extension_id: '13',
			number: '301',
			name: 'Ben Schulz',
			department_id: '2',
			department_name: 'Sales',
			status: 'available',
			status_message: '',
			line: 'on_call',
			devices_online: 1,
			calls: [],
			may_open_status: false,
			may_set_status: false
		},
		{
			extension_id: '14',
			number: '290',
			name: 'Meeting room',
			department_id: '1',
			department_name: 'Support',
			status: 'available',
			status_message: '',
			line: 'idle',
			devices_online: 1,
			calls: [],
			may_open_status: false,
			may_set_status: false
		}
	];
}

function sampleCall(overrides: Partial<SupervisorLiveCall> = {}): SupervisorLiveCall {
	return {
		id: 'c1',
		state: 'ringing',
		direction: 'inbound',
		department_id: '1',
		trunk_id: '1',
		trunk_name: 'Carrier',
		emergency: false,
		help_line: false,
		on_hold: false,
		from: {
			extension_id: '',
			extension: '',
			name: 'Brandt Logistics',
			device_id: '',
			number: '+493023125234',
			trunk_id: '1'
		},
		to: { extension_id: '', extension: '', name: 'Support line', device_id: '', number: '700', trunk_id: '' },
		answered_by: null,
		ringing_device_ids: [],
		started_at: '2026-12-08T09:59:00.000Z',
		answered_at: null,
		ended_at: null,
		outcome: '',
		ended_by: '',
		parties: [],
		held_by: null,
		queue: null,
		recording: false,
		may_control: true,
		may_listen: false,
		may_park: false,
		control_extension_ids: [],
		...overrides
	};
}

describe('live-board helpers', () => {
	test('formatTimer renders MM:SS and H:MM:SS', () => {
		expect(formatTimer(-4)).toBe('00:00');
		expect(formatTimer(8)).toBe('00:08');
		expect(formatTimer(102)).toBe('01:42');
		expect(formatTimer(3665)).toBe('1:01:05');
	});

	test('applyBoardEvent tracks a call from ringing in queue to talking to ended in-place', () => {
		let b = emptyBoard();
		const ringing = sampleCall();
		b = applyBoardEvent(b, { type: 'call.ringing', call: ringing }, { canControl: true, canListen: true });
		expect(b.waiting).toHaveLength(1);
		expect(b.waiting[0]!.queue?.name).toBe('Support line');
		expect(activeCallsForBoard(b.calls, b.waiting)).toHaveLength(0);

		const answered = sampleCall({
			state: 'talking',
			answered_at: '2026-12-08T09:59:20.000Z',
			answered_by: {
				extension_id: '11',
				extension: '201',
				name: 'Jonas Weber',
				device_id: 'd1',
				number: '201',
				trunk_id: ''
			},
			parties: [
				ringing.from,
				{
					extension_id: '11',
					extension: '201',
					name: 'Jonas Weber',
					device_id: 'd1',
					number: '201',
					trunk_id: ''
				}
			]
		});
		b = applyBoardEvent(b, { type: 'call.answered', call: answered }, { canControl: true, canListen: true });
		expect(b.waiting).toHaveLength(0);
		expect(activeCallsForBoard(b.calls, b.waiting)).toHaveLength(1);
		expect(b.calls[0]!.may_listen).toBe(true);

		b = applyBoardEvent(
			b,
			{ type: 'call.ended', call: { ...answered, state: 'ended' } },
			{ canControl: true, canListen: true }
		);
		expect(b.calls).toHaveLength(0);
		expect(b.waiting).toHaveLength(0);
	});

	test('a call that ends leaves the agent who talked in it (#873)', () => {
		const board = emptyBoard();
		const call = sampleCall({ id: 'c7', state: 'talking' });
		board.agents = board.agents.map((a, i) => ({ ...a, call_id: i === 0 ? 'c7' : 'c8' }));
		const b = applyBoardEvent(
			board,
			{ type: 'call.ended', call: { ...call, state: 'ended' } },
			{ canControl: true, canListen: true }
		);
		expect(b.agents.map((a) => a.call_id)).toEqual([null, 'c8']);
	});

	test('joining a monitored call does not put the listening leg above it as a new call', () => {
		const board = emptyBoard();
		const target = sampleCall({ state: 'talking' });
		const supervisor = { extension_id: '10', number: '200', name: 'Clara Fernhill' };
		board.calls = [target];
		board.sessions = [
			{
				call_id: 'monitor',
				mode: 'barge',
				supervisor,
				target_call_id: target.id,
				party: { extension_id: '11', number: '201', name: 'Jonas Weber' },
				department_id: '1',
				started_at: target.started_at,
				own: true
			}
		];
		const call = sampleCall({ id: 'monitor', state: 'talking' });
		const permissions = { canControl: true, canListen: true };
		const joined = applyBoardEvent(board, { type: 'call.changed', call }, permissions);
		expect(joined.calls).toEqual([target]);
		expect(joined.sessions).toHaveLength(1);
		const stopped = applyBoardEvent(
			joined,
			{ type: 'call.ended', call: { ...call, state: 'ended' } },
			permissions
		);
		expect(stopped.sessions).toHaveLength(0);
		expect(stopped.calls).toEqual([target]);
	});

	test('applyBoardEvent updates presence, status and pbx link in-place', () => {
		let b = emptyBoard();
		b = applyBoardEvent(
			b,
			{ type: 'extension.presence', extension: { id: '11', state: 'on_call', registered_devices: 2 } },
			{ canControl: true, canListen: true }
		);
		expect(b.agents[0]!.line).toBe('on_call');
		expect(b.agents[0]!.devices_online).toBe(2);

		b = applyBoardEvent(
			b,
			{ type: 'extension.status', status: { extension_id: '11', status: 'dnd', message: 'In meeting' } },
			{ canControl: true, canListen: true }
		);
		expect(b.agents[0]!.status).toBe('dnd');
		expect(b.agents[0]!.status_message).toBe('In meeting');

		b = applyBoardEvent(
			b,
			{ type: 'pbx.link', link: { connected: false } },
			{ canControl: true, canListen: true }
		);
		expect(b.live).toBe(false);
	});

	test('event classification keeps call bursts off refresh loops', () => {
		expect(isLiveBoardEvent({ type: 'call.started' })).toBe(true);
		expect(isLiveBoardEvent({ type: 'parking.changed' })).toBe(true);
		expect(isLiveBoardEvent({ type: 'extension.status' })).toBe(true);
		expect(isLiveBoardEvent({ type: 'chat.message' })).toBe(false);

		expect(shouldRefreshBoard({ type: 'call.started' })).toBe(false);
		expect(shouldRefreshBoard({ type: 'call.ringing' })).toBe(false);
		expect(shouldRefreshBoard({ type: 'queue.changed' })).toBe(true);
		expect(shouldRefreshBoard({ type: 'parking.changed' })).toBe(true);

		// Whether an agent is free is the server's call: an agent's line or
		// status asks again, a meeting room's does not
		const b = emptyBoard();
		expect(
			shouldRefreshBoard({ type: 'extension.presence', extension: { id: '11', state: 'on_call' } }, b)
		).toBe(true);
		expect(
			shouldRefreshBoard({ type: 'extension.status', status: { extension_id: '12', status: 'dnd' } }, b)
		).toBe(true);
		expect(
			shouldRefreshBoard({ type: 'extension.presence', extension: { id: '14', state: 'on_call' } }, b)
		).toBe(false);
		expect(shouldRefreshBoard({ type: 'extension.presence', extension: { id: '11', state: 'idle' } })).toBe(
			false
		);
	});

	test('a steady stream of changes reloads the board once per 400 ms, one request at a time', async () => {
		vi.useFakeTimers();
		try {
			let loads = 0;
			let running = 0;
			let most = 0;
			const sync = boardSync(async () => {
				loads++;
				running++;
				most = Math.max(most, running);
				// A slow answer: 600 ms, longer than the wait
				await new Promise((r) => setTimeout(r, 600));
				running--;
			});
			// A change every 100 ms for 4 seconds
			for (let i = 0; i < 40; i++) {
				sync.schedule();
				await vi.advanceTimersByTimeAsync(100);
			}
			expect(loads).toBeGreaterThanOrEqual(4);
			expect(loads).toBeLessThanOrEqual(10);
			expect(most).toBe(1);
			// Quiet: one last reload for the changes during the last one, then nothing
			await vi.advanceTimersByTimeAsync(5_000);
			const settled = loads;
			await vi.advanceTimersByTimeAsync(10_000);
			expect(loads).toBe(settled);
			sync.schedule();
			sync.cancel();
			await vi.advanceTimersByTimeAsync(1_000);
			expect(loads).toBe(settled);
		} finally {
			vi.useRealTimers();
		}
	});

	test('a reload of the board loads the people again once they are a minute old', () => {
		expect(peopleDue(null, 1_000_000)).toBe(false);
		expect(peopleDue(1_000_000, 1_000_000 + 59_999)).toBe(false);
		expect(peopleDue(1_000_000, 1_000_000 + PEOPLE_MAX_AGE_MS)).toBe(true);
	});

	test('the people list loads every page of the statuses, not only the first', async () => {
		const all = Array.from({ length: 1203 }, (_, i) => i);
		const offsets: number[] = [];
		const got = await everyPage(async (offset) => {
			offsets.push(offset);
			return { items: all.slice(offset, offset + 500), total: all.length };
		});
		expect(offsets).toEqual([0, 500, 1000]);
		expect(got.items).toEqual(all);
		expect(got.total).toBe(1203);
		// A list that shrinks while it loads, and a cap for very large systems
		expect((await everyPage(async () => ({ items: [], total: 9 }))).items).toEqual([]);
		const capped = await everyPage(
			async (offset) => ({ items: all.slice(offset, offset + 500), total: 1203 }),
			600
		);
		expect(capped.items.length).toBe(1000);
	});

	test("the ribbon, the queue card and the rows count free agents with the server's one test", () => {
		const b = emptyBoard();
		expect(agentAvailability(b.agents, b.queues, 'all')).toEqual({ free: 1, total: 2 });
		expect(agentAvailability(b.agents, b.queues, '7')).toEqual({ free: 1, total: 2 });
		// The server says nobody is free: the ribbon follows it, whatever the line says
		const none = b.agents.map((a) => ({
			...a,
			free: false,
			queues: a.queues.map((m) => ({ ...m, free: false }))
		}));
		expect(agentAvailability(none, b.queues, 'all')).toEqual({ free: 0, total: 2 });
		expect(agentPresenceKind(none[0]!, 'all')).not.toBe('available');
		expect(agentPresenceKind(none[0]!, '7')).not.toBe('available');
		expect(agentPresenceKind(b.agents[0]!, 'all')).toBe('available');
		// Someone signed out of every queue is no free agent and shows as off
		const out: SupervisorLiveAgent = {
			...b.agents[0]!,
			free: false,
			queues: [member({ logged_in: false, state: 'logged_out' })]
		};
		expect(agentPresenceKind(out, 'all')).toBe('offline');
		// Wrap-up counts as busy, not free
		const wrap: SupervisorLiveAgent = {
			...b.agents[0]!,
			free: false,
			queues: [member({ state: 'wrap_up' })]
		};
		expect(agentPresenceKind(wrap, '7')).toBe('on-call');
	});

	test('pause and resume only for agents signed in to a queue the person may manage', () => {
		const a = emptyBoard().agents[0]!;
		const out = { ...a, queues: [member({ logged_in: false, state: 'logged_out' })] };
		expect(agentRowAction(out, '7')).toEqual({ kind: 'log_in', queueId: '7' });
		expect(agentRowAction(out, 'all')).toBeNull();
		expect(agentRowAction(a, '7')).toEqual({ kind: 'pause', queueId: '7' });
		expect(agentRowAction(a, 'all')).toEqual({ kind: 'pause', queueId: '7' });
		const paused = { ...a, queues: [member({ on_break: true, state: 'on_break' })] };
		expect(agentRowAction(paused, '7')).toEqual({ kind: 'resume', queueId: '7' });
		// A queue the person may only watch offers nothing
		const watched = { ...a, queues: [member({ may_change: false })] };
		expect(agentRowAction(watched, '7')).toBeNull();
		expect(agentRowAction(watched, 'all')).toBeNull();
		// Under Everyone the queue the agent is signed in to is the one paused
		const two = {
			...a,
			queues: [member({ queue_id: '7', logged_in: false, state: 'logged_out' }), member({ queue_id: '8' })]
		};
		expect(agentRowAction(two, 'all')).toEqual({ kind: 'pause', queueId: '8' });
		// A break that would reach queues the person may not change is not
		// offered, also not to end it; logging in to their own queue still is (#567)
		const elsewhere = { ...a, queues: [member({ may_break: false })] };
		expect(agentRowAction(elsewhere, '7')).toBeNull();
		expect(agentRowAction(elsewhere, 'all')).toBeNull();
		const elsewherePaused = {
			...a,
			queues: [member({ may_break: false, on_break: true, state: 'on_break' })]
		};
		expect(agentRowAction(elsewherePaused, '7')).toBeNull();
		const elsewhereOut = {
			...a,
			queues: [member({ may_break: false, logged_in: false, state: 'logged_out' })]
		};
		expect(agentRowAction(elsewhereOut, '7')).toEqual({ kind: 'log_in', queueId: '7' });
	});

	test("waiting callers carry the queue monitor's marks and wrap-up counts down", () => {
		expect(waitingMarks(waiting())).toEqual([]);
		expect(waitingMarks(waiting({ priority: true, sla_breached: true, callback: true }))).toEqual([
			'sla',
			'priority',
			'callback'
		]);
		// A booked callback without a call keeps a key of its own
		expect(waitingKey(waiting())).toBe('w1');
		expect(
			waitingKey(waiting({ call_id: '', position: 2, queue: { id: '7', number: '700', name: 'S' } }))
		).toBe('7:2:2026-12-08T09:59:00.000Z');
		const now = Date.parse('2026-12-08T10:00:00.000Z');
		expect(
			wrapUpSecondsLeft(member({ state: 'wrap_up', wrap_up_until: '2026-12-08T10:00:12.300Z' }), now)
		).toBe(13);
		expect(wrapUpSecondsLeft(member({ state: 'available', wrap_up_until: null }), now)).toBeNull();
		expect(wrapUpSecondsLeft(null, now)).toBeNull();
		expect(secondsLeft('2026-12-08T09:59:00.000Z', now)).toBe(0);
		expect(secondsLeft('2026-12-08T10:01:00.000Z', now)).toBe(60);
	});

	test('filtering, presence, availability and transfer ordering', () => {
		const b = emptyBoard();
		expect(agentPresenceKind(b.agents[0]!, '7')).toBe('available');
		expect(agentPresenceKind(b.agents[1]!, '7')).toBe('away');
		expect(agentPresenceKind({ ...b.agents[0]!, line: 'on_call' }, 'all')).toBe('on-call');
		expect(agentPresenceKind({ ...b.agents[0]!, line: 'in_call' }, 'all')).toBe('on-call');

		expect(agentAvailability(b.agents, b.queues, '7')).toEqual({ free: 1, total: 2 });

		// Internal ringing call stays in Active calls (up now) and never inflates Waiting in queue
		const internalRinging = sampleCall({
			id: 'c-ring-internal',
			direction: 'internal',
			from: {
				extension_id: '11',
				extension: '201',
				name: 'Jonas Weber',
				device_id: 'd1',
				number: '201',
				trunk_id: ''
			},
			to: {
				extension_id: '12',
				extension: '202',
				name: 'Lea Brandt',
				device_id: 'd2',
				number: '202',
				trunk_id: ''
			}
		});
		const afterRing = applyBoardEvent(
			b,
			{ type: 'call.ringing', call: internalRinging },
			{ canControl: true, canListen: true }
		);
		expect(afterRing.waiting).toHaveLength(0);
		expect(boardWaitingCount(afterRing.queues)).toBe(0);
		expect(activeCallsForBoard(afterRing.calls, afterRing.waiting).map((c) => c.id)).toEqual([
			'c-ring-internal'
		]);

		expect(partyLabel({ name: '', number: '+493023125992' })).toBe('+49 30 23125 992');
		expect(partyNumber({ number: '+493023125992' })).toBe('+49 30 23125 992');

		expect(filterBoardAgents(b.agents, '7', '').map((a) => a.number)).toEqual(['201', '202']);
		expect(filterBoardAgents(b.agents, 'all', 'lea').map((a) => a.number)).toEqual(['202']);
		expect(filterBoardPeople(boardPeople(), 'room').map((a) => a.number)).toEqual(['290']);

		// Transfer targets are every person (a meeting room too), available first, without the call's parties
		expect(transferTargets(boardPeople(), ['13'], '').map((a) => a.number)).toEqual(['201', '202', '290']);
		expect(transferTargets(boardPeople(), [], '').map((a) => a.number)).toEqual(['201', '202', '290', '301']);

		const calls = [
			sampleCall({ id: 'c1', state: 'talking' }),
			sampleCall({ id: 'c2', state: 'talking', trunk_name: 'SIPgate' })
		];
		expect(filterActiveCalls(calls, 'sipgate').map((c) => c.id)).toEqual(['c2']);

		const now = Date.parse('2026-12-08T10:00:30.000Z');
		expect(longestWaitSeconds([waiting()], b.queues, now)).toBe(90);
	});
});

describe('the people of the board load once and follow the events (#850)', () => {
	test('a line, the registered devices and a status change the person, nobody else', () => {
		const before = boardPeople();
		let people = applyPeopleEvent(before, {
			type: 'extension.presence',
			extension: { id: '11', state: 'on_call', registered_devices: 2 }
		});
		expect(people[0]).toMatchObject({ line: 'on_call', devices_online: 2 });
		expect(people[1]).toBe(before[1]);
		people = applyPeopleEvent(people, {
			type: 'extension.status',
			status: { extension_id: '11', status: 'dnd', message: 'In meeting' }
		});
		expect(people[0]).toMatchObject({ status: 'dnd', status_message: 'In meeting' });
	});

	test('an event about nobody of them, or of another kind, leaves the same list', () => {
		const before = boardPeople();
		expect(
			applyPeopleEvent(before, { type: 'extension.presence', extension: { id: '99', state: 'on_call' } })
		).toBe(before);
		expect(applyPeopleEvent(before, { type: 'queue.changed', queue: { id: '7', waiting: 1 } })).toBe(before);
	});

	test('their calls come from each snapshot: a call that ends leaves the person', () => {
		const call = {
			call_id: 'c9',
			state: 'talking',
			direction: 'internal',
			on_hold: false,
			emergency: false,
			help_line: false,
			peer: { extension_id: '12', number: '202', name: 'Lea Brandt' },
			since: '2026-12-08T09:59:00.000Z'
		};
		let b: SupervisorLiveBoard = { ...emptyBoard(), people_calls: { '11': [call] } };
		const shown = withPeopleCalls(boardPeople(), b.people_calls);
		expect(shown[0]!.calls).toEqual([call]);
		expect(shown.slice(1).every((p) => p.calls.length === 0)).toBe(true);

		b = applyBoardEvent(
			b,
			{ type: 'call.ended', call: { ...sampleCall({ id: 'c9' }), state: 'ended' } },
			{ canControl: true, canListen: true }
		);
		expect(b.people_calls).toEqual({});
		expect(withPeopleCalls(shown, b.people_calls)[0]!.calls).toEqual([]);
	});

	test('a call is controlled for whoever holds it and joined through the person on both', () => {
		const party = (id: string) => ({
			extension_id: id,
			extension: id,
			name: id,
			device_id: '',
			number: id,
			trunk_id: ''
		});
		const talking = (id: string, a: string, b: string, may = [b, a]) =>
			sampleCall({ id, state: 'talking', parties: [party(a), party(b)], control_extension_ids: may });
		const one = talking('c1', '201', '203');
		expect(callActor(one)).toBe('203');
		expect(callActor({ ...one, on_hold: true, held_by: party('201') })).toBe('201');
		expect(callActor({ ...one, control_extension_ids: [] })).toBe('');

		const others = [
			one,
			talking('c2', '201', '204'),
			talking('c3', '205', '206'),
			talking('c4', '201', '207', ['207']),
			{ ...talking('c5', '201', '208'), parties: [party('201'), party('208'), party('209')] }
		];
		expect(joinableCalls(others, one).map((x) => [x.call.id, x.actor])).toEqual([['c2', '201']]);
		expect(joinableCalls(others, { ...one, parties: others[4]!.parties })).toEqual([]);
	});

	test('a call that becomes an emergency call is ended only by the people on it', () => {
		const event = { type: 'call.changed', call: sampleCall({ state: 'talking', emergency: true }) } as const;
		const may = { canControl: true, canListen: true };
		const b = { ...emptyBoard(), calls: [sampleCall({ state: 'talking' })] };
		expect(applyBoardEvent(b, event, may).calls[0]!.may_control).toBe(false);
		expect(applyBoardEvent(emptyBoard(), event, may).calls[0]!.may_control).toBe(false);
	});

	test('an event keeps only the rights over who is still on the call', () => {
		const b = {
			...emptyBoard(),
			calls: [sampleCall({ state: 'talking', control_extension_ids: ['11', '12'] })]
		};
		const party = { ...sampleCall().from, extension_id: '12', trunk_id: '' };
		const after = applyBoardEvent(
			b,
			{ type: 'call.changed', call: sampleCall({ state: 'talking', parties: [sampleCall().from, party] }) },
			{ canControl: true, canListen: true }
		);
		expect(after.calls[0]!.control_extension_ids).toEqual(['12']);
	});
});
