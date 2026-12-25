/**
 * The logic of the status and forwarding pages without DOM: the word and
 * tone of a status, the editable form of a forwarding target and back,
 * the durations of a temporary status, and how days and hours read.
 */
import type {
	ExtensionStatus,
	ForwardCase,
	ForwardHours,
	ForwardRules,
	ForwardTarget,
	StatusNames,
	StatusProfile,
	StatusValue
} from '#lib/api/forwarding.ts';
import { joinParts } from '#lib/i18n/parts.ts';

/** The language key of each status's default word */
export const STATUS_KEY: Record<StatusValue, string> = {
	available: 'forwarding.status_available',
	away: 'forwarding.status_away',
	dnd: 'forwarding.status_dnd',
	custom_1: 'forwarding.status_custom_1',
	custom_2: 'forwarding.status_custom_2'
};

/** Which calls a call forward takes */
export const CASE_KEY: Record<ForwardCase, string> = {
	all: 'forwarding.calls_all',
	no_answer: 'forwarding.when_no_answer',
	busy: 'forwarding.when_busy'
};

/** The sentence that says where the calls of a forward that is on go */
export const ACTIVE_KEY: Record<ForwardCase, string> = {
	all: 'forwarding.active_all',
	no_answer: 'forwarding.active_no_answer',
	busy: 'forwarding.active_busy'
};

/** The tone of each status's mark */
export const STATUS_TONE: Record<StatusValue, string> = {
	available: 'good',
	away: 'waiting',
	dnd: 'danger',
	custom_1: 'neutral',
	custom_2: 'neutral'
};

/**
 * The words of a status: a custom status's own name when it has one,
 * else the translated default. t is the translation function.
 */
export function statusLabel(
	status: StatusValue,
	names: StatusNames | null,
	t: (key: string) => string
): string {
	if (status === 'custom_1' && names?.custom_1) return names.custom_1;
	if (status === 'custom_2' && names?.custom_2) return names.custom_2;
	return t(STATUS_KEY[status]);
}

/** The mark of an extension: busy while on a call, else its status */
export function statusMark(s: Pick<ExtensionStatus, 'status' | 'on_call'>): { tone: string; busy: boolean } {
	if (s.on_call) return { tone: 'warning', busy: true };
	return { tone: STATUS_TONE[s.status], busy: false };
}

/** The kinds a forwarding target picker offers, in order; '' forwards nowhere */
export const TARGET_KINDS = [
	'',
	'extension',
	'voicemail',
	'queue',
	'ring_group',
	'ivr_menu',
	'call_flow',
	'fax',
	'my_mobile',
	'external_number',
	'busy'
] as const;
export type TargetKind = (typeof TARGET_KINDS)[number];

/** The kinds that name a place of the phone system from the list the server offers */
export const PLACE_KINDS: readonly string[] = ['queue', 'ring_group', 'ivr_menu', 'call_flow', 'fax'];

/** The language key of each target kind */
export const TARGET_KEY: Record<TargetKind, string> = {
	'': 'forwarding.target_none',
	extension: 'forwarding.target_extension',
	voicemail: 'forwarding.target_voicemail',
	queue: 'callrules.kind_queue',
	ring_group: 'callrules.kind_ring_group',
	ivr_menu: 'callrules.kind_ivr_menu',
	call_flow: 'callrules.kind_call_flow',
	fax: 'callrules.kind_fax',
	my_mobile: 'forwarding.target_my_mobile',
	external_number: 'forwarding.target_external',
	busy: 'forwarding.target_busy'
};

/** A target as the form edits it: the kind and the value a kind may need */
export interface TargetForm {
	/**
	 * One of TARGET_KINDS, or the kind of a target this page does not offer, kept as it is; 'keep'
	 * leaves a rule as it is, in a change of several extensions
	 */
	kind: string;
	extension: string;
	number: string;
	/** The mailbox of a voicemail target (a box id) */
	box?: string;
	/** The id of a queue, a ring group or another place */
	place?: string;
}

export function targetForm(t: ForwardTarget | null): TargetForm {
	if (!t) return { kind: '', extension: '', number: '' };
	switch (t.kind) {
		case 'extension':
			return { kind: 'extension', extension: t.id, number: '' };
		case 'external_number':
			return { kind: 'external_number', extension: '', number: t.id };
		case 'voicemail':
			return { kind: 'voicemail', extension: '', number: '', box: t.id };
		case 'my_mobile':
		case 'busy':
			return { kind: t.kind, extension: '', number: '' };
	}
	return { kind: t.kind, extension: '', number: '', place: t.id };
}

/** The target a form stands for; null forwards nowhere. An incomplete form is null too. */
export function targetOf(f: TargetForm): ForwardTarget | null {
	switch (f.kind) {
		case 'extension':
			return f.extension ? { kind: 'extension', id: f.extension } : null;
		case 'external_number':
			return f.number.trim() ? { kind: 'external_number', id: f.number.trim() } : null;
		case 'voicemail':
			return f.box ? { kind: 'voicemail', id: f.box } : null;
		case 'my_mobile':
			return { kind: 'my_mobile', id: '' };
		case 'busy':
			return { kind: 'busy', id: '' };
	}
	return f.kind && f.place ? { kind: f.kind, id: f.place } : null;
}

/** Whether a form misses the value its kind needs */
export function targetIncomplete(f: TargetForm): boolean {
	return (
		(f.kind === 'extension' && !f.extension) ||
		(f.kind === 'external_number' && !f.number.trim()) ||
		(f.kind === 'voicemail' && !f.box) ||
		(PLACE_KINDS.includes(f.kind) && !f.place)
	);
}

export const CONDITIONS = ['no_answer', 'busy', 'unregistered'] as const;
export type Condition = (typeof CONDITIONS)[number];
export const CALLERS = ['internal', 'external'] as const;
export type Caller = (typeof CALLERS)[number];

/** The rules of a profile as forms, by condition and caller */
export type RulesForm = Record<Condition, Record<Caller, TargetForm>>;

export function rulesForm(r: ForwardRules): RulesForm {
	const out = {} as RulesForm;
	for (const c of CONDITIONS)
		out[c] = { internal: targetForm(r[c].internal), external: targetForm(r[c].external) };
	return out;
}

export function rulesOf(f: RulesForm): ForwardRules {
	const out = {} as ForwardRules;
	for (const c of CONDITIONS)
		out[c] = { internal: targetOf(f[c].internal), external: targetOf(f[c].external) };
	return out;
}

/** A profile as the form edits it */
export interface ProfileForm extends Omit<StatusProfile, 'forward'> {
	rules: RulesForm;
	/** Both caller classes take the same rule; the form shows one picker per condition */
	same: Record<Condition, boolean>;
}

const sameTarget = (a: TargetForm, b: TargetForm) =>
	a.kind === b.kind &&
	a.extension === b.extension &&
	a.number === b.number &&
	(a.box ?? '') === (b.box ?? '') &&
	(a.place ?? '') === (b.place ?? '');

export function profileForm(p: StatusProfile): ProfileForm {
	const { forward, ...rest } = p;
	const rules = rulesForm(forward);
	const same = {} as Record<Condition, boolean>;
	for (const c of CONDITIONS) same[c] = sameTarget(rules[c].internal, rules[c].external);
	return { ...rest, rules, same };
}

export function profileOf(f: ProfileForm): StatusProfile {
	const { rules, same, ...rest } = f;
	const r = plain(rules);
	for (const c of CONDITIONS) if (same[c]) r[c].external = { ...r[c].internal };
	return { ...rest, forward: rulesOf(r) };
}

/** A deep copy of plain data */
function plain<T>(v: T): T {
	return JSON.parse(JSON.stringify(v)) as T;
}

/** The first incomplete target of a profile form, as "condition.caller"; '' when complete */
export function firstIncomplete(f: ProfileForm): string {
	for (const c of CONDITIONS) {
		for (const who of CALLERS) {
			if (who === 'external' && f.same[c]) continue;
			if (targetIncomplete(f.rules[c][who])) return `${c}.${who}`;
		}
	}
	return '';
}

/** The durations of a temporary status, in seconds; 0 has no end */
export const DURATIONS = [0, 1800, 3600, 7200, 14400, 28800] as const;

/** ISO weekdays, Monday first */
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;

/** The days of an exception or schedule entry in words: every day, weekdays, the weekend, or the list */
export function daysText(
	days: readonly number[],
	t: (key: string) => string,
	dayName: (iso: number) => string
): string {
	const set = [...new Set(days)].sort((a, b) => a - b);
	if (set.length === 0 || set.length === 7) return t('forwarding.days_every');
	if (set.join() === '1,2,3,4,5') return t('forwarding.days_weekdays');
	if (set.join() === '6,7') return t('forwarding.days_weekend');
	return joinParts(set.map(dayName));
}

/** The language key of each office hours option of an exception */
export const WHEN_KEY: Record<ForwardHours['when'], string> = {
	'': 'forwarding.when_times',
	office_hours: 'incoming.step2_open',
	out_of_office: 'incoming.step4_closed',
	break: 'forwarding.when_break',
	holiday: 'incoming.on_holidays'
};

/** Whether a time is HH:MM */
export function validClock(s: string): boolean {
	const m = /^(\d{2}):(\d{2})$/.exec(s);
	return !!m && Number(m[1]) < 24 && Number(m[2]) < 60;
}

/** Problems of hours as language keys: both times or neither, valid and different */
export function hoursProblem(h: Pick<ForwardHours, 'from' | 'to'>): string {
	if (!h.from && !h.to) return '';
	if (!h.from || !h.to || !validClock(h.from) || !validClock(h.to) || h.from === h.to)
		return 'forwarding.hours_invalid';
	return '';
}

/** The ids of the status dial codes, by status */
export function statusCodes(
	codes: readonly { feature: string; code: string; enabled: boolean }[]
): Map<string, string> {
	const out = new Map<string, string>();
	for (const c of codes) {
		if (c.enabled && c.feature.startsWith('status.')) out.set(c.feature.slice('status.'.length), c.code);
	}
	return out;
}

/** Whether the page sets another person's status. The server checks the department. */
export function maySetStatusOfOthers(canWrite: (permission: string) => boolean): boolean {
	return canWrite('status.edit') || canWrite('extension.edit');
}

/** Whether the page changes another person's rules, exceptions and status schedule */
export function mayEditOthers(canWrite: (permission: string) => boolean): boolean {
	return canWrite('forwarding.edit') || canWrite('extension.edit');
}

/** Whether the list of statuses opens an extension's page: the account may read its rules */
export function mayOpenOthers(can: (permission: string) => boolean): boolean {
	return can('status.edit') || can('forwarding.edit') || can('extension.view') || can('extension.edit');
}
