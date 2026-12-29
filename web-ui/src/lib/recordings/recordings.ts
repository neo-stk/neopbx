/**
 * The logic of the recording pages without a DOM: the list's view in the
 * address, the words of states, directions, modes and announcements,
 * how a party and a rule's target read, what the rule sheet sends, and
 * the sizes of the settings.
 */

import type {
	Announcement,
	AppliesTo,
	Mode,
	Recording,
	RecordingParty,
	RecordingRule,
	RuleDirection,
	RuleFields
} from '#lib/api/recordings.ts';
import { phoneText } from '#lib/i18n/phone.ts';
import { ANNOUNCEMENTS } from '#lib/api/recordings.ts';

// The recordings list.

export const LIST_DIRECTIONS = ['inbound', 'outbound', 'internal', 'emergency'] as const;
/** not_deleted: those whose deletion failed, whatever their own state */
export const LIST_STATES = ['ready', 'recording', 'processing', 'failed', 'not_deleted'] as const;

export interface ListView {
	number: string;
	direction: string;
	state: string;
	page: number;
}

/** The view from ?number=&direction=&state=&page=; values it does not know are left out */
export function viewFromParams(params: { get(name: string): string | null }): ListView {
	const direction = params.get('direction') ?? '';
	const state = params.get('state') ?? '';
	return {
		number: (params.get('number') ?? '').trim(),
		direction: (LIST_DIRECTIONS as readonly string[]).includes(direction) ? direction : '',
		state: (LIST_STATES as readonly string[]).includes(state) ? state : '',
		page: Math.max(1, Math.floor(Number(params.get('page'))) || 1)
	};
}

/** The query string of a view, without the defaults */
export function viewSearch(view: ListView): string {
	const q = new URLSearchParams();
	if (view.number) q.set('number', view.number);
	if (view.direction) q.set('direction', view.direction);
	if (view.state) q.set('state', view.state);
	if (view.page > 1) q.set('page', String(view.page));
	const s = q.toString();
	return s ? `?${s}` : '';
}

export function filtered(view: ListView): boolean {
	return !!(view.number || view.direction || view.state);
}

export const STATE_KEY: Record<(typeof LIST_STATES)[number], string> = {
	ready: 'recordings.state_ready',
	recording: 'recordings.state_recording',
	processing: 'recordings.state_processing',
	failed: 'recordings.state_failed',
	not_deleted: 'recordings.state_not_deleted'
};

/** The state a row shows: a deletion that failed comes before its own */
export function shownState(r: Recording): (typeof LIST_STATES)[number] {
	return r.delete_failed_at ? 'not_deleted' : r.state;
}

/** The tone of a state's mark (ui/Status) */
export function stateTone(state: (typeof LIST_STATES)[number]): 'good' | 'waiting' | 'danger' {
	if (state === 'ready') return 'good';
	if (state === 'failed' || state === 'not_deleted') return 'danger';
	return 'waiting';
}

export const DIRECTION_KEY: Record<(typeof LIST_DIRECTIONS)[number], string> = {
	inbound: 'recordings.direction_inbound',
	outbound: 'recordings.direction_outbound',
	internal: 'recordings.direction_internal',
	emergency: 'recordings.direction_emergency'
};

/** The key of a call's direction; an unknown one reads as internal */
export function directionKey(direction: string): string {
	return (DIRECTION_KEY as Record<string, string>)[direction] ?? DIRECTION_KEY.internal;
}

/** The key of why a recording failed */
export function errorKey(code: string): string {
	return ERROR_KEY[code] ?? 'recordings.error_file_failed';
}

export const ERROR_KEY: Record<string, string> = {
	no_audio: 'recordings.error_no_audio',
	bad_audio: 'recordings.error_bad_audio',
	file_failed: 'recordings.error_file_failed',
	server_stopped: 'recordings.error_server_stopped'
};

/** How a party reads: "Mira Novak (300)", the formatted number alone, or "" for none */
export function partyText(p: RecordingParty): string {
	const name = p.name.trim();
	const raw = p.number.trim();
	const number = phoneText(raw);
	if (name && number && name !== raw && name !== number) return `${name} (${number})`;
	return name || number;
}

/** Who a recording's call went to; a conference room's recording has no call: room says what it is */
export function toText(r: Recording, room: string): string {
	return r.call_id ? partyText(r.to) : room;
}

/** Whether the recording can be played and downloaded */
export function playable(r: Recording): boolean {
	return r.state === 'ready';
}

/** A file name for a download: recording-<date>-<id>.wav */
export function fileName(r: Recording): string {
	const day = r.started_at.slice(0, 10).replaceAll('-', '');
	return `recording-${day}-${r.id}.wav`;
}

// Rules.

export const APPLIES_KEY: Record<AppliesTo, string> = {
	server: 'recording_rules.applies_server',
	department: 'recording_rules.applies_department',
	trunk: 'recording_rules.applies_trunk',
	queue: 'recording_rules.applies_queue',
	extension: 'recording_rules.applies_extension',
	conference_room: 'recording_rules.applies_conference_room'
};

export const RULE_DIRECTION_KEY: Record<RuleDirection, string> = {
	all: 'recording_rules.direction_all',
	external: 'recording_rules.direction_external',
	inbound: 'recording_rules.direction_inbound',
	outbound: 'recording_rules.direction_outbound',
	internal: 'recording_rules.direction_internal',
	emergency: 'recording_rules.direction_emergency'
};

export const MODE_KEY: Record<Mode, string> = {
	always: 'recording_rules.mode_always',
	on_demand: 'recording_rules.mode_on_demand',
	never: 'recording_rules.mode_never'
};

export const MODE_HINT_KEY: Record<Mode, string> = {
	always: 'recording_rules.mode_always_hint',
	on_demand: 'recording_rules.mode_on_demand_hint',
	never: 'recording_rules.mode_never_hint'
};

export const ANNOUNCE_KEY: Record<Announcement, string> = {
	none: 'recording_rules.announce_none',
	notice: 'recording_rules.announce_notice',
	notice_key: 'recording_rules.announce_notice_key',
	notice_optin: 'recording_rules.announce_notice_optin'
};

export const ANNOUNCE_HINT_KEY: Record<Announcement, string> = {
	none: 'recording_rules.announce_none_hint',
	notice: 'recording_rules.announce_notice_hint',
	notice_key: 'recording_rules.announce_notice_key_hint',
	notice_optin: 'recording_rules.announce_notice_optin_hint'
};

/** The announcements a rule may have: asking the caller to agree only on a queue's rule */
export function announcementsFor(applies: AppliesTo): readonly Announcement[] {
	return ANNOUNCEMENTS.filter((a) => a !== 'notice_optin' || applies === 'queue');
}

/** Whether the announcement takes a key: to object, or to agree */
export function takesKey(a: Announcement): boolean {
	return a === 'notice_key' || a === 'notice_optin';
}

/** Rules of the whole server need recording.edit from a system role */
export function serverWide(applies: AppliesTo): boolean {
	return applies === 'server' || applies === 'trunk';
}

export interface Lookups {
	extension: (id: string) => { number: string; name: string } | undefined;
	trunk: (id: string) => { name: string } | undefined;
	department: (id: string) => string | undefined;
	queue?: (id: string) => { number: string; name: string } | undefined;
	room?: (id: string) => { number: string; name: string } | undefined;
}

/** A queue a rule can pick */
export interface QueueChoice {
	id: string;
	number: string;
	name: string;
	department_id: string;
}

/** The rule sheet's queue choices: the queues of the rule's department, a prompt first (#419) */
export function queueOptions(
	queues: readonly QueueChoice[],
	departmentId: string,
	prompt: string
): { value: string; label: string }[] {
	return [
		{ value: '', label: prompt },
		...queues
			.filter((q) => q.department_id === departmentId)
			.map((q) => ({ value: q.id, label: `${q.number} ${q.name}`.trim() }))
	];
}

/** What a rule's target reads as in the list: "201 Anna Weber", a trunk's or department's name, "700 Support" */
export function targetText(rule: RecordingRule, l: Lookups): string {
	switch (rule.applies_to) {
		case 'extension': {
			const x = l.extension(rule.target_id);
			return x ? `${x.number} ${x.name}`.trim() : rule.target_id;
		}
		case 'trunk':
			return l.trunk(rule.target_id)?.name ?? rule.target_id;
		case 'department':
			return l.department(rule.department_id) ?? '';
		case 'queue': {
			const q = l.queue?.(rule.target_id);
			return q ? `${q.number} ${q.name}`.trim() : rule.target_id;
		}
		case 'conference_room': {
			const r = l.room?.(rule.target_id);
			return r ? `${r.number} ${r.name}`.trim() : rule.target_id;
		}
	}
	return '';
}

/** The rule sheet's values */
export interface RuleValues {
	name: string;
	applies_to: AppliesTo;
	department_id: string;
	target_id: string;
	direction: RuleDirection;
	mode: Mode;
	announcement: Announcement;
	objection_key: string;
	allow_control: boolean;
	protect: boolean;
	retention_days: string;
	enabled: boolean;
}

export function ruleValues(rule: RecordingRule | null, defaultDepartment: string): RuleValues {
	return {
		name: rule?.name ?? '',
		applies_to: rule?.applies_to ?? 'department',
		department_id: rule?.department_id || defaultDepartment,
		target_id: rule?.target_id ?? '',
		direction: rule?.direction ?? 'all',
		mode: rule?.mode ?? 'always',
		announcement: rule?.announcement ?? 'notice',
		objection_key: rule?.objection_key || '5',
		allow_control: rule?.allow_control ?? false,
		protect: rule?.protect ?? false,
		retention_days: String(rule?.retention_days ?? 0),
		enabled: rule?.enabled ?? true
	};
}

/** Whole days from 0 to 36500, or null */
export function days(text: string): number | null {
	const t = text.trim();
	if (!/^\d{1,5}$/.test(t)) return null;
	const n = Number(t);
	return n <= 36500 ? n : null;
}

/** The body of a create from the values: only what applies to the kind */
export function ruleBody(v: RuleValues): RuleFields & { name: string; applies_to: AppliesTo; mode: Mode } {
	const body: RuleFields & { name: string; applies_to: AppliesTo; mode: Mode } = {
		name: v.name.trim(),
		applies_to: v.applies_to,
		// People reach a room from inside and outside: its rule has no direction
		direction: v.applies_to === 'conference_room' ? 'all' : v.direction,
		mode: v.mode,
		announcement: v.mode === 'never' ? 'none' : v.announcement,
		allow_control: v.mode === 'always' ? v.allow_control : false,
		protect: v.applies_to === 'extension' ? v.protect : false,
		retention_days: days(v.retention_days) ?? 0,
		enabled: v.enabled
	};
	if (body.announcement && takesKey(body.announcement)) body.objection_key = v.objection_key;
	if (v.applies_to === 'department' || v.applies_to === 'queue') body.department_id = v.department_id;
	if (['extension', 'trunk', 'queue', 'conference_room'].includes(v.applies_to))
		body.target_id = v.target_id.trim();
	return body;
}

/** What changed against the rule, for an update */
export function ruleChanges(rule: RecordingRule, v: RuleValues): RuleFields {
	const next = ruleBody(v) as Record<string, unknown>;
	const out: Record<string, unknown> = {};
	for (const [key, value] of Object.entries(next)) {
		if ((rule as Record<string, unknown>)[key] !== value) out[key] = value;
	}
	return out as RuleFields;
}

/** The error key of a value the sheet refuses, or '' */
export function ruleProblem(v: RuleValues): string {
	if (!v.name.trim()) return 'recording_rules.name_required';
	if (['extension', 'trunk', 'queue', 'conference_room'].includes(v.applies_to) && !v.target_id.trim())
		return 'recording_rules.target_required';
	if ((v.applies_to === 'department' || v.applies_to === 'queue') && !v.department_id)
		return 'recording_rules.department_required';
	if (days(v.retention_days) === null) return 'recording_rules.retention_invalid';
	if (v.mode !== 'never' && takesKey(v.announcement) && !/^[0-9*#]$/.test(v.objection_key))
		return 'recording_rules.key_invalid';
	return '';
}

// Settings.

const MB = 1024 * 1024;

/** Bytes as whole megabytes for an input */
export function megabytes(bytes: number): string {
	return String(Math.round(bytes / MB));
}

/** Whole megabytes from an input to bytes, or null */
export function fromMegabytes(text: string): number | null {
	const t = text.trim();
	if (!/^\d{1,9}$/.test(t)) return null;
	return Number(t) * MB;
}

/** A dial code: * or # and up to five more of 0-9, * and # */
export function codeOk(code: string): boolean {
	return /^[*#][0-9*#]{1,5}$/.test(code);
}

/** The share of the quota the recordings take, 0 to 1; null without a quota */
export function quotaShare(used: number, quota: number): number | null {
	if (quota <= 0) return null;
	return Math.min(1, Math.max(0, used / quota));
}
