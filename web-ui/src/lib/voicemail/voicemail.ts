/**
 * The logic of the voicemail pages without a DOM: how a caller and a box
 * are named, the words of deliveries and greetings, which box a page
 * shows, what a box's settings form sends, and the server's settings.
 */

import type { RecordingTranscripts } from '#lib/api/speech.ts';
import type { Box, Delivery, GreetingKind, Message, MyBox, Settings } from '#lib/api/voicemail.ts';
import { phoneText } from '#lib/i18n/phone.ts';

/** The language key of each delivery */
export const DELIVERY_KEY: Readonly<Record<Delivery, string>> = {
	none: 'voicemail.delivery_none',
	notify: 'voicemail.delivery_notify',
	attach: 'voicemail.delivery_attach',
	attach_delete: 'voicemail.delivery_attach_delete'
};

/** The name and the hint of each greeting */
export const GREETING_KEY: Readonly<Record<GreetingKind, string>> = {
	unavailable: 'voicemail.greeting_unavailable',
	busy: 'voicemail.greeting_busy',
	temporary: 'voicemail.greeting_temporary',
	name: 'voicemail.greeting_name'
};
export const GREETING_HINT_KEY: Readonly<Record<GreetingKind, string>> = {
	unavailable: 'voicemail.greeting_unavailable_hint',
	busy: 'voicemail.greeting_busy_hint',
	temporary: 'voicemail.greeting_temporary_hint',
	name: 'voicemail.greeting_name_hint'
};

/** "Lena Brandt, +49 30 23125017", the number alone, or null for a hidden one */
export function callerText(
	m: Pick<Message, 'caller_name' | 'caller_number'>
): { name: string; number: string } | null {
	if (!m.caller_name && !m.caller_number) return null;
	const number = phoneText(m.caller_number);
	return { name: m.caller_name || number, number: m.caller_name ? number : '' };
}

/** "201 Anna Weber": how lists and pickers name a box */
export function boxLabel(b: Pick<Box, 'number' | 'name'>): string {
	return `${b.number} ${b.name}`.trim();
}

/** The box a page opens: the one the address names when the person has it, else their own, else the first */
export function pickBox(boxes: readonly MyBox[], wanted: string | null): MyBox | null {
	if (wanted) {
		const b = boxes.find((x) => x.id === wanted);
		if (b) return b;
	}
	return boxes.find((b) => b.own) ?? boxes[0] ?? null;
}

/** Whether a PIN may be sent: digits only, minLength to 12 of them */
export function pinShapeOk(pin: string, minLength: number): boolean {
	return /^\d+$/.test(pin) && pin.length >= minLength && pin.length <= 12;
}

/** The fields of a box the settings form edits, as text and switches */
export interface BoxValues {
	[key: string]: unknown;
	enabled: boolean;
	take_unanswered: boolean;
	skip_pin_own_device: boolean;
	play_caller_id: boolean;
	play_received_at: boolean;
	language: string;
	temporary_greeting: boolean;
	delivery: Delivery;
	mail_address: string;
	name: string;
	number: string;
	max_messages: number;
	dial_out: boolean;
	transcripts: RecordingTranscripts;
}

/** Whether the temporary greeting plays now: once its time is over it is off, whatever the box says */
export function temporaryOn(b: Pick<Box, 'temporary_greeting' | 'temporary_until'>): boolean {
	return b.temporary_greeting && (!b.temporary_until || Date.parse(b.temporary_until) > Date.now());
}

export function boxValues(b: Box | null): BoxValues {
	return {
		enabled: b?.enabled ?? true,
		take_unanswered: b?.take_unanswered ?? true,
		skip_pin_own_device: b?.skip_pin_own_device ?? true,
		play_caller_id: b?.play_caller_id ?? true,
		play_received_at: b?.play_received_at ?? true,
		language: b?.language ?? '',
		temporary_greeting: !!b && temporaryOn(b),
		delivery: b?.delivery ?? 'notify',
		mail_address: b?.mail_address ?? '',
		name: b?.name ?? '',
		number: b?.number ?? '',
		max_messages: b?.max_messages ?? 0,
		dial_out: b?.dial_out ?? false,
		transcripts: b?.transcripts ?? 'server'
	};
}

/** The fields only voicemail.edit changes, and only on a shared box for name and number */
export const ADMIN_FIELDS = ['name', 'number', 'max_messages', 'dial_out'] as const;

/** What a save of the box form sends: the changed fields, the name and number only for a shared box */
export function boxChange(
	values: BoxValues,
	changed: readonly string[],
	kind: Box['kind']
): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	for (const f of changed) {
		if ((f === 'name' || f === 'number') && kind !== 'shared') continue;
		const v = values[f];
		out[f] = f === 'mail_address' || f === 'name' || f === 'number' ? String(v).trim() : v;
	}
	return out;
}

/** The server's settings as the form edits them: sizes in MiB, everything else as it is */
export interface ServerValues {
	[key: string]: unknown;
	max_message_seconds: number;
	min_message_seconds: number;
	silence_seconds: number;
	max_messages: number;
	pin_min_length: number;
	pin_max_failures: number;
	pin_lockout_seconds: number;
	retention_days: number;
	quota_mib: number;
	warn_percent: number;
	callback: boolean;
	callback_outside: boolean;
	attach_max_mib: number;
	default_delivery: Delivery;
	archive_target_id: string;
	archive_after_days: number;
	archive_keep: boolean;
}

const MiB = 1 << 20;

export function serverValues(s: Settings | null): ServerValues {
	return {
		max_message_seconds: s?.max_message_seconds ?? 180,
		min_message_seconds: s?.min_message_seconds ?? 2,
		silence_seconds: s?.silence_seconds ?? 5,
		max_messages: s?.max_messages ?? 100,
		pin_min_length: s?.pin_min_length ?? 4,
		pin_max_failures: s?.pin_max_failures ?? 5,
		pin_lockout_seconds: s?.pin_lockout_seconds ?? 900,
		retention_days: s?.retention_days ?? 0,
		quota_mib: Math.round((s?.quota_bytes ?? 0) / MiB),
		warn_percent: s?.warn_percent ?? 80,
		callback: s?.callback ?? false,
		callback_outside: s?.callback_outside ?? false,
		attach_max_mib: Math.round((s?.attach_max_bytes ?? 10 * MiB) / MiB),
		default_delivery: s?.default_delivery ?? 'notify',
		archive_target_id: s?.archive_target_id ?? '',
		archive_after_days: s?.archive_after_days ?? 0,
		archive_keep: s?.archive_keep ?? false
	};
}

/** A quota in whole MiB; only 0 becomes 0, which is no quota */
const quotaMiB = (n: number) => Math.round(n) || Math.sign(n);

/** What a save of the server's settings sends: the changed fields, sizes back in bytes */
export function serverChange(values: ServerValues, changed: readonly string[]): Partial<Settings> {
	const out: Record<string, unknown> = {};
	for (const f of changed) {
		if (f === 'quota_mib') out.quota_bytes = quotaMiB(Number(values.quota_mib)) * MiB;
		else if (f === 'attach_max_mib') out.attach_max_bytes = Number(values.attach_max_mib) * MiB;
		else out[f] = values[f];
	}
	return out as Partial<Settings>;
}

/** Why a value of the server's settings would be refused, as a language key; '' when it is fine */
export function serverProblem(values: ServerValues, field: string): string {
	const n = (f: string) => Number(values[f]);
	const within = (f: string, lo: number, hi: number) => Number.isInteger(n(f)) && n(f) >= lo && n(f) <= hi;
	switch (field) {
		case 'max_message_seconds':
			return within(field, 10, 3600) ? '' : 'api_errors.voicemail_max_length_invalid';
		case 'min_message_seconds':
			return within(field, 0, 30) && n(field) < n('max_message_seconds')
				? ''
				: 'api_errors.voicemail_min_length_invalid';
		case 'silence_seconds':
			return within(field, 0, 60) ? '' : 'api_errors.voicemail_silence_invalid';
		case 'max_messages':
			return within(field, 1, 10000) ? '' : 'api_errors.voicemail_max_messages_invalid';
		case 'pin_min_length':
		case 'pin_max_failures':
		case 'pin_lockout_seconds': {
			const ok =
				within('pin_min_length', 4, 12) &&
				within('pin_max_failures', 1, 20) &&
				within('pin_lockout_seconds', 60, 86400);
			return ok ? '' : 'api_errors.voicemail_pin_rules_invalid';
		}
		case 'retention_days':
			return within(field, 0, 3650) ? '' : 'api_errors.voicemail_retention_invalid';
		case 'quota_mib':
		case 'warn_percent':
			return n('quota_mib') >= 0 && within('warn_percent', 1, 100)
				? ''
				: 'api_errors.voicemail_quota_invalid';
		case 'attach_max_mib':
			return within(field, 0, 25) ? '' : 'api_errors.voicemail_attach_size_invalid';
		case 'archive_after_days':
			return within(field, 0, 3650) ? '' : 'api_errors.voicemail_archive_days_invalid';
	}
	return '';
}
