/**
 * Calls: the call journal (GET /api/calls, /api/calls/{id}), what its
 * filters offer (/api/calls/filters), its CSV export (/api/calls/export),
 * the calls up now (/api/calls/live) and ending one
 * (POST /api/calls/{id}/hangup), joining two calls into a call of three
 * for the web caller (POST /api/calls/{id}/merge, when the server has it);
 * the count of one's own missed calls not seen yet (/api/me/missed-calls);
 * the start page's state of the phone
 * system (GET /api/overview). One's own calls need no permission; call.view
 * adds the calls of the departments it reaches, call.control lets one end
 * them. Shapes as in openapi.json (Call, CallPage, CallFilters, LiveCall,
 * LiveCallPage, Overview); the live events carry LiveCall
 * (docs/live-events.md).
 */

import * as v from 'valibot';
import { Ok, api, request, wrapped } from './client.ts';
import { pageOf } from './users.ts';

const TimeOrNull = v.nullable(v.string());

const NumOrNull = v.nullable(v.number());

/** What a web or app device measured on its leg (docs/call-quality.md). */
export const CallQuality = v.object({
	device_id: v.string(),
	reported_at: v.string(),
	duration_ms: v.number(),
	samples: v.number(),
	codec: v.nullable(v.string()),
	mos: v.number(),
	level: v.picklist(['good', 'fair', 'poor']),
	reason: v.nullable(v.picklist(['packet_loss', 'latency', 'jitter', 'no_audio'])),
	average: v.object({
		packets_lost_percent: NumOrNull,
		jitter_ms: NumOrNull,
		rtt_ms: NumOrNull,
		bitrate_kbps: NumOrNull,
		concealed_percent: NumOrNull
	}),
	worst: v.object({
		offset_ms: v.number(),
		duration_ms: v.number(),
		mos: v.number(),
		reason: v.nullable(v.picklist(['packet_loss', 'latency', 'jitter', 'no_audio'])),
		packets_lost_percent: NumOrNull,
		jitter_ms: NumOrNull,
		rtt_ms: NumOrNull
	}),
	levels_percent: v.object({ good: v.number(), fair: v.number(), poor: v.number() }),
	recoveries: v.number(),
	relayed: v.boolean()
});
export type CallQuality = v.InferOutput<typeof CallQuality>;

export const CallLeg = v.object({
	channel_id: v.string(),
	/** caller, callee or transfer */
	role: v.string(),
	extension_id: v.string(),
	device_id: v.string(),
	device_name: v.optional(v.string()),
	trunk_id: v.string(),
	trunk_name: v.optional(v.string()),
	number: v.string(),
	started_at: v.string(),
	ringing_at: TimeOrNull,
	answered_at: TimeOrNull,
	ended_at: TimeOrNull,
	result: v.string(),
	cause: v.number(),
	/** What the device measured, for a web or app device that sent it; null otherwise */
	quality: v.nullable(CallQuality)
});
export type CallLeg = v.InferOutput<typeof CallLeg>;

export const CallSegment = v.object({
	/** ring, talk, dial, hours, ivr, queue and others */
	kind: v.string(),
	extension_id: v.string(),
	device_id: v.string(),
	device_name: v.optional(v.string()),
	trunk_id: v.string(),
	trunk_name: v.optional(v.string()),
	/** What the stretch was about: the IVR menu, the office hours, the queue */
	target_kind: v.string(),
	target_id: v.string(),
	target_name: v.optional(v.string()),
	target_number: v.optional(v.string()),
	queue_name: v.optional(v.string()),
	started_at: v.string(),
	ended_at: TimeOrNull,
	duration_ms: v.number(),
	result: v.string(),
	/** What happened there, such as the keys pressed in a menu */
	detail: v.string(),
	/** The recording of a recorded span (recording, recording_paused), "" otherwise */
	recording_id: v.string()
});
export type CallSegment = v.InferOutput<typeof CallSegment>;

export const DIRECTIONS = ['internal', 'inbound', 'outbound', 'emergency'] as const;
export type Direction = (typeof DIRECTIONS)[number];

export const Call = v.object({
	id: v.string(),
	department_id: v.string(),
	direction: v.picklist(DIRECTIONS),
	from_number: v.string(),
	from_name: v.string(),
	from_extension_id: v.string(),
	from_device_id: v.string(),
	from_device_name: v.optional(v.string()),
	to_number: v.string(),
	to_name: v.string(),
	to_extension_id: v.string(),
	answered_extension_id: v.string(),
	answered_device_id: v.string(),
	answered_device_name: v.optional(v.string()),
	trunk_id: v.string(),
	trunk_name: v.optional(v.string()),
	did: v.string(),
	outbound_rule_id: v.string(),
	inbound_rule_id: v.string(),
	caller_id_received: v.string(),
	caller_id_presented: v.string(),
	anonymous: v.boolean(),
	emergency: v.boolean(),
	/** A call to a help line (decision P86): the server sends no number; show "Help line" */
	help_line: v.boolean(),
	/** Fax detection took it from ringing phones and no page arrived: a missed call (docs/fax.md) */
	missed_as_fax: v.boolean(),
	started_at: v.string(),
	answered_at: TimeOrNull,
	ended_at: TimeOrNull,
	ring_ms: v.number(),
	talk_ms: v.number(),
	outcome: v.string(),
	ended_by: v.string(),
	cause: v.number(),
	has_recording: v.optional(v.boolean()),
	has_transcript: v.optional(v.boolean()),
	queue_name: v.optional(v.string()),
	queue_number: v.optional(v.string()),
	ring_group_name: v.optional(v.string()),
	ring_group_number: v.optional(v.string()),
	menu_name: v.optional(v.string()),
	/** Outside numbers someone added or merged into the call (E.164) */
	also_called: v.optional(v.array(v.string())),
	/** Only in GET /api/calls/{id} */
	legs: v.optional(v.array(CallLeg)),
	segments: v.optional(v.array(CallSegment)),
	kind: v.optional(v.picklist(['voice', 'fax'])),
	fax_box_id: v.optional(v.string()),
	/** One's own extension in the call, the one had then; missing for a call that is not one's own */
	own_extension_id: v.optional(v.string())
});
export type Call = v.InferOutput<typeof Call>;

export const CallPage = pageOf(Call);
export type CallPage = v.InferOutput<typeof CallPage>;

export interface CallQuery {
	/** 'true' for one's own calls only, also those of an extension one had */
	own?: string;
	extension_id?: string;
	direction?: string;
	outcome?: string;
	trunk_id?: string;
	number?: string;
	q?: string;
	missed?: string;
	recorded?: string;
	queue_id?: string;
	/** Calls a call flow tagged with this tag, without case */
	tag?: string;
	department_id?: string;
	ended_by?: string;
	/** RFC 3339 */
	from?: string;
	to?: string;
}

export function listCalls(
	query: CallQuery & { limit: number; offset: number },
	signal?: AbortSignal
): Promise<CallPage> {
	return api(wrapped(CallPage), '/api/calls', { query: { ...query }, signal });
}

export function getCall(id: string, signal?: AbortSignal): Promise<Call> {
	return api(wrapped(Call), `/api/calls/${encodeURIComponent(id)}`, { signal });
}

/** What the server decided about a call (openapi.json CallTraceStep) */
export const CallTraceStep = v.object({
	at: v.string(),
	kind: v.string(),
	target_kind: v.string(),
	target_id: v.string(),
	target_name: v.string(),
	/** The reader may not see what the step names, or it is gone */
	hidden: v.boolean(),
	result: v.string(),
	cause: v.number()
});
export type CallTraceStep = v.InferOutput<typeof CallTraceStep>;
export const CallTraceStepPage = pageOf(CallTraceStep);

/** GET /api/calls/{id}/trace: 404 without call.view in the call's department */
export async function getCallTrace(id: string, signal?: AbortSignal): Promise<CallTraceStep[]> {
	const page = await api(wrapped(CallTraceStepPage), `/api/calls/${encodeURIComponent(id)}/trace`, {
		signal
	});
	return page.items;
}

/** Missed calls of one's own extension not seen yet, and up to when they were (openapi.json MissedCallsSummary) */
export const MissedCallsSummary = v.object({ unseen: v.number(), seen_at: TimeOrNull });
export type MissedCallsSummary = v.InferOutput<typeof MissedCallsSummary>;

/** GET /api/me/missed-calls: the count every device of the account shows */
export function getMyMissedCalls(signal?: AbortSignal): Promise<MissedCallsSummary> {
	return api(wrapped(MissedCallsSummary), '/api/me/missed-calls', { signal });
}

/** POST /api/me/missed-calls/seen: marks every missed call up to now seen; the other devices hear calls.missed_seen */
export function markMyMissedCallsSeen(): Promise<MissedCallsSummary> {
	return api(wrapped(MissedCallsSummary), '/api/me/missed-calls/seen', { method: 'POST', body: {} });
}

export const CallFilterChoice = v.object({ id: v.string(), name: v.string(), number: v.string() });
export type CallFilterChoice = v.InferOutput<typeof CallFilterChoice>;

export const CallFilters = v.object({
	departments: v.array(CallFilterChoice),
	extensions: v.array(CallFilterChoice),
	trunks: v.array(CallFilterChoice),
	queues: v.array(CallFilterChoice)
});
export type CallFilters = v.InferOutput<typeof CallFilters>;

export function callFilters(signal?: AbortSignal): Promise<CallFilters> {
	return api(wrapped(CallFilters), '/api/calls/filters', { signal });
}

export interface CallExport {
	/** The CSV, as the server wrote it */
	text: string;
	/** The file name the server gave it */
	name: string;
	/** Calls in it: the lines after the header */
	rows: number;
}

/** The journal as CSV with the same filters as listCalls */
export async function exportCalls(query: CallQuery): Promise<CallExport> {
	let name = 'calls.csv';
	const body = await request('/api/calls/export', {
		query: { ...query },
		activity: true,
		onHeaders: (h) => {
			const m = /filename="([^"]+)"/.exec(h.get('content-disposition') ?? '');
			if (m?.[1]) name = m[1];
		}
	});
	const text = typeof body === 'string' ? body : '';
	const lines = text.split('\r\n').filter((l) => l !== '');
	return { text, name, rows: Math.max(0, lines.length - 1) };
}

export const LiveParty = v.object({
	extension_id: v.string(),
	extension: v.string(),
	name: v.string(),
	device_id: v.string(),
	number: v.string(),
	trunk_id: v.string()
});
export type LiveParty = v.InferOutput<typeof LiveParty>;

export const LIVE_STATES = ['routing', 'ringing', 'talking', 'ended'] as const;

/** The fax of a fax call (docs/fax.md, A fax call in the call data) */
export const CallFax = v.object({
	box_id: v.string(),
	direction: v.picklist(['in', 'out']),
	stage: v.picklist(['dialling', 'connected', 'transferring', 'ended']),
	page: v.number(),
	pages_done: v.number(),
	page_count: v.number(),
	rate_bps: v.number(),
	t38: v.boolean(),
	page_elapsed_ms: v.optional(v.number()),
	page_estimate_ms: v.optional(v.number()),
	left_ms: v.optional(v.number())
});
export type CallFax = v.InferOutput<typeof CallFax>;

export const LiveCall = v.object({
	id: v.string(),
	state: v.picklist(LIVE_STATES),
	direction: v.string(),
	department_id: v.string(),
	trunk_id: v.string(),
	trunk_name: v.string(),
	emergency: v.boolean(),
	/** A call to a help line (decision P86): the server sends no number; show "Help line" */
	help_line: v.boolean(),
	on_hold: v.boolean(),
	from: LiveParty,
	to: LiveParty,
	answered_by: v.nullable(LiveParty),
	ringing_device_ids: v.array(v.string()),
	started_at: v.string(),
	answered_at: TimeOrNull,
	ended_at: TimeOrNull,
	outcome: v.string(),
	ended_by: v.string(),
	/** Who talks now: two, or three in a conference of three; empty while it rings */
	parties: v.array(LiveParty),
	/** The party that holds the call */
	held_by: v.nullable(LiveParty),
	/** Who rings to join the call, or for a few seconds why nobody joined */
	adding: v.optional(
		v.nullable(
			v.object({
				party: LiveParty,
				state: v.picklist(['ringing', 'failed']),
				reason: v.picklist(['', 'no_answer', 'busy', 'declined', 'unavailable', 'failed'])
			})
		)
	),
	kind: v.optional(v.picklist(['voice', 'fax'])),
	fax: v.optional(v.nullable(CallFax))
});
export type LiveCall = v.InferOutput<typeof LiveCall>;

export const LiveCallPage = pageOf(LiveCall);
export type LiveCallPage = v.InferOutput<typeof LiveCallPage>;

export function liveCalls(signal?: AbortSignal): Promise<LiveCallPage> {
	return api(wrapped(LiveCallPage), '/api/calls/live', { signal });
}

export async function hangUpCall(id: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(id)}/hangup`, { method: 'POST' });
}

/** Joins the other party of call `other` into call `id`: a call of three */
export async function mergeCalls(id: string, other: string): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(id)}/merge`, { method: 'POST', body: { call_id: other } });
}

/**
 * Transfers a call of one's own extension: blind to `number`, or attended
 * to the party of the extension's other call `call_id` (both leave this
 * extension). POST /api/calls/{id}/transfer.
 */
export async function transferCall(id: string, to: { number?: string; call_id?: string }): Promise<void> {
	await api(Ok, `/api/calls/${encodeURIComponent(id)}/transfer`, { method: 'POST', body: to });
}

export const OverviewDevice = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.string(),
	enabled: v.boolean(),
	extension_id: v.string(),
	extension: v.string(),
	extension_name: v.string(),
	registered: v.boolean()
});
export type OverviewDevice = v.InferOutput<typeof OverviewDevice>;

export const OverviewTrunk = v.object({
	id: v.string(),
	name: v.string(),
	enabled: v.boolean(),
	state: v.picklist(['up', 'down', 'unknown', 'off']),
	registration: v.string(),
	calls_up: v.number()
});
export type OverviewTrunk = v.InferOutput<typeof OverviewTrunk>;

export const Overview = v.object({
	asterisk: v.picklist(['off', 'connected', 'disconnected']),
	calls_now: v.number(),
	devices_registered: v.number(),
	devices_on: v.number(),
	devices: v.nullable(v.array(OverviewDevice)),
	trunks: v.nullable(v.array(OverviewTrunk))
});
export type Overview = v.InferOutput<typeof Overview>;

export function getOverview(signal?: AbortSignal): Promise<Overview> {
	return api(wrapped(Overview), '/api/overview', { signal });
}
