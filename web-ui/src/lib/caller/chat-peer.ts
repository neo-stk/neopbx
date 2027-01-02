/**
 * Helpers for recent call and colleague actions: finding the chat account
 * behind a colleague's extension, checking whether an external number is
 * already in a phonebook, and prefilling the contact sheet from a call.
 */

import {
	listPeople,
	startConversation,
	type ChatConversation,
	type ChatPersonResult
} from '#lib/api/chat.ts';
import { listPhonebook, type NumberKind, type PhonebookEntry } from '#lib/api/phonebook.ts';
import { systemText } from '#lib/chat/logic.ts';
import { formatNumber, formatPhone } from '#lib/i18n/format.ts';

export interface ContactPrefill {
	first_name: string;
	last_name: string;
	company: string;
	email: string;
	numbers: Partial<Record<NumberKind, string>>;
}

/** Digits of a phone number without a leading 00 or 0 trunk prefix. */
function phoneDigits(s: string): string {
	return s.replace(/\D/g, '').replace(/^00/, '').replace(/^0/, '');
}

/** True when two phone numbers refer to the same subscriber number. */
export function samePhoneNumber(a: string, b: string): boolean {
	const da = phoneDigits(a);
	const db = phoneDigits(b);
	if (!da || !db) return false;
	return da === db || (da.length >= 6 && db.length >= 6 && (da.endsWith(db) || db.endsWith(da)));
}

/** Finds the reachable chat account behind an internal extension number. */
export async function findChatPeer(
	extensionNumber: string,
	signal?: AbortSignal
): Promise<ChatPersonResult | null> {
	const ext = extensionNumber.trim();
	if (!ext) return null;
	const page = await listPeople(ext, signal);
	return page.items.find((p) => p.extension === ext) ?? null;
}

/** Opens (or creates) a direct chat conversation with an account and returns its id. */
export async function openDirectChat(accountId: string): Promise<string> {
	const conv = await startConversation({ kind: 'direct', account_id: accountId });
	return conv.id;
}

const PHONE_TEXT = /^(?:\+|00|0\d)[\d\s()./-]{5,}$/;

/** Formats a string as a Quiet phone number when it looks like one, keeping names as-is. */
export function formatIfPhone(value: string): string {
	const s = value.trim();
	return PHONE_TEXT.test(s) ? formatPhone(s) : value;
}

/** Title of a chat conversation in the caller: resolves known phonebook names and formats numbers. */
export function callerChatTitle(
	c: Pick<ChatConversation, 'kind' | 'title' | 'contact'> & Partial<Pick<ChatConversation, 'channel'>>,
	nameOf?: (number: string) => string
): string {
	// A website visitor is the name they typed, else the widget's name.
	if (c.kind === 'external' && c.channel === 'web') return c.contact?.name || c.title;
	if (c.kind === 'external') {
		const addr = c.contact?.address ?? '';
		const known = c.contact?.name || (addr && nameOf ? nameOf(addr) : '');
		if (known) return known;
		return formatPhone(addr || c.title);
	}
	return formatIfPhone(c.title);
}

/**
 * One-line preview for a conversation in the caller's chat list: never repeats
 * an external customer's own number or name on the second line, and formats
 * phone-number author names when shown.
 */
export function callerChatPreview(
	c: ChatConversation,
	t: (key: string, params?: Record<string, string | number>) => string
): string {
	const m = c.last_message;
	if (!m) return '';
	if (m.deleted) return t('chat.message_deleted');
	if (m.system) return systemText(m.system, t);
	const text = m.text || (m.files ? t('chat.files_count', { count: formatNumber(m.files) }) : '');
	if (c.kind === 'direct' || !m.author_name) return text;
	if (c.kind === 'external') {
		const addr = c.contact?.address ?? '';
		const byCustomer =
			m.author_name === c.title ||
			m.author_name === c.contact?.name ||
			(addr !== '' && (m.author_name === addr || samePhoneNumber(m.author_name, addr)));
		if (byCustomer) return text;
	}
	return t('chat.preview_by', { name: formatIfPhone(m.author_name), text });
}

/** Reports whether the number is already stored in the personal or company phonebook. */
export async function isNumberInPhonebook(number: string, signal?: AbortSignal): Promise<boolean> {
	return (await phonebookEntryOf(number, signal)) !== null;
}

/** The entry of the person's or the company's phonebook that has a number, else null. */
export async function phonebookEntryOf(number: string, signal?: AbortSignal): Promise<PhonebookEntry | null> {
	const q = number.trim();
	if (!q) return null;
	const digits = phoneDigits(q);
	const search = digits.length >= 6 ? digits : q;
	const page = await listPhonebook({ search, limit: 20 }, signal);
	return page.items.find((e) => e.numbers.some((n) => samePhoneNumber(n.number, q))) ?? null;
}

/**
 * Prefills the add-contact sheet from a call's caller name and number.
 * Two plain words go into first and last name; a single word, a company
 * name with "&" or three or more words goes into company.
 */
export function prefillContact(name: string, number: string): ContactPrefill {
	// A caller nobody knows has the number for a name
	const named = name.trim();
	const unknown = named === number.trim() || (PHONE_TEXT.test(named) && samePhoneNumber(named, number));
	const clean = unknown ? '' : named;
	const parts = clean ? clean.split(/\s+/) : [];
	let first_name = '';
	let last_name = '';
	let company = '';
	if (parts.length === 2 && !clean.includes('&')) {
		first_name = parts[0] ?? '';
		last_name = parts[1] ?? '';
	} else if (clean) {
		company = clean;
	}
	return {
		first_name,
		last_name,
		company,
		email: '',
		numbers: number.trim() ? { work: number.trim() } : {}
	};
}
