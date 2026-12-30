/**
 * The live chat widget: /api/live-chat/widgets (LiveChatWidget,
 * LiveChatWidgetPage, LiveChatEmbed), /api/live-chat/visitors
 * (LiveChatVisitor, LiveChatVisitorPage, LiveChatBlock), the block of a
 * widget's waiting visitors (LiveChatBlockedWaiting) and
 * /api/live-chat/conversations/{id}/visitor. Shapes as in openapi.json;
 * docs/live-chat.md describes the model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { LookupContact } from './lookup.ts';
import { pageOf } from './users.ts';

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const POSITIONS = ['end', 'start'] as const;
export const STYLES = ['bubble', 'bar'] as const;
export const THEMES = ['auto', 'light', 'dark'] as const;
export const AGENT_DISPLAYS = ['first', 'real', 'default'] as const;
export const AGENT_PICTURES = ['agreed', 'all', 'off'] as const;
export const FONTS = ['system', 'website', 'serif', 'ibm_plex_sans'] as const;
export const ANIMATIONS = ['none', 'fade', 'slide'] as const;
export const FIELD_STATES = ['off', 'optional', 'required'] as const;
export const CHALLENGES = ['proof_of_work', 'off'] as const;
export type FieldState = (typeof FIELD_STATES)[number];

export const Look = v.object({
	color: v.string(),
	position: v.picklist(POSITIONS),
	style: v.picklist(STYLES),
	theme: v.picklist(THEMES),
	show_on_mobile: v.boolean(),
	agent_display: v.picklist(AGENT_DISPLAYS),
	agent_name: v.string(),
	agent_picture: v.picklist(AGENT_PICTURES),
	font: v.picklist(FONTS),
	animation: v.picklist(ANIMATIONS)
});
export type Look = v.InferOutput<typeof Look>;

export const Texts = v.object({
	title: v.string(),
	greeting_online: v.string(),
	greeting_offline: v.string(),
	privacy_notice: v.string()
});
export type Texts = v.InferOutput<typeof Texts>;

export const Prechat = v.object({
	name: v.picklist(FIELD_STATES),
	email: v.picklist(FIELD_STATES),
	phone: v.picklist(FIELD_STATES)
});
export type Prechat = v.InferOutput<typeof Prechat>;

export const Limits = v.object({
	sessions_per_hour: v.number(),
	messages_per_minute: v.number(),
	calls_per_hour: v.number(),
	calls_at_once: v.number(),
	max_call_seconds: v.number(),
	waiting_chats: v.number(),
	answer_minutes: v.number(),
	chats_per_day: v.number(),
	widget_chats_per_day: v.number()
});
export type Limits = v.InferOutput<typeof Limits>;

export const Widget = v.object({
	id: v.string(),
	department_id: v.string(),
	name: v.string(),
	public_key: v.string(),
	enabled: v.boolean(),
	destination: v.nullable(Destination),
	call_enabled: v.boolean(),
	call_destination: v.nullable(Destination),
	schedule_id: v.string(),
	language: v.string(),
	allowed_origins: v.array(v.string()),
	look: Look,
	/** Names the widget's own icon; null while its button shows the speech bubble */
	icon_version: v.nullable(v.string()),
	texts: v.record(v.string(), Texts),
	prechat: Prechat,
	offline_form: v.boolean(),
	offline_mail_to: v.string(),
	ratings_enabled: v.boolean(),
	transcript_enabled: v.boolean(),
	challenge: v.picklist(CHALLENGES),
	limits: Limits,
	visitor_files_mb_per_day: v.number(),
	/** Seconds a visitor's chat waits for an agent before the widget offers a call; 0 offers none */
	offer_call_after_seconds: v.number(),
	created_at: v.string(),
	updated_at: v.string()
});
export type Widget = v.InferOutput<typeof Widget>;
export const WidgetPage = pageOf(Widget);

export type WidgetFields = Partial<
	Omit<Widget, 'id' | 'public_key' | 'icon_version' | 'created_at' | 'updated_at'>
>;

export const Embed = v.object({ script_url: v.string(), snippet: v.string(), public_key: v.string() });
export type Embed = v.InferOutput<typeof Embed>;

export const Visitor = v.object({
	id: v.string(),
	widget_id: v.string(),
	/** Empty unless the reader may block the visitor (chat.edit) */
	address: v.string(),
	/** The short form of the browser ("Firefox, Windows") */
	browser: v.string(),
	page_url: v.string(),
	page_title: v.string(),
	referrer: v.string(),
	language: v.string(),
	name: v.string(),
	email: v.string(),
	phone: v.string(),
	conversation_id: v.string(),
	rating: v.picklist(['', 'good', 'bad']),
	rating_comment: v.string(),
	offline: v.boolean(),
	created_at: v.string(),
	last_seen_at: v.string(),
	ended_at: v.nullable(v.string()),
	ended_by: v.picklist(['', 'visitor', 'agent', 'missed']),
	widget_name: v.string(),
	page_on_site: v.boolean(),
	active: v.boolean()
});
export type Visitor = v.InferOutput<typeof Visitor>;
/** What a list does with the missed chats of addresses blocked now: leaves them out, or lists only them */
export type BlockedMissed = 'hidden' | 'only';
export const VisitorPage = v.object({
	...pageOf(Visitor).entries,
	/** How many of them fit the other filters, in the list or not (#1069) */
	blocked_missed: v.number()
});

export const Block = v.object({
	id: v.string(),
	department_id: v.string(),
	address: v.string(),
	reason: v.string(),
	created_by_id: v.nullable(v.string()),
	created_by_name: v.string(),
	created_at: v.string(),
	expires_at: v.nullable(v.string())
});
export type Block = v.InferOutput<typeof Block>;
export const BlockPage = pageOf(Block);

const widgetPath = (id: string) => `/api/live-chat/widgets/${encodeURIComponent(id)}`;
const visitorPath = (id: string) => `/api/live-chat/visitors/${encodeURIComponent(id)}`;

export function listWidgets(
	query: { q?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof WidgetPage>> {
	const q: Record<string, string | number> = { limit: query.limit, offset: query.offset };
	if (query.q) q.q = query.q;
	return api(wrapped(WidgetPage), '/api/live-chat/widgets', { query: q, signal });
}

export function createWidget(body: WidgetFields & { name: string }): Promise<Widget> {
	return api(wrapped(Widget), '/api/live-chat/widgets', { method: 'POST', body });
}

export function updateWidget(id: string, body: WidgetFields): Promise<Widget> {
	return api(wrapped(Widget), widgetPath(id), { method: 'PATCH', body });
}

/** The address of a widget's own icon, for the console */
export const widgetIconUrl = (id: string, version: string): string =>
	`${widgetPath(id)}/icon?v=${encodeURIComponent(version)}`;

/** Sets the widget's own icon: the file is the body, the server checks and encodes it */
export function setWidgetIcon(id: string, file: Blob): Promise<Widget> {
	return api(wrapped(Widget), `${widgetPath(id)}/icon`, { method: 'PUT', body: file });
}

export function removeWidgetIcon(id: string): Promise<Widget> {
	return api(wrapped(Widget), `${widgetPath(id)}/icon`, { method: 'DELETE' });
}

export function deleteWidget(id: string): Promise<unknown> {
	return api(Ok, widgetPath(id), { method: 'DELETE' });
}

export function renewWidgetKey(id: string): Promise<Widget> {
	return api(wrapped(Widget), `${widgetPath(id)}/key`, { method: 'POST' });
}

export function getEmbed(id: string, signal?: AbortSignal): Promise<Embed> {
	return api(wrapped(Embed), `${widgetPath(id)}/embed`, { signal });
}

export function listVisitors(
	query: { widget_id?: string; active?: boolean; blocked?: BlockedMissed; limit: number; offset: number },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof VisitorPage>> {
	const q: Record<string, string | number> = { limit: query.limit, offset: query.offset };
	if (query.widget_id) q.widget_id = query.widget_id;
	if (query.active) q.active = 'true';
	if (query.blocked) q.blocked = query.blocked;
	return api(wrapped(VisitorPage), '/api/live-chat/visitors', { query: q, signal });
}

export function getVisitor(id: string, signal?: AbortSignal): Promise<Visitor> {
	return api(wrapped(Visitor), visitorPath(id), { signal });
}

export function conversationVisitor(conversationId: string, signal?: AbortSignal): Promise<Visitor> {
	return api(wrapped(Visitor), `/api/live-chat/conversations/${encodeURIComponent(conversationId)}/visitor`, {
		signal
	});
}

const VisitorContact = v.object({ contact: v.nullable(LookupContact) });

/** Who the lookup providers know under the address the visitor gave, null for nobody */
export function conversationContact(
	conversationId: string,
	signal?: AbortSignal
): Promise<LookupContact | null> {
	return api(
		wrapped(VisitorContact),
		`/api/live-chat/conversations/${encodeURIComponent(conversationId)}/contact`,
		{ signal }
	).then((x) => x.contact);
}

/** A widget that holds as many chats nobody answered as it may */
export const BusyWidget = v.object({
	widget_id: v.string(),
	widget_name: v.string(),
	waiting: v.number(),
	waiting_chats: v.number(),
	/** The reader may block its waiting visitors (chat.edit in its department) */
	can_block: v.boolean()
});
export type BusyWidget = v.InferOutput<typeof BusyWidget>;
export const BusyWidgetPage = pageOf(BusyWidget);

/** The full widgets whose chats the reader sees: new visitors are asked to try later */
export function listBusyWidgets(signal?: AbortSignal): Promise<v.InferOutput<typeof BusyWidgetPage>> {
	return api(wrapped(BusyWidgetPage), '/api/live-chat/busy', { signal });
}

export function endVisitor(id: string): Promise<Visitor> {
	return api(wrapped(Visitor), `${visitorPath(id)}/end`, { method: 'POST' });
}

export function blockVisitor(id: string, body: { hours: number; reason: string }): Promise<Block> {
	return api(wrapped(Block), `${visitorPath(id)}/block`, { method: 'POST', body });
}

/** What a block of a widget's waiting visitors did: addresses blocked now, and those blocked already */
export const BlockedWaiting = v.object({ blocked: v.number(), skipped: v.number() });
export type BlockedWaiting = v.InferOutput<typeof BlockedWaiting>;

/** Blocks the addresses of every visitor whose chat waits on the widget, and ends those chats */
export function blockWaitingVisitors(
	widgetId: string,
	body: { hours: number; reason: string }
): Promise<BlockedWaiting> {
	return api(wrapped(BlockedWaiting), `${widgetPath(widgetId)}/block-waiting`, { method: 'POST', body });
}

export function listBlocks(
	query: { department_id?: string; limit: number; offset: number },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof BlockPage>> {
	const q: Record<string, string | number> = { limit: query.limit, offset: query.offset };
	if (query.department_id) q.department_id = query.department_id;
	return api(wrapped(BlockPage), '/api/live-chat/blocks', { query: q, signal });
}

export function deleteBlock(id: string): Promise<unknown> {
	return api(Ok, `/api/live-chat/blocks/${encodeURIComponent(id)}`, { method: 'DELETE' });
}
