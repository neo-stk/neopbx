/**
 * The chat: team conversations, conversations with people outside the
 * company through SMS, quick replies, contacts, SMS numbers and the chat's
 * settings. Shapes as in openapi.json (ChatConversation, ChatMessage,
 * ChatMember, ChatQuickReply, ChatContact, ChatSettings, ChatSMSSettings,
 * ChatSMSNumber, ...); docs/chat.md describes them.
 *
 *   GET    /api/chat/conversations                 list
 *   POST   /api/chat/conversations                 start (direct, group, SMS)
 *   GET    /api/chat/conversations/{id}            one
 *   PATCH  /api/chat/conversations/{id}            rename, mute
 *   DELETE /api/chat/conversations/{id}            delete
 *   GET    /api/chat/conversations/{id}/members    members
 *   POST   /api/chat/conversations/{id}/members    add a member
 *   PATCH  /api/chat/conversations/{id}/members/{account_id}  role
 *   DELETE /api/chat/conversations/{id}/members/{account_id}  remove, leave
 *   GET    /api/chat/conversations/{id}/messages   a page of messages
 *   POST   /api/chat/conversations/{id}/messages   send
 *   POST   /api/chat/conversations/{id}/read       read mark
 *   POST   /api/chat/conversations/{id}/typing     typing
 *   POST   /api/chat/conversations/{id}/take|decline|transfer|close|reopen
 *   GET    /api/chat/conversations/{id}/export     a file
 *   PATCH  /api/chat/messages/{id}                 edit
 *   DELETE /api/chat/messages/{id}                 delete
 *   POST   /api/chat/files                         upload
 *   GET    /api/chat/search, /api/chat/people, /api/chat/unread
 *   GET    /api/chat/preferences, PATCH            own settings
 *   GET    /api/chat/quick-replies, POST, PATCH, DELETE
 *   GET    /api/chat/contacts, PATCH /api/chat/contacts/{id}
 *   GET    /api/chat/settings, PATCH
 *   GET    /api/chat/sms, PATCH
 *   GET    /api/chat/sms/numbers, POST, PATCH, DELETE
 */

import * as v from 'valibot';
import { link } from '#lib/nav.ts';
import { api, Ok, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

export const CONVERSATION_KINDS = ['direct', 'group', 'department', 'external'] as const;
export type ConversationKind = (typeof CONVERSATION_KINDS)[number];
export const CONVERSATION_STATES = ['open', 'waiting', 'active', 'closed'] as const;
export type ConversationState = (typeof CONVERSATION_STATES)[number];
export const SHOWS = ['', 'team', 'external', 'waiting', 'mine', 'closed'] as const;
export type Show = (typeof SHOWS)[number];

const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const ChatParty = v.object({
	kind: v.picklist(['account', 'contact', 'system']),
	id: v.string(),
	name: v.string()
});

export const ChatSystemLine = v.object({ code: v.string(), vars: v.record(v.string(), v.string()) });
export type ChatSystemLine = v.InferOutput<typeof ChatSystemLine>;

export const ChatFile = v.object({
	id: v.string(),
	name: v.string(),
	media_type: v.string(),
	size_bytes: v.number(),
	width: v.nullable(v.number()),
	height: v.nullable(v.number()),
	url: v.string()
});
export type ChatFile = v.InferOutput<typeof ChatFile>;

export const ChatMessage = v.object({
	id: v.string(),
	conversation_id: v.string(),
	author: ChatParty,
	body: v.string(),
	reply_to: v.nullable(
		v.object({ id: v.string(), author_name: v.string(), preview: v.string(), deleted: v.boolean() })
	),
	attachments: v.array(ChatFile),
	mentions: v.array(v.object({ account_id: v.string(), username: v.string() })),
	system: v.nullable(ChatSystemLine),
	client_id: v.string(),
	direction: v.picklist(['', 'in', 'out']),
	delivery: v.picklist(['', 'queued', 'sent', 'delivered', 'failed']),
	delivery_error: v.string(),
	created_at: v.string(),
	edited_at: v.nullable(v.string()),
	deleted: v.boolean(),
	editable_until: v.nullable(v.string())
});
export type ChatMessage = v.InferOutput<typeof ChatMessage>;

export const ChatMessagePage = v.object({
	items: v.array(ChatMessage),
	total: v.number(),
	limit: v.number(),
	offset: v.number(),
	has_more: v.boolean()
});
export type ChatMessagePage = v.InferOutput<typeof ChatMessagePage>;

export const ChatPerson = v.object({
	id: v.string(),
	username: v.string(),
	name: v.string(),
	extension: v.optional(v.string()),
	extension_id: v.optional(v.string())
});
export type ChatPerson = v.InferOutput<typeof ChatPerson>;

export const ChatContact = v.object({
	id: v.string(),
	department_id: v.string(),
	channel: v.string(),
	address: v.string(),
	name: v.string(),
	opted_out: v.boolean(),
	opted_out_at: v.nullable(v.string()),
	created_at: v.string(),
	updated_at: v.string()
});
export type ChatContact = v.InferOutput<typeof ChatContact>;
export const ChatContactPage = pageOf(ChatContact);

export const ChatAbilities = v.object({
	write: v.boolean(),
	manage: v.boolean(),
	take: v.boolean(),
	/** Hand a chat the queue offers you on to the next agent */
	decline: v.boolean(),
	transfer: v.boolean(),
	close: v.boolean(),
	reopen: v.boolean(),
	delete: v.boolean(),
	leave: v.boolean()
});
export type ChatAbilities = v.InferOutput<typeof ChatAbilities>;

const conversationEntries = {
	id: v.string(),
	kind: v.picklist(CONVERSATION_KINDS),
	title: v.string(),
	department_id: v.nullable(v.string()),
	state: v.picklist(CONVERSATION_STATES),
	channel: v.string(),
	channel_address: v.string(),
	contact: v.nullable(ChatContact),
	peer: v.nullable(ChatPerson),
	assignee: v.nullable(ChatPerson),
	/** The agent a queue offers the waiting chat to now: supervisors and that agent see it */
	offered_to: v.nullable(ChatPerson),
	/** The queue offers the waiting chat to you: take it or decline it */
	offered_to_me: v.boolean(),
	destination: v.nullable(Destination),
	destination_name: v.string(),
	member_count: v.number(),
	role: v.picklist(['', 'owner', 'admin', 'member']),
	muted: v.boolean(),
	last_message: v.nullable(
		v.object({
			id: v.string(),
			author_name: v.string(),
			text: v.string(),
			system: v.nullable(ChatSystemLine),
			files: v.number(),
			deleted: v.boolean(),
			created_at: v.string()
		})
	),
	last_message_at: v.nullable(v.string()),
	unread_count: v.number(),
	last_read_id: v.string(),
	closed_at: v.nullable(v.string()),
	can: ChatAbilities,
	created_at: v.string(),
	updated_at: v.string()
};
export const ChatConversation = v.object(conversationEntries);
export type ChatConversation = v.InferOutput<typeof ChatConversation>;
export const ChatConversationPage = v.object({
	...pageOf(ChatConversation).entries,
	/** How many missed live chats of addresses blocked now fit the filter, in the list or not (#1069) */
	blocked_missed: v.optional(v.number())
});
export type ChatConversationPage = v.InferOutput<typeof ChatConversationPage>;
export const ChatConversationClosed = v.object({ ...conversationEntries, transcript_queued: v.boolean() });

export const ChatMember = v.object({
	id: v.string(),
	username: v.string(),
	name: v.string(),
	extension: v.optional(v.string()),
	extension_id: v.optional(v.string()),
	role: v.picklist(['owner', 'admin', 'member']),
	online: v.boolean(),
	last_read_id: v.string(),
	joined_at: v.nullable(v.string())
});
export type ChatMember = v.InferOutput<typeof ChatMember>;
export const ChatMemberPage = pageOf(ChatMember);

export const ChatPersonResult = v.object({
	id: v.string(),
	username: v.string(),
	name: v.string(),
	online: v.boolean(),
	extension: v.string(),
	extension_id: v.optional(v.string()),
	departments: v.string()
});
export type ChatPersonResult = v.InferOutput<typeof ChatPersonResult>;
export const ChatPersonResultPage = pageOf(ChatPersonResult);

export const ChatSearchResult = v.object({
	message: ChatMessage,
	conversation_title: v.string(),
	conversation_kind: v.picklist(CONVERSATION_KINDS)
});
export type ChatSearchResult = v.InferOutput<typeof ChatSearchResult>;
export const ChatSearchResultPage = pageOf(ChatSearchResult);

export const ChatUnread = v.object({ conversations: v.number(), messages: v.number(), waiting: v.number() });
export type ChatUnread = v.InferOutput<typeof ChatUnread>;

export const ChatPreferences = v.object({
	digest_mail: v.boolean(),
	digest_minutes: v.number(),
	file_types: v.array(v.string()),
	max_file_bytes: v.number(),
	team_chats_archived: v.boolean()
});
export type ChatPreferences = v.InferOutput<typeof ChatPreferences>;

export const ChatQuickReply = v.object({
	id: v.string(),
	department_id: v.nullable(v.string()),
	category: v.string(),
	language: v.string(),
	title: v.string(),
	body: v.string(),
	can_edit: v.boolean(),
	created_at: v.string(),
	updated_at: v.string()
});
export type ChatQuickReply = v.InferOutput<typeof ChatQuickReply>;
export const ChatQuickReplyPage = pageOf(ChatQuickReply);

export const ChatSettings = v.object({
	retention_days: v.number(),
	close_after_days: v.number(),
	edit_minutes: v.number(),
	max_file_bytes: v.number(),
	digest_minutes: v.number(),
	clamd_address: v.string(),
	visitor_retention_days: v.number(),
	archive_target_id: v.string(),
	archive_team_chats: v.boolean(),
	can_edit: v.boolean(),
	file_types: v.array(v.string()),
	can_edit_archive: v.boolean(),
	archive_targets: v.array(v.object({ id: v.string(), name: v.string() })),
	archive: v.object({
		archived_through: v.string(),
		last_run_at: v.nullable(v.string()),
		last_error: v.string(),
		failed: v.boolean(),
		second_name: v.string(),
		encrypted: v.boolean(),
		stays_encrypted: v.boolean(),
		not_archived_days: v.number()
	})
});
export type ChatSettings = v.InferOutput<typeof ChatSettings>;

export const ChatSMSSettings = v.object({
	provider: v.string(),
	api_key_set: v.boolean(),
	signing_key_set: v.boolean(),
	webhook_path: v.string(),
	providers: v.array(v.string()),
	webhook_url: v.string(),
	can_edit: v.boolean()
});
export type ChatSMSSettings = v.InferOutput<typeof ChatSMSSettings>;

export const ChatSMSNumber = v.object({
	id: v.string(),
	did_id: v.string(),
	number: v.string(),
	did_name: v.string(),
	department_id: v.string(),
	destination: v.nullable(Destination),
	destination_name: v.string(),
	enabled: v.boolean(),
	/** Minutes a conversation waits with nobody taking or answering it before its supervisors get a mail; 0 sends none */
	supervisor_notice_minutes: v.number(),
	/** The office hours the number follows; '' for none, always open */
	schedule_id: v.string(),
	/** Where a conversation that starts outside the office hours waits; null for the destination */
	closed_destination: v.nullable(Destination),
	/** The auto reply a person who writes outside the office hours gets once per closed stretch; '' sends none */
	closed_reply: v.string(),
	created_at: v.string(),
	updated_at: v.string()
});
export type ChatSMSNumber = v.InferOutput<typeof ChatSMSNumber>;
export const ChatSMSNumberPage = pageOf(ChatSMSNumber);

const enc = encodeURIComponent;
const conv = (id: string) => `/api/chat/conversations/${enc(id)}`;

export interface ConversationQuery {
	show?: Show;
	search?: string;
	/** With show closed: leave the missed live chats of blocked addresses out, or list only them */
	blocked?: 'hidden' | 'only';
	limit?: number;
	offset?: number;
}

export function listConversations(
	query: ConversationQuery,
	signal?: AbortSignal
): Promise<ChatConversationPage> {
	return api(wrapped(ChatConversationPage), '/api/chat/conversations', { query: { ...query }, signal });
}

export function getConversation(id: string, signal?: AbortSignal): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id), { signal });
}

export type StartInput =
	| { kind: 'direct'; account_id: string }
	| { kind: 'group'; title: string; account_ids: string[] }
	| { kind: 'external'; channel: 'sms'; number_id: string; to: string; body?: string };

export function startConversation(input: StartInput): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), '/api/chat/conversations', { method: 'POST', body: input });
}

export function updateConversation(
	id: string,
	input: { title?: string; muted?: boolean }
): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id), { method: 'PATCH', body: input });
}

export async function deleteConversation(id: string): Promise<void> {
	await api(Ok, conv(id), { method: 'DELETE' });
}

export async function listMembers(id: string, signal?: AbortSignal): Promise<ChatMember[]> {
	return (await api(wrapped(ChatMemberPage), conv(id) + '/members', { signal })).items;
}

export async function addMember(id: string, accountId: string): Promise<ChatMember[]> {
	return (
		await api(wrapped(ChatMemberPage), conv(id) + '/members', {
			method: 'POST',
			body: { account_id: accountId }
		})
	).items;
}

export async function setMemberRole(
	id: string,
	accountId: string,
	role: ChatMember['role']
): Promise<ChatMember[]> {
	return (
		await api(wrapped(ChatMemberPage), conv(id) + '/members/' + enc(accountId), {
			method: 'PATCH',
			body: { role }
		})
	).items;
}

export async function removeMember(id: string, accountId: string): Promise<void> {
	await api(Ok, conv(id) + '/members/' + enc(accountId), { method: 'DELETE' });
}

export function listMessages(
	id: string,
	query: { limit?: number; offset?: number; after_id?: string },
	signal?: AbortSignal
): Promise<ChatMessagePage> {
	return api(wrapped(ChatMessagePage), conv(id) + '/messages', { query: { ...query }, signal });
}

export interface SendInput {
	body: string;
	reply_to_id?: string;
	file_ids?: string[];
	client_id?: string;
}

export function sendMessage(id: string, input: SendInput): Promise<ChatMessage> {
	return api(wrapped(ChatMessage), conv(id) + '/messages', { method: 'POST', body: input });
}

export function editMessage(id: string, body: string): Promise<ChatMessage> {
	return api(wrapped(ChatMessage), `/api/chat/messages/${enc(id)}`, { method: 'PATCH', body: { body } });
}

export function deleteMessage(id: string): Promise<ChatMessage> {
	return api(wrapped(ChatMessage), `/api/chat/messages/${enc(id)}`, { method: 'DELETE' });
}

export async function markRead(id: string, lastReadId?: string): Promise<string> {
	const out = await api(wrapped(v.object({ last_read_id: v.string() })), conv(id) + '/read', {
		method: 'POST',
		body: lastReadId ? { last_read_id: lastReadId } : {},
		activity: false
	});
	return out.last_read_id;
}

export async function sendTyping(id: string): Promise<void> {
	await api(Ok, conv(id) + '/typing', { method: 'POST', activity: false });
}

export function takeConversation(id: string): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id) + '/take', { method: 'POST' });
}

export function declineConversation(id: string): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id) + '/decline', { method: 'POST' });
}

export function transferConversation(
	id: string,
	to: { account_id: string } | { destination: Destination }
): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id) + '/transfer', { method: 'POST', body: to });
}

export function closeConversation(id: string, transcriptTo?: string) {
	return api(wrapped(ChatConversationClosed), conv(id) + '/close', {
		method: 'POST',
		body: transcriptTo ? { transcript_to: transcriptTo } : {}
	});
}

export function reopenConversation(id: string): Promise<ChatConversation> {
	return api(wrapped(ChatConversation), conv(id) + '/reopen', { method: 'POST' });
}

/** The address of a conversation's export, for a download link */
export function exportAddress(id: string, format: 'text' | 'json'): string {
	return link(`${conv(id)}/export?format=${format}`);
}

/** The address of a file, for an image or a download link */
export function fileAddress(file: ChatFile): string {
	return link(file.url);
}

export function uploadFile(file: File): Promise<ChatFile> {
	const body = new FormData();
	body.append('file', file);
	return api(wrapped(ChatFile), '/api/chat/files', { method: 'POST', body });
}

export function searchMessages(q: string, signal?: AbortSignal) {
	return api(wrapped(ChatSearchResultPage), '/api/chat/search', { query: { q, limit: 20 }, signal });
}

export function listPeople(search: string, signal?: AbortSignal) {
	return api(wrapped(ChatPersonResultPage), '/api/chat/people', { query: { search, limit: 50 }, signal });
}

export function getUnread(signal?: AbortSignal): Promise<ChatUnread> {
	return api(wrapped(ChatUnread), '/api/chat/unread', { signal });
}

export function getPreferences(signal?: AbortSignal): Promise<ChatPreferences> {
	return api(wrapped(ChatPreferences), '/api/chat/preferences', { signal });
}

export function setPreferences(input: { digest_mail: boolean }): Promise<ChatPreferences> {
	return api(wrapped(ChatPreferences), '/api/chat/preferences', { method: 'PATCH', body: input });
}

export function listQuickReplies(query: { search?: string; language?: string } = {}, signal?: AbortSignal) {
	return api(wrapped(ChatQuickReplyPage), '/api/chat/quick-replies', {
		query: { ...query, limit: 500 },
		signal
	});
}

export interface QuickReplyInput {
	department_id?: string;
	category: string;
	language: string;
	title: string;
	body: string;
}

export function createQuickReply(input: QuickReplyInput): Promise<ChatQuickReply> {
	return api(wrapped(ChatQuickReply), '/api/chat/quick-replies', { method: 'POST', body: input });
}

export function updateQuickReply(id: string, input: Partial<QuickReplyInput>): Promise<ChatQuickReply> {
	return api(wrapped(ChatQuickReply), `/api/chat/quick-replies/${enc(id)}`, { method: 'PATCH', body: input });
}

export async function deleteQuickReply(id: string): Promise<void> {
	await api(Ok, `/api/chat/quick-replies/${enc(id)}`, { method: 'DELETE' });
}

export function listContacts(
	query: { search?: string; opted_out?: boolean; limit?: number; offset?: number },
	signal?: AbortSignal
) {
	return api(wrapped(ChatContactPage), '/api/chat/contacts', { query: { ...query }, signal });
}

export function updateContact(
	id: string,
	input: { name?: string; opted_out?: boolean }
): Promise<ChatContact> {
	return api(wrapped(ChatContact), `/api/chat/contacts/${enc(id)}`, { method: 'PATCH', body: input });
}

export function getChatSettings(signal?: AbortSignal): Promise<ChatSettings> {
	return api(wrapped(ChatSettings), '/api/chat/settings', { signal });
}

export type ChatSettingsInput = Partial<
	Omit<ChatSettings, 'can_edit' | 'file_types' | 'can_edit_archive' | 'archive_targets' | 'archive'> & {
		/** Confirms that an archive saved encrypted goes on unencrypted */
		archive_without_encryption: boolean;
	}
>;

export function saveChatSettings(input: ChatSettingsInput): Promise<ChatSettings> {
	return api(wrapped(ChatSettings), '/api/chat/settings', { method: 'PATCH', body: input });
}

export function getSMSSettings(signal?: AbortSignal): Promise<ChatSMSSettings> {
	return api(wrapped(ChatSMSSettings), '/api/chat/sms', { signal });
}

export interface SMSSettingsInput {
	provider?: string;
	api_key?: string;
	signing_key?: string;
	new_webhook_token?: boolean;
}

export function saveSMSSettings(input: SMSSettingsInput): Promise<ChatSMSSettings> {
	return api(wrapped(ChatSMSSettings), '/api/chat/sms', { method: 'PATCH', body: input });
}

export function listSMSNumbers(signal?: AbortSignal) {
	return allItems((limit, offset) =>
		api(wrapped(ChatSMSNumberPage), '/api/chat/sms/numbers', { query: { limit, offset }, signal })
	);
}

export function createSMSNumber(input: {
	did_id: string;
	destination?: Destination;
	enabled?: boolean;
	supervisor_notice_minutes?: number;
	schedule_id?: string;
	closed_destination?: Destination | null;
	closed_reply?: string;
}): Promise<ChatSMSNumber> {
	return api(wrapped(ChatSMSNumber), '/api/chat/sms/numbers', { method: 'POST', body: input });
}

export function updateSMSNumber(
	id: string,
	input: {
		destination?: Destination | null;
		enabled?: boolean;
		supervisor_notice_minutes?: number;
		schedule_id?: string;
		closed_destination?: Destination | null;
		closed_reply?: string;
	}
): Promise<ChatSMSNumber> {
	return api(wrapped(ChatSMSNumber), `/api/chat/sms/numbers/${enc(id)}`, { method: 'PATCH', body: input });
}

export async function deleteSMSNumber(id: string): Promise<void> {
	await api(Ok, `/api/chat/sms/numbers/${enc(id)}`, { method: 'DELETE' });
}
