/**
 * The five limits on what call flows send across calls (decision P99),
 * as the server keeps them (GET and PATCH /api/call-flows/settings), with
 * the defaults of a new server. Pure data and helpers, tested without a
 * DOM.
 */

export type LimitKey =
	| 'sms_per_flow_hour'
	| 'sms_per_recipient_day'
	| 'mails_per_flow_hour'
	| 'mails_per_recipient_day'
	| 'posts_per_flow_hour';

export interface Limit {
	key: LimitKey;
	label: string;
	default: number;
}

export const LIMITS: readonly Limit[] = [
	{ key: 'sms_per_flow_hour', label: 'settings.call_flow_limits.sms_per_flow_hour', default: 20 },
	{ key: 'sms_per_recipient_day', label: 'settings.call_flow_limits.sms_per_recipient_day', default: 3 },
	{ key: 'mails_per_flow_hour', label: 'settings.call_flow_limits.mails_per_flow_hour', default: 60 },
	{
		key: 'mails_per_recipient_day',
		label: 'settings.call_flow_limits.mails_per_recipient_day',
		default: 100
	},
	{ key: 'posts_per_flow_hour', label: 'settings.call_flow_limits.posts_per_flow_hour', default: 120 }
];

/** The largest limit the server takes */
export const MAX_LIMIT = 10000;

/** A limit as typed, or null when it is no whole number from 1 to MAX_LIMIT */
export function limitOf(text: string): number | null {
	const s = text.trim();
	if (!/^\d+$/.test(s)) return null;
	const n = Number(s);
	return n >= 1 && n <= MAX_LIMIT ? n : null;
}
