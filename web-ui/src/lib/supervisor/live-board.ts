/**
 * Pure state, event, filtering and formatting helpers for Supervisor > Live
 * (/supervisor/live). Tested without DOM.
 */

import * as v from 'valibot';
import { phoneText } from '#lib/i18n/phone.ts';
import { LiveCall, type LiveParty } from '#lib/api/calls.ts';
import type {
	MonitorSession,
	SupervisorLiveAgent,
	SupervisorLiveAgentQueue,
	SupervisorLiveBoard,
	SupervisorLiveCall,
	SupervisorLivePerson,
	SupervisorLiveQueue,
	SupervisorLiveWaiting,
	SwitchboardParty
} from '#lib/api/supervisor.ts';
import type { ConsoleEvent } from '#lib/shell/live-events.svelte.ts';

export type AgentPresenceKind = 'available' | 'on-call' | 'away' | 'offline';

/** Seconds elapsed since an ISO timestamp, clamped at 0 */
export function secondsSince(iso: string | null | undefined, nowMs: number): number {
	if (!iso) return 0;
	const t = Date.parse(iso);
	return Number.isNaN(t) ? 0 : Math.max(0, Math.floor((nowMs - t) / 1000));
}

/** Whole seconds until an ISO timestamp, clamped at 0 */
export function secondsLeft(iso: string | null | undefined, nowMs: number): number {
	if (!iso) return 0;
	const t = Date.parse(iso);
	return Number.isNaN(t) ? 0 : Math.max(0, Math.ceil((t - nowMs) / 1000));
}

/** MM:SS (or H:MM:SS over an hour) for live timers and wait lengths */
export function formatTimer(totalSeconds: number): string {
	const s = Math.max(0, Math.floor(totalSeconds));
	const h = Math.floor(s / 3600);
	const m = Math.floor((s % 3600) / 60);
	const sec = s % 60;
	const mm = String(m).padStart(2, '0');
	const ss = String(sec).padStart(2, '0');
	return h > 0 ? `${h}:${mm}:${ss}` : `${mm}:${ss}`;
}

/** Display label for a call party: name when set, else extension or formatted phone number */
export function partyLabel(
	p: { name: string; extension?: string; number: string } | null | undefined
): string {
	if (!p) return '';
	return p.name || p.extension || phoneText(p.number);
}

/** Formatted display number or extension for a party */
export function partyNumber(p: { extension?: string; number: string } | null | undefined): string {
	if (!p) return '';
	return p.extension || phoneText(p.number);
}

/** Who is speaking with the caller on an active call (the agent/answered side) */
export function callCounterparty(c: SupervisorLiveCall): LiveParty {
	if (c.answered_by && (c.answered_by.name || c.answered_by.extension || c.answered_by.number)) {
		return c.answered_by;
	}
	return c.to;
}

/** The extension id to target when starting listen/whisper/barge or blind transfer */
export function callTargetExtension(c: SupervisorLiveCall, ownExtensionId = ''): string {
	if (c.answered_by?.extension_id && c.answered_by.extension_id !== ownExtensionId) {
		return c.answered_by.extension_id;
	}
	for (const p of c.parties) {
		if (p.extension_id && p.extension_id !== ownExtensionId) return p.extension_id;
	}
	if (c.answered_by?.extension_id) return c.answered_by.extension_id;
	return c.parties.find((p) => p.extension_id)?.extension_id ?? c.to.extension_id ?? c.from.extension_id;
}

/**
 * The extension whose part of the call the person acts for (hold,
 * transfer, merge, add, park): the one that holds it when they may, else
 * their own, else the one that answered; '' when they may act for none
 */
export function callActor(c: SupervisorLiveCall): string {
	const holder = c.held_by?.extension_id ?? '';
	if (holder && c.control_extension_ids.includes(holder)) return holder;
	return c.control_extension_ids[0] ?? '';
}

/** The first party of the call that is not the acting extension */
export function otherParty(c: SupervisorLiveCall, actor: string): LiveParty {
	return c.parties.find((p) => p.extension_id !== actor) ?? c.from;
}

export interface JoinableCall {
	call: SupervisorLiveCall;
	/** The extension that is on both calls */
	actor: string;
}

/**
 * The answered calls of two this one can be merged or connected with: the
 * other calls of an extension the person may act for on both
 */
export function joinableCalls(calls: readonly SupervisorLiveCall[], c: SupervisorLiveCall): JoinableCall[] {
	const two = (x: SupervisorLiveCall) => x.state === 'talking' && x.parties.length === 2 && x.kind !== 'fax';
	if (!two(c)) return [];
	return calls
		.filter((x) => x.id !== c.id && two(x))
		.flatMap((call) => {
			const actor = c.control_extension_ids.find((id) => call.control_extension_ids.includes(id));
			return actor ? [{ call, actor }] : [];
		});
}

/** Whether a console event concerns the live board */
export function isLiveBoardEvent(e: ConsoleEvent): boolean {
	return (
		e.type === 'resync' ||
		e.type === 'pbx.link' ||
		e.type === 'queue.changed' ||
		e.type === 'parking.changed' ||
		e.type === 'extension.presence' ||
		e.type === 'extension.status' ||
		e.type.startsWith('call.')
	);
}

/**
 * Coalesces the board's reloads. The first change starts a wait of delayMs
 * and every change during it joins that one reload; a change while a
 * reload runs asks for one more after it. A steady stream of changes so
 * reloads once per delayMs: never once per event, never not at all, and
 * never two requests at once.
 */
export function boardSync(load: () => Promise<void>, delayMs = 400) {
	let timer: ReturnType<typeof setTimeout> | null = null;
	let running = false;
	let again = false;
	async function run() {
		timer = null;
		if (running) {
			again = true;
			return;
		}
		running = true;
		try {
			await load();
		} finally {
			running = false;
			if (again) {
				again = false;
				schedule();
			}
		}
	}
	function schedule() {
		if (timer) return;
		timer = setTimeout(() => void run(), delayMs);
	}
	function cancel() {
		if (timer) clearTimeout(timer);
		timer = null;
		again = false;
	}
	return { schedule, cancel };
}

/**
 * Every page of a list route, one after the other, up to max items: the
 * People list shows and searches every extension, not only the first page.
 */
export async function everyPage<T>(
	fetchPage: (offset: number) => Promise<{ items: T[]; total: number }>,
	max = 10_000
): Promise<{ items: T[]; total: number }> {
	const items: T[] = [];
	for (;;) {
		const page = await fetchPage(items.length);
		items.push(...page.items);
		if (page.items.length === 0 || items.length >= page.total || items.length >= max) {
			return { items, total: page.total };
		}
	}
}

/**
 * How old the board's people may get before a reload of the board loads
 * them again. The events follow their line and status, but none says that
 * someone was added, renamed, moved to another department or removed.
 */
export const PEOPLE_MAX_AGE_MS = 60_000;

/** Whether a reload of the board loads the people again: they loaded at loadedAt (null for not yet) */
export function peopleDue(loadedAt: number | null, now: number): boolean {
	return loadedAt !== null && now - loadedAt >= PEOPLE_MAX_AGE_MS;
}

/** The extension an extension.presence or extension.status event is about */
function eventExtension(e: ConsoleEvent): string | null {
	if (e.type === 'extension.presence') {
		const id = (e.extension as { id?: unknown } | undefined)?.id;
		return typeof id === 'string' ? id : null;
	}
	if (e.type === 'extension.status') {
		const id = (e.status as { extension_id?: unknown } | undefined)?.extension_id;
		return typeof id === 'string' ? id : null;
	}
	return null;
}

/**
 * Whether an event warrants a debounced snapshot refresh from
 * GET /api/supervisor/live (for queue counters, parked slots, sessions, or
 * server-side permissions). Plain call.started/ringing/held/resumed bursts
 * update in-place without triggering extra requests. A change of an
 * agent's line or status refreshes too, because whether an agent is free
 * is the server's call; the same change for anyone else does not.
 */
export function shouldRefreshBoard(e: ConsoleEvent, board?: SupervisorLiveBoard | null): boolean {
	const ext = eventExtension(e);
	if (ext !== null) return !!board?.agents.some((a) => a.extension_id === ext);
	return (
		e.type === 'resync' ||
		e.type === 'pbx.link' ||
		e.type === 'queue.changed' ||
		e.type === 'parking.changed' ||
		e.type === 'call.answered' ||
		e.type === 'call.transferred' ||
		e.type === 'call.ended'
	);
}

function toSwitchboardParty(p: LiveParty): SwitchboardParty {
	return { extension_id: p.extension_id, number: p.extension || p.number, name: p.name };
}

/**
 * Applies a single console WebSocket event onto the current board snapshot
 * in-place, returning a new board object when changed (or the same reference
 * when unaffected). Keeps 200-call bursts smooth with zero reload storms.
 * The people are not in the snapshot: applyPeopleEvent follows them.
 */
export function applyBoardEvent(
	board: SupervisorLiveBoard,
	event: ConsoleEvent,
	permissions: { canControl: boolean; canListen: boolean }
): SupervisorLiveBoard {
	if (event.type === 'pbx.link') {
		const link = event.link as { connected?: unknown } | undefined;
		if (typeof link?.connected === 'boolean') {
			return { ...board, live: link.connected };
		}
		return board;
	}

	if (event.type === 'extension.presence') {
		const ext = event.extension as
			{ id?: unknown; state?: unknown; registered_devices?: unknown } | undefined;
		if (typeof ext?.id !== 'string' || typeof ext.state !== 'string') return board;
		let changed = false;
		const patch = <T extends SupervisorLivePerson>(a: T): T => {
			if (a.extension_id !== ext.id) return a;
			changed = true;
			return {
				...a,
				line: ext.state as string,
				devices_online: typeof ext.registered_devices === 'number' ? ext.registered_devices : a.devices_online
			};
		};
		const agents = board.agents.map(patch);
		return changed ? { ...board, agents } : board;
	}

	if (event.type === 'extension.status') {
		const st = event.status as { extension_id?: unknown; status?: unknown; message?: unknown } | undefined;
		if (typeof st?.extension_id !== 'string' || typeof st.status !== 'string') return board;
		let changed = false;
		const patch = <T extends SupervisorLivePerson>(a: T): T => {
			if (a.extension_id !== st.extension_id) return a;
			changed = true;
			return {
				...a,
				status: st.status as string,
				status_message: typeof st.message === 'string' ? st.message : a.status_message
			};
		};
		const agents = board.agents.map(patch);
		return changed ? { ...board, agents } : board;
	}

	if (event.type === 'queue.changed') {
		const q = event.queue as { id?: unknown; waiting?: unknown } | undefined;
		if (typeof q?.id !== 'string' || typeof q.waiting !== 'number') return board;
		let changed = false;
		const queues = board.queues.map((item) => {
			if (item.id !== q.id) return item;
			changed = true;
			return { ...item, waiting: q.waiting as number };
		});
		return changed ? { ...board, queues } : board;
	}

	if (!event.type.startsWith('call.')) return board;
	const parsed = v.safeParse(LiveCall, event.call);
	if (!parsed.success) return board;
	const c = parsed.output;
	const ownId = board.own_extension?.extension_id ?? '';

	if (event.type === 'call.ended' || c.state === 'ended') {
		const calls = board.calls.filter((x) => x.id !== c.id);
		const waiting = board.waiting.filter((x) => x.call_id !== c.id);
		const sessions = board.sessions.filter((s) => s.call_id !== c.id && s.target_call_id !== c.id);
		const drop = <T extends SupervisorLivePerson>(a: T): T =>
			a.calls.some((ac) => ac.call_id === c.id)
				? { ...a, calls: a.calls.filter((ac) => ac.call_id !== c.id) }
				: a;
		const peopleCalls = Object.fromEntries(
			Object.entries(board.people_calls)
				.map(([ext, list]) => [ext, list.filter((pc) => pc.call_id !== c.id)] as const)
				.filter(([, list]) => list.length > 0)
		);
		return {
			...board,
			calls,
			waiting,
			sessions,
			agents: board.agents.map(drop).map((a) => (a.call_id === c.id ? { ...a, call_id: null } : a)),
			people_calls: peopleCalls
		};
	}

	if (board.sessions.some((session) => session.call_id === c.id)) return board;

	const prev = board.calls.find((x) => x.id === c.id);
	const prevWait = board.waiting.find((w) => w.call_id === c.id);
	const matchedQueue =
		prev?.queue ??
		prevWait?.queue ??
		(() => {
			if (c.to.extension_id) return null;
			const found = board.queues.find((q) => q.number === c.to.number);
			return found ? { id: found.id, number: found.number, name: found.name } : null;
		})();

	const isMine =
		!!ownId &&
		(c.from.extension_id === ownId ||
			c.to.extension_id === ownId ||
			c.answered_by?.extension_id === ownId ||
			c.parties.some((p) => p.extension_id === ownId));

	const targetExt = callTargetExtension(
		{
			...c,
			queue: matchedQueue,
			recording: false,
			may_control: false,
			may_listen: false,
			may_park: false,
			control_extension_ids: []
		},
		ownId
	);
	const wasTalking = prev?.state === 'talking';
	const updatedCall: SupervisorLiveCall = {
		...c,
		queue: matchedQueue,
		recording: prev?.recording ?? false,
		// Only the people on an emergency call end it
		may_control: c.emergency ? isMine : (prev?.may_control ?? (permissions.canControl || isMine)),
		may_listen:
			c.state === 'talking' && !c.emergency
				? wasTalking
					? (prev?.may_listen ?? false)
					: permissions.canListen && !!ownId && !!targetExt && targetExt !== ownId
				: false,
		may_park:
			c.state === 'talking' && !c.emergency
				? wasTalking
					? (prev?.may_park ?? false)
					: permissions.canControl && board.park_slots.length > 0
				: false,
		// The reload that follows says for whom else the person may act
		control_extension_ids:
			c.state !== 'talking' || c.kind === 'fax'
				? []
				: wasTalking && prev
					? prev.control_extension_ids.filter((id) => c.parties.some((p) => p.extension_id === id))
					: c.parties.some((p) => p.extension_id === ownId && !!ownId)
						? [ownId]
						: []
	};

	const calls = prev
		? board.calls.map((x) => (x.id === c.id ? updatedCall : x))
		: [updatedCall, ...board.calls];

	let waiting = board.waiting.filter((w) => w.call_id !== c.id);
	if (
		(c.state === 'ringing' || c.state === 'routing') &&
		!c.emergency &&
		c.direction !== 'outbound' &&
		matchedQueue !== null
	) {
		const entry: SupervisorLiveWaiting = {
			call_id: c.id,
			kind: 'queue',
			from: toSwitchboardParty(c.from),
			to: toSwitchboardParty(c.to),
			queue: matchedQueue,
			department_id: c.department_id,
			since: prevWait?.since ?? c.started_at,
			may_divert:
				prevWait?.may_divert ?? (permissions.canControl || (!!ownId && c.to.extension_id === ownId)),
			// The place and the marks come with the next snapshot
			position: prevWait?.position ?? null,
			priority: prevWait?.priority ?? false,
			sla_breached: prevWait?.sla_breached ?? false,
			callback: prevWait?.callback ?? false
		};
		waiting = [...waiting, entry];
	}

	return { ...board, calls, waiting };
}

/**
 * A console event applied to the board's people (GET
 * /api/supervisor/live/people, loaded once): an extension's line and its
 * registered devices, its status. Answers the same list when the event is
 * about nobody in it. Their calls come from each snapshot (withPeopleCalls).
 */
export function applyPeopleEvent(
	people: readonly SupervisorLivePerson[],
	event: ConsoleEvent
): readonly SupervisorLivePerson[] {
	let changed = false;
	let next: SupervisorLivePerson[] = [];
	if (event.type === 'extension.presence') {
		const ext = event.extension as
			{ id?: unknown; state?: unknown; registered_devices?: unknown } | undefined;
		if (typeof ext?.id !== 'string' || typeof ext.state !== 'string') return people;
		next = people.map((p) => {
			if (p.extension_id !== ext.id) return p;
			changed = true;
			return {
				...p,
				line: ext.state as string,
				devices_online: typeof ext.registered_devices === 'number' ? ext.registered_devices : p.devices_online
			};
		});
	} else if (event.type === 'extension.status') {
		const st = event.status as { extension_id?: unknown; status?: unknown; message?: unknown } | undefined;
		if (typeof st?.extension_id !== 'string' || typeof st.status !== 'string') return people;
		next = people.map((p) => {
			if (p.extension_id !== st.extension_id) return p;
			changed = true;
			return {
				...p,
				status: st.status as string,
				status_message: typeof st.message === 'string' ? st.message : p.status_message
			};
		});
	}
	return changed ? next : people;
}

/** The people with the calls of the latest snapshot: everyone without one has none */
export function withPeopleCalls(
	people: readonly SupervisorLivePerson[],
	calls: Readonly<Record<string, SupervisorLivePerson['calls']>>
): SupervisorLivePerson[] {
	return people.map((p) => {
		const mine = calls[p.extension_id] ?? [];
		return mine.length === 0 && p.calls.length === 0 ? p : { ...p, calls: mine };
	});
}

/** Active calls excluding calls currently waiting to be answered in Waiting in queue */
export function activeCallsForBoard(
	calls: readonly SupervisorLiveCall[],
	waiting: readonly SupervisorLiveWaiting[]
): SupervisorLiveCall[] {
	const waitIds = new Set(waiting.map((w) => w.call_id));
	return calls.filter((c) => !waitIds.has(c.id));
}

/** Filters active calls by caller, callee, number, extension, queue or trunk */
export function filterActiveCalls(calls: readonly SupervisorLiveCall[], query: string): SupervisorLiveCall[] {
	const q = query.trim().toLowerCase();
	if (!q) return [...calls];
	return calls.filter((c) => {
		const parts = [
			c.from.name,
			c.from.number,
			c.from.extension,
			c.to.name,
			c.to.number,
			c.to.extension,
			c.answered_by?.name ?? '',
			c.answered_by?.number ?? '',
			c.answered_by?.extension ?? '',
			c.queue?.name ?? '',
			c.trunk_name
		];
		return parts.some((p) => p.toLowerCase().includes(q));
	});
}

/** Filters waiting calls by caller, number, queue or target extension */
export function filterWaitingCalls(
	waiting: readonly SupervisorLiveWaiting[],
	query: string
): SupervisorLiveWaiting[] {
	const q = query.trim().toLowerCase();
	if (!q) return [...waiting];
	return waiting.filter((w) =>
		[w.from.name, w.from.number, w.to.name, w.to.number, w.queue?.name ?? ''].some((p) =>
			p.toLowerCase().includes(q)
		)
	);
}

/**
 * Callers waiting in a queue: the sum of the visible queues' own counts, the
 * one number the ribbon and every queue card show. Calls that ring a person
 * directly are calls up now, never waiting.
 */
export function boardWaitingCount(queues: readonly SupervisorLiveQueue[]): number {
	return queues.reduce((sum, q) => sum + q.waiting, 0);
}

/** Longest current wait in seconds across the waiting calls and the queues */
export function longestWaitSeconds(
	waiting: readonly SupervisorLiveWaiting[],
	queues: readonly SupervisorLiveQueue[],
	nowMs: number
): number {
	let longest = 0;
	for (const w of waiting) {
		longest = Math.max(longest, secondsSince(w.since, nowMs));
	}
	for (const q of queues) {
		if (q.longest_waiting_since) {
			longest = Math.max(longest, secondsSince(q.longest_waiting_since, nowMs));
		}
	}
	return longest;
}

/** Whether a person is on a call or one rings there: a line of the API (in_call, calling) or of an event (on_call) */
export function lineInUse(p: SupervisorLivePerson): boolean {
	return p.calls.length > 0 || ['on_call', 'in_call', 'calling', 'on_hold', 'ringing'].includes(p.line);
}

/** Presence dot kind of anyone on the board, from their line and status */
export function personPresenceKind(p: SupervisorLivePerson): AgentPresenceKind {
	if (lineInUse(p)) {
		return 'on-call';
	}
	if (p.line === 'offline') return 'offline';
	if (p.status !== 'available') return 'away';
	return 'available';
}

/** The membership an agent row shows: the selected queue's, or under Everyone the first one */
export function agentMembership(
	agent: SupervisorLiveAgent,
	queueId: string
): SupervisorLiveAgentQueue | null {
	if (queueId !== 'all') return agent.queues.find((q) => q.queue_id === queueId) ?? null;
	return (
		agent.queues.find((q) => q.on_break) ?? agent.queues.find((q) => q.logged_in) ?? agent.queues[0] ?? null
	);
}

/**
 * Presence dot kind for an agent row. The lime dot means free, the
 * server's test (free in the selected queue, or in any queue under
 * Everyone), so the dots, the queue cards and the ribbon agree.
 */
export function agentPresenceKind(agent: SupervisorLiveAgent, queueId: string): AgentPresenceKind {
	const person = personPresenceKind(agent);
	if (person === 'on-call') return person;
	const m = agentMembership(agent, queueId);
	if (m?.on_break) return 'away';
	if (queueId === 'all' ? agent.free : !!m?.free) return 'available';
	if (m && (m.state === 'busy' || m.state === 'ringing' || m.state === 'wrap_up')) return 'on-call';
	if (!agent.queues.some((q) => q.logged_in) || (queueId !== 'all' && m && !m.logged_in)) return 'offline';
	return person === 'available' ? 'away' : person;
}

/** Filters agents by queue chip ('all' or queue id) and optional search text */
export function filterBoardAgents(
	agents: readonly SupervisorLiveAgent[],
	queueFilter: string,
	query: string
): SupervisorLiveAgent[] {
	const q = query.trim().toLowerCase();
	return agents
		.filter((a) => {
			if (queueFilter !== 'all' && !a.queues.some((m) => m.queue_id === queueFilter)) {
				return false;
			}
			return matchesPerson(a, q);
		})
		.sort(byNumber);
}

function matchesPerson(p: SupervisorLivePerson, q: string): boolean {
	return (
		!q ||
		p.name.toLowerCase().includes(q) ||
		p.number.toLowerCase().includes(q) ||
		p.department_name.toLowerCase().includes(q)
	);
}

function byNumber(a: { number: string }, b: { number: string }): number {
	return a.number.length - b.number.length || a.number.localeCompare(b.number);
}

/** Filters people (every extension, agent or not) by search text */
export function filterBoardPeople(
	people: readonly SupervisorLivePerson[],
	query: string
): SupervisorLivePerson[] {
	const q = query.trim().toLowerCase();
	return people.filter((p) => matchesPerson(p, q)).sort(byNumber);
}

/**
 * Free and total agents for the ribbon: the selected queue's own counts,
 * or under Everyone the agents the server marks free. Both come from the
 * server's one test, so the ribbon, the queue cards and the list agree.
 */
export function agentAvailability(
	agents: readonly SupervisorLiveAgent[],
	queues: readonly SupervisorLiveQueue[],
	queueFilter: string
): { free: number; total: number } {
	if (queueFilter !== 'all') {
		const q = queues.find((item) => item.id === queueFilter);
		if (q) return { free: q.free_agents, total: q.total_agents };
	}
	return { free: agents.filter((a) => a.free).length, total: agents.length };
}

export type AgentRowAction = { kind: 'pause' | 'resume' | 'log_in'; queueId: string };

/**
 * The one button an agent row offers. Pause and Resume only for an agent
 * signed in to a queue the person may manage, and only where the break
 * reaches no queue the person may not change (may_break, #567; a break of
 * someone who takes no queue calls changes nothing); Log in for one signed
 * out of the selected queue; nothing when the person may manage none of
 * the queues.
 */
export function agentRowAction(agent: SupervisorLiveAgent, queueFilter: string): AgentRowAction | null {
	if (queueFilter !== 'all') {
		const m = agent.queues.find((q) => q.queue_id === queueFilter);
		if (!m?.may_change) return null;
		if (!m.logged_in) return { kind: 'log_in', queueId: m.queue_id };
		if (!m.may_break) return null;
		return { kind: m.on_break ? 'resume' : 'pause', queueId: m.queue_id };
	}
	const m = agent.queues.find((q) => q.may_change && q.logged_in && q.may_break);
	if (!m) return null;
	return { kind: m.on_break ? 'resume' : 'pause', queueId: m.queue_id };
}

/** Seconds of wrap-up left for a membership, null outside a wrap-up */
export function wrapUpSecondsLeft(m: SupervisorLiveAgentQueue | null, nowMs: number): number | null {
	if (!m || m.state !== 'wrap_up' || !m.wrap_up_until) return null;
	return secondsLeft(m.wrap_up_until, nowMs);
}

export type WaitingMark = 'priority' | 'sla' | 'callback';

/** The marks a waiting caller carries, in the order the card shows them */
export function waitingMarks(w: SupervisorLiveWaiting): WaitingMark[] {
	const out: WaitingMark[] = [];
	if (w.sla_breached) out.push('sla');
	if (w.priority) out.push('priority');
	if (w.callback) out.push('callback');
	return out;
}

/** A key for a waiting caller: a booked callback whose caller hung up has no call */
export function waitingKey(w: SupervisorLiveWaiting): string {
	return w.call_id || `${w.queue?.id ?? ''}:${w.position ?? ''}:${w.since}`;
}

/** Active listen-in sessions for a given call */
export function sessionsForCall(sessions: readonly MonitorSession[], callId: string): MonitorSession[] {
	return sessions.filter((s) => s.target_call_id === callId);
}

/** Candidate extensions for the transfer drawer: free first, then others, excluding current parties */
export function transferTargets(
	people: readonly SupervisorLivePerson[],
	excludeExtensionIds: readonly string[],
	query: string
): SupervisorLivePerson[] {
	const excluded = new Set(excludeExtensionIds.filter(Boolean));
	const q = query.trim().toLowerCase();
	const list = people.filter((a) => {
		if (excluded.has(a.extension_id)) return false;
		if (!q) return true;
		return a.name.toLowerCase().includes(q) || a.number.includes(q);
	});
	const rank = (a: SupervisorLivePerson) => {
		const kind = personPresenceKind(a);
		if (kind === 'available') return 0;
		if (kind === 'away') return 1;
		if (kind === 'on-call') return 2;
		return 3;
	};
	return list.sort((a, b) => rank(a) - rank(b) || byNumber(a, b));
}
