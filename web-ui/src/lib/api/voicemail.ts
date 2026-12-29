/**
 * Voicemail: /api/voicemail/my-boxes, /api/voicemail/boxes (and a box's
 * messages, greetings, PIN and lockout), /api/voicemail/messages,
 * /api/voicemail/settings and /api/voicemail/usage, and POST /api/calls to
 * call a caller back. Shapes as in openapi.json (VoicemailBox,
 * VoicemailMyBox, VoicemailMessage, VoicemailGreeting, VoicemailSettings,
 * VoicemailUsage and their pages). docs/voicemail.md describes the model.
 */

import * as v from 'valibot';
import { link } from '#lib/nav.ts';
import { Ok, api, request, wrapped } from './client.ts';
import { RECORDING_TRANSCRIPTS } from './speech.ts';
import { pageOf } from './users.ts';

export const DELIVERIES = ['none', 'notify', 'attach', 'attach_delete'] as const;
export type Delivery = (typeof DELIVERIES)[number];

export const GREETING_KINDS = ['unavailable', 'busy', 'temporary', 'name'] as const;
export type GreetingKind = (typeof GREETING_KINDS)[number];

const Destination = v.object({ kind: v.string(), id: v.string() });

const boxEntries = {
	id: v.string(),
	kind: v.picklist(['extension', 'shared']),
	department_id: v.string(),
	extension_id: v.nullable(v.string()),
	number: v.string(),
	name: v.string(),
	enabled: v.boolean(),
	take_unanswered: v.boolean(),
	pin_set: v.boolean(),
	locked_until: v.nullable(v.string()),
	skip_pin_own_device: v.boolean(),
	play_caller_id: v.boolean(),
	play_received_at: v.boolean(),
	language: v.string(),
	temporary_greeting: v.boolean(),
	temporary_until: v.nullable(v.string()),
	delivery: v.picklist(DELIVERIES),
	mail_address: v.string(),
	operator: Destination,
	max_messages: v.number(),
	dial_out: v.boolean(),
	transcripts: v.picklist(RECORDING_TRANSCRIPTS),
	members: v.array(v.string()),
	new_messages: v.number(),
	total_messages: v.number(),
	size_bytes: v.number(),
	greetings: v.array(v.picklist(GREETING_KINDS)),
	created_at: v.string(),
	updated_at: v.string()
};

export const Box = v.object({
	...boxEntries,
	/** Only from getBoxToDelete */
	messages_revision: v.optional(v.string())
});
export type Box = v.InferOutput<typeof Box>;
export const BoxPage = pageOf(Box);
export type BoxPage = v.InferOutput<typeof BoxPage>;

export const MyBox = v.object({ ...boxEntries, own: v.boolean() });
export type MyBox = v.InferOutput<typeof MyBox>;
export const MyBoxPage = pageOf(MyBox);

const ForwardTarget = v.pick(Box, ['id', 'kind', 'number', 'name']);
export type ForwardTarget = v.InferOutput<typeof ForwardTarget>;
const ForwardTargetPage = pageOf(ForwardTarget);

export const Message = v.object({
	id: v.string(),
	box_id: v.string(),
	call_id: v.string(),
	caller_number: v.string(),
	caller_name: v.string(),
	caller_extension_id: v.nullable(v.string()),
	received_at: v.string(),
	duration_ms: v.number(),
	size_bytes: v.number(),
	heard: v.boolean(),
	heard_at: v.nullable(v.string()),
	forwarded_from_box_id: v.nullable(v.string()),
	transcript: v.string(),
	transcript_status: v.picklist(['', 'pending', 'done', 'failed'])
});
export type Message = v.InferOutput<typeof Message>;
export const MessagePage = pageOf(Message);
export type MessagePage = v.InferOutput<typeof MessagePage>;

export const Greeting = v.object({
	box_id: v.string(),
	kind: v.picklist(GREETING_KINDS),
	source: v.picklist(['upload', 'microphone', 'phone']),
	duration_ms: v.number(),
	created_at: v.string()
});
export type Greeting = v.InferOutput<typeof Greeting>;
export const GreetingPage = pageOf(Greeting);

export const Settings = v.object({
	max_message_seconds: v.number(),
	min_message_seconds: v.number(),
	silence_seconds: v.number(),
	max_messages: v.number(),
	pin_min_length: v.number(),
	pin_max_failures: v.number(),
	pin_lockout_seconds: v.number(),
	retention_days: v.number(),
	quota_bytes: v.number(),
	warn_percent: v.number(),
	callback: v.boolean(),
	callback_outside: v.boolean(),
	attach_max_bytes: v.number(),
	default_delivery: v.picklist(DELIVERIES),
	archive_target_id: v.string(),
	archive_after_days: v.number(),
	archive_keep: v.boolean(),
	archive: v.object({
		last_run_at: v.nullable(v.string()),
		failed: v.boolean(),
		last_error: v.string(),
		waiting: v.number(),
		without_copy: v.number(),
		copies_not_removed: v.number(),
		removal_error: v.string()
	})
});
export type Settings = v.InferOutput<typeof Settings>;

export const Usage = v.object({
	size_bytes: v.number(),
	messages: v.number(),
	quota_bytes: v.number(),
	used_percent: v.number()
});
export type Usage = v.InferOutput<typeof Usage>;

const Purged = v.object({ messages: v.number(), boxes: v.number() });

const Recording = v.object({ call_id: v.string() });

const id = (s: string) => encodeURIComponent(s);

// Boxes.

export function listMyBoxes(signal?: AbortSignal): Promise<v.InferOutput<typeof MyBoxPage>> {
	return api(wrapped(MyBoxPage), '/api/voicemail/my-boxes', { query: { limit: 200, offset: 0 }, signal });
}

export async function listForwardTargets(
	sourceBoxId: string,
	signal?: AbortSignal
): Promise<ForwardTarget[]> {
	const targets: ForwardTarget[] = [];
	for (;;) {
		const page = await api(wrapped(ForwardTargetPage), '/api/voicemail/forward-targets', {
			query: { source_box_id: sourceBoxId, limit: 500, offset: targets.length },
			signal
		});
		targets.push(...page.items);
		if (!page.items.length || targets.length >= page.total) return targets;
	}
}

export interface BoxQuery {
	kind?: 'extension' | 'shared' | '';
	search?: string;
	limit: number;
	offset: number;
}

export function listBoxes(q: BoxQuery, signal?: AbortSignal): Promise<BoxPage> {
	const query: Record<string, string | number> = { limit: q.limit, offset: q.offset };
	if (q.kind) query.kind = q.kind;
	if (q.search) query.search = q.search;
	return api(wrapped(BoxPage), '/api/voicemail/boxes', { query, signal });
}

export function getBox(boxId: string, signal?: AbortSignal): Promise<Box> {
	return api(wrapped(Box), `/api/voicemail/boxes/${id(boxId)}`, { signal });
}

export interface SharedBoxFields {
	number: string;
	name: string;
	department_id?: string;
	delivery?: Delivery;
	members?: string[];
}

export function createSharedBox(body: SharedBoxFields): Promise<Box> {
	return api(wrapped(Box), '/api/voicemail/boxes', { method: 'POST', body });
}

export interface BoxFields {
	enabled?: boolean;
	take_unanswered?: boolean;
	skip_pin_own_device?: boolean;
	play_caller_id?: boolean;
	play_received_at?: boolean;
	language?: string;
	temporary_greeting?: boolean;
	temporary_until?: string | null;
	clear_temporary_until?: boolean;
	delivery?: Delivery;
	mail_address?: string;
	name?: string;
	number?: string;
	max_messages?: number;
	dial_out?: boolean;
	members?: string[];
}

/** With `version` (the copy's updated_at), a change on an older copy is refused with 412 changed_meanwhile */
export function updateBox(boxId: string, body: BoxFields, version?: string): Promise<Box> {
	return api(wrapped(Box), `/api/voicemail/boxes/${id(boxId)}`, {
		method: 'PATCH',
		body,
		...(version ? { headers: { 'If-Match': `"${version}"` } } : {})
	});
}

const BoxToDelete = v.object({ ...boxEntries, messages_revision: v.string() });
export type BoxToDelete = v.InferOutput<typeof BoxToDelete>;

/** A box as it is now, for the question before it is deleted: its messages are counted and named */
export function getBoxToDelete(boxId: string): Promise<BoxToDelete> {
	return api(wrapped(BoxToDelete), `/api/voicemail/boxes/${id(boxId)}`, {
		query: { messages_revision: 'true' }
	});
}

/** Deletes a box with the messages the person was asked about; with others it stays, 412 changed_meanwhile */
export function deleteBox(box: BoxToDelete): Promise<unknown> {
	return api(Ok, `/api/voicemail/boxes/${id(box.id)}`, {
		method: 'DELETE',
		headers: { 'If-Match': `"${box.messages_revision}"` }
	});
}

export function setPin(boxId: string, pin: string): Promise<Box> {
	return api(wrapped(Box), `/api/voicemail/boxes/${id(boxId)}/pin`, { method: 'PUT', body: { pin } });
}

export function unlockBox(boxId: string): Promise<Box> {
	return api(wrapped(Box), `/api/voicemail/boxes/${id(boxId)}/unlock`, { method: 'POST' });
}

// Messages.

export function listMessages(
	boxId: string,
	q: { heard?: 'new' | 'heard' | ''; limit: number; offset: number },
	signal?: AbortSignal
): Promise<MessagePage> {
	const query: Record<string, string | number> = { limit: q.limit, offset: q.offset };
	if (q.heard) query.heard = q.heard;
	return api(wrapped(MessagePage), `/api/voicemail/boxes/${id(boxId)}/messages`, { query, signal });
}

export function getMessage(messageId: string, signal?: AbortSignal): Promise<Message> {
	return api(wrapped(Message), `/api/voicemail/messages/${id(messageId)}`, { signal });
}

export function markMessage(messageId: string, heard: boolean): Promise<Message> {
	return api(wrapped(Message), `/api/voicemail/messages/${id(messageId)}`, {
		method: 'PATCH',
		body: { heard }
	});
}

export function deleteMessage(messageId: string): Promise<unknown> {
	return api(Ok, `/api/voicemail/messages/${id(messageId)}`, { method: 'DELETE' });
}

export function forwardMessage(messageId: string, boxId: string): Promise<Message> {
	return api(wrapped(Message), `/api/voicemail/messages/${id(messageId)}/forward`, {
		method: 'POST',
		body: { box_id: boxId }
	});
}

export function moveMessage(messageId: string, boxId: string): Promise<Message> {
	return api(wrapped(Message), `/api/voicemail/messages/${id(messageId)}/move`, {
		method: 'POST',
		body: { box_id: boxId }
	});
}

/** Where the player streams a message from (WAV, with ranges) */
export function messageAudioURL(messageId: string): string {
	return link(`/api/voicemail/messages/${id(messageId)}/audio`);
}

/** Deletes every message of every mailbox voicemail.edit reaches */
export function purgeMessages(): Promise<v.InferOutput<typeof Purged>> {
	return api(wrapped(Purged), '/api/voicemail/purge', { method: 'POST', body: { confirm: true } });
}

// Greetings.

export function listGreetings(boxId: string, signal?: AbortSignal): Promise<Greeting[]> {
	return api(wrapped(GreetingPage), `/api/voicemail/boxes/${id(boxId)}/greetings`, { signal }).then(
		(p) => p.items
	);
}

/** recorded: the file was recorded just now, with the microphone. */
export function uploadGreeting(
	boxId: string,
	kind: GreetingKind,
	file: File,
	recorded = false
): Promise<Greeting> {
	const form = new FormData();
	form.append('file', file);
	return api(wrapped(Greeting), `/api/voicemail/boxes/${id(boxId)}/greetings/${kind}`, {
		method: 'PUT',
		query: recorded ? { recorded } : undefined,
		body: form
	});
}

export function deleteGreeting(boxId: string, kind: GreetingKind): Promise<unknown> {
	return api(Ok, `/api/voicemail/boxes/${id(boxId)}/greetings/${kind}`, { method: 'DELETE' });
}

export function recordGreeting(boxId: string, kind: GreetingKind): Promise<{ call_id: string }> {
	return api(wrapped(Recording), `/api/voicemail/boxes/${id(boxId)}/greetings/${kind}/record`, {
		method: 'POST'
	});
}

export function greetingAudioURL(boxId: string, kind: GreetingKind): string {
	return link(`/api/voicemail/boxes/${id(boxId)}/greetings/${kind}/audio`);
}

// Settings.

export function getSettings(signal?: AbortSignal): Promise<Settings> {
	return api(wrapped(Settings), '/api/voicemail/settings', { signal });
}

export function saveSettings(body: Partial<Settings>): Promise<Settings> {
	return api(wrapped(Settings), '/api/voicemail/settings', { method: 'PATCH', body });
}

export function getUsage(signal?: AbortSignal): Promise<Usage> {
	return api(wrapped(Usage), '/api/voicemail/usage', { signal });
}

// Calling back: the person's own phone rings, then the number is dialled.

export function callBack(number: string): Promise<unknown> {
	return request('/api/calls', { method: 'POST', body: { number } });
}
