/**
 * The call centre's live tools (docs/supervisor.md): listen, whisper and
 * barge (/api/calls/{id}/monitor, /api/monitor/sessions,
 * /api/settings/monitor), divert a waiting call (/api/calls/{id}/divert),
 * the queue supervisors (/api/queues/{id}/supervisors) and their live
 * queue monitor (/api/supervisor/queues), the wallboards with their kiosk
 * links (/api/wallboards, /api/kiosk/wallboard), the switchboard
 * (/api/switchboard) and the live board with its people
 * (/api/supervisor/live, /api/supervisor/live/people). Shapes as in
 * openapi.json (MonitorSession, MonitorQueue, Wallboard, WallboardBoard,
 * Switchboard, SupervisorLiveBoard and the rest).
 */

import * as v from 'valibot';
import { LiveCall } from './calls.ts';
import { Ok, api, wrapped } from './client.ts';
import { ParkedParty } from './parking.ts';
import { AGENT_STATES, QueueChats } from './queues.ts';
import { pageOf } from './users.ts';

export const MODES = ['listen', 'whisper', 'barge'] as const;
export type Mode = (typeof MODES)[number];

const NullableTime = v.nullable(v.string());

/* ── Listen, whisper, barge ── */

export const MonitorParty = v.object({ extension_id: v.string(), number: v.string(), name: v.string() });
export type MonitorParty = v.InferOutput<typeof MonitorParty>;

export const MonitorSession = v.object({
	call_id: v.string(),
	mode: v.picklist(MODES),
	supervisor: MonitorParty,
	target_call_id: v.string(),
	party: MonitorParty,
	department_id: v.string(),
	started_at: v.string(),
	/** True for a session the person started: only those can be switched or ended */
	own: v.boolean()
});
export type MonitorSession = v.InferOutput<typeof MonitorSession>;
export const MonitorSessionPage = pageOf(MonitorSession);

export const MonitorStarted = v.object({ call_id: v.string() });
export const MonitorSettings = v.object({ tone: v.boolean() });
export type MonitorSettings = v.InferOutput<typeof MonitorSettings>;

/** Rings the person's device; once it answers it joins the call */
export function startMonitor(
	callId: string,
	mode: Mode,
	extensionId = ''
): Promise<v.InferOutput<typeof MonitorStarted>> {
	const body: Record<string, string> = { mode };
	if (extensionId) body.extension_id = extensionId;
	return api(wrapped(MonitorStarted), `/api/calls/${encodeURIComponent(callId)}/monitor`, {
		method: 'POST',
		body
	});
}

export function listMonitorSessions(signal?: AbortSignal): Promise<MonitorSession[]> {
	return api(wrapped(MonitorSessionPage), '/api/monitor/sessions', { signal }).then((p) => p.items);
}

export function setMonitorMode(callId: string, mode: Mode): Promise<MonitorSession> {
	return api(wrapped(MonitorSession), `/api/monitor/sessions/${encodeURIComponent(callId)}`, {
		method: 'PATCH',
		body: { mode }
	});
}

export async function endMonitorSession(callId: string): Promise<void> {
	await api(Ok, `/api/monitor/sessions/${encodeURIComponent(callId)}`, { method: 'DELETE' });
}

export function getMonitorSettings(): Promise<MonitorSettings> {
	return api(wrapped(MonitorSettings), '/api/settings/monitor');
}

export function setMonitorSettings(tone: boolean): Promise<MonitorSettings> {
	return api(wrapped(MonitorSettings), '/api/settings/monitor', { method: 'PATCH', body: { tone } });
}

/** Sends a call that rings or waits in a queue to number */
export async function divertCall(callId: string, number: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/divert`, { method: 'POST', body: { number } });
}

/* ── Queue supervisors and the live queue monitor ── */

export const QueueSupervisor = v.object({ extension_id: v.string(), number: v.string(), name: v.string() });
export type QueueSupervisor = v.InferOutput<typeof QueueSupervisor>;
export const QueueSupervisorPage = pageOf(QueueSupervisor);

export function listQueueSupervisors(queueId: string): Promise<QueueSupervisor[]> {
	return api(wrapped(QueueSupervisorPage), `/api/queues/${encodeURIComponent(queueId)}/supervisors`).then(
		(p) => p.items
	);
}

export function setQueueSupervisors(queueId: string, extensionIds: string[]): Promise<QueueSupervisor[]> {
	return api(wrapped(QueueSupervisorPage), `/api/queues/${encodeURIComponent(queueId)}/supervisors`, {
		method: 'PUT',
		body: { extension_ids: extensionIds }
	}).then((p) => p.items);
}

const rights = {
	supervised: v.boolean(),
	may_change_agents: v.boolean(),
	may_listen: v.boolean()
};

export const MonitorQueueItem = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	...rights,
	waiting: v.nullable(v.number())
});
export type MonitorQueueItem = v.InferOutput<typeof MonitorQueueItem>;
export const MonitorQueuePage = pageOf(MonitorQueueItem);

export const MonitorCaller = v.object({
	position: v.number(),
	number: v.string(),
	name: v.string(),
	waiting_since: v.string(),
	priority: v.boolean(),
	sla_breached: v.boolean(),
	callback: v.boolean()
});
export type MonitorCaller = v.InferOutput<typeof MonitorCaller>;

export const MonitorAgent = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	logged_in: v.boolean(),
	on_break: v.boolean(),
	state: v.nullable(v.picklist(AGENT_STATES)),
	wrap_up_until: NullableTime,
	answered: v.number(),
	call_id: v.nullable(v.string()),
	monitor_call_id: v.nullable(v.string()),
	/** The person may start or end the break here: it holds in every queue of the agent (#567) */
	may_break: v.boolean()
});
export type MonitorAgent = v.InferOutput<typeof MonitorAgent>;

export const MonitorQueue = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	sla_seconds: v.number(),
	...rights,
	live: v.boolean(),
	waiting: v.number(),
	longest_waiting_since: NullableTime,
	answered: v.number(),
	abandoned: v.number(),
	service_level_percent: v.nullable(v.number()),
	callers: v.array(MonitorCaller),
	agents: v.array(MonitorAgent),
	chats: QueueChats
});
export type MonitorQueue = v.InferOutput<typeof MonitorQueue>;

export function listMonitorQueues(signal?: AbortSignal): Promise<MonitorQueueItem[]> {
	return api(wrapped(MonitorQueuePage), '/api/supervisor/queues', { signal }).then((p) => p.items);
}

export function getMonitorQueue(id: string, signal?: AbortSignal): Promise<MonitorQueue> {
	return api(wrapped(MonitorQueue), `/api/supervisor/queues/${encodeURIComponent(id)}`, { signal });
}

export function setMonitorAgent(
	queueId: string,
	extensionId: string,
	change: { logged_in?: boolean; on_break?: boolean }
): Promise<MonitorAgent> {
	return api(
		wrapped(MonitorAgent),
		`/api/supervisor/queues/${encodeURIComponent(queueId)}/agents/${encodeURIComponent(extensionId)}`,
		{ method: 'PATCH', body: change }
	);
}

/* ── Wallboards ── */

export const Wallboard = v.object({
	id: v.string(),
	name: v.string(),
	department_id: v.string(),
	queue_ids: v.array(v.string()),
	kiosk: v.boolean(),
	kiosk_hint: v.string(),
	kiosk_created_at: NullableTime,
	may_edit: v.boolean(),
	created_at: v.string(),
	updated_at: v.string()
});
export type Wallboard = v.InferOutput<typeof Wallboard>;
export const WallboardPage = pageOf(Wallboard);

const count = v.number();
export const WallboardNumbers = v.object({
	waiting: count,
	longest_waiting_since: NullableTime,
	agents: v.object({
		available: count,
		ringing: count,
		busy: count,
		wrap_up: count,
		on_break: count,
		logged_out: count
	}),
	calls: count,
	answered: count,
	abandoned: count,
	answered_in_sla: count,
	service_level_percent: v.nullable(v.number()),
	average_wait_ms: count,
	sla_breached_waiting: count,
	chats: QueueChats
});
export type WallboardNumbers = v.InferOutput<typeof WallboardNumbers>;

export const WallboardBoard = v.object({
	id: v.string(),
	name: v.string(),
	live: v.boolean(),
	queues: v.array(
		v.object({
			id: v.string(),
			number: v.string(),
			name: v.string(),
			sla_seconds: v.number(),
			counters_since: NullableTime,
			numbers: WallboardNumbers
		})
	),
	totals: WallboardNumbers,
	agents: v.array(
		v.object({
			extension_id: v.string(),
			number: v.string(),
			name: v.string(),
			state: v.picklist(AGENT_STATES)
		})
	),
	at: v.string()
});
export type WallboardBoard = v.InferOutput<typeof WallboardBoard>;

export const KioskLink = v.object({ token: v.string(), path: v.string() });
export type KioskLink = v.InferOutput<typeof KioskLink>;

export interface WallboardBody {
	name?: string;
	department_id?: string;
	queue_ids?: string[];
}

export function listWallboards(signal?: AbortSignal): Promise<Wallboard[]> {
	return api(wrapped(WallboardPage), '/api/wallboards', { signal }).then((p) => p.items);
}

export function getWallboard(id: string): Promise<Wallboard> {
	return api(wrapped(Wallboard), `/api/wallboards/${encodeURIComponent(id)}`);
}

export function createWallboard(body: WallboardBody): Promise<Wallboard> {
	return api(wrapped(Wallboard), '/api/wallboards', { method: 'POST', body });
}

export function updateWallboard(id: string, body: WallboardBody): Promise<Wallboard> {
	return api(wrapped(Wallboard), `/api/wallboards/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export async function deleteWallboard(id: string): Promise<void> {
	await api(Ok, `/api/wallboards/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function getWallboardLive(id: string, signal?: AbortSignal): Promise<WallboardBoard> {
	return api(wrapped(WallboardBoard), `/api/wallboards/${encodeURIComponent(id)}/live`, { signal });
}

export function createKioskLink(id: string): Promise<KioskLink> {
	return api(wrapped(KioskLink), `/api/wallboards/${encodeURIComponent(id)}/kiosk-link`, { method: 'POST' });
}

export async function revokeKioskLink(id: string): Promise<void> {
	await api(Ok, `/api/wallboards/${encodeURIComponent(id)}/kiosk-link`, { method: 'DELETE' });
}

/** The board of a kiosk link, without a session */
export function getKioskBoard(token: string, signal?: AbortSignal): Promise<WallboardBoard> {
	return api(wrapped(WallboardBoard), '/api/kiosk/wallboard', {
		headers: { 'X-NeoPBX-Kiosk': token },
		allowAnonymous: true,
		signal
	});
}

/* ── The switchboard ── */

export const SwitchboardParty = v.object({ extension_id: v.string(), number: v.string(), name: v.string() });
export type SwitchboardParty = v.InferOutput<typeof SwitchboardParty>;

export const SwitchboardCall = v.object({
	call_id: v.string(),
	state: v.string(),
	direction: v.string(),
	on_hold: v.boolean(),
	emergency: v.boolean(),
	/** A call to a help line (decision P86): the server sends no number; show "Help line" */
	help_line: v.boolean(),
	peer: SwitchboardParty,
	since: v.string()
});
export type SwitchboardCall = v.InferOutput<typeof SwitchboardCall>;

export const SwitchboardExtension = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	status: v.string(),
	status_message: v.string(),
	line: v.string(),
	devices_online: v.number(),
	calls: v.array(SwitchboardCall)
});
export type SwitchboardExtension = v.InferOutput<typeof SwitchboardExtension>;

const SwitchboardQueueRef = v.object({ id: v.string(), number: v.string(), name: v.string() });

export const SwitchboardWaiting = v.object({
	call_id: v.string(),
	kind: v.picklist(['ringing', 'queue']),
	from: SwitchboardParty,
	to: SwitchboardParty,
	queue: v.nullable(SwitchboardQueueRef),
	department_id: v.string(),
	since: v.string(),
	may_divert: v.boolean()
});
export type SwitchboardWaiting = v.InferOutput<typeof SwitchboardWaiting>;

export const SwitchboardAgent = v.object({
	extension_id: v.string(),
	on_break: v.boolean(),
	queues: v.array(
		v.object({
			queue_id: v.string(),
			number: v.string(),
			name: v.string(),
			logged_in: v.boolean(),
			state: v.nullable(v.string()),
			waiting: v.nullable(v.number()),
			offered: v.array(v.object({ number: v.string(), name: v.string(), since: v.string() }))
		})
	)
});
export type SwitchboardAgent = v.InferOutput<typeof SwitchboardAgent>;

export const Switchboard = v.object({
	own_extension: v.nullable(SwitchboardParty),
	live: v.boolean(),
	extensions: v.array(SwitchboardExtension),
	waiting: v.array(SwitchboardWaiting),
	agent: v.nullable(SwitchboardAgent),
	at: v.string()
});
export type Switchboard = v.InferOutput<typeof Switchboard>;

export function getSwitchboard(signal?: AbortSignal): Promise<Switchboard> {
	return api(wrapped(Switchboard), '/api/switchboard', { signal });
}

/**
 * Hands the other party of an extension's call to number (a blind
 * transfer, POST /api/calls/{id}/transfer); the switchboard does it for
 * another extension with call.control.
 */
export async function transferCall(callId: string, extensionId: string, number: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/transfer`, {
		method: 'POST',
		body: { extension_id: extensionId, number }
	});
}

export async function holdCall(callId: string, extensionId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/hold`, {
		method: 'POST',
		body: { extension_id: extensionId }
	});
}

export async function resumeCall(callId: string, extensionId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/resume`, {
		method: 'POST',
		body: { extension_id: extensionId }
	});
}

/** Connects the other parties of two calls of the extension with each other */
export async function connectCalls(callId: string, extensionId: string, otherId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/transfer`, {
		method: 'POST',
		body: { extension_id: extensionId, call_id: otherId }
	});
}

/** Joins the other party of the extension's call `otherId` into this one */
export async function mergeInto(callId: string, extensionId: string, otherId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/merge`, {
		method: 'POST',
		body: { extension_id: extensionId, call_id: otherId }
	});
}

/** Rings a number that joins the call once it answers */
export async function addToCall(callId: string, extensionId: string, number: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/add`, {
		method: 'POST',
		body: { extension_id: extensionId, number }
	});
}

export async function cancelAdd(callId: string, extensionId: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(callId)}/add/cancel`, {
		method: 'POST',
		body: { extension_id: extensionId }
	});
}

/** Logs the signed-in agent into or out of a queue (PATCH /api/me/queues/{id}) */
export async function setOwnQueueLogin(queueId: string, loggedIn: boolean): Promise<void> {
	await api(Ok, `/api/me/queues/${encodeURIComponent(queueId)}`, {
		method: 'PATCH',
		body: { logged_in: loggedIn }
	});
}

/** Starts or ends the signed-in agent's break (PATCH /api/me/agent) */
export async function setOwnBreak(onBreak: boolean): Promise<void> {
	await api(Ok, '/api/me/agent', { method: 'PATCH', body: { on_break: onBreak } });
}

/* ── Unified Supervisor Live Board ── */

export const SupervisorLiveSections = v.object({
	calls: v.boolean(),
	queues: v.boolean(),
	ring_groups: v.boolean(),
	agents: v.boolean(),
	parking: v.boolean(),
	wallboards: v.boolean(),
	/** May list the people (GET /api/supervisor/live/people) */
	people: v.boolean()
});
export type SupervisorLiveSections = v.InferOutput<typeof SupervisorLiveSections>;

export const SupervisorLiveCall = v.object({
	...LiveCall.entries,
	queue: v.nullable(v.object({ id: v.string(), number: v.string(), name: v.string() })),
	recording: v.boolean(),
	may_control: v.boolean(),
	may_listen: v.boolean(),
	may_park: v.boolean(),
	/** The extensions on the answered call the person may hold, transfer, merge and add for, their own first */
	control_extension_ids: v.array(v.string())
});
export type SupervisorLiveCall = v.InferOutput<typeof SupervisorLiveCall>;

export const SupervisorLiveQueue = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	sla_seconds: v.number(),
	...rights,
	may_edit_supervisors: v.boolean(),
	waiting: v.number(),
	longest_waiting_since: NullableTime,
	answered: v.number(),
	abandoned: v.number(),
	service_level_percent: v.nullable(v.number()),
	free_agents: v.number(),
	total_agents: v.number(),
	chats: QueueChats
});
export type SupervisorLiveQueue = v.InferOutput<typeof SupervisorLiveQueue>;

export const SupervisorLiveRingGroup = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	member_ids: v.array(v.string()),
	free_members: v.number(),
	total_members: v.number()
});
export type SupervisorLiveRingGroup = v.InferOutput<typeof SupervisorLiveRingGroup>;

/** One queue membership of an agent; free is the server's one test of a free agent */
export const SupervisorLiveAgentQueue = v.object({
	queue_id: v.string(),
	logged_in: v.boolean(),
	on_break: v.boolean(),
	state: v.nullable(v.string()),
	wrap_up_until: NullableTime,
	answered: v.number(),
	free: v.boolean(),
	may_change: v.boolean(),
	/** The person may start or end the break through this queue: it holds in every queue of the agent (#567) */
	may_break: v.boolean(),
	/** The agent's status logged them out of the queue */
	by_status: v.boolean()
});
export type SupervisorLiveAgentQueue = v.InferOutput<typeof SupervisorLiveAgentQueue>;

/** An extension presence.view shows: rooms and door phones too (transfer targets) */
export const SupervisorLivePerson = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	department_name: v.string(),
	status: v.string(),
	status_message: v.string(),
	line: v.string(),
	devices_online: v.number(),
	calls: v.array(SwitchboardCall),
	may_open_status: v.boolean(),
	/** The person may set this extension's status */
	may_set_status: v.boolean()
});
export type SupervisorLivePerson = v.InferOutput<typeof SupervisorLivePerson>;

/** An agent: a member of a queue the person may watch, free in at least one of them or not */
export const SupervisorLiveAgent = v.object({
	...SupervisorLivePerson.entries,
	free: v.boolean(),
	queues: v.array(SupervisorLiveAgentQueue),
	/** The queue call the agent talks in now, when the person may see or listen to it */
	call_id: v.nullable(v.string())
});
export type SupervisorLiveAgent = v.InferOutput<typeof SupervisorLiveAgent>;

/** A caller waiting in a queue, with the queue monitor's marks */
export const SupervisorLiveWaiting = v.object({
	...SwitchboardWaiting.entries,
	kind: v.literal('queue'),
	queue: SwitchboardQueueRef,
	position: v.number(),
	priority: v.boolean(),
	sla_breached: v.boolean(),
	callback: v.boolean()
});
/**
 * The same on the page's board: an entry it added from a live event before
 * the next snapshot has no position yet, and may lack its queue.
 */
export type SupervisorLiveWaiting = Omit<
	v.InferOutput<typeof SupervisorLiveWaiting>,
	'queue' | 'position'
> & {
	queue: v.InferOutput<typeof SwitchboardQueueRef> | null;
	position: number | null;
};

export const SupervisorLiveParkSlot = v.object({
	id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string(),
	capacity: v.number(),
	/** How long a call stays parked before it comes back */
	timeout_seconds: v.number(),
	may_retrieve: v.boolean()
});
export type SupervisorLiveParkSlot = v.InferOutput<typeof SupervisorLiveParkSlot>;

export const SupervisorLiveParkedCall = v.object({
	call_id: v.string(),
	slot_id: v.string(),
	slot_number: v.string(),
	slot_name: v.string(),
	department_id: v.string(),
	party: ParkedParty,
	parker: ParkedParty,
	parked_at: v.string(),
	returns_at: v.string(),
	may_retrieve: v.boolean()
});
export type SupervisorLiveParkedCall = v.InferOutput<typeof SupervisorLiveParkedCall>;

export const SupervisorLiveParkCodes = v.object({ park_code: v.string(), retrieve_code: v.string() });
export type SupervisorLiveParkCodes = v.InferOutput<typeof SupervisorLiveParkCodes>;

export const SupervisorLiveBoard = v.object({
	live: v.boolean(),
	own_extension: v.nullable(SwitchboardParty),
	own_agent: v.nullable(SwitchboardAgent),
	sections: SupervisorLiveSections,
	may_edit_parking: v.boolean(),
	calls: v.array(SupervisorLiveCall),
	waiting: v.array(SupervisorLiveWaiting),
	parked: v.array(SupervisorLiveParkedCall),
	park_slots: v.array(SupervisorLiveParkSlot),
	park_codes: v.nullable(SupervisorLiveParkCodes),
	queues: v.array(SupervisorLiveQueue),
	ring_groups: v.array(SupervisorLiveRingGroup),
	agents: v.array(SupervisorLiveAgent),
	/** The calls of the people who are in one now, by extension id */
	people_calls: v.record(v.string(), v.array(SwitchboardCall)),
	sessions: v.array(MonitorSession),
	at: v.string()
});
export type SupervisorLiveBoard = Omit<v.InferOutput<typeof SupervisorLiveBoard>, 'waiting'> & {
	waiting: SupervisorLiveWaiting[];
};

export function getSupervisorLiveBoard(signal?: AbortSignal): Promise<SupervisorLiveBoard> {
	return api(wrapped(SupervisorLiveBoard), '/api/supervisor/live', { signal });
}

export const SupervisorLivePersonPage = pageOf(SupervisorLivePerson);
export type SupervisorLivePersonPage = v.InferOutput<typeof SupervisorLivePersonPage>;

/**
 * A page of the people of the board (GET /api/supervisor/live/people):
 * every extension presence.view shows, by number. The board loads every
 * page once and then follows the events, so its reloads stay small.
 */
export function listSupervisorLivePeople(
	query: { q?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<SupervisorLivePersonPage> {
	return api(wrapped(SupervisorLivePersonPage), '/api/supervisor/live/people', {
		query: { ...query },
		signal
	});
}
