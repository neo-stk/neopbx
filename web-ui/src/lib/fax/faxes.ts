/**
 * The fax list's logic without state, shared by the web caller's Fax tab
 * and the console's fax page: who is on the other side of a fax, whether
 * it matches a search, where a live fax stands in plain words, and how
 * far its pages are.
 */

import type { Fax } from '#lib/api/fax.ts';
import { LANGUAGE_FORMATS, formatLocale, formatNumber, formatTime } from '#lib/i18n/format.ts';
import { has, i18n, t } from '#lib/i18n/i18n.svelte.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import { phoneText } from '#lib/i18n/phone.ts';
import { leftOf, paceOf, type Left, type Pace, type PaceMembers } from './pace.ts';

/**
 * Where a fax that goes out or comes in stands. The server reports the
 * status (queued, sending, receiving, sent, failed); the steps inside a
 * call (dialling, connected, which page at which speed) come from the
 * fax's live progress once the server sends it, and are drawn the same
 * way from either source.
 */
export interface FaxProgress {
	phase: 'waiting' | 'dialling' | 'connected' | 'pages' | 'retry' | 'done' | 'failed';
	/** The page being sent or received, 1 for the first */
	page: number;
	/** All pages; 0 while a received fax's count is not known */
	pages: number;
	rateBps: number;
	/** A retry: when, which try and how many */
	retryAt: string | null;
	attempt: number;
	attempts: number;
	/** The reason of a retry or a failure: a code of fax.error */
	reason: string;
	/** The pages that went over whole */
	pagesDone: number;
	/** How far the page is and how long it takes (pace.ts); null while no page goes over */
	pace: Pace | null;
}

/** The members of a fax.changed message that say how far a fax got (docs/fax.md, Progress) */
export interface FaxStageMembers extends PaceMembers {
	direction?: 'in' | 'out';
	stage?: string;
	pages?: number;
	rate_bps?: number;
	attempts?: number;
	max_attempts?: number;
	next_attempt_at?: string | null;
	error?: string;
}

/**
 * The live progress a fax.changed message carries, or null when the fax
 * is at rest (done, failed, cancelled, or no stage): then the fax's own
 * status, loaded again, says where it stands.
 */
export function progressOf(m: FaxStageMembers): FaxProgress | null {
	const base = {
		page: m.page ?? 0,
		pages: m.direction === 'in' ? 0 : (m.pages ?? 0),
		rateBps: m.rate_bps ?? 0,
		retryAt: null,
		attempt: (m.attempts ?? 0) + 1,
		attempts: m.max_attempts ?? 0,
		reason: m.error ?? '',
		pagesDone: m.pages_done ?? 0,
		pace: null
	};
	switch (m.stage) {
		case 'queued':
			return { ...base, phase: 'waiting' };
		case 'retry_wait':
			return { ...base, phase: 'retry', retryAt: m.next_attempt_at ?? null };
		case 'dialling':
			return { ...base, phase: 'dialling' };
		case 'connected':
			return { ...base, phase: 'connected' };
		case 'sending':
		case 'receiving':
			return { ...base, phase: 'pages', pace: paceOf(m) };
		default:
			return null;
	}
}

/** A received fax nobody opened */
export function isUnread(f: Fax): boolean {
	return f.direction === 'in' && f.status === 'received' && !f.read_at;
}

/** The fax is going out or coming in right now, or waits for its turn */
export function isLive(f: Fax, p?: FaxProgress): boolean {
	if (p) return p.phase !== 'done' && p.phase !== 'failed';
	return f.status === 'queued' || f.status === 'sending' || f.status === 'receiving';
}

/** The fax went wrong: it was not sent, or nothing arrived */
export function isFailed(f: Fax, p?: FaxProgress): boolean {
	return p ? p.phase === 'failed' : f.status === 'failed';
}

/** Who is on the other side: the name the fax carries, a known name of the number, or the number */
export function nameOf(f: Fax, known: (number: string) => string = () => ''): string {
	if (f.remote_name) return f.remote_name;
	const name = f.remote_number ? known(f.remote_number) : '';
	if (name) return name;
	return f.remote_number ? phoneText(f.remote_number) : t('fax.unknown_number');
}

/** The digits of a number in its national form, so 030 23125 993 and +49 30 23125993 are one */
export function numberKey(n: string): string {
	const d = n.replace(/[^\d+]/g, '');
	if (d.startsWith('+49')) return '0' + d.slice(3);
	if (d.startsWith('0049')) return '0' + d.slice(4);
	return d;
}

/** The search of the list: the name, the subject, the box, or three or more digits of the number */
export function matches(f: Fax, name: string, box: string, query: string): boolean {
	const q = query.trim().toLowerCase();
	if (!q) return true;
	if (name.toLowerCase().includes(q)) return true;
	if (f.subject.toLowerCase().includes(q) || box.toLowerCase().includes(q)) return true;
	const digits = q.replace(/[^\d]/g, '');
	if (digits.length < 3 || /[a-z]/.test(q)) return false;
	if (numberKey(f.remote_number).includes(numberKey(q))) return true;
	// Other countries: 0662 0123456 and 0043 662 0123456 are +436620123456 too
	const remote = f.remote_number.replace(/[^\d+]/g, '');
	if (digits.startsWith('00')) return remote.startsWith(`+${digits.slice(2)}`);
	return (
		digits.startsWith('0') &&
		!remote.startsWith('+49') &&
		new RegExp(`^\\+\\d{1,3}${digits.slice(1)}`).test(remote)
	);
}

/**
 * The speed in the page's language: "14.4" on an English page, "14,4" on a
 * German one, also in a browser set to another region. The Formats
 * setting's region counts when its language is the page's.
 */
export function kbit(bps: number): string {
	const formats = formatLocale();
	const lang = i18n.lang || 'en';
	const base = (tag: string) => tag.split('-')[0]?.toLowerCase() ?? '';
	const locale =
		base(formats) === base(lang) ? formats : (LANGUAGE_FORMATS[lang] ?? LANGUAGE_FORMATS[base(lang)] ?? lang);
	return formatNumber(bps / 1000, { maximumFractionDigits: 1, locale });
}

/** The time left in words: "about 3 minutes left" */
export function leftText(left: Left | null): string {
	switch (left?.words) {
		case 'seconds':
			return t('caller.fax.progress.left_seconds');
		case 'under_minute':
			return t('caller.fax.progress.left_under_minute');
		case 'minute':
			return t('caller.fax.progress.left_minute');
		case 'minutes':
			return t('caller.fax.progress.left_minutes', { count: formatNumber(left.count) });
		default:
			return '';
	}
}

/** How long a running fax still takes at now, in rough words; '' while nobody can say */
export function timeLeft(p: FaxProgress | undefined, now: number): string {
	return p?.pace ? leftText(leftOf(p.pace, now)) : '';
}

/** The line of a list: where the fax stands, with the time left in place of the speed once it is known */
export function rowText(f: Fax, p: FaxProgress | undefined, now: number): string {
	const left = timeLeft(p, now);
	if (!p || !left || !p.pages) return stateText(f, p);
	return joinParts([t('caller.fax.progress.sending_page', { page: p.page, pages: p.pages }), left]);
}

/** The one line that says where a fax stands, in plain words; empty for a fax that is simply there */
export function stateText(f: Fax, p?: FaxProgress): string {
	if (p) {
		switch (p.phase) {
			case 'waiting':
				return t('caller.fax.progress.waiting');
			case 'dialling':
				return t('caller.fax.progress.dialling');
			case 'connected':
				return t('caller.fax.progress.connected');
			case 'pages':
				return p.pages
					? t(f.direction === 'in' ? 'caller.fax.progress.receiving_of' : 'caller.fax.progress.sending_of', {
							page: p.page,
							pages: p.pages,
							speed: kbit(p.rateBps)
						})
					: t('caller.fax.progress.receiving', { page: p.page, speed: kbit(p.rateBps) });
			case 'retry':
				return retryText(p.reason, p.retryAt, p.attempt, p.attempts);
			case 'done':
				return '';
			case 'failed':
				return failedText(f, p.reason);
		}
	}
	switch (f.status) {
		case 'queued':
			if (f.attempts > 0 && f.next_attempt_at)
				return retryText(f.error, f.next_attempt_at, f.attempts + 1, f.max_attempts);
			return t('caller.fax.progress.waiting');
		case 'sending':
			return t('fax.status_sending');
		case 'receiving':
			return t('fax.status_receiving');
		case 'failed':
			return failedText(f, f.error);
		case 'cancelled':
			return t('fax.status_cancelled');
		default:
			return f.error === 'incomplete' ? t('fax.error.incomplete') : '';
	}
}

/**
 * The sentence for a reason a fax failed or waits for a retry: main's
 * fax.error texts, the API's words for a refused number (docs/fax.md,
 * Reasons), else that the fax failed. line_dropped names the page it
 * broke at.
 */
export function reasonText(code: string, pagesDone = 0): string {
	if (code && has(`fax.error.${code}`)) return t(`fax.error.${code}`, { page: pagesDone + 1 });
	if (code && has(`api_errors.fax_${code}`)) return t(`api_errors.fax_${code}`);
	return t('fax.error.failed');
}

/** Reasons a new try cannot change: the number, the sender or the document is the problem */
const FINAL_REASONS = new Set([
	'number_not_allowed',
	'number_unreachable',
	'recipient_emergency',
	'recipient_internal',
	'recipient_invalid',
	'no_extension',
	'sender_left',
	'not_a_fax',
	'document_error',
	'no_route',
	'barred',
	'blocked',
	'refused',
	'unknown_number'
]);

/** A failed fax that a new try can get through */
export function retryable(code: string): boolean {
	return !FINAL_REASONS.has(code);
}

/** Codes whose reason in a word or two another code's says */
const SHORT_REASON: Readonly<Record<string, string>> = {
	negotiation_failed: 'fax_failed',
	transmission_failed: 'fax_failed',
	line_dropped: 'hung_up'
};

/** "Busy, trying again at 14:05 (2 of 3)": short enough that a list shows the time */
function retryText(code: string, at: string | null, attempt: number, attempts: number): string {
	const short = `caller.fax.reason.${SHORT_REASON[code] ?? code}`;
	return t('caller.fax.progress.retry', {
		reason: t(code && has(short) ? short : 'caller.fax.reason.failed'),
		time: at ? formatTime(at) : '',
		attempt,
		attempts: Math.max(attempt, attempts)
	});
}

function failedText(f: Fax, code: string): string {
	return t(f.direction === 'in' ? 'caller.fax.progress.not_received' : 'caller.fax.progress.failed', {
		reason: reasonText(code, f.pages_done ?? 0)
	});
}

/**
 * What the bar of a live fax shows before its pages go over, 0 to 1; null
 * when there is no bar: a fax that waits or rests. While pages go over
 * FaxMeter draws the pace.
 */
export function startShare(f: Fax, p?: FaxProgress): number | null {
	if (!p || !isLive(f, p)) return null;
	if (p.phase === 'pages' || p.phase === 'dialling') return 0;
	return p.phase === 'connected' ? 0.02 : null;
}

/** The words of a print's states, named literally for the language check */
const PRINT_KEY = {
	waiting: 'fax.print.state.waiting',
	sending: 'fax.print.state.printing',
	printing: 'fax.print.state.printing',
	printed: 'fax.print.state.printed',
	failed: 'fax.print.state.failed',
	unsure: 'fax.print.state.unsure',
	cancelled: 'fax.print.state.cancelled'
} as const;

/** Where the paper of a fax is, in words; '' for a fax that was never to be printed */
export function printText(f: Fax): string {
	if (!f.print) return '';
	return [t(PRINT_KEY[f.print.state], { printer: f.print.printer_name }), f.print.reason_text]
		.filter(Boolean)
		.join(' ');
}
