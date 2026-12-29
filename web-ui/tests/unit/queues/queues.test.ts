// @vitest-environment node
import { describe, expect, test } from 'vitest';
import type { Queue, QueueLiveSummary } from '../../../src/lib/api/queues.ts';
import {
	bodyFrom,
	changesFrom,
	chatsLine,
	countersLine,
	destFrom,
	destValue,
	formFrom,
	formProblems,
	hasChats,
	liveLines,
	moveAgent,
	splitList,
	usesSkills,
	waitedSeconds,
	withLogins,
	ownQueueStateKey
} from '../../../src/lib/queues/queues.ts';

const counters = {
	since: '2026-12-07T00:00:00.000Z',
	calls: 14,
	answered: 12,
	answered_in_sla: 9,
	abandoned: 2,
	timed_out: 0,
	full: 0,
	no_agents: 0,
	missed: 1,
	sla_breached: 3,
	callbacks_booked: 0,
	callbacks_answered: 0,
	callbacks_failed: 0,
	wait_ms: 120000,
	talk_ms: 900000,
	average_wait_ms: 10000,
	average_talk_ms: 75000,
	service_level_percent: 75
};

function live(waiting: number, since: string | null, available = 2): QueueLiveSummary {
	return {
		waiting,
		longest_waiting_since: since,
		agents: { available, ringing: 0, busy: 1, wrap_up: 0, on_break: 0, logged_out: 1 },
		counters
	};
}

const queue: Queue = {
	id: '3',
	number: '800',
	department_id: '1',
	name: 'Support line',
	strategy: 'round_robin',
	escalation: 'availability',
	escalation_seconds: 30,
	ring_seconds: 20,
	max_wait_seconds: 600,
	max_callers: 20,
	wrap_up_seconds: 15,
	priority: 5,
	sla_seconds: 30,
	missed_calls_logout: 0,
	music_class: '',
	language: '',
	prompt_set_id: '',
	intro_prompt: '',
	intro_full: false,
	position_interval_seconds: 60,
	announce_wait: true,
	comfort_prompts: ['queue.still_busy', 'queue.thanks_for_waiting'],
	comfort_interval_seconds: 45,
	comfort_random: false,
	callback: 'offer',
	callback_after_seconds: 120,
	callback_key: '2',
	callback_on_timeout: false,
	callback_prefix: '',
	leave_prompts: true,
	followup_days: 7,
	ring_mobiles: false,
	show_name: 'off',
	chat_limit: 3,
	chat_during_calls: false,
	recording_transcripts: 'server',
	schedule_id: '',
	supervisor_mails: ['callback_failed'],
	priority_callers: ['+4930231255*'],
	timeout_destination: { kind: 'extension', id: '7' },
	full_destination: null,
	no_agents_destination: null,
	stats_reset: 'daily',
	agents: [
		{ extension_id: '7', number: '202', name: 'Petra Lang', skill: 1, logged_in: true },
		{ extension_id: '8', number: '203', name: 'Lena Meyer', skill: 2, logged_in: false }
	],
	created_at: '2026-12-07T08:00:00.000Z',
	updated_at: '2026-12-07T08:00:00.000Z'
};

describe('the live sentences', () => {
	const now = Date.parse('2026-12-07T10:00:00.000Z');

	test('say who waits and for how long, and how many agents are free', () => {
		expect(liveLines(live(3, '2026-12-07T09:58:25.000Z'), 4, now)).toEqual([
			{ key: 'queues.live_waiting_other', values: { count: 3, seconds: 95 } },
			{ key: 'queues.live_agents', values: { free: 2, total: 4 } }
		]);
	});

	test('use the singular for one caller and say when nobody waits', () => {
		expect(liveLines(live(1, '2026-12-07T09:59:50.000Z'), 2, now)[0]?.key).toBe('queues.live_waiting_one');
		expect(liveLines(live(0, null), 2, now)[0]).toEqual({ key: 'queues.live_nobody', values: {} });
	});

	test('say that there are no live numbers without the engine', () => {
		expect(liveLines(null, 2, now)).toEqual([{ key: 'queues.live_off', values: {} }]);
		expect(countersLine(null)).toBeNull();
	});

	test('add the service level when the queue has one', () => {
		expect(countersLine(live(0, null))).toEqual({
			key: 'queues.counters_sla',
			values: { answered: 12, abandoned: 2, percent: 75 }
		});
		const plain = live(0, null);
		plain.counters = { ...counters, service_level_percent: null };
		expect(countersLine(plain)?.key).toBe('queues.counters');
	});

	test('show the chats only when the queue has any (#523)', () => {
		const none = {
			waiting: 0,
			longest_waiting_since: null,
			taken: 0,
			taken_in_sla: 0,
			service_level_percent: null
		};
		expect(hasChats(none)).toBe(false);
		expect(chatsLine(none)).toBeNull();
		expect(hasChats({ ...none, waiting: 1 })).toBe(true);
		expect(chatsLine({ ...none, taken: 3 })).toEqual({
			key: 'queues.chats_summary',
			values: { waiting: 0, taken: 3 }
		});
		expect(chatsLine({ ...none, waiting: 2, taken: 4, taken_in_sla: 3, service_level_percent: 75 })).toEqual({
			key: 'queues.chats_summary_sla',
			values: { waiting: 2, taken: 4, percent: 75 }
		});
	});

	test('never count a wait below zero', () => {
		expect(waitedSeconds('2026-12-07T10:00:05.000Z', now)).toBe(0);
		expect(waitedSeconds(null, now)).toBe(0);
		expect(waitedSeconds('not a time', now)).toBe(0);
	});
});

describe('the queue form', () => {
	test('reads a queue and sends it back unchanged', () => {
		const f = formFrom(queue);
		expect(f.comfort_prompts).toBe('queue.still_busy, queue.thanks_for_waiting');
		expect(f.timeout_destination).toBe('extension:7');
		const body = bodyFrom(f);
		expect(body.comfort_prompts).toEqual(queue.comfort_prompts);
		expect(body.timeout_destination).toEqual({ kind: 'extension', id: '7' });
		expect(body.full_destination).toBeNull();
		expect(body.agents).toEqual([
			{ extension_id: '7', skill: 1, logged_in: true },
			{ extension_id: '8', skill: 2, logged_in: false }
		]);
		expect(changesFrom(queue, f)).toEqual({});
	});

	test('sends only what changed', () => {
		const f = formFrom(queue);
		f.wrap_up_seconds = 30;
		f.full_destination = 'queue:4';
		f.schedule_id = '12';
		f.supervisor_mails = ['abandoned', 'callback_failed'];
		f.agents = moveAgent(f.agents, 1, -1);
		expect(changesFrom(queue, f)).toEqual({
			wrap_up_seconds: 30,
			full_destination: { kind: 'queue', id: '4' },
			schedule_id: '12',
			supervisor_mails: ['callback_failed', 'abandoned'],
			agents: [
				{ extension_id: '8', skill: 2 },
				{ extension_id: '7', skill: 1 }
			]
		});
		f.agents = f.agents.map((a) => ({ ...a, logged_in: !a.logged_in }));
		expect(changesFrom(queue, f).agents).toEqual([
			{ extension_id: '8', skill: 2, logged_in: true },
			{ extension_id: '7', skill: 1, logged_in: false }
		]);
	});

	test('an agent who signed out while the form was open stays signed out', () => {
		const before = formFrom(queue);
		const now = formFrom({ ...queue, agents: queue.agents.map((a) => ({ ...a, logged_in: false })) });
		expect(withLogins(before, now, before).agents.map((a) => a.logged_in)).toEqual([false, false]);
		// A box ticked in the form stays as ticked
		const mine = { ...before, agents: before.agents.map((a) => ({ ...a, logged_in: true })) };
		expect(withLogins(mine, now, before).agents.map((a) => a.logged_in)).toEqual([false, true]);
	});

	test('starts a new queue with the server defaults', () => {
		const f = formFrom(null);
		expect(f.strategy).toBe('ring_all');
		expect(f.ring_seconds).toBe(20);
		expect(f.stats_reset).toBe('daily');
		expect(f.chat_limit).toBe(3);
		expect(f.chat_during_calls).toBe(false);
		expect(f.agents).toEqual([]);
	});

	test('says early what the server would refuse', () => {
		const f = formFrom(null);
		expect(formProblems(f)).toEqual({ name: 'queues.name_required', number: 'queues.number_invalid' });
		Object.assign(f, {
			name: 'Support',
			number: '0800',
			ring_seconds: 2,
			position_interval_seconds: 5,
			comfort_interval_seconds: 3601,
			callback: 'offer',
			callback_key: '22',
			chat_limit: 101
		});
		expect(formProblems(f)).toEqual({
			number: 'queues.number_invalid',
			ring_seconds: 'queues.ring_invalid',
			position_interval_seconds: 'queues.interval_invalid',
			comfort_interval_seconds: 'queues.interval_invalid',
			callback_key: 'queues.key_invalid',
			chat_limit: 'queues.chat_limit_invalid'
		});
		Object.assign(f, {
			number: '800',
			ring_seconds: 20,
			position_interval_seconds: 0,
			comfort_interval_seconds: 10,
			callback_key: '#',
			chat_limit: 0
		});
		expect(formProblems(f)).toEqual({});
	});
});

describe('the helpers', () => {
	test('move an agent within the list only', () => {
		const list = formFrom(queue).agents;
		expect(moveAgent(list, 0, -1)).toBe(list);
		expect(moveAgent(list, 1, 1)).toBe(list);
		expect(moveAgent(list, 0, 1).map((a) => a.extension_id)).toEqual(['8', '7']);
	});

	test('turn destinations into select values and back', () => {
		expect(destValue(null)).toBe('');
		expect(destFrom('')).toBeNull();
		expect(destFrom('queue:12')).toEqual({ kind: 'queue', id: '12' });
		expect(destFrom(destValue({ kind: 'extension', id: '5' }))).toEqual({ kind: 'extension', id: '5' });
	});

	test('split lists and tell skill strategies apart', () => {
		expect(splitList(' a, ,b ,')).toEqual(['a', 'b']);
		expect(usesSkills('skills_round_robin')).toBe(true);
		expect(usesSkills('round_robin')).toBe(false);
	});
});

describe('own queue row (#2117)', () => {
	test('logged in without a device online says so, not "Logged out" next to Log out', () => {
		expect(ownQueueStateKey({ logged_in: true, state: 'logged_out' })).toBe('queues.state_no_device');
		expect(ownQueueStateKey({ logged_in: true, state: 'available' })).toBe('queues.state_available');
		expect(ownQueueStateKey({ logged_in: true, state: null })).toBe('queues.logged_in');
		expect(ownQueueStateKey({ logged_in: false, state: 'logged_out' })).toBe('switchboard.agent_off');
	});
});
