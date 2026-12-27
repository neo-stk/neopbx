/**
 * Call recording: /api/recordings (the list, one recording, its audio and
 * download, delete), /api/recordings/settings, /api/recording-rules and
 * /api/calls/{id}/recording. Shapes as in openapi.json (Recording,
 * RecordingPage, RecordingParty, RecordingPause, RecordingRule,
 * RecordingRulePage, RecordingSettings, RecordingStorage,
 * CallRecordingState). docs/recording.md describes the model.
 */

import * as v from 'valibot';
import { link } from '#lib/nav.ts';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

export const RecordingParty = v.object({ number: v.string(), name: v.string(), extension_id: v.string() });
export type RecordingParty = v.InferOutput<typeof RecordingParty>;

export const RecordingPause = v.object({ from_ms: v.number(), to_ms: v.number() });
export type RecordingPause = v.InferOutput<typeof RecordingPause>;

export const RECORDING_STATES = ['recording', 'processing', 'ready', 'failed'] as const;
export type RecordingState = (typeof RECORDING_STATES)[number];

/** Where a stereo recording lacks one of its sides; to_ms is null to its end */
export const RecordingMissingSide = v.object({
	side: v.picklist(['from', 'to']),
	from_ms: v.number(),
	to_ms: v.nullable(v.number())
});
export type RecordingMissingSide = v.InferOutput<typeof RecordingMissingSide>;

/** Where and why the file of a conference room ends early, or that somebody is not in it (left_out) */
export const RecordingCut = v.object({
	reason: v.picklist(['notice_missed', 'halted', 'left_out']),
	from: v.string(),
	/** null when nothing was cut, or when nobody saw the end */
	to: v.nullable(v.string()),
	/** Somebody is not in it, whatever the reason */
	left_out: v.boolean()
});
export type RecordingCut = v.InferOutput<typeof RecordingCut>;

export const Recording = v.object({
	id: v.string(),
	call_id: v.string(),
	department_id: v.string(),
	direction: v.string(),
	emergency: v.boolean(),
	from: RecordingParty,
	to: RecordingParty,
	trunk_id: v.string(),
	reason: v.picklist(['rule', 'on_demand', 'call_flow', 'call_flow_message', 'recovered']),
	rule_id: v.string(),
	started_by_extension_id: v.string(),
	/** Whose yes in a call flow the recording rests on (reason call_flow) */
	consent_numbers: v.optional(v.array(v.string())),
	started_at: v.string(),
	ended_at: v.nullable(v.string()),
	duration_ms: v.number(),
	paused_ms: v.number(),
	pauses: v.array(RecordingPause),
	missing_sides: v.array(RecordingMissingSide),
	state: v.picklist(RECORDING_STATES),
	error: v.string(),
	/** 2 for stereo (a party per channel), 1 for mixed */
	channels: v.number(),
	stereo: v.boolean(),
	encrypted: v.boolean(),
	size_bytes: v.number(),
	sha256: v.string(),
	location: v.picklist(['local', 'archive', 'both']),
	archived_at: v.nullable(v.string()),
	keep_until: v.nullable(v.string()),
	/** When deleting it last failed; the server tries again every hour */
	delete_failed_at: v.nullable(v.string()),
	transcript_state: v.string(),
	extension_ids: v.array(v.string()),
	/** The conference room a recording of a room holds; "" for a call */
	conference_room_id: v.string(),
	cut: v.nullable(RecordingCut)
});
export type Recording = v.InferOutput<typeof Recording>;

export const RecordingPage = pageOf(Recording);
export type RecordingPage = v.InferOutput<typeof RecordingPage>;

export const APPLIES = ['server', 'department', 'trunk', 'queue', 'extension', 'conference_room'] as const;
export type AppliesTo = (typeof APPLIES)[number];
export const DIRECTIONS = ['all', 'external', 'inbound', 'outbound', 'internal', 'emergency'] as const;
export type RuleDirection = (typeof DIRECTIONS)[number];
export const MODES = ['always', 'on_demand', 'never'] as const;
export type Mode = (typeof MODES)[number];
/** notice_optin: a queue's caller is recorded only after agreeing with a key (queue rules only, #416) */
export const ANNOUNCEMENTS = ['none', 'notice', 'notice_key', 'notice_optin'] as const;
export type Announcement = (typeof ANNOUNCEMENTS)[number];

export const RecordingRule = v.object({
	id: v.string(),
	/** "" for a rule of the whole server (server, trunk) */
	department_id: v.string(),
	name: v.string(),
	position: v.number(),
	enabled: v.boolean(),
	applies_to: v.picklist(APPLIES),
	/** The extension, trunk, queue or conference room; "" for server and department rules */
	target_id: v.string(),
	direction: v.picklist(DIRECTIONS),
	mode: v.picklist(MODES),
	announcement: v.picklist(ANNOUNCEMENTS),
	objection_key: v.string(),
	allow_control: v.boolean(),
	protect: v.boolean(),
	retention_days: v.number(),
	created_at: v.string(),
	updated_at: v.string()
});
export type RecordingRule = v.InferOutput<typeof RecordingRule>;

export const RecordingRulePage = pageOf(RecordingRule);
export type RecordingRulePage = v.InferOutput<typeof RecordingRulePage>;

export const RecordingStorage = v.object({
	count: v.number(),
	used_bytes: v.number(),
	quota_bytes: v.number(),
	/** -1 when unknown */
	free_bytes: v.number(),
	min_free_bytes: v.number(),
	full: v.boolean(),
	/** quota or disk while full */
	reason: v.string()
});
export type RecordingStorage = v.InferOutput<typeof RecordingStorage>;

export const RecordingSettings = v.object({
	stereo: v.boolean(),
	retention_days: v.number(),
	message_retention_days: v.number(),
	quota_bytes: v.number(),
	min_free_bytes: v.number(),
	encrypt: v.boolean(),
	archive_target_id: v.string(),
	archive_after_days: v.number(),
	archive_mode: v.picklist(['copy', 'move']),
	toggle_code: v.string(),
	pause_code: v.string(),
	storage: RecordingStorage
});
export type RecordingSettings = v.InferOutput<typeof RecordingSettings>;

export const CallRecordingState = v.object({
	recording: v.boolean(),
	paused: v.boolean(),
	recording_id: v.string(),
	announcing: v.boolean(),
	objected: v.boolean(),
	may_control: v.boolean(),
	announcement: v.picklist(ANNOUNCEMENTS)
});
export type CallRecordingState = v.InferOutput<typeof CallRecordingState>;

/** A trunk as the rule sheet offers it (GET /api/trunks: only id and name are read) */
export const TrunkChoice = v.looseObject({ id: v.string(), name: v.string() });
export type TrunkChoice = v.InferOutput<typeof TrunkChoice>;
const TrunkChoicePage = pageOf(TrunkChoice);

// Recordings.

export interface RecordingQuery {
	number?: string;
	direction?: string;
	state?: string;
	extension_id?: string;
	/** The recordings of one call of the journal */
	call_id?: string;
	from?: string;
	to?: string;
	limit: number;
	offset: number;
}

export function listRecordings(q: RecordingQuery, signal?: AbortSignal): Promise<RecordingPage> {
	const query: Record<string, string | number> = { limit: q.limit, offset: q.offset };
	for (const key of ['number', 'direction', 'state', 'extension_id', 'call_id', 'from', 'to'] as const) {
		const value = q[key];
		if (value) query[key] = value;
	}
	return api(wrapped(RecordingPage), '/api/recordings', { query, signal });
}

export function getRecording(id: string, signal?: AbortSignal): Promise<Recording> {
	return api(wrapped(Recording), `/api/recordings/${encodeURIComponent(id)}`, { signal });
}

const RecordingDeleted = v.object({
	success: v.literal(true),
	/** Only when the copy in the archive was left on its target */
	data: v.optional(
		v.object({
			copy_left: v.object({ target_id: v.string(), target: v.string(), place: v.string(), file: v.string() })
		})
	)
});
/** place is where the copy was last found: its target may point elsewhere by now */
export type CopyLeft = { target_id: string; target: string; place: string; file: string };

/** The data of the error recording_archive_copy_stays: what leaves that copy */
export const CopyStays = v.object({ leave_copy: v.string() });

/** Deletes a recording; with leaveCopy (CopyStays) also when that copy cannot be removed, which it answers then */
export async function deleteRecording(id: string, leaveCopy = ''): Promise<CopyLeft | null> {
	const answer = await api(RecordingDeleted, `/api/recordings/${encodeURIComponent(id)}`, {
		method: 'DELETE',
		...(leaveCopy && { query: { leave_copy: leaveCopy } })
	});
	return answer.data?.copy_left ?? null;
}

export const RecordingsDeleted = v.object({
	matched: v.number(),
	deleted: v.number(),
	/** Still waiting: the same request again goes on with them */
	remaining: v.number(),
	items: v.array(
		v.object({
			id: v.string(),
			result: v.picklist(['deleted', 'not_found', 'forbidden', 'not_ready', 'failed', 'pending'])
		})
	)
});
export type RecordingsDeleted = v.InferOutput<typeof RecordingsDeleted>;

/** The most recordings one request names */
export const RECORDINGS_AT_ONCE = 200;

/** The recordings a delete is about: these, or those a filter matches that started before `to` */
export type RecordingsChoice =
	{ ids: string[] } | { number?: string; direction?: string; state?: string; to: string; dry_run?: boolean };

export function deleteRecordings(choice: RecordingsChoice): Promise<RecordingsDeleted> {
	return api(wrapped(RecordingsDeleted), '/api/recordings/delete', { method: 'POST', body: choice });
}

/** The address that downloads several recordings as a ZIP file */
export function downloadManyHref(ids: readonly string[]): string {
	return link(`/api/recordings/download?ids=${ids.map(encodeURIComponent).join(',')}`);
}

/** The address the player streams from (ranges; the session cookie signs it) */
export function audioHref(id: string): string {
	return link(`/api/recordings/${encodeURIComponent(id)}/audio`);
}

/** The address that downloads the file as an attachment */
export function downloadHref(id: string): string {
	return link(`/api/recordings/${encodeURIComponent(id)}/download`);
}

// Settings.

export function getRecordingSettings(signal?: AbortSignal): Promise<RecordingSettings> {
	return api(wrapped(RecordingSettings), '/api/recordings/settings', { signal });
}

export type RecordingSettingsChange = Partial<Omit<RecordingSettings, 'storage'>>;

export function saveRecordingSettings(body: RecordingSettingsChange): Promise<RecordingSettings> {
	return api(wrapped(RecordingSettings), '/api/recordings/settings', { method: 'PATCH', body });
}

// Rules.

export function listRules(
	q: { limit: number; offset: number; applies_to?: string },
	signal?: AbortSignal
): Promise<RecordingRulePage> {
	const query: Record<string, string | number> = { limit: q.limit, offset: q.offset };
	if (q.applies_to) query.applies_to = q.applies_to;
	return api(wrapped(RecordingRulePage), '/api/recording-rules', { query, signal });
}

export type RuleFields = Partial<Omit<RecordingRule, 'id' | 'created_at' | 'updated_at'>>;

export function createRule(
	body: RuleFields & { name: string; applies_to: AppliesTo; mode: Mode }
): Promise<RecordingRule> {
	return api(wrapped(RecordingRule), '/api/recording-rules', { method: 'POST', body });
}

export function updateRule(id: string, body: RuleFields): Promise<RecordingRule> {
	return api(wrapped(RecordingRule), `/api/recording-rules/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		body
	});
}

export function deleteRule(id: string): Promise<unknown> {
	return api(Ok, `/api/recording-rules/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** Every trunk the account may see, for the rule sheet */
export function allTrunks(signal?: AbortSignal): Promise<TrunkChoice[]> {
	return allItems((limit, offset) =>
		api(wrapped(TrunkChoicePage), '/api/trunks', { query: { limit, offset }, signal })
	);
}

// A live call.

export function getCallRecording(callID: string, signal?: AbortSignal): Promise<CallRecordingState> {
	return api(wrapped(CallRecordingState), `/api/calls/${encodeURIComponent(callID)}/recording`, { signal });
}

export function controlCallRecording(
	callID: string,
	action: 'start' | 'pause' | 'resume' | 'stop'
): Promise<CallRecordingState> {
	return api(wrapped(CallRecordingState), `/api/calls/${encodeURIComponent(callID)}/recording`, {
		method: 'POST',
		body: { action }
	});
}
