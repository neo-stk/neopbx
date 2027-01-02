/**
 * What the chat decides without a browser: how messages are kept in
 * order as answers and live events come in, the day breaks of a thread,
 * the text of a system line and a preview, who may still change a
 * message, and the keys of states. The pages and the state module only
 * wire these up; tests/unit/chat checks them.
 */

import type { ChatConversation, ChatMessage, ChatSystemLine } from '#lib/api/chat.ts';
import { phoneText } from '#lib/i18n/phone.ts';
import { joinParts } from '#lib/i18n/parts.ts';
import type { PersonLike } from '#lib/util/display.ts';
import { formatNumber } from '#lib/i18n/format.ts';

/** The language keys of system lines, by their code (chat.system.<code>). */
export const SYSTEM_KEY: Readonly<Record<string, string>> = {
	group_created: 'chat.system.group_created',
	group_renamed: 'chat.system.group_renamed',
	member_added: 'chat.system.member_added',
	member_removed: 'chat.system.member_removed',
	member_left: 'chat.system.member_left',
	member_role_owner: 'chat.system.member_role_owner',
	member_role_admin: 'chat.system.member_role_admin',
	member_role_member: 'chat.system.member_role_member',
	taken: 'chat.system.taken',
	transferred_to_person: 'chat.system.transferred_to_person',
	transferred_to_destination: 'chat.system.transferred_to_destination',
	closed: 'chat.system.closed',
	closed_idle: 'chat.system.closed_idle',
	reopened: 'chat.system.reopened',
	contact_opted_out: 'chat.system.contact_opted_out',
	contact_opted_in: 'chat.system.contact_opted_in',
	visitor_left: 'chat.system.visitor_left',
	visitor_ended: 'chat.system.visitor_ended',
	visitor_offline_message: 'chat.system.visitor_offline_message',
	visitor_missed: 'chat.system.visitor_missed'
};

/** The bounds of an SMS number's supervisor notice, in minutes; 0 is off. */
export const NOTICE_BOUNDS: [number, number] = [1, 1440];

/** The minutes of a supervisor notice as typed: 0 or a number within its bounds, else null */
export function noticeMinutesValue(text: string): number | null {
	const t = text.trim();
	if (!/^\d+$/.test(t)) return null;
	const n = Number(t);
	return n === 0 || (n >= NOTICE_BOUNDS[0] && n <= NOTICE_BOUNDS[1]) ? n : null;
}

const DELIVERY_KEY: Readonly<Record<string, string>> = {
	queued: 'chat.delivery.queued',
	sent: 'chat.delivery.sent',
	delivered: 'chat.delivery.delivered',
	failed: 'chat.delivery.failed'
};

/** The key of a message's delivery to a contact, '' for a message among colleagues. */
export function deliveryKey(m: Pick<ChatMessage, 'delivery' | 'delivery_error'>): string {
	// It may have gone out: who reads "Not delivered" would send it a second time
	if (m.delivery === 'failed' && m.delivery_error === 'outcome_unknown') return 'chat.delivery.unknown';
	return DELIVERY_KEY[m.delivery] ?? '';
}

/** The keys and tones of a conversation's state with a contact. */
export const STATE_KEY: Readonly<Record<string, string>> = {
	waiting: 'chat.state.waiting',
	active: 'chat.state.active',
	closed: 'chat.state.closed'
};
export const STATE_TONE: Readonly<Record<string, string>> = {
	waiting: 'waiting',
	active: 'good',
	closed: 'neutral'
};

/** The keys of the list's filters. */
export const SHOW_KEY: Readonly<Record<string, string>> = {
	'': 'chat.show.all',
	team: 'chat.show.team',
	external: 'chat.show.external',
	waiting: 'chat.show.waiting',
	mine: 'chat.show.mine',
	closed: 'chat.show.closed'
};

type T = (key: string, params?: Record<string, string | number>) => string;

/** The sentence of a system line in the reader's language. */
export function systemText(line: ChatSystemLine, t: T): string {
	const key = SYSTEM_KEY[line.code];
	return key ? t(key, line.vars) : line.code;
}

/** One line for a conversation in a list: the newest message's text. */
export function previewText(c: ChatConversation, t: T): string {
	const m = c.last_message;
	if (!m) return '';
	if (m.deleted) return t('chat.message_deleted');
	if (m.system) return systemText(m.system, t);
	const text = m.text || (m.files ? t('chat.files_count', { count: formatNumber(m.files) }) : '');
	if (c.kind === 'direct' || !m.author_name) return text;
	return t('chat.preview_by', { name: m.author_name, text });
}

/** Ids are digits as text; a higher id is newer. */
/**
 * Applies a `chat.online` event to a list of people or members (#524): the
 * person's first socket opened (online) or their last one closed. Any other
 * event, or one for nobody in the list, gives the list back unchanged.
 */
export function withOnline<T extends { id: string; online: boolean }>(list: T[], event: unknown): T[] {
	if (!event || typeof event !== 'object') return list;
	const e = event as { type?: unknown; chat?: { account_id?: unknown; online?: unknown } };
	if (
		e.type !== 'chat.online' ||
		typeof e.chat?.account_id !== 'string' ||
		typeof e.chat.online !== 'boolean'
	) {
		return list;
	}
	const id = e.chat.account_id;
	const online = e.chat.online;
	if (!list.some((p) => p.id === id && p.online !== online)) return list;
	return list.map((p) => (p.id === id ? { ...p, online } : p));
}

/** A phone number written as people write it: +49 30 ..., 0049 ..., 030 ... */
const PHONE_TEXT = /^(?:\+|00|0\d)[\d\s()./-]{5,}$/;

/**
 * Who a message's avatar shows (#1102): an account by its id, so its
 * picture loads; a contact by their name, or by the plain person glyph ('')
 * when the name is a phone number, never initials made from digits.
 */
export function authorAvatar(author: ChatMessage['author']): PersonLike | string {
	if (author.kind === 'account') return { id: author.id, display_name: author.name };
	return PHONE_TEXT.test(author.name.trim()) ? '' : author.name;
}

export function compareIds(a: string, b: string): number {
	if (a.length !== b.length) return a.length - b.length;
	return a < b ? -1 : a > b ? 1 : 0;
}

/**
 * Puts a message into a thread kept oldest first: a newer copy of a
 * message replaces it, a new one goes into its place by id, and a message
 * that answers the sender's own unsent one (same client_id) takes its
 * place.
 */
export function upsertMessage(list: readonly ChatMessage[], m: ChatMessage): ChatMessage[] {
	const out = list.filter(
		(x) => x.id !== m.id && !(m.client_id && x.id.startsWith('pending-') && x.client_id === m.client_id)
	);
	let i = out.length;
	if (!m.id.startsWith('pending-')) {
		// Pending messages stay last; a message the server knows goes before them, in id order
		const pending = (x: ChatMessage | undefined) => !!x && x.id.startsWith('pending-');
		while (pending(out[i - 1])) i--;
		for (let prev = out[i - 1]; prev && compareIds(prev.id, m.id) > 0; prev = out[i - 1]) i--;
	}
	out.splice(i, 0, m);
	return out;
}

/** Joins an older page in front of a thread, without duplicates. */
export function prependPage(list: readonly ChatMessage[], older: readonly ChatMessage[]): ChatMessage[] {
	let out = [...list];
	for (const m of older) out = upsertMessage(out, m);
	return out;
}

/** The newest message id of a thread that the server knows, '' for none. */
export function newestId(list: readonly ChatMessage[]): string {
	for (const m of [...list].reverse()) if (!m.id.startsWith('pending-')) return m.id;
	return '';
}

/** Whether a message is the reader's own and may still be changed. */
export function canEdit(m: ChatMessage, me: string, now: number): boolean {
	return (
		!m.deleted &&
		m.author.kind === 'account' &&
		m.author.id === me &&
		m.editable_until !== null &&
		Date.parse(m.editable_until) > now
	);
}

/** Whether the reader may delete a message: their own, or as a moderator. */
export function canDelete(m: ChatMessage, me: string, moderator: boolean): boolean {
	if (m.deleted || m.author.kind === 'system' || m.id.startsWith('pending-')) return false;
	if (moderator) return true;
	if (m.author.kind !== 'account' || m.author.id !== me) return false;
	// A text a channel took cannot be called back
	return m.direction === '' || m.delivery === 'queued';
}

/** Whether a message names the reader. */
export function mentionsMe(m: ChatMessage, me: string): boolean {
	return m.mentions.some((x) => x.account_id === me);
}

/** A day break goes before a message whose local day differs from the one before it. */
export function dayBreaks(list: readonly ChatMessage[], dayOf: (iso: string) => string): Set<string> {
	const out = new Set<string>();
	let last = '';
	for (const m of list) {
		const day = dayOf(m.created_at);
		if (day !== last) out.add(m.id);
		last = day;
	}
	return out;
}

/** Messages of the same author within five minutes join one group (no repeated name). */
export function startsGroup(prev: ChatMessage | undefined, m: ChatMessage): boolean {
	if (!prev || prev.system || m.system) return true;
	if (
		prev.author.kind !== m.author.kind ||
		prev.author.id !== m.author.id ||
		prev.author.name !== m.author.name
	)
		return true;
	return Date.parse(m.created_at) - Date.parse(prev.created_at) > 5 * 60_000;
}

/** Who types now, as a sentence; '' for nobody. Entries end after their time. */
export function typingText(
	typing: ReadonlyMap<string, { name: string; until: number }>,
	now: number,
	t: T
): string {
	const names = [...typing.values()].filter((x) => x.until > now).map((x) => x.name);
	if (names.length === 0) return '';
	if (names.length === 1) return t('chat.typing_one', { name: names[0] ?? '' });
	return t('chat.typing_many', { count: formatNumber(names.length) });
}

/** A conversation's title: a contact known only by their number has it written as a number */
export function conversationTitle(c: Pick<ChatConversation, 'kind' | 'title'>): string {
	return c.kind === 'external' && /^\+?\d{3,}$/.test(c.title) ? phoneText(c.title) : c.title;
}

/** A conversation's line under its title in the list and the thread. */
export function conversationSub(c: ChatConversation, t: T): string {
	switch (c.kind) {
		case 'group':
			return t('chat.members_count', { count: formatNumber(c.member_count) });
		case 'department':
			return t('chat.department_conversation');
		case 'external': {
			const where = c.channel_address ? t('chat.sms_via', { number: phoneText(c.channel_address) }) : '';
			if (c.state === 'waiting') {
				const offer = c.offered_to_me
					? t('chat.offered_to_you')
					: c.offered_to
						? t('chat.offered_to', { name: c.offered_to.name })
						: '';
				return joinParts([where, c.destination_name, offer]);
			}
			if (c.assignee) return joinParts([where, t('chat.taken_by', { name: c.assignee.name })]);
			return where;
		}
	}
	return '';
}

/** Sorts conversations the newest first, as the server does. */
export function sortConversations(list: readonly ChatConversation[]): ChatConversation[] {
	const at = (c: ChatConversation) => Date.parse(c.last_message_at ?? c.created_at) || 0;
	return [...list].sort((a, b) => at(b) - at(a) || compareIds(b.id, a.id));
}

/** Whether a file is a picture the thread shows inline. */
export function isPicture(mediaType: string): boolean {
	return /^image\/(png|jpeg|gif|webp)$/.test(mediaType);
}

/** The file types the file picker offers, from the server's list of extensions. */
export function acceptOf(extensions: readonly string[]): string {
	return extensions.join(',');
}
