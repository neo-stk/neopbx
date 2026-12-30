/**
 * What the meetings page decides without a browser: names, the form's
 * values and the request it sends, the invitees people type.
 */

import type { Meeting, MeetingFields, Rights } from '#lib/api/meetings.ts';
import type { Figures } from './stats.ts';
import { wallClockInstant, wallClockText } from '#lib/i18n/format.ts';

type T = (key: string, vars?: Record<string, string | number>) => string;

/** A meeting's name: a personal room is named after its owner */
export function meetingTitle(m: Pick<Meeting, 'kind' | 'title' | 'organiser'>, t: T): string {
	if (m.kind === 'personal') return t('meetings.personal_title', { name: m.organiser?.name ?? '' });
	return m.title;
}

/** The language key of a meeting's kind */
export const KIND_KEY = {
	personal: 'meetings.kind_personal',
	scheduled: 'meetings.kind_scheduled',
	instant: 'meetings.kind_instant'
} as const;

/** The language key of a participant's role */
export const ROLE_KEY = {
	organiser: 'meetings.role_organiser',
	co_organiser: 'meetings.role_co_organiser',
	participant: 'meetings.role_participant'
} as const;

/** The form's values */
export interface FormValues {
	kind: 'scheduled' | 'instant';
	title: string;
	description: string;
	/** Wall clock "YYYY-MM-DDTHH:mm" in the browser's zone, as datetime-local gives it */
	starts: string;
	ends: string;
	passcode: string;
	lobby: boolean;
	waitForOrganiser: boolean;
	allowGuests: boolean;
	hideNames: boolean;
	webinar: boolean;
	rights: Rights;
	invitees: string;
}

/** The next full hour as datetime-local text in zone, and one hour after it */
export function nextHour(now: number, zone = ''): { starts: string; ends: string } {
	const starts = wallClockText(now + 3600_000, zone).slice(0, 14) + '00';
	const at = wallClockInstant(starts, zone) ?? now;
	return { starts, ends: wallClockText(at + 3600_000, zone) };
}

/** The form's values for a meeting, or for a new one */
export function formValues(m: Meeting | null, now: number, zone = ''): FormValues {
	const next = nextHour(now, zone);
	return {
		kind: m?.kind === 'scheduled' ? 'scheduled' : m ? 'instant' : 'scheduled',
		title: m && m.kind !== 'personal' ? m.title : '',
		description: m?.description ?? '',
		starts: m?.starts_at ? wallClockText(Date.parse(m.starts_at), zone).slice(0, 16) : next.starts,
		ends: m?.ends_at ? wallClockText(Date.parse(m.ends_at), zone).slice(0, 16) : next.ends,
		passcode: m?.passcode ?? '',
		lobby: m?.lobby ?? false,
		waitForOrganiser: m?.wait_for_organiser ?? false,
		allowGuests: m?.allow_guests ?? true,
		hideNames: m?.hide_names ?? false,
		webinar: m?.profile === 'webinar',
		rights: m?.rights ?? { audio: true, video: true, screen_share: true, chat: true },
		invitees: (m?.invitees ?? []).map(inviteeLine).join('\n')
	};
}

/** An invitee as parseInvitees reads it: a name with a separator in it stands in quotes */
function inviteeLine({ name, email }: { name?: string; email: string }): string {
	if (!name) return email;
	return `${/[,;"<>]/.test(name) ? `"${name.replace(/["\\]/g, '\\$&')}"` : name} <${email}>`;
}

/** One invitee per line, or separated by , or ; outside quotes: "Name <mail>" or the address alone */
export function parseInvitees(text: string): { email: string; name?: string }[] | null {
	const out: { email: string; name?: string }[] = [];
	for (const raw of text.match(/(?:"(?:\\.|[^"\\\n])*"|[^\n,;])+/g) ?? []) {
		const line = raw.trim();
		if (!line) continue;
		const m = /^(.*?)<([^<>\s]+@[^<>\s]+)>$/.exec(line);
		const email = (m?.[2] ?? line).trim().toLowerCase();
		if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return null;
		const written = (m?.[1] ?? '').trim();
		const quoted = /^"(.*)"$/.exec(written)?.[1];
		const name = quoted?.replace(/\\(.)/g, '$1') ?? written.replace(/^"|"$/g, '');
		out.push(name ? { email, name } : { email });
	}
	return out;
}

export interface FormProblems {
	title?: string;
	times?: string;
	passcode?: string;
	invitees?: string;
}

/** What is wrong with the values, as language keys */
export function checkForm(v: FormValues, personal: boolean): FormProblems {
	const p: FormProblems = {};
	if (!personal && !v.title.trim()) p.title = 'api_errors.meeting_title_missing';
	if (!personal && v.kind === 'scheduled') {
		const s = wallClockInstant(v.starts);
		const e = wallClockInstant(v.ends);
		if (s === null || e === null || e <= s) p.times = 'api_errors.meeting_times_invalid';
	}
	if (v.passcode && !/^\d{4,10}$/.test(v.passcode)) p.passcode = 'api_errors.meeting_passcode_invalid';
	if (parseInvitees(v.invitees) === null) p.invitees = 'api_errors.meeting_invitee_invalid';
	return p;
}

/** The request for the values: the whole meeting for a new one */
export function toFields(v: FormValues, personal: boolean, adding: boolean, zone = ''): MeetingFields {
	const f: MeetingFields = {
		description: v.description.trim(),
		profile: v.webinar ? 'webinar' : 'meeting',
		lobby: v.lobby,
		wait_for_organiser: v.waitForOrganiser,
		allow_guests: v.allowGuests,
		hide_names: v.hideNames,
		rights: v.rights,
		passcode: v.passcode,
		invitees: parseInvitees(v.invitees) ?? []
	};
	if (!personal) f.title = v.title.trim();
	if (adding) f.kind = v.kind;
	if (!personal && v.kind === 'scheduled') {
		f.starts_at = new Date(wallClockInstant(v.starts, zone) ?? 0).toISOString();
		f.ends_at = new Date(wallClockInstant(v.ends, zone) ?? 0).toISOString();
	}
	return f;
}

/** What the page says while the own camera is off for its blur */
export const BLUR_KEY = {
	starting: 'meet.blur_starting',
	failed: 'meet.blur_failed',
	slow: 'meet.blur_slow'
} as const;

/** The words and colours of a connection's rating */
export const RATING_KEY = {
	good: 'supervisor.quality_good',
	fair: 'supervisor.quality_fair',
	poor: 'supervisor.quality_poor'
} as const;
export const RATING_TONE = { good: 'good', fair: 'warning', poor: 'danger' } as const;

/** "1.7 Mbit/s, 0.4% lost, 1280 × 720" */
export function figureText(
	f: Figures,
	t: T,
	number: (v: number, o?: Intl.NumberFormatOptions) => string,
	percent: (v: number, o: { fraction: boolean; digits: number }) => string
): string {
	const rate =
		f.rate >= 1e6
			? t('meet.stats_mbit', { rate: number(f.rate / 1e6, { maximumFractionDigits: 1 }) })
			: t('meet.stats_kbit', { rate: number(Math.round(f.rate / 1000)) });
	const lost = t('meet.stats_lost', { share: percent(f.loss, { fraction: true, digits: 1 }) });
	const size = f.picture
		? [
				`${number(f.picture.width, { useGrouping: false })} × ${number(f.picture.height, { useGrouping: false })}`
			]
		: [];
	return [rate, lost, ...size].join(', ');
}
