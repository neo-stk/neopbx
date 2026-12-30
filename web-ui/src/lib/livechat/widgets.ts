/**
 * What the live chat pages decide without a browser: the sites a widget
 * answers as text and back, the widget sheet's form and the changes it
 * sends, the words of a visitor's state, and a short name of a visitor's
 * browser. docs/live-chat.md describes the widget.
 */

import type {
	Destination,
	FieldState,
	Limits,
	Look,
	Prechat,
	Texts,
	Visitor,
	Widget,
	WidgetFields
} from '#lib/api/livechat.ts';

/** The sites of a widget from the text people type: one per line, or separated by commas or spaces */
export function originsFromText(text: string): string[] {
	const out: string[] = [];
	for (const part of text.split(/[\s,]+/)) {
		const o = part.trim().replace(/\/+$/, '');
		if (o && !out.includes(o)) out.push(o);
	}
	return out;
}

export function originsText(list: readonly string[]): string {
	return list.join('\n');
}

/** Whether a typed site has the form the server takes, so the sheet can say so before saving */
export function originLooksRight(o: string): boolean {
	const m = /^(https?):\/\/([^/:?#@*\s]+)(:\d{1,5})?$/i.exec(o);
	if (!m) return false;
	const local = /^(localhost|127\.0\.0\.1|\[::1\])$/i.test(m[2] ?? '');
	return (m[1] ?? '').toLowerCase() === 'https' || local;
}

export const EMPTY_TEXTS: Texts = {
	title: '',
	greeting_online: '',
	greeting_offline: '',
	privacy_notice: ''
};

export const DEFAULT_LOOK: Look = {
	color: '#1f5fbf',
	position: 'end',
	style: 'bubble',
	theme: 'auto',
	show_on_mobile: true,
	agent_display: 'first',
	agent_name: '',
	agent_picture: 'agreed',
	font: 'system',
	animation: 'none'
};

export const DEFAULT_LIMITS: Limits = {
	sessions_per_hour: 10,
	chats_per_day: 10,
	widget_chats_per_day: 500,
	messages_per_minute: 20,
	calls_per_hour: 3,
	calls_at_once: 5,
	max_call_seconds: 1800,
	waiting_chats: 20,
	answer_minutes: 30
};

/** The bounds of each limit, as the server checks them */
export const LIMIT_BOUNDS: Record<keyof Limits, [number, number]> = {
	sessions_per_hour: [1, 120],
	chats_per_day: [1, 1000],
	widget_chats_per_day: [1, 10000],
	messages_per_minute: [1, 60],
	calls_per_hour: [1, 30],
	calls_at_once: [1, 50],
	max_call_seconds: [60, 14400],
	waiting_chats: [1, 500],
	answer_minutes: [1, 1440]
};

export const LIMIT_KEYS = Object.keys(LIMIT_BOUNDS) as (keyof Limits)[];

/** The bounds of the MB of files a widget's visitors may upload a day; 0 takes none */
export const VISITOR_FILES_BOUNDS: [number, number] = [0, 10000];
export const DEFAULT_VISITOR_FILES_MB = 200;

/** The MB of visitor files a day as a number within its bounds, or null */
export function visitorFilesValue(text: string): number | null {
	const t = text.trim();
	if (!/^\d+$/.test(t)) return null;
	const n = Number(t);
	return n >= VISITOR_FILES_BOUNDS[0] && n <= VISITOR_FILES_BOUNDS[1] ? n : null;
}

/** The bounds of the seconds before a widget offers a call, when it offers one; 0 offers none */
export const OFFER_CALL_BOUNDS: [number, number] = [30, 1800];

/** The seconds before a call is offered: 0 or a number within its bounds, else null */
export function offerCallValue(text: string): number | null {
	const t = text.trim();
	if (!/^\d+$/.test(t)) return null;
	const n = Number(t);
	return n === 0 || (n >= OFFER_CALL_BOUNDS[0] && n <= OFFER_CALL_BOUNDS[1]) ? n : null;
}

export interface WidgetForm {
	name: string;
	department_id: string;
	enabled: boolean;
	destination: Destination | null;
	call_enabled: boolean;
	call_destination: Destination | null;
	schedule_id: string;
	language: string;
	origins: string;
	look: Look;
	/** The language whose texts the sheet edits */
	texts_language: string;
	texts: Record<string, Texts>;
	prechat: Prechat;
	offline_form: boolean;
	offline_mail_to: string;
	ratings_enabled: boolean;
	transcript_enabled: boolean;
	challenge: Widget['challenge'];
	limits: Record<keyof Limits, string>;
	/** The MB of files the widget's visitors may upload a day, as typed */
	visitor_files: string;
	/** The seconds before the widget offers a call, as typed */
	offer_call: string;
}

export function formFromWidget(w: Widget | null, department: string, language: string): WidgetForm {
	const limits = w?.limits ?? DEFAULT_LIMITS;
	const texts: Record<string, Texts> = {};
	for (const [lang, x] of Object.entries(w?.texts ?? {})) texts[lang] = { ...x };
	return {
		name: w?.name ?? '',
		department_id: w?.department_id ?? department,
		enabled: w?.enabled ?? true,
		destination: w?.destination ?? null,
		call_enabled: w?.call_enabled ?? false,
		call_destination: w?.call_destination ?? null,
		schedule_id: w?.schedule_id ?? '',
		language: w?.language ?? '',
		origins: originsText(w?.allowed_origins ?? []),
		look: { ...(w?.look ?? DEFAULT_LOOK) },
		texts_language: w?.language || language,
		texts,
		prechat: { ...(w?.prechat ?? { name: 'optional', email: 'optional', phone: 'off' }) },
		offline_form: w?.offline_form ?? true,
		offline_mail_to: w?.offline_mail_to ?? '',
		ratings_enabled: w?.ratings_enabled ?? true,
		transcript_enabled: w?.transcript_enabled ?? true,
		challenge: w?.challenge ?? 'proof_of_work',
		limits: Object.fromEntries(LIMIT_KEYS.map((k) => [k, String(limits[k])])) as Record<keyof Limits, string>,
		visitor_files: String(w?.visitor_files_mb_per_day ?? DEFAULT_VISITOR_FILES_MB),
		offer_call: String(w?.offer_call_after_seconds ?? 0)
	};
}

/** A limit as a number within its bounds, or null */
export function limitValue(key: keyof Limits, text: string): number | null {
	const t = text.trim();
	if (!/^\d+$/.test(t)) return null;
	const n = Number(t);
	const [min, max] = LIMIT_BOUNDS[key];
	return n >= min && n <= max ? n : null;
}

/** The texts without the languages whose texts are all empty */
export function cleanTexts(texts: Record<string, Texts>): Record<string, Texts> {
	const out: Record<string, Texts> = {};
	for (const [lang, x] of Object.entries(texts)) {
		const clean = {
			title: x.title.trim(),
			greeting_online: x.greeting_online.trim(),
			greeting_offline: x.greeting_offline.trim(),
			privacy_notice: x.privacy_notice.trim()
		};
		if (Object.values(clean).some(Boolean)) out[lang] = clean;
	}
	return out;
}

/** What the form sets, as the API's members */
export function bodyOf(f: WidgetForm): WidgetFields & { name: string } {
	const limits = Object.fromEntries(LIMIT_KEYS.map((k) => [k, limitValue(k, f.limits[k]) ?? 0])) as Limits;
	return {
		name: f.name.trim(),
		department_id: f.department_id,
		enabled: f.enabled,
		destination: f.destination,
		call_enabled: f.call_enabled,
		call_destination: f.call_destination,
		schedule_id: f.schedule_id,
		language: f.language,
		allowed_origins: originsFromText(f.origins),
		look: { ...f.look, agent_name: f.look.agent_name.trim() },
		texts: cleanTexts(f.texts),
		prechat: f.prechat,
		offline_form: f.offline_form,
		offline_mail_to: f.offline_mail_to.trim(),
		ratings_enabled: f.ratings_enabled,
		transcript_enabled: f.transcript_enabled,
		challenge: f.challenge,
		limits,
		visitor_files_mb_per_day: visitorFilesValue(f.visitor_files) ?? 0,
		// The offer needs calls on: calls turned off take it with them.
		offer_call_after_seconds: f.call_enabled ? (offerCallValue(f.offer_call) ?? 0) : 0
	};
}

/** JSON with every object's members sorted, so the order a server writes them in doesn't count */
const sorted = (v: unknown): unknown =>
	Array.isArray(v)
		? v.map(sorted)
		: v && typeof v === 'object'
			? Object.fromEntries(
					Object.keys(v)
						.sort()
						.map((k) => [k, sorted((v as Record<string, unknown>)[k])])
				)
			: v;
const same = (a: unknown, b: unknown) => JSON.stringify(sorted(a)) === JSON.stringify(sorted(b));

/** The members of a change: only what differs from the widget */
export function changesOf(w: Widget, f: WidgetForm): WidgetFields {
	const body = bodyOf(f);
	const out: Record<string, unknown> = {};
	for (const [k, value] of Object.entries(body)) {
		if (!same(value, (w as Record<string, unknown>)[k])) out[k] = value;
	}
	return out as WidgetFields;
}

/** The fields of the pre-chat form, in their order */
export const PRECHAT_FIELDS = ['name', 'email', 'phone'] as const;

export const FIELD_STATE_KEY: Record<FieldState, string> = {
	off: 'live_chat.field_off',
	optional: 'live_chat.field_optional',
	required: 'live_chat.field_required'
};

export type VisitorState = 'active' | 'away' | 'ended' | 'offline';

/** Where a visitor stands: on the site now, gone without ending, ended, or a message of the offline form */
export function visitorState(v: Visitor): VisitorState {
	if (v.offline) return 'offline';
	if (v.ended_at) return 'ended';
	return v.active ? 'active' : 'away';
}

export const VISITOR_STATE_KEY: Record<VisitorState, string> = {
	active: 'live_chat.state_active',
	away: 'live_chat.state_away',
	ended: 'live_chat.state_ended',
	offline: 'live_chat.state_offline'
};

export const VISITOR_STATE_TONE: Record<VisitorState, 'good' | 'neutral' | 'waiting'> = {
	active: 'good',
	away: 'waiting',
	ended: 'neutral',
	offline: 'waiting'
};

/** The hours a block lasts, as the block dialog offers them */
export const BLOCK_HOURS = [1, 24, 168, 720] as const;

/** The words of each of BLOCK_HOURS */
export const BLOCK_HOURS_KEY: Record<(typeof BLOCK_HOURS)[number], string> = {
	1: 'live_chat.block_hour',
	24: 'live_chat.block_day',
	168: 'live_chat.block_week',
	720: 'live_chat.block_month'
};
