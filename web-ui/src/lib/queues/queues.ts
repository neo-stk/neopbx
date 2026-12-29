/**
 * The logic of the queue pages without DOM: the language keys of
 * strategies and agent states, the live numbers and the chats as
 * sentences, and the queue sheet's form with its checks and the body it
 * sends.
 */

import type {
	AgentState,
	Destination,
	Queue,
	QueueBody,
	QueueChats,
	QueueLiveSummary,
	Strategy
} from '#lib/api/queues.ts';
import { type RecordingTranscripts } from '#lib/api/speech.ts';
import type { ShowName } from '#lib/callrules/show-name.ts';

/** Literal keys, so the language test finds them */
export const STRATEGY_KEY: Record<Strategy, string> = {
	ring_all: 'queues.strategy_ring_all',
	hunt: 'queues.strategy_hunt',
	hunt_random_start: 'queues.strategy_hunt_random_start',
	round_robin: 'queues.strategy_round_robin',
	longest_waiting: 'queues.strategy_longest_waiting',
	least_talk_time: 'queues.strategy_least_talk_time',
	fewest_answered: 'queues.strategy_fewest_answered',
	hunt_by_threes_random: 'queues.strategy_hunt_by_threes_random',
	hunt_by_threes_prioritized: 'queues.strategy_hunt_by_threes_prioritized',
	skills_ring_all: 'queues.strategy_skills_ring_all',
	skills_hunt_random_start: 'queues.strategy_skills_hunt_random_start',
	skills_round_robin: 'queues.strategy_skills_round_robin',
	skills_fewest_answered: 'queues.strategy_skills_fewest_answered'
};

export const ESCALATION_KEY: Record<string, string> = {
	availability: 'queues.escalation_availability',
	time: 'queues.escalation_time',
	cumulative: 'queues.escalation_cumulative'
};

export const RESET_KEY: Record<string, string> = {
	never: 'queues.reset_never',
	daily: 'queues.reset_daily',
	weekly: 'queues.reset_weekly',
	monthly: 'queues.reset_monthly'
};

export const AGENT_STATE_KEY: Record<AgentState, string> = {
	available: 'queues.state_available',
	ringing: 'queues.state_ringing',
	busy: 'queues.state_busy',
	wrap_up: 'queues.state_wrap_up',
	on_break: 'queues.state_on_break',
	logged_out: 'queues.state_logged_out'
};

/**
 * What one's own row of a queue says. The login comes first: logged in
 * while the queue engine says logged_out means that no device of the
 * agent is online, not that the agent logged out (#2117).
 */
export function ownQueueStateKey(q: { logged_in: boolean; state: string | null }): string {
	if (!q.logged_in) return 'switchboard.agent_off';
	if (q.state === 'logged_out') return 'queues.state_no_device';
	return (q.state && AGENT_STATE_KEY[q.state as AgentState]) || 'queues.logged_in';
}

export const AGENT_STATE_TONE: Record<AgentState, 'good' | 'waiting' | 'neutral' | 'warning'> = {
	available: 'good',
	ringing: 'waiting',
	busy: 'waiting',
	wrap_up: 'neutral',
	on_break: 'warning',
	logged_out: 'neutral'
};

/** Whether a strategy routes by skill level */
export function usesSkills(s: Strategy): boolean {
	return s.startsWith('skills_');
}

/** How long someone has waited, in whole seconds, never below zero */
export function waitedSeconds(since: string | null, now: number): number {
	if (!since) return 0;
	const at = Date.parse(since);
	if (Number.isNaN(at)) return 0;
	return Math.max(0, Math.floor((now - at) / 1000));
}

/** A sentence: a language key and its values */
export interface Line {
	key: string;
	values: Record<string, number>;
}

/**
 * The live numbers of a queue as sentences for its row: who waits and for
 * how long, and how many agents are free. A null live means the call
 * engine does not run.
 */
export function liveLines(live: QueueLiveSummary | null, agents: number, now: number): Line[] {
	if (!live) return [{ key: 'queues.live_off', values: {} }];
	const lines: Line[] = [];
	if (live.waiting === 0) {
		lines.push({ key: 'queues.live_nobody', values: {} });
	} else {
		lines.push({
			key: live.waiting === 1 ? 'queues.live_waiting_one' : 'queues.live_waiting_other',
			values: { count: live.waiting, seconds: waitedSeconds(live.longest_waiting_since, now) }
		});
	}
	lines.push({ key: 'queues.live_agents', values: { free: live.agents.available, total: agents } });
	return lines;
}

/** The counters of a queue as one sentence, null without live numbers */
export function countersLine(live: QueueLiveSummary | null): Line | null {
	if (!live) return null;
	const c = live.counters;
	if (c.service_level_percent !== null) {
		return {
			key: 'queues.counters_sla',
			values: { answered: c.answered, abandoned: c.abandoned, percent: c.service_level_percent }
		};
	}
	return { key: 'queues.counters', values: { answered: c.answered, abandoned: c.abandoned } };
}

/** Whether a queue has chats to show: one waits or one was taken (#523) */
export function hasChats(c: QueueChats): boolean {
	return c.waiting > 0 || c.taken > 0;
}

/** A queue's chats as one sentence, beside its calls; null without chats */
export function chatsLine(c: QueueChats): Line | null {
	if (!hasChats(c)) return null;
	if (c.service_level_percent !== null) {
		return {
			key: 'queues.chats_summary_sla',
			values: { waiting: c.waiting, taken: c.taken, percent: c.service_level_percent }
		};
	}
	return { key: 'queues.chats_summary', values: { waiting: c.waiting, taken: c.taken } };
}

/** A destination as the value of a Select: kind:id, "" for none */
export function destValue(d: Destination | null): string {
	return d ? `${d.kind}:${d.id}` : '';
}

export function destFrom(value: string): Destination | null {
	const i = value.indexOf(':');
	if (i <= 0) return null;
	return { kind: value.slice(0, i), id: value.slice(i + 1) };
}

/** A comma-separated text as a list without blanks */
export function splitList(text: string): string[] {
	return text
		.split(',')
		.map((s) => s.trim())
		.filter(Boolean);
}

export interface AgentRow {
	extension_id: string;
	number: string;
	name: string;
	skill: number;
	logged_in: boolean;
}

/** The queue sheet's values */
export interface QueueForm {
	name: string;
	number: string;
	strategy: Strategy;
	escalation: 'availability' | 'time' | 'cumulative';
	escalation_seconds: number;
	ring_seconds: number;
	wrap_up_seconds: number;
	priority: number;
	max_wait_seconds: number;
	max_callers: number;
	sla_seconds: number;
	missed_calls_logout: number;
	stats_reset: 'never' | 'daily' | 'weekly' | 'monthly';
	music_class: string;
	language: string;
	prompt_set_id: string;
	intro_prompt: string;
	intro_full: boolean;
	position_interval_seconds: number;
	announce_wait: boolean;
	comfort_prompts: string;
	comfort_interval_seconds: number;
	comfort_random: boolean;
	callback: 'off' | 'offer';
	callback_after_seconds: number;
	callback_key: string;
	callback_on_timeout: boolean;
	callback_prefix: string;
	leave_prompts: boolean;
	followup_days: number;
	ring_mobiles: boolean;
	show_name: ShowName;
	chat_limit: number;
	chat_during_calls: boolean;
	recording_transcripts: RecordingTranscripts;
	schedule_id: string;
	supervisor_mails: string[];
	priority_callers: string;
	timeout_destination: string;
	full_destination: string;
	no_agents_destination: string;
	agents: AgentRow[];
}

/** The events a queue may mail its supervisors about, in the sheet's order */
export const SUPERVISOR_MAILS = [
	'callback_booked',
	'callback_failed',
	'sla_breached',
	'abandoned',
	'agent_logged_out'
] as const;

/** The label of each supervisor mail */
export const SUPERVISOR_MAIL_KEY: Record<(typeof SUPERVISOR_MAILS)[number], string> = {
	callback_booked: 'queues.mails_callback_booked',
	callback_failed: 'queues.mails_callback_failed',
	sla_breached: 'queues.mails_sla_breached',
	abandoned: 'queues.mails_abandoned',
	agent_logged_out: 'queues.mails_agent_logged_out'
};

/** The form of a queue, or of a new one with the server's defaults */
export function formFrom(q: Queue | null): QueueForm {
	return {
		name: q?.name ?? '',
		number: q?.number ?? '',
		strategy: q?.strategy ?? 'ring_all',
		escalation: q?.escalation ?? 'availability',
		escalation_seconds: q?.escalation_seconds ?? 30,
		ring_seconds: q?.ring_seconds ?? 20,
		wrap_up_seconds: q?.wrap_up_seconds ?? 0,
		priority: q?.priority ?? 0,
		max_wait_seconds: q?.max_wait_seconds ?? 0,
		max_callers: q?.max_callers ?? 0,
		sla_seconds: q?.sla_seconds ?? 0,
		missed_calls_logout: q?.missed_calls_logout ?? 0,
		stats_reset: q?.stats_reset ?? 'daily',
		music_class: q?.music_class ?? '',
		language: q?.language ?? '',
		prompt_set_id: q?.prompt_set_id ?? '',
		intro_prompt: q?.intro_prompt ?? '',
		intro_full: q?.intro_full ?? false,
		position_interval_seconds: q?.position_interval_seconds ?? 0,
		announce_wait: q?.announce_wait ?? false,
		comfort_prompts: (q?.comfort_prompts ?? []).join(', '),
		comfort_interval_seconds: q?.comfort_interval_seconds ?? 0,
		comfort_random: q?.comfort_random ?? false,
		callback: q?.callback ?? 'off',
		callback_after_seconds: q?.callback_after_seconds ?? 120,
		callback_key: q?.callback_key ?? '2',
		callback_on_timeout: q?.callback_on_timeout ?? false,
		callback_prefix: q?.callback_prefix ?? '',
		leave_prompts: q?.leave_prompts ?? true,
		followup_days: q?.followup_days ?? 7,
		ring_mobiles: q?.ring_mobiles ?? false,
		show_name: q?.show_name ?? 'off',
		chat_limit: q?.chat_limit ?? 3,
		chat_during_calls: q?.chat_during_calls ?? false,
		recording_transcripts: q?.recording_transcripts ?? 'server',
		schedule_id: q?.schedule_id ?? '',
		supervisor_mails: [...(q?.supervisor_mails ?? ['callback_failed', 'agent_logged_out'])],
		priority_callers: (q?.priority_callers ?? []).join(', '),
		timeout_destination: destValue(q?.timeout_destination ?? null),
		full_destination: destValue(q?.full_destination ?? null),
		no_agents_destination: destValue(q?.no_agents_destination ?? null),
		agents: (q?.agents ?? []).map((a) => ({ ...a }))
	};
}

export type Checked =
	| 'name'
	| 'number'
	| 'ring_seconds'
	| 'position_interval_seconds'
	| 'comfort_interval_seconds'
	| 'callback_key'
	| 'chat_limit';

/**
 * The fields the server would refuse, with the language key of the
 * reason. The server checks everything again; this only says it early.
 */
export function formProblems(f: QueueForm): Partial<Record<Checked, string>> {
	const out: Partial<Record<Checked, string>> = {};
	const interval = (n: number, lo: number) => n === 0 || (n >= lo && n <= 3600);
	if (!f.name.trim()) out.name = 'queues.name_required';
	if (!/^[1-9][0-9]{1,7}$/.test(f.number.trim())) out.number = 'queues.number_invalid';
	if (!(f.ring_seconds >= 5 && f.ring_seconds <= 600)) out.ring_seconds = 'queues.ring_invalid';
	if (!interval(f.position_interval_seconds, 15)) out.position_interval_seconds = 'queues.interval_invalid';
	if (!interval(f.comfort_interval_seconds, 10)) out.comfort_interval_seconds = 'queues.interval_invalid';
	if (f.callback === 'offer' && !/^[0-9*#]$/.test(f.callback_key)) out.callback_key = 'queues.key_invalid';
	if (!(Number.isInteger(f.chat_limit) && f.chat_limit >= 0 && f.chat_limit <= 100))
		out.chat_limit = 'queues.chat_limit_invalid';
	return out;
}

/** The whole body of a create */
export function bodyFrom(f: QueueForm): QueueBody {
	return {
		name: f.name.trim(),
		number: f.number.trim(),
		strategy: f.strategy,
		escalation: f.escalation,
		escalation_seconds: f.escalation_seconds,
		ring_seconds: f.ring_seconds,
		wrap_up_seconds: f.wrap_up_seconds,
		priority: f.priority,
		max_wait_seconds: f.max_wait_seconds,
		max_callers: f.max_callers,
		sla_seconds: f.sla_seconds,
		missed_calls_logout: f.missed_calls_logout,
		stats_reset: f.stats_reset,
		music_class: f.music_class.trim(),
		language: f.language,
		prompt_set_id: f.prompt_set_id,
		intro_prompt: f.intro_prompt.trim(),
		intro_full: f.intro_full,
		position_interval_seconds: f.position_interval_seconds,
		announce_wait: f.announce_wait,
		comfort_prompts: splitList(f.comfort_prompts),
		comfort_interval_seconds: f.comfort_interval_seconds,
		comfort_random: f.comfort_random,
		callback: f.callback,
		callback_after_seconds: f.callback_after_seconds,
		callback_key: f.callback_key,
		callback_on_timeout: f.callback_on_timeout,
		callback_prefix: f.callback_prefix.trim(),
		leave_prompts: f.leave_prompts,
		followup_days: f.followup_days,
		ring_mobiles: f.ring_mobiles,
		show_name: f.show_name,
		chat_limit: f.chat_limit,
		chat_during_calls: f.chat_during_calls,
		recording_transcripts: f.recording_transcripts,
		schedule_id: f.schedule_id,
		supervisor_mails: SUPERVISOR_MAILS.filter((k) => f.supervisor_mails.includes(k)),
		priority_callers: splitList(f.priority_callers),
		timeout_destination: destFrom(f.timeout_destination),
		full_destination: destFrom(f.full_destination),
		no_agents_destination: destFrom(f.no_agents_destination),
		agents: f.agents.map((a) => ({ extension_id: a.extension_id, skill: a.skill, logged_in: a.logged_in }))
	};
}

/** The members of a change that differ from the queue as it is */
export function changesFrom(q: Queue, f: QueueForm): QueueBody {
	const now = bodyFrom(f) as Record<string, unknown>;
	const was = bodyFrom(formFrom(q)) as Record<string, unknown>;
	const out: Record<string, unknown> = {};
	for (const [k, v] of Object.entries(now)) {
		if (JSON.stringify(v) !== JSON.stringify(was[k])) out[k] = v;
	}
	const body = out as QueueBody;
	if (body.agents) {
		// Agents sign in and out while the form is open: only a box ticked here goes out
		const logins = new Map(q.agents.map((a) => [a.extension_id, a.logged_in]));
		body.agents = body.agents.map(({ logged_in, ...a }) =>
			logins.get(a.extension_id) === logged_in ? a : { ...a, logged_in }
		);
	}
	return body;
}

/** A form filled from `before`, with the logins of `now` where nobody changed them in the form */
export function withLogins(f: QueueForm, now: QueueForm, before: QueueForm): QueueForm {
	const login = (list: AgentRow[], id: string) => list.find((a) => a.extension_id === id)?.logged_in;
	return {
		...f,
		agents: f.agents.map((a) => ({
			...a,
			logged_in:
				a.logged_in === login(before.agents, a.extension_id)
					? (login(now.agents, a.extension_id) ?? a.logged_in)
					: a.logged_in
		}))
	};
}

/** Moves an agent one place up (-1) or down (1) in the hunting order */
export function moveAgent(list: AgentRow[], index: number, by: -1 | 1): AgentRow[] {
	const to = index + by;
	if (index < 0 || index >= list.length || to < 0 || to >= list.length) return list;
	const out = [...list];
	const a = out[index] as AgentRow;
	out[index] = out[to] as AgentRow;
	out[to] = a;
	return out;
}
