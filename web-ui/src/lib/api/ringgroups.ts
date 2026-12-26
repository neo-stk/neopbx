/**
 * Ring groups, paging groups and intercom: /api/ring-groups,
 * /api/paging-groups, /api/intercom/settings, and the extensions the
 * member pickers offer (/api/extensions). Shapes as in openapi.json
 * (RingGroup, RingGroupPage, PagingGroup, PagingGroupPage, GroupMember,
 * IntercomSettings, Destination, Extension). docs/ring-groups.md
 * describes the model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { NamedLine } from './departments.ts';
import { pageOf } from './users.ts';

export const GroupMember = v.object({
	extension_id: v.string(),
	number: v.string(),
	name: v.string(),
	department_id: v.string()
});
export type GroupMember = v.InferOutput<typeof GroupMember>;

export const Destination = v.object({ kind: v.string(), id: v.string() });
export type Destination = v.InferOutput<typeof Destination>;

export const STRATEGIES = ['ring_all', 'hunt', 'prioritised_hunt'] as const;
export type Strategy = (typeof STRATEGIES)[number];

export const RingGroup = v.object({
	id: v.string(),
	department_id: v.string(),
	number: v.string(),
	name: v.string(),
	strategy: v.picklist(STRATEGIES),
	/** The whole ring time for ring_all, the time per member for the hunts */
	ring_seconds: v.number(),
	/** Where unanswered calls go; null ends them */
	no_answer_destination: v.nullable(Destination),
	/** The group's office hours (a schedule's id); "" for none */
	schedule_id: v.string(),
	/** Where calls go while the hours are closed, on a break and on a holiday */
	closed_destination: v.nullable(Destination),
	break_destination: v.nullable(Destination),
	holiday_destination: v.nullable(Destination),
	/** In the order they ring */
	members: v.array(GroupMember),
	created_at: v.string(),
	updated_at: v.string()
});
export type RingGroup = v.InferOutput<typeof RingGroup>;

export const RingGroupPage = pageOf(RingGroup);
export type RingGroupPage = v.InferOutput<typeof RingGroupPage>;

export const SENDERS = ['everyone', 'department', 'listed'] as const;
export type Senders = (typeof SENDERS)[number];

export const PagingGroup = v.object({
	id: v.string(),
	department_id: v.string(),
	number: v.string(),
	name: v.string(),
	senders: v.picklist(SENDERS),
	/** With senders listed: who may page */
	sender_extensions: v.array(GroupMember),
	include_busy: v.boolean(),
	/** 0 for no limit */
	max_seconds: v.number(),
	members: v.array(GroupMember),
	created_at: v.string(),
	updated_at: v.string()
});
export type PagingGroup = v.InferOutput<typeof PagingGroup>;

export const PagingGroupPage = pageOf(PagingGroup);
export type PagingGroupPage = v.InferOutput<typeof PagingGroupPage>;

export const INTERCOM_SCOPES = ['off', 'department', 'everyone'] as const;
export type IntercomScope = (typeof INTERCOM_SCOPES)[number];

export const IntercomSettings = v.object({ code: v.string(), scope: v.picklist(INTERCOM_SCOPES) });
export type IntercomSettings = v.InferOutput<typeof IntercomSettings>;

/** An extension as GET /api/extensions answers it; the pickers read number and name */
export const ExtensionChoice = v.object({
	id: v.string(),
	number: v.string(),
	department_id: v.string(),
	account_id: v.nullable(v.string()),
	account_name: v.string(),
	name: v.string(),
	enabled: v.boolean(),
	outbound_caller_id: v.string(),
	emergency_caller_id: v.string(),
	outbound_calls: v.string(),
	show_number: v.string(),
	forwarded_caller: v.string(),
	hide_in_phonebook: v.boolean(),
	recording_mail: v.boolean(),
	recording_transcripts: v.string(),
	voicemail_transcripts: v.string(),
	prompt_set_id: v.string(),
	ring_seconds: v.number(),
	devices: v.number(),
	created_at: v.string(),
	updated_at: v.string(),
	/** Only on one extension's answer; the pickers do not read it */
	lines_that_cannot_hide: v.optional(v.array(NamedLine)),
	lines_with_own_number: v.optional(v.array(NamedLine))
});
export type ExtensionChoice = v.InferOutput<typeof ExtensionChoice>;
export const ExtensionChoicePage = pageOf(ExtensionChoice);

export interface ListQuery {
	q?: string;
	department_id?: string;
	limit: number;
	offset: number;
}

function query(q: ListQuery): Record<string, string | number> {
	const out: Record<string, string | number> = { limit: q.limit, offset: q.offset };
	if (q.q) out.q = q.q;
	if (q.department_id) out.department_id = q.department_id;
	return out;
}

/** Every item of a list route, page after page (the server caps a page at 500) */
async function all<T>(load: (offset: number) => Promise<{ items: T[]; total: number }>): Promise<T[]> {
	const out: T[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await load(offset);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

// Ring groups.

export function listRingGroups(q: ListQuery, signal?: AbortSignal): Promise<RingGroupPage> {
	return api(wrapped(RingGroupPage), '/api/ring-groups', { query: query(q), signal });
}

export function allRingGroups(signal?: AbortSignal): Promise<RingGroup[]> {
	return all((offset) => listRingGroups({ limit: 500, offset }, signal));
}

export function getRingGroup(id: string, signal?: AbortSignal): Promise<RingGroup> {
	return api(wrapped(RingGroup), `/api/ring-groups/${encodeURIComponent(id)}`, { signal });
}

export interface RingGroupFields {
	number?: string;
	name?: string;
	department_id?: string;
	strategy?: Strategy;
	ring_seconds?: number;
	no_answer_destination?: Destination | null;
	member_ids?: string[];
	schedule_id?: string;
	closed_destination?: Destination | null;
	break_destination?: Destination | null;
	holiday_destination?: Destination | null;
}

export function createRingGroup(
	body: RingGroupFields & { number: string; name: string }
): Promise<RingGroup> {
	return api(wrapped(RingGroup), '/api/ring-groups', { method: 'POST', body });
}

export function updateRingGroup(id: string, body: RingGroupFields): Promise<RingGroup> {
	return api(wrapped(RingGroup), `/api/ring-groups/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deleteRingGroup(id: string): Promise<unknown> {
	return api(Ok, `/api/ring-groups/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

// Paging groups.

export function listPagingGroups(q: ListQuery, signal?: AbortSignal): Promise<PagingGroupPage> {
	return api(wrapped(PagingGroupPage), '/api/paging-groups', { query: query(q), signal });
}

export interface PagingGroupFields {
	number?: string;
	name?: string;
	department_id?: string;
	senders?: Senders;
	sender_ids?: string[];
	include_busy?: boolean;
	max_seconds?: number;
	member_ids?: string[];
}

export function createPagingGroup(
	body: PagingGroupFields & { number: string; name: string }
): Promise<PagingGroup> {
	return api(wrapped(PagingGroup), '/api/paging-groups', { method: 'POST', body });
}

export function updatePagingGroup(id: string, body: PagingGroupFields): Promise<PagingGroup> {
	return api(wrapped(PagingGroup), `/api/paging-groups/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

export function deletePagingGroup(id: string): Promise<unknown> {
	return api(Ok, `/api/paging-groups/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

// Intercom.

export function getIntercom(signal?: AbortSignal): Promise<IntercomSettings> {
	return api(wrapped(IntercomSettings), '/api/intercom/settings', { signal });
}

export function setIntercom(body: Partial<IntercomSettings>): Promise<IntercomSettings> {
	return api(wrapped(IntercomSettings), '/api/intercom/settings', { method: 'PATCH', body });
}

// Extensions for the pickers.

export function allExtensions(signal?: AbortSignal): Promise<ExtensionChoice[]> {
	return all((offset) =>
		api(wrapped(ExtensionChoicePage), '/api/extensions', { query: { limit: 500, offset }, signal })
	);
}
