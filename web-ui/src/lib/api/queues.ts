/**
 * Call queues: /api/queues (list with live numbers, create, read, change,
 * delete), /api/queues/{id}/live, /api/queues/{id}/counters/reset,
 * /api/queues/{id}/agents/{extension_id} (a supervisor logs an agent in or
 * out), and an agent's own /api/me/queues and /api/me/agent. Shapes as in
 * openapi.json (Queue, QueueAgent, QueueListItem, QueuePage, QueueLive,
 * QueueChats, MyQueue, MyQueuePage, MyAgent). The pickers read /api/extensions.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';
import { RECORDING_TRANSCRIPTS } from './speech.ts';

export const STRATEGIES = [
	'ring_all',
	'hunt',
	'hunt_random_start',
	'round_robin',
	'longest_waiting',
	'least_talk_time',
	'fewest_answered',
	'hunt_by_threes_random',
	'hunt_by_threes_prioritized',
	'skills_ring_all',
	'skills_hunt_random_start',
	'skills_round_robin',
	'skills_fewest_answered'
] as const;
export type Strategy = (typeof STRATEGIES)[number];

export const ESCALATIONS = ['availability', 'time', 'cumulative'] as const;
export const RESETS = ['never', 'daily', 'weekly', 'monthly'] as const;
export const AGENT_STATES = ['available', 'ringing', 'busy', 'wrap_up', 'on_break', 'logged_out'] as const;
export type AgentState = (typeof AGENT_STATES)[number];

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const QueueAgent = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	/** 1 (best) to 5 */
	skill: v.number(),
	logged_in: v.boolean()
});
export type QueueAgent = v.InferOutput<typeof QueueAgent>;

const queueEntries = {
	id: v.string(),
	number: v.string(),
	department_id: v.string(),
	name: v.string(),
	strategy: v.picklist(STRATEGIES),
	escalation: v.picklist(ESCALATIONS),
	escalation_seconds: v.number(),
	ring_seconds: v.number(),
	max_wait_seconds: v.number(),
	max_callers: v.number(),
	wrap_up_seconds: v.number(),
	priority: v.number(),
	sla_seconds: v.number(),
	missed_calls_logout: v.number(),
	music_class: v.string(),
	language: v.string(),
	/** '' for its department's */
	prompt_set_id: v.string(),
	intro_prompt: v.string(),
	intro_full: v.boolean(),
	position_interval_seconds: v.number(),
	announce_wait: v.boolean(),
	comfort_prompts: v.array(v.string()),
	comfort_interval_seconds: v.number(),
	comfort_random: v.boolean(),
	callback: v.picklist(['off', 'offer']),
	callback_after_seconds: v.number(),
	callback_key: v.string(),
	callback_on_timeout: v.boolean(),
	callback_prefix: v.string(),
	/** Tell callers why before the queue sends them on (queue.full, queue.no_agents) */
	leave_prompts: v.boolean(),
	/** Days abandoned calls stay on the team's follow-up list; 0 keeps none */
	followup_days: v.number(),
	/** Ring agents' mobiles too, while their status rings the mobile */
	ring_mobiles: v.boolean(),
	/** Where the queue's name goes with the caller's on ringing devices */
	show_name: v.picklist(['off', 'before', 'after']),
	/** Open chats an agent may hold before the queue offers them no other; 0 is no limit */
	chat_limit: v.number(),
	/** Offer chats to agents on a call or in wrap-up too */
	chat_during_calls: v.boolean(),
	recording_transcripts: v.picklist(RECORDING_TRANSCRIPTS),
	/** The office hours the queue follows; "" for none */
	schedule_id: v.string(),
	/** The events the queue mails its supervisors about */
	supervisor_mails: v.array(v.string()),
	priority_callers: v.array(v.string()),
	timeout_destination: v.nullable(Destination),
	full_destination: v.nullable(Destination),
	no_agents_destination: v.nullable(Destination),
	stats_reset: v.picklist(RESETS),
	agents: v.array(QueueAgent),
	created_at: v.string(),
	updated_at: v.string()
};

export const Queue = v.object(queueEntries);
export type Queue = v.InferOutput<typeof Queue>;

export const QueueCounters = v.object({
	since: v.string(),
	calls: v.number(),
	answered: v.number(),
	answered_in_sla: v.number(),
	abandoned: v.number(),
	timed_out: v.number(),
	full: v.number(),
	no_agents: v.number(),
	missed: v.number(),
	sla_breached: v.number(),
	callbacks_booked: v.number(),
	callbacks_answered: v.number(),
	callbacks_failed: v.number(),
	wait_ms: v.number(),
	talk_ms: v.number(),
	average_wait_ms: v.number(),
	average_talk_ms: v.number(),
	service_level_percent: v.nullable(v.number())
});
export type QueueCounters = v.InferOutput<typeof QueueCounters>;

export const QueueAgentCounts = v.object({
	available: v.number(),
	ringing: v.number(),
	busy: v.number(),
	wrap_up: v.number(),
	on_break: v.number(),
	logged_out: v.number()
});
export type QueueAgentCounts = v.InferOutput<typeof QueueAgentCounts>;

const summaryEntries = {
	waiting: v.number(),
	longest_waiting_since: v.nullable(v.string()),
	agents: QueueAgentCounts,
	counters: QueueCounters
};
export const QueueLiveSummary = v.object(summaryEntries);
export type QueueLiveSummary = v.InferOutput<typeof QueueLiveSummary>;

export const QueueListItem = v.object({ ...queueEntries, live: v.nullable(QueueLiveSummary) });
export type QueueListItem = v.InferOutput<typeof QueueListItem>;
export const QueuePage = pageOf(QueueListItem);
export type QueuePage = v.InferOutput<typeof QueuePage>;

export const QueueCaller = v.object({
	position: v.number(),
	number: v.string(),
	name: v.string(),
	waiting_since: v.string(),
	priority: v.boolean(),
	sla_breached: v.boolean(),
	callback: v.boolean(),
	ringing_extension_ids: v.array(v.string())
});
export type QueueCaller = v.InferOutput<typeof QueueCaller>;

export const QueueLiveAgent = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	skill: v.number(),
	state: v.picklist(AGENT_STATES),
	wrap_up_until: v.nullable(v.string()),
	answered: v.number(),
	talk_ms: v.number(),
	missed_in_row: v.number()
});
export type QueueLiveAgent = v.InferOutput<typeof QueueLiveAgent>;

/** A queue's chat numbers, beside its call numbers (#523) */
export const QueueChats = v.object({
	waiting: v.number(),
	longest_waiting_since: v.nullable(v.string()),
	taken: v.number(),
	taken_in_sla: v.number(),
	service_level_percent: v.nullable(v.number())
});
export type QueueChats = v.InferOutput<typeof QueueChats>;

export const QueueLive = v.object({
	queue_id: v.string(),
	...summaryEntries,
	callers: v.array(QueueCaller),
	agent_states: v.array(QueueLiveAgent),
	chats: QueueChats
});
export type QueueLive = v.InferOutput<typeof QueueLive>;

export const MyQueue = v.object({
	queue_id: v.string(),
	number: v.string(),
	name: v.string(),
	skill: v.number(),
	logged_in: v.boolean(),
	state: v.nullable(v.picklist(AGENT_STATES)),
	waiting: v.nullable(v.number())
});
export type MyQueue = v.InferOutput<typeof MyQueue>;
export const MyQueuePage = pageOf(MyQueue);
export type MyQueuePage = v.InferOutput<typeof MyQueuePage>;

export const MyAgent = v.object({
	extension_id: v.string(),
	queues: v.number(),
	logged_in_queues: v.number(),
	on_break: v.boolean(),
	break_started_at: v.nullable(v.string()),
	break_reason: v.optional(v.string()),
	break_reason_id: v.optional(v.nullable(v.string()))
});
export type MyAgent = v.InferOutput<typeof MyAgent>;

/** An extension as the pickers need it (GET /api/extensions) */
export const ExtensionChoice = v.looseObject({ id: v.string(), number: v.string(), name: v.string() });
export type ExtensionChoice = v.InferOutput<typeof ExtensionChoice>;
export const ExtensionChoicePage = pageOf(ExtensionChoice);

/** What a create or a change sends; every member is optional on a change */
export type QueueBody = Partial<
	Omit<Queue, 'id' | 'agents' | 'created_at' | 'updated_at' | 'department_id'> & {
		department_id: string;
		agents: { extension_id: string; skill: number; logged_in: boolean }[];
	}
>;

/** Every queue the account may see, for pickers */
export function allQueues(signal?: AbortSignal): Promise<QueueListItem[]> {
	return allItems((limit, offset) => listQueues({ limit, offset }, signal));
}

export function listQueues(
	query: { q?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<QueuePage> {
	return api(wrapped(QueuePage), '/api/queues', {
		query: { q: query.q || undefined, limit: query.limit, offset: query.offset },
		signal
	});
}

export function getQueue(id: string, signal?: AbortSignal): Promise<Queue> {
	return api(wrapped(Queue), `/api/queues/${encodeURIComponent(id)}`, { signal });
}

export function createQueue(body: QueueBody): Promise<Queue> {
	return api(wrapped(Queue), '/api/queues', { method: 'POST', body });
}

export function updateQueue(id: string, body: QueueBody): Promise<Queue> {
	return api(wrapped(Queue), `/api/queues/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteQueue(id: string): Promise<unknown> {
	return api(Ok, `/api/queues/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function getQueueLive(id: string, signal?: AbortSignal): Promise<QueueLive> {
	return api(wrapped(QueueLive), `/api/queues/${encodeURIComponent(id)}/live`, { signal });
}

export function resetQueueCounters(id: string): Promise<unknown> {
	return api(Ok, `/api/queues/${encodeURIComponent(id)}/counters/reset`, { method: 'POST' });
}

export function setQueueAgent(id: string, extensionId: string, loggedIn: boolean): Promise<QueueAgent> {
	return api(
		wrapped(QueueAgent),
		`/api/queues/${encodeURIComponent(id)}/agents/${encodeURIComponent(extensionId)}`,
		{
			method: 'PATCH',
			body: { logged_in: loggedIn }
		}
	);
}

export function listMyQueues(signal?: AbortSignal): Promise<MyQueuePage> {
	return api(wrapped(MyQueuePage), '/api/me/queues', { query: { limit: 500, offset: 0 }, signal });
}

export function setMyQueue(id: string, loggedIn: boolean): Promise<MyQueue> {
	return api(wrapped(MyQueue), `/api/me/queues/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body: { logged_in: loggedIn }
	});
}

export function getMyAgent(signal?: AbortSignal): Promise<MyAgent> {
	return api(wrapped(MyAgent), '/api/me/agent', { signal });
}

export function setMyAgent(body: { on_break?: boolean; logged_in?: boolean }): Promise<MyAgent> {
	return api(wrapped(MyAgent), '/api/me/agent', { method: 'PATCH', body });
}

export function searchExtensions(
	q: string,
	signal?: AbortSignal
): Promise<v.InferOutput<typeof ExtensionChoicePage>> {
	return api(wrapped(ExtensionChoicePage), '/api/extensions', {
		query: { q: q || undefined, limit: 500, offset: 0 },
		signal
	});
}

/** An abandoned queue call on the follow-up list (GET /api/me/queue-missed) */
export const QueueMissedCall = v.object({
	call_id: v.string(),
	queue: v.object({ id: v.string(), number: v.string(), name: v.string() }),
	/** Empty for a caller who hid their number */
	number: v.string(),
	name: v.string(),
	started_at: v.string(),
	waited_ms: v.number()
});
export type QueueMissedCall = v.InferOutput<typeof QueueMissedCall>;
export const QueueMissedCallPage = pageOf(QueueMissedCall);

/** The abandoned calls of the queues whose waiting callers one sees, newest first */
export function listQueueMissed(signal?: AbortSignal): Promise<QueueMissedCall[]> {
	return api(wrapped(QueueMissedCallPage), '/api/me/queue-missed', { query: { limit: 500 }, signal }).then(
		(p) => p.items
	);
}

/** Takes an abandoned queue call off the team's follow-up list */
export async function handleQueueMissed(callId: string, calledBack: boolean): Promise<void> {
	await api(Ok, `/api/me/queue-missed/${encodeURIComponent(callId)}/handled`, {
		method: 'POST',
		body: { called_back: calledBack }
	});
}
