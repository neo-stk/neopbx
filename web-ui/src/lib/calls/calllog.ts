/**
 * The call log's logic without a DOM: the view in the address, the query
 * it sends, the words of directions, outcomes and leg results, the names
 * of extensions, trunks and departments from /api/calls/filters, and the
 * timeline of one call's segments and legs.
 */

import type { Call, CallFilters, CallLeg, CallQuery, CallSegment } from '#lib/api/calls.ts';
import { dayStart, shiftDay } from '#lib/i18n/format.ts';

export interface CallLogView {
	/** Days as YYYY-MM-DD in the reader's zone, '' for open */
	from: string;
	to: string;
	direction: string;
	/** How it ended: an outcome, or '' for all */
	outcome: string;
	extension: string;
	department: string;
	trunk: string;
	number: string;
	page: number;
}

export const EMPTY_VIEW: CallLogView = {
	from: '',
	to: '',
	direction: '',
	outcome: '',
	extension: '',
	department: '',
	trunk: '',
	number: '',
	page: 1
};

const DAY = /^\d{4}-\d{2}-\d{2}$/;

/** The view an address names; what does not read is left out */
export function callLogViewFromParams(p: Pick<URLSearchParams, 'get'>): CallLogView {
	const day = (name: string) => {
		const v = p.get(name) ?? '';
		return DAY.test(v) ? v : '';
	};
	const word = (name: string, allowed?: readonly string[]) => {
		const v = (p.get(name) ?? '').trim();
		return allowed && !allowed.includes(v) ? '' : v;
	};
	const page = Number.parseInt(p.get('page') ?? '1', 10);
	return {
		from: day('from'),
		to: day('to'),
		direction: word('direction', DIRECTION_VALUES),
		outcome: word('outcome', OUTCOME_VALUES),
		extension: word('extension'),
		department: word('department'),
		trunk: word('trunk'),
		number: word('number').slice(0, 40),
		page: Number.isFinite(page) && page > 0 ? page : 1
	};
}

/** The address of a view: "?direction=inbound&page=2", '' for the plain list */
export function callLogViewSearch(v: CallLogView): string {
	const p = new URLSearchParams();
	const keys: (keyof CallLogView)[] = [
		'from',
		'to',
		'direction',
		'outcome',
		'extension',
		'department',
		'trunk',
		'number'
	];
	for (const k of keys) {
		const value = String(v[k]);
		if (value) p.set(k, value);
	}
	if (v.page > 1) p.set('page', String(v.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

/** Whether the view filters anything */
export function filtered(v: CallLogView): boolean {
	return Boolean(
		v.from || v.to || v.direction || v.outcome || v.extension || v.department || v.trunk || v.number
	);
}

/** The query of GET /api/calls and its export: whole days in the reader's zone */
export function callLogQuery(v: CallLogView): CallQuery {
	const q: CallQuery = {};
	if (v.from) q.from = dayStart(v.from)?.toISOString();
	if (v.to) q.to = dayStart(shiftDay(v.to, 1))?.toISOString();
	if (v.direction) q.direction = v.direction;
	if (v.outcome) q.outcome = v.outcome;
	if (v.extension) q.extension_id = v.extension;
	if (v.department) q.department_id = v.department;
	if (v.trunk) q.trunk_id = v.trunk;
	if (v.number) q.number = v.number;
	return q;
}

/* ── Words ── */

export const DIRECTION_KEY: Readonly<Record<string, string>> = {
	internal: 'calls.direction_internal',
	inbound: 'calls.direction_inbound',
	outbound: 'calls.direction_outbound',
	emergency: 'calls.direction_emergency'
};
const DIRECTION_VALUES = Object.keys(DIRECTION_KEY);

/** How a call ended (engine.Outcome), with its tone */
export const OUTCOME_KEY: Readonly<Record<string, string>> = {
	answered: 'calls.outcome_answered',
	no_answer: 'calls.outcome_no_answer',
	busy: 'calls.outcome_busy',
	cancelled: 'calls.outcome_cancelled',
	unavailable: 'calls.outcome_unavailable',
	unknown_number: 'calls.outcome_unknown_number',
	bridge_refused: 'calls.outcome_bridge_refused',
	self_call: 'calls.outcome_self_call',
	no_route: 'calls.outcome_no_route',
	cannot_hide: 'calls.outcome_cannot_hide',
	failed: 'calls.outcome_failed',
	blocked: 'calls.outcome_blocked',
	barred: 'calls.outcome_barred',
	trunks_failed: 'calls.outcome_trunks_failed',
	interrupted: 'calls.outcome_interrupted',
	voicemail: 'calls.outcome_voicemail',
	discord_refused: 'calls.outcome_discord_refused'
};
const OUTCOME_VALUES = Object.keys(OUTCOME_KEY);

/** The word of an outcome; a call still up has none yet */
export function outcomeKey(outcome: string): string {
	return outcome ? (OUTCOME_KEY[outcome] ?? '') : 'calls.outcome_in_progress';
}

/** The Status tone of an outcome: answered is good, a missed call a warning, a failure danger */
export function outcomeTone(outcome: string): string {
	switch (outcome) {
		case 'answered':
			return 'good';
		case 'no_answer':
		case 'busy':
		case 'unavailable':
		case 'voicemail':
			return 'warning';
		case '':
			return 'waiting';
		case 'cancelled':
		case 'self_call':
			return 'neutral';
	}
	return 'danger';
}

export const ENDED_BY_KEY: Readonly<Record<string, string>> = {
	caller: 'calls.ended_by_caller',
	callee: 'calls.ended_by_callee',
	system: 'calls.ended_by_system'
};

/** A leg's or a segment's result (engine.LegResult and the segment words) */
export const RESULT_KEY: Readonly<Record<string, string>> = {
	answered: 'calls.result_answered',
	answered_elsewhere: 'calls.result_answered_elsewhere',
	declined_elsewhere: 'calls.result_declined_elsewhere',
	moved: 'calls.result_moved',
	busy: 'calls.result_busy',
	rejected: 'calls.result_rejected',
	no_answer: 'calls.result_no_answer',
	unavailable: 'calls.result_unavailable',
	cancelled: 'calls.result_cancelled',
	failed: 'calls.result_failed',
	hung_up: 'calls.result_hung_up',
	line_lost: 'calls.result_line_lost',
	transfer_unsupported: 'calls.result_transfer_unsupported',
	// What a voicemail segment ended with
	message: 'calls.result_vm_message',
	box_full: 'calls.result_vm_box_full',
	operator: 'calls.result_vm_operator',
	call_back: 'calls.result_vm_call_back',
	call_back_refused: 'calls.result_vm_call_back_refused',
	dial_out: 'calls.result_vm_dial_out',
	dial_out_refused: 'calls.result_vm_dial_out_refused',
	// What a recording segment ended with
	agreed: 'calls.result_rec_agreed',
	not_agreed: 'calls.result_rec_not_agreed',
	objected: 'calls.result_rec_objected',
	notice_failed: 'calls.result_rec_notice_failed',
	storage_full: 'calls.result_rec_storage_full',
	refused: 'calls.result_rec_refused',
	not_kept: 'calls.result_rec_not_kept',
	pending: 'calls.result_rec_pending',
	stopped: 'calls.result_rec_stopped',
	resumed: 'calls.result_rec_resumed',
	parties_changed: 'calls.result_rec_parties_changed',
	call_ended: 'calls.result_rec_call_ended',
	// What a call into a Discord channel ended with; a conference has "left" too
	left: 'calls.result_dc_left',
	full: 'calls.result_dc_full',
	removed: 'calls.result_dc_removed',
	lost: 'calls.result_dc_lost',
	time_up: 'calls.result_dc_time_up',
	ended: 'calls.result_dc_ended',
	over: 'calls.result_dc_over',
	not_allowed: 'calls.result_dc_not_allowed',
	wrong_pin: 'calls.result_dc_wrong_pin'
};

/** What a segment was; a kind a later part adds shows as it is */
export const SEGMENT_KEY: Readonly<Record<string, string>> = {
	ring: 'calls.segment_ring',
	talk: 'calls.segment_talk',
	dial: 'calls.segment_dial',
	voicemail: 'calls.segment_voicemail',
	move: 'calls.segment_move',
	hours: 'supervisor.path_hours',
	ivr: 'supervisor.path_menu',
	queue: 'supervisor.path_queue',
	queue_offer: 'calls.segment_queue_offer',
	queue_callback: 'queues.callback',
	ring_group: 'supervisor.path_ring_group',
	ring_group_member: 'calls.segment_ring',
	call_flow_consent: 'supervisor.path_flow_consent',
	hold: 'live_calls.state_on_hold',
	park: 'calls.segment_park',
	conference: 'audit.target_conference_room',
	discord_channel: 'audit.target_discord_channel',
	fax_detect: 'supervisor.path_fax_detect',
	recording: 'calls.segment_recording',
	recording_paused: 'calls.segment_recording_paused'
};

export const ROLE_KEY: Readonly<Record<string, string>> = {
	caller: 'calls.role_caller',
	callee: 'calls.role_callee',
	transfer: 'calls.role_transfer',
	move: 'calls.role_move'
};

/** The text of a key table, or the word itself when the table lacks it */
export function word(
	table: Readonly<Record<string, string>>,
	value: string,
	t: (key: string) => string
): string {
	const key = table[value];
	return key ? t(key) : value;
}

/* ── Names ── */

export interface Names {
	extension(id: string): string;
	trunk(id: string): string;
	department(id: string): string;
}

/** Names from the filter choices; an id the person may not see stays '' */
export function namesFrom(f: CallFilters | null): Names {
	const ext = new Map((f?.extensions ?? []).map((x) => [x.id, x.number ? `${x.number} ${x.name}` : x.name]));
	const trunk = new Map((f?.trunks ?? []).map((x) => [x.id, x.name]));
	const dept = new Map((f?.departments ?? []).map((x) => [x.id, x.name]));
	return {
		extension: (id) => ext.get(id) ?? '',
		trunk: (id) => trunk.get(id) ?? '',
		department: (id) => dept.get(id) ?? ''
	};
}

/** One side of a call as people read it: the name, else the number */
export function sideName(name: string, number: string): string {
	return name.trim() || number.trim();
}

/**
 * The direction a text keeps inside a right-to-left page: a phone number
 * ("+493023125000", "301") reads left to right, a name follows its own
 * letters.
 */
export function textDir(s: string): 'ltr' | 'auto' {
	return /^[+\d\s()*#-]+$/.test(s.trim()) ? 'ltr' : 'auto';
}

/** The number under the name, when there is a name */
export function sideNumber(name: string, number: string): string {
	return name.trim() ? number.trim() : '';
}

/* ── The timeline ── */

export interface Bar {
	/** 'segment' or 'leg' */
	kind: 'segment' | 'leg';
	/** The segment's kind or the leg's role */
	what: string;
	/** Who: an extension id, a trunk id or a number */
	extensionId: string;
	trunkId: string;
	deviceId: string;
	number: string;
	result: string;
	/** From the call's start, in ms; end is null while it lasts */
	start: number;
	end: number | null;
	/** Where the bar sits on the call's length, in percent */
	offset: number;
	width: number;
	/** For a leg: when it rang and was answered, from the start in ms */
	ringing: number | null;
	answered: number | null;
}

const ms = (iso: string | null | undefined): number | null => {
	if (!iso) return null;
	const n = Date.parse(iso);
	return Number.isNaN(n) ? null : n;
};

/**
 * The call's segments and legs on one scale: the call's start is 0, its
 * end (or the latest moment in it) is 100 %. A bar is at least 1 % wide
 * so a moment stays visible.
 */
export function timeline(call: Call): { length: number; segments: Bar[]; legs: Bar[] } {
	const start = ms(call.started_at) ?? 0;
	// The steps of a call flow are in the API's answer only: a call can have 200
	const segs: CallSegment[] = (call.segments ?? []).filter((s) => s.kind !== 'call_flow_node');
	const legs: CallLeg[] = call.legs ?? [];
	let end = ms(call.ended_at) ?? start;
	for (const s of segs) end = Math.max(end, ms(s.ended_at) ?? ms(s.started_at) ?? start);
	for (const l of legs) end = Math.max(end, ms(l.ended_at) ?? ms(l.started_at) ?? start);
	const length = Math.max(end - start, 0);
	const place = (from: number, to: number | null) => {
		if (length === 0) return { offset: 0, width: 100 };
		const offset = Math.min(100, Math.max(0, ((from - start) / length) * 100));
		const until = to ?? end;
		const width = Math.max(1, Math.min(100 - offset, ((until - from) / length) * 100));
		return { offset, width };
	};
	const rel = (t: number | null) => (t === null ? null : t - start);
	return {
		length,
		segments: segs.map((s) => {
			const from = ms(s.started_at) ?? start;
			const to = ms(s.ended_at);
			return {
				kind: 'segment',
				what: s.kind,
				extensionId: s.extension_id,
				trunkId: s.trunk_id,
				deviceId: s.device_id,
				number: '',
				result: s.result,
				start: from - start,
				end: rel(to),
				ringing: null,
				answered: null,
				...place(from, to)
			};
		}),
		legs: legs.map((l) => {
			const from = ms(l.started_at) ?? start;
			const to = ms(l.ended_at);
			return {
				kind: 'leg',
				what: l.role,
				extensionId: l.extension_id,
				trunkId: l.trunk_id,
				deviceId: l.device_id,
				number: l.number,
				result: l.result,
				start: from - start,
				end: rel(to),
				ringing: rel(ms(l.ringing_at)),
				answered: rel(ms(l.answered_at)),
				...place(from, to)
			};
		})
	};
}

/** Whole seconds of a duration in ms, for formatDuration and formatClock */
export function seconds(msValue: number | null | undefined): number {
	return Math.max(0, Math.round((msValue ?? 0) / 1000));
}
