/**
 * The wallboard's logic without DOM: its numbers as sentences, the agents
 * grouped by state, and the rows of a board of several queues. The board
 * shows each number once, in a sentence a person reads across a room.
 */

import type { AgentState } from '#lib/api/queues.ts';
import type { WallboardBoard, WallboardNumbers } from '#lib/api/supervisor.ts';
import { AGENT_STATE_KEY, AGENT_STATE_TONE, hasChats, waitedSeconds } from '#lib/queues/queues.ts';

/** A sentence: a language key and its values */
export interface Line {
	key: string;
	values: Record<string, number | string>;
	/** good, waiting, warning: how the line reads at a glance */
	tone?: 'good' | 'waiting' | 'warning' | 'danger' | 'neutral';
}

/** The headline: who waits now; with chats waiting and no caller, no caller (#523) */
export function waitingLine(n: WallboardNumbers): Line {
	if (n.waiting === 0 && n.chats.waiting > 0)
		return { key: 'wallboard.no_caller_waiting', values: {}, tone: 'good' };
	if (n.waiting === 0) return { key: 'wallboard.nobody_waiting', values: {}, tone: 'good' };
	return {
		key: n.waiting === 1 ? 'wallboard.waiting_one' : 'wallboard.waiting_other',
		values: { count: n.waiting },
		tone: n.sla_breached_waiting > 0 ? 'danger' : 'waiting'
	};
}

/** How long the caller who waits longest has waited, null when nobody waits */
export function longestWaitSeconds(n: WallboardNumbers, now: number): number | null {
	if (n.waiting === 0 || !n.longest_waiting_since) return null;
	return waitedSeconds(n.longest_waiting_since, now);
}

/**
 * The service level against the SLA time: the share of answered callers
 * who waited no longer. slaSeconds is the queue's; 0 on a board of
 * queues with different times. Null when there is nothing to say.
 */
export function serviceLevelLine(n: WallboardNumbers, slaSeconds: number): Line | null {
	if (n.service_level_percent === null) return null;
	const p = n.service_level_percent;
	const tone = p >= 80 ? 'good' : p >= 60 ? 'warning' : 'danger';
	if (slaSeconds > 0) {
		return { key: 'wallboard.service_level', values: { percent: p, seconds: slaSeconds }, tone };
	}
	return { key: 'wallboard.service_level_mixed', values: { percent: p }, tone };
}

/** The calls of the day: answered and abandoned, one sentence each */
export function dayLines(n: WallboardNumbers): Line[] {
	return [
		{
			key: n.answered === 1 ? 'wallboard.answered_one' : 'wallboard.answered_other',
			values: { count: n.answered }
		},
		{
			key: n.abandoned === 1 ? 'wallboard.abandoned_one' : 'wallboard.abandoned_other',
			values: { count: n.abandoned },
			tone: n.abandoned > 0 ? 'warning' : 'neutral'
		}
	];
}

/**
 * The chats beside the calls: who waits, the chats taken and the share
 * taken within the SLA time. Empty when there are no chats, so a queue
 * without chats shows nothing of them.
 */
export function chatLines(n: WallboardNumbers, slaSeconds: number): Line[] {
	const c = n.chats;
	if (!hasChats(c)) return [];
	const lines: Line[] = [
		c.waiting === 0
			? { key: 'wallboard.chats_nobody_waiting', values: {} }
			: {
					key: c.waiting === 1 ? 'wallboard.chats_waiting_one' : 'wallboard.chats_waiting_other',
					values: { count: c.waiting }
				},
		{
			key: c.taken === 1 ? 'wallboard.chats_taken_one' : 'wallboard.chats_taken_other',
			values: { count: c.taken }
		}
	];
	if (c.service_level_percent !== null) {
		const p = c.service_level_percent;
		const tone = p >= 80 ? 'good' : p >= 60 ? 'warning' : 'danger';
		lines.push(
			slaSeconds > 0
				? { key: 'wallboard.chats_service_level', values: { percent: p, seconds: slaSeconds }, tone }
				: { key: 'wallboard.chats_service_level_mixed', values: { percent: p }, tone }
		);
	}
	return lines;
}

/** How long the chat that waits longest has waited, null when none waits */
export function chatLongestWaitSeconds(n: WallboardNumbers, now: number): number | null {
	if (n.chats.waiting === 0 || !n.chats.longest_waiting_since) return null;
	return waitedSeconds(n.chats.longest_waiting_since, now);
}

/** The order agents are shown in: those who work first */
export const STATE_ORDER: AgentState[] = [
	'ringing',
	'busy',
	'wrap_up',
	'available',
	'on_break',
	'logged_out'
];

export interface AgentGroup {
	state: AgentState;
	key: string;
	tone: string;
	names: string[];
}

/** The agents grouped by state, in STATE_ORDER, without empty groups */
export function agentGroups(board: WallboardBoard): AgentGroup[] {
	const groups: AgentGroup[] = [];
	for (const state of STATE_ORDER) {
		const names = board.agents.filter((a) => a.state === state).map((a) => a.name || a.number);
		if (names.length)
			groups.push({ state, key: AGENT_STATE_KEY[state], tone: AGENT_STATE_TONE[state], names });
	}
	return groups;
}

/** The single SLA time of a board, 0 when its queues differ or have none */
export function boardSLA(board: WallboardBoard): number {
	const times = [...new Set(board.queues.map((q) => q.sla_seconds).filter((s) => s > 0))];
	return times.length === 1 ? (times[0] ?? 0) : 0;
}

/** The numbers the board leads with: the one queue's, or the totals of several */
export function headNumbers(board: WallboardBoard): WallboardNumbers {
	const only = board.queues.length === 1 ? board.queues[0] : undefined;
	return only ? only.numbers : board.totals;
}

/** The kiosk token in a page's address: everything after "#" */
export function tokenFromHash(hash: string): string {
	const t = hash.startsWith('#') ? hash.slice(1) : hash;
	return /^npk_[0-9a-f]{12}_[0-9a-f]{40}$/.test(t) ? t : '';
}

/** The kiosk link's full address for the console at origin; the server's path holds the console's base */
export function kioskURL(origin: string, path: string): string {
	return origin.replace(/\/$/, '') + path;
}
