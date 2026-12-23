/**
 * Pure, DOM-free helpers for Supervisor > Calls (/supervisor/calls) and
 * Call detail (/supervisor/calls/[id]): URL filter state, API query builder,
 * two-line list row labels, chronological Call path steps, Call quality strip
 * extraction, and transcript playback synchronisation.
 */

import { faxCallBox } from '#lib/fax/calls.ts';
import type { Call, CallFilters, CallLeg, CallQuality, CallQuery, CallSegment } from '#lib/api/calls.ts';
import { DIRECTION_KEY, OUTCOME_KEY, RESULT_KEY, SEGMENT_KEY, word } from '#lib/calls/calllog.ts';
import { dayStart, formatClock, formatDuration, formatPhone, shiftDay } from '#lib/i18n/format.ts';
import { joinParts } from '#lib/i18n/parts.ts';

export type TranscriptSourceFilter = '' | 'recording' | 'voicemail';

export interface SupervisorCallsView {
	q: string;
	missed: boolean;
	recorded: boolean;
	transcript: boolean;
	source: TranscriptSourceFilter;
	queue: string;
	direction: string;
	outcome: string;
	extension: string;
	department: string;
	trunk: string;
	from: string;
	to: string;
	page: number;
}

export const EMPTY_SUPERVISOR_CALLS_VIEW: SupervisorCallsView = {
	q: '',
	missed: false,
	recorded: false,
	transcript: false,
	source: '',
	queue: '',
	direction: '',
	outcome: '',
	extension: '',
	department: '',
	trunk: '',
	from: '',
	to: '',
	page: 1
};

const DAY = /^\d{4}-\d{2}-\d{2}$/;
const DIRECTION_VALUES = Object.keys(DIRECTION_KEY);
const OUTCOME_VALUES = Object.keys(OUTCOME_KEY);

function flag(raw: string | null): boolean {
	return raw === '1' || raw === 'true';
}

export function supervisorCallsViewFromParams(p: Pick<URLSearchParams, 'get'>): SupervisorCallsView {
	const day = (name: string) => {
		const v = p.get(name) ?? '';
		return DAY.test(v) ? v : '';
	};
	const word = (name: string, allowed?: readonly string[]) => {
		const v = (p.get(name) ?? '').trim();
		return allowed && !allowed.includes(v) ? '' : v;
	};
	const q = (p.get('q') ?? p.get('number') ?? '').trim().slice(0, 80);
	const rawSource = (p.get('source') ?? '').trim();
	const source: TranscriptSourceFilter =
		rawSource === 'recording' || rawSource === 'voicemail' ? rawSource : '';
	const page = Number.parseInt(p.get('page') ?? '1', 10);
	return {
		q,
		missed: flag(p.get('missed')),
		recorded: flag(p.get('recorded')),
		transcript: flag(p.get('transcript')),
		source,
		queue: word('queue'),
		direction: word('direction', DIRECTION_VALUES),
		outcome: word('outcome', OUTCOME_VALUES),
		extension: word('extension'),
		department: word('department'),
		trunk: word('trunk'),
		from: day('from'),
		to: day('to'),
		page: Number.isFinite(page) && page > 0 ? page : 1
	};
}

export function supervisorCallsViewSearch(v: SupervisorCallsView): string {
	const p = new URLSearchParams();
	if (v.q) p.set('q', v.q);
	if (v.missed) p.set('missed', '1');
	if (v.recorded) p.set('recorded', '1');
	if (v.transcript) p.set('transcript', '1');
	if (v.transcript && v.source) p.set('source', v.source);
	if (v.queue) p.set('queue', v.queue);
	if (v.direction) p.set('direction', v.direction);
	if (v.outcome) p.set('outcome', v.outcome);
	if (v.extension) p.set('extension', v.extension);
	if (v.department) p.set('department', v.department);
	if (v.trunk) p.set('trunk', v.trunk);
	if (v.from) p.set('from', v.from);
	if (v.to) p.set('to', v.to);
	if (v.page > 1) p.set('page', String(v.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

export function hasAdvancedCallFilters(v: SupervisorCallsView): boolean {
	return Boolean(v.direction || v.outcome || v.extension || v.department || v.trunk || v.from || v.to);
}

export function isSupervisorCallsFiltered(v: SupervisorCallsView): boolean {
	return Boolean(v.q || v.missed || v.recorded || v.transcript || v.queue || hasAdvancedCallFilters(v));
}

export function supervisorCallsQuery(v: SupervisorCallsView): CallQuery {
	const q: CallQuery = {};
	if (v.q) q.q = v.q;
	if (v.missed) q.missed = 'true';
	if (v.recorded) q.recorded = 'true';
	if (v.queue) q.queue_id = v.queue;
	if (v.direction) q.direction = v.direction;
	if (v.outcome) q.outcome = v.outcome;
	if (v.extension) q.extension_id = v.extension;
	if (v.department) q.department_id = v.department;
	if (v.trunk) q.trunk_id = v.trunk;
	if (v.from) q.from = dayStart(v.from)?.toISOString();
	if (v.to) q.to = dayStart(shiftDay(v.to, 1))?.toISOString();
	return q;
}

/* ── Row presentation ── */

export interface CallNameLookup {
	extension(id: string): string;
	extensionName(id: string): string;
	extensionNumber(id: string): string;
	trunk(id: string): string;
	department(id: string): string;
	queue(id: string): string;
	/** A fax box's name, for fax calls; '' when it is out of sight */
	faxBox?(id: string): string;
}

export function callNameLookupFrom(f: CallFilters | null): CallNameLookup {
	const extFull = new Map<string, string>();
	const extName = new Map<string, string>();
	const extNum = new Map<string, string>();
	for (const x of f?.extensions ?? []) {
		const label = [x.name, x.number].filter(Boolean).join(' ').trim();
		extFull.set(x.id, label);
		extName.set(x.id, x.name || x.number);
		extNum.set(x.id, x.number);
	}
	const trunk = new Map((f?.trunks ?? []).map((x) => [x.id, x.name]));
	const dept = new Map((f?.departments ?? []).map((d) => [d.id, d.name]));
	const queue = new Map(
		(f?.queues ?? []).map((q) => [q.id, [q.name, q.number].filter(Boolean).join(' ').trim()])
	);
	return {
		extension: (id) => extFull.get(id) ?? '',
		extensionName: (id) => extName.get(id) ?? '',
		extensionNumber: (id) => extNum.get(id) ?? '',
		trunk: (id) => trunk.get(id) ?? '',
		department: (id) => dept.get(id) ?? '',
		queue: (id) => queue.get(id) ?? ''
	};
}

export function isMissedCall(c: Pick<Call, 'answered_at' | 'outcome'>): boolean {
	if (c.answered_at) return false;
	return Boolean(c.outcome && c.outcome !== 'answered');
}

export interface CallPartySummary {
	name: string;
	number: string;
}

/** Primary external/other party displayed as the call's headline, with the numbers added to the call */
export function callPrimaryParty(
	c: Call,
	anonymousLabel: string,
	helpLineLabel = anonymousLabel
): CallPartySummary {
	if (c.help_line) {
		// The server keeps no number of a help line (decision P86)
		return { name: helpLineLabel, number: '' };
	}
	const also = (c.also_called ?? []).map((n) => formatPhone(n));
	if (c.direction === 'outbound' || c.direction === 'emergency') {
		const fmt = formatPhone(c.to_number.trim());
		const name = c.to_name.trim() || fmt || anonymousLabel;
		return { name, number: [c.to_name.trim() ? fmt : '', ...also].filter(Boolean).join(', ') };
	}
	if (c.anonymous && !c.from_name.trim() && !c.from_number.trim()) {
		return { name: anonymousLabel, number: also.join(', ') };
	}
	const fmt = formatPhone(c.from_number.trim());
	const name = c.from_name.trim() || fmt || anonymousLabel;
	return { name, number: [c.from_name.trim() ? fmt : '', ...also].filter(Boolean).join(', ') };
}

/** The internal person/extension that handled or placed the call */
export function callHandlerLabel(c: Call, names: CallNameLookup): string {
	if (c.direction === 'outbound' || c.direction === 'emergency') {
		if (c.from_extension_id) {
			const ext = names.extension(c.from_extension_id);
			if (ext) return ext;
		}
		return [c.from_name.trim(), formatPhone(c.from_number.trim())]
			.filter((v, i, a) => v && a.indexOf(v) === i)
			.join(' ');
	}
	const extId = c.answered_extension_id || c.to_extension_id;
	if (extId) {
		const ext = names.extension(extId);
		if (ext) return ext;
	}
	const toName = c.to_name.trim();
	const toNum = formatPhone(c.to_number.trim());
	if (toName) return toName;
	return toNum;
}

/** Dialable phone number for the Call back button on Call detail */
export function callBackNumber(c: Call): string {
	if (c.help_line) return '';
	if (c.direction === 'outbound' || c.direction === 'emergency') {
		return c.to_number.trim();
	}
	if (c.anonymous) return '';
	return c.from_number.trim();
}

/** Duration in whole seconds: talk time when answered, else total elapsed time */
export function callDurationSeconds(c: Pick<Call, 'talk_ms' | 'started_at' | 'ended_at'>): number {
	if (c.talk_ms > 0) return Math.round(c.talk_ms / 1000);
	if (c.started_at && c.ended_at) {
		const diff = Date.parse(c.ended_at) - Date.parse(c.started_at);
		if (Number.isFinite(diff) && diff > 0) return Math.round(diff / 1000);
	}
	return 0;
}

export function formatCallClock(seconds: number): string {
	return formatClock(Math.max(0, Math.round(seconds)), { pad: true });
}

/** Comma-separated quiet summary parts for the second line of a call row */
export function callRowSummaryParts(
	c: Call,
	names: CallNameLookup,
	t: (key: string, vars?: Record<string, string>) => string
): string[] {
	const parts: string[] = [];
	const handler = callHandlerLabel(c, names);
	if (handler) parts.push(handler);

	if (c.menu_name) parts.push(c.menu_name);
	if (c.queue_name) {
		parts.push([c.queue_name, c.queue_number].filter(Boolean).join(' '));
	} else if (c.ring_group_name) {
		parts.push([c.ring_group_name, c.ring_group_number].filter(Boolean).join(' '));
	} else if (c.did && c.direction === 'inbound') {
		parts.push(t('supervisor.calls_via_direct', { number: formatPhone(c.did) }));
	} else if (c.trunk_name) {
		parts.push(c.trunk_name);
	} else if (c.trunk_id && names.trunk(c.trunk_id)) {
		parts.push(names.trunk(c.trunk_id));
	} else if (c.direction === 'internal') {
		parts.push(t('calls.direction_internal'));
	}

	if (c.kind === 'fax') {
		// A fax call is a fax, never a missed or answered voice call: its box and direction say it
		parts.push(faxCallBox(c.direction, names.faxBox?.(c.fax_box_id ?? '') ?? '', t));
	} else if (c.missed_as_fax) {
		parts.push(t('caller.recent.missed_fax'));
	} else if (isMissedCall(c)) {
		const outcomeKey = OUTCOME_KEY[c.outcome];
		if (outcomeKey) parts.push(t(outcomeKey));
	}
	if (c.has_recording) parts.push(t('supervisor.calls_tag_recording'));
	if (c.has_transcript) parts.push(t('supervisor.calls_tag_transcript'));

	return parts;
}

/* ── Call path timeline ── */

export interface CallPathStep {
	at: string;
	title: string;
	detail: string;
	kind: 'start' | 'step' | 'end';
}

function segmentExtensionLabel(s: CallSegment, c: Call, names: CallNameLookup): string {
	if (s.extension_id) {
		const ext = names.extension(s.extension_id);
		if (ext) return ext;
		if (s.extension_id === c.to_extension_id && c.to_name) return c.to_name;
		if (s.extension_id === c.from_extension_id && c.from_name) return c.from_name;
	}
	if (s.trunk_name) return s.trunk_name;
	if (s.trunk_id) return names.trunk(s.trunk_id) || s.trunk_id;
	return '';
}

function endedReason(c: Call, t: (key: string, vars?: Record<string, string>) => string): string {
	if (c.outcome && c.outcome !== 'answered') {
		const key = OUTCOME_KEY[c.outcome];
		if (key) return t(key);
	}
	if (c.ended_by === 'caller') return t('supervisor.path_caller_hung_up');
	if (c.ended_by === 'callee') return t('supervisor.path_callee_hung_up');
	if (c.ended_by === 'system') return t('supervisor.path_system_ended');
	return '';
}

const HOURS_RESULT_KEY: Readonly<Record<string, string>> = {
	open: 'officehours.state_open',
	closed: 'officehours.state_closed',
	holiday: 'officehours.state_holiday'
};

const CONSENT_KEY: Readonly<Record<string, string>> = {
	asked: 'supervisor.path_flow_consent_asked',
	yes: 'recordings.yes',
	no: 'recordings.no',
	no_answer: 'callflows.test_no_answer',
	failed: 'supervisor.path_flow_consent_failed'
};

const FLOW_MESSAGE_KEY: Readonly<Record<string, string>> = {
	sms: 'supervisor.path_flow_message_sms',
	mail: 'supervisor.path_flow_message_mail',
	chat_post: 'supervisor.path_flow_message_chat_post',
	webhook_event: 'supervisor.path_flow_message_webhook_event'
};

const FLOW_MESSAGE_WHY_KEY: Readonly<Record<string, string>> = {
	chat_body_empty: 'api_errors.chat_body_empty',
	chat_body_too_long: 'api_errors.chat_body_too_long',
	chat_channel_off: 'api_errors.chat_channel_off',
	chat_contact_not_found: 'api_errors.chat_contact_not_found',
	chat_contact_not_reachable: 'api_errors.chat_contact_not_reachable',
	chat_contact_opted_out: 'api_errors.chat_contact_opted_out',
	chat_number_invalid: 'api_errors.chat_number_invalid',
	chat_sms_call_instead: 'api_errors.chat_sms_call_instead',
	chat_sms_not_allowed: 'api_errors.chat_sms_not_allowed',
	chat_sms_number_not_found: 'api_errors.chat_sms_number_not_found',
	no_chat: 'api_errors.chat_channel_off',
	invalid_recipient: 'api_errors.chat_number_invalid',
	invalid_text: 'supervisor.path_flow_message_why_invalid_text',
	barred: 'supervisor.path_flow_message_why_barred',
	flow_hour: 'supervisor.path_flow_message_why_flow_hour',
	recipient_day: 'supervisor.path_flow_message_why_recipient_day',
	draft: 'supervisor.path_flow_message_why_draft',
	error: 'supervisor.path_flow_message_why_error'
};

export function buildCallPath(
	c: Call,
	names: CallNameLookup,
	t: (key: string, vars?: Record<string, string>) => string
): CallPathStep[] {
	const steps: CallPathStep[] = [];
	const segs = (c.segments ?? []).filter(
		(s) => !['recording', 'recording_paused', 'call_flow_node'].includes(s.kind)
	);
	// A step without a name of its own is named as on the call sheet (SEGMENT_KEY)
	const kind = (k: string) => word(SEGMENT_KEY, k, t);

	// 1. Entry step
	if (c.direction === 'inbound') {
		const entryTitle = formatPhone(c.did || c.to_number) || c.trunk_name || names.trunk(c.trunk_id);
		const entryDetail = c.trunk_name || names.trunk(c.trunk_id) || t('supervisor.path_inbound_line');
		if (entryTitle) {
			steps.push({ at: c.started_at, title: entryTitle, detail: entryDetail, kind: 'start' });
		}
	} else {
		const callerTitle =
			(c.from_extension_id && names.extension(c.from_extension_id)) ||
			c.from_name ||
			formatPhone(c.from_number);
		const callerDetail =
			c.from_device_name ||
			(c.direction === 'outbound' ? t('calls.direction_outbound') : t('calls.direction_internal'));
		if (callerTitle) {
			steps.push({ at: c.started_at, title: callerTitle, detail: callerDetail, kind: 'start' });
		}
	}

	// Track whether a talk segment covers the same extension as an answered ring/offer
	const hasTalkFor = new Set(
		segs.filter((s) => s.kind === 'talk' && s.extension_id).map((s) => s.extension_id)
	);
	const hasAnyTalk = segs.some((s) => s.kind === 'talk');

	for (let i = 0; i < segs.length; i++) {
		const s = segs[i];
		if (!s) continue;
		const durSec = Math.max(0, Math.round(s.duration_ms / 1000));
		const durText = durSec > 0 ? formatDuration(durSec) : '';
		const clockText = durSec > 0 ? formatCallClock(durSec) : '';

		switch (s.kind) {
			case 'hours': {
				const title = s.target_name || kind('hours');
				const hKey = HOURS_RESULT_KEY[s.result];
				const detail = hKey ? t(hKey) : s.result || '';
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
				break;
			}
			case 'ivr': {
				const title = s.target_name || kind('ivr');
				const resKey = RESULT_KEY[s.result];
				const detail = s.detail
					? t('supervisor.path_pressed', { keys: s.detail })
					: resKey
						? t(resKey)
						: s.result;
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
				break;
			}
			case 'queue': {
				const qLabel = [s.target_name || s.queue_name || kind('queue'), s.target_number]
					.filter(Boolean)
					.join(' ');
				let totalWaitMs = s.duration_ms;
				for (let j = i + 1; j < segs.length; j++) {
					const next = segs[j];
					if (next?.kind === 'queue_offer' && (!s.target_id || next.target_id === s.target_id)) {
						totalWaitMs += next.duration_ms;
					} else {
						break;
					}
				}
				const waitSec = Math.max(0, Math.round(totalWaitMs / 1000));
				const waitText = waitSec > 0 ? formatDuration(waitSec) : '';
				const resKey = RESULT_KEY[s.result];
				const detail = waitText
					? t('supervisor.path_waited', { duration: waitText })
					: resKey
						? t(resKey)
						: s.result;
				steps.push({ at: s.started_at, title: qLabel, detail, kind: 'step' });
				break;
			}
			case 'queue_offer': {
				if (s.extension_id && hasTalkFor.has(s.extension_id) && s.result === 'answered') {
					continue;
				}
				const qLabel = [s.target_name || s.queue_name || kind('queue'), s.target_number]
					.filter(Boolean)
					.join(' ');
				const who = segmentExtensionLabel(s, c, names) || qLabel;
				const resKey = RESULT_KEY[s.result];
				const resLabel = resKey ? t(resKey) : s.result === 'abandoned' ? t('calls.result_cancelled') : '';
				const detail = joinParts([durText ? t('supervisor.path_rang', { duration: durText }) : '', resLabel]);
				steps.push({ at: s.started_at, title: who, detail, kind: 'step' });
				break;
			}
			case 'queue_callback': {
				const qLabel = [s.target_name || s.queue_name || kind('queue'), s.target_number]
					.filter(Boolean)
					.join(' ');
				const detail = joinParts([t('queues.callback'), durText]);
				steps.push({ at: s.started_at, title: qLabel, detail, kind: 'step' });
				break;
			}
			case 'ring_group': {
				const rgLabel = [s.target_name || kind('ring_group'), s.target_number].filter(Boolean).join(' ');
				const resKey = RESULT_KEY[s.result];
				const detail = durText
					? t('supervisor.path_rang', { duration: durText })
					: resKey
						? t(resKey)
						: s.result;
				steps.push({ at: s.started_at, title: rgLabel, detail, kind: 'step' });
				break;
			}
			case 'ring_group_member': {
				let maxMs = s.duration_ms;
				while (
					i + 1 < segs.length &&
					segs[i + 1]?.kind === 'ring_group_member' &&
					segs[i + 1]?.target_id === s.target_id &&
					segs[i + 1]?.started_at === s.started_at
				) {
					i++;
					maxMs = Math.max(maxMs, segs[i]?.duration_ms ?? 0);
				}
				const rgLabel = [s.target_name || kind('ring_group'), s.target_number].filter(Boolean).join(' ');
				const rgSec = Math.max(0, Math.round(maxMs / 1000));
				const rgDur = rgSec > 0 ? formatDuration(rgSec) : '';
				const detail = rgDur ? t('supervisor.path_rang', { duration: rgDur }) : '';
				steps.push({ at: s.started_at, title: rgLabel, detail, kind: 'step' });
				break;
			}
			case 'call_flow_consent':
				steps.push({
					at: s.started_at,
					title: kind('call_flow_consent'),
					detail: t(CONSENT_KEY[s.result] ?? 'supervisor.path_flow_consent_failed'),
					kind: 'step'
				});
				break;
			case 'call_flow_draft':
				// The call tried a flow's draft from one's own phone
				steps.push({
					at: s.started_at,
					title: t('supervisor.path_flow_message_why_draft'),
					detail: s.target_name ?? '',
					kind: 'step'
				});
				break;
			case 'call_flow_message': {
				// A text, mail, post or event a call flow did not send (P99):
				// detail is the kind and why, "sms:flow_hour"
				const [what = '', why = ''] = s.detail.split(':');
				const titleKey = FLOW_MESSAGE_KEY[what];
				const title = titleKey ? t(titleKey) : s.detail;
				const whyKey = FLOW_MESSAGE_WHY_KEY[why];
				steps.push({
					at: s.started_at,
					title,
					detail: t(whyKey ?? 'supervisor.path_flow_message_why_unknown'),
					kind: 'step'
				});
				break;
			}
			case 'voicemail': {
				const vmLabel = [s.target_name || kind('voicemail'), s.target_number].filter(Boolean).join(' ');
				const resKey = RESULT_KEY[s.result];
				const resLabel = resKey ? t(resKey) : s.result;
				const detail = joinParts([resLabel, clockText]);
				steps.push({ at: s.started_at, title: vmLabel, detail, kind: 'step' });
				break;
			}
			case 'ring': {
				// Fold brief ringing into the ensuing talk step for the same person
				if (s.extension_id && hasTalkFor.has(s.extension_id) && s.result === 'answered') {
					continue;
				}
				const who = segmentExtensionLabel(s, c, names) || kind('ring');
				const resKey = RESULT_KEY[s.result];
				const resLabel = resKey ? t(resKey) : '';
				const detail = joinParts([durText ? t('supervisor.path_rang', { duration: durText }) : '', resLabel]);
				steps.push({ at: s.started_at, title: who, detail, kind: 'step' });
				break;
			}
			case 'dial': {
				if (s.result === 'answered' && hasAnyTalk) {
					continue;
				}
				const target = c.help_line
					? t('calls.help_line')
					: c.to_name || formatPhone(c.to_number) || segmentExtensionLabel(s, c, names);
				const resKey = RESULT_KEY[s.result];
				const resLabel = resKey ? t(resKey) : s.result;
				steps.push({
					at: s.started_at,
					title: target || kind('dial'),
					detail: joinParts([durText, resLabel]),
					kind: 'step'
				});
				break;
			}
			case 'talk': {
				const who =
					segmentExtensionLabel(s, c, names) ||
					(c.help_line
						? t('calls.help_line')
						: c.direction === 'outbound'
							? c.to_name || formatPhone(c.to_number)
							: callHandlerLabel(c, names)) ||
					kind('talk');
				const device = s.device_name || c.answered_device_name || '';
				const detail = joinParts([device, clockText]);
				steps.push({ at: s.started_at, title: who, detail, kind: 'step' });
				break;
			}
			case 'hold': {
				const who = segmentExtensionLabel(s, c, names);
				const title = who || kind('hold');
				const detail = joinParts([who ? kind('hold') : '', durText]);
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
				break;
			}
			case 'conference': {
				const title = s.target_name || kind('conference');
				const detail = clockText || durText;
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
				break;
			}
			case 'discord_channel': {
				const name = s.target_name || (c.direction === 'inbound' ? '' : c.to_name.trim());
				const title = name || kind('discord_channel');
				const resLabel = s.result ? word(RESULT_KEY, s.result, t) : '';
				const detail = [name ? kind('discord_channel') : '', resLabel, clockText].filter(Boolean).join(', ');
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
				break;
			}
			case 'fax_detect': {
				// Listened for a fax machine next to the call (docs/fax.md)
				const heard =
					s.result === 'fax'
						? t('supervisor.path_fax_heard')
						: s.result === 'hung_up'
							? t('supervisor.path_fax_hung_up')
							: s.result === 'answered'
								? t('supervisor.path_fax_answered')
								: t('supervisor.path_fax_none');
				const detail = joinParts([durText, heard]);
				steps.push({ at: s.started_at, title: kind('fax_detect'), detail, kind: 'step' });
				break;
			}
			case 'tag': {
				steps.push({
					at: s.started_at,
					title: t('supervisor.path_tag', { tag: s.detail }),
					detail: '',
					kind: 'step'
				});
				break;
			}
			case 'park': {
				const title = s.target_name
					? [s.target_name, s.target_number].filter(Boolean).join(' ')
					: kind('park');
				steps.push({ at: s.started_at, title, detail: durText, kind: 'step' });
				break;
			}
			default: {
				const title = s.target_name || segmentExtensionLabel(s, c, names) || kind(s.kind);
				const detail = joinParts([s.detail, durText]);
				steps.push({ at: s.started_at, title, detail, kind: 'step' });
			}
		}
	}

	// Fallback when an answered call recorded pre-answer steps (or no segments) without a talk segment
	const inDiscord = segs.some((s) => s.kind === 'discord_channel');
	if (!hasAnyTalk && !inDiscord && c.answered_at) {
		const handler = callHandlerLabel(c, names);
		const talkClock = c.talk_ms > 0 ? formatCallClock(c.talk_ms / 1000) : '';
		if (handler) {
			steps.push({
				at: c.answered_at,
				title: handler,
				detail: joinParts([c.answered_device_name || '', talkClock]),
				kind: 'step'
			});
		}
	}

	// Final step: Call ended
	if (c.ended_at) {
		steps.push({
			at: c.ended_at,
			title: t('supervisor.path_ended'),
			detail: endedReason(c, t),
			kind: 'end'
		});
	}

	return steps;
}

/* ── Call quality summary ── */

export interface QualityStrip {
	leg: CallLeg;
	quality: CallQuality;
	/** 1..4 bars for the signal strength indicator */
	bars: number;
}

const LEVEL_RANK: Record<CallQuality['level'], number> = { poor: 3, fair: 2, good: 1 };

/** Picks the primary (worst) measured quality leg for the top summary strip */
export function primaryCallQuality(call: Call): QualityStrip | null {
	const measured = (call.legs ?? []).filter(
		(l): l is CallLeg & { quality: CallQuality } => l.quality !== null
	);
	if (measured.length === 0) return null;
	measured.sort((a, b) => LEVEL_RANK[b.quality.level] - LEVEL_RANK[a.quality.level]);
	const top = measured[0];
	if (!top) return null;
	const bars =
		top.quality.level === 'good' ? 4 : top.quality.level === 'fair' ? (top.quality.mos >= 3.5 ? 3 : 2) : 1;
	return { leg: top, quality: top.quality, bars };
}

/** Formats a codec string nicely for people (e.g. "opus" -> "Opus") */
export function formatCodecName(
	codec: string | null | undefined,
	relayed: boolean,
	relayedLabel: string
): string {
	const raw = (codec ?? '').trim();
	let name = '';
	if (raw) {
		name = raw.toLowerCase() === 'opus' ? 'Opus' : raw.toUpperCase();
	}
	if (relayed && name) return `${name}, ${relayedLabel}`;
	if (relayed) return relayedLabel;
	return name;
}

/* ── Transcript sync ── */

export function activeTranscriptIndex(
	lines: readonly { start_ms: number; end_ms?: number }[],
	currentSeconds: number
): number {
	if (lines.length === 0 || !Number.isFinite(currentSeconds) || currentSeconds < 0) return -1;
	const ms = currentSeconds * 1000;
	let active = -1;
	for (let i = 0; i < lines.length; i++) {
		const line = lines[i];
		if (line && line.start_ms <= ms + 150) {
			active = i;
		} else {
			break;
		}
	}
	return active;
}
