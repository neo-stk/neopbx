/**
 * The admins' own announcements (docs/prompts.md): GET and POST
 * /api/announcements, GET, PATCH and DELETE /api/announcements/{id}, and
 * GET, PUT and DELETE /api/announcements/{id}/recordings/{language}. Also
 * the prompt sets a menu can speak with (GET /api/prompts/sets). Shapes as
 * in openapi.json (Announcement, AnnouncementRecording, AnnouncementUse,
 * AnnouncementPage, PromptSet).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { allItems } from './pages.ts';
import { pageOf } from './users.ts';

export const AnnouncementRecording = v.object({
	/** '' plays for every language without a recording of its own */
	language: v.string(),
	original_name: v.string(),
	original_type: v.string(),
	original_bytes: v.number(),
	duration_ms: v.number(),
	uploaded_at: v.string()
});
export type AnnouncementRecording = v.InferOutput<typeof AnnouncementRecording>;

export const AnnouncementUse = v.object({
	kind: v.picklist(['queue', 'ivr_menu', 'call_flow', 'schedule', 'discord_channel']),
	/** '' with the name for a record of a department the account does not see */
	id: v.string(),
	name: v.string(),
	department_id: v.string()
});
export type AnnouncementUse = v.InferOutput<typeof AnnouncementUse>;

export const Announcement = v.object({
	id: v.string(),
	/** How a queue, a menu, a call flow or a holiday names it, where they name a prompt */
	key: v.string(),
	name: v.string(),
	department_id: v.string(),
	recordings: v.array(AnnouncementRecording),
	created_at: v.string(),
	updated_at: v.string(),
	uses: v.array(AnnouncementUse)
});
export type Announcement = v.InferOutput<typeof Announcement>;
export const AnnouncementPage = pageOf(Announcement);

/** Every announcement, or those a record of a department may play: with several companies its own */
export function allAnnouncements(signal?: AbortSignal, forDepartment?: string): Promise<Announcement[]> {
	const which = forDepartment ? { for_department: forDepartment } : {};
	return allItems((limit, offset) =>
		api(wrapped(AnnouncementPage), '/api/announcements', { query: { limit, offset, ...which }, signal })
	);
}

/** The recordings with the one for every other language last */
export const byLanguage = (list: readonly AnnouncementRecording[]): AnnouncementRecording[] =>
	[...list].sort((a, b) => Number(!a.language) - Number(!b.language) || a.language.localeCompare(b.language));

const path = (id: string) => `/api/announcements/${encodeURIComponent(id)}`;

export function createAnnouncement(body: { name: string; department_id?: string }): Promise<Announcement> {
	return api(wrapped(Announcement), '/api/announcements', { method: 'POST', body });
}

export function renameAnnouncement(id: string, name: string): Promise<Announcement> {
	return api(wrapped(Announcement), path(id), { method: 'PATCH', body: { name } });
}

export function deleteAnnouncement(id: string): Promise<unknown> {
	return api(Ok, path(id), { method: 'DELETE' });
}

/** The address of a recording: to play it, replace it or remove it */
export const recordingPath = (id: string, language: string) =>
	`${path(id)}/recordings/${encodeURIComponent(language || 'default')}`;

export function uploadRecording(id: string, language: string, file: File): Promise<Announcement> {
	const form = new FormData();
	form.append('file', file, file.name);
	return api(wrapped(Announcement), recordingPath(id, language), { method: 'PUT', body: form });
}

export function removeRecording(id: string, language: string): Promise<Announcement> {
	return api(wrapped(Announcement), recordingPath(id, language), { method: 'DELETE' });
}

export const PromptSetUse = v.object({
	kind: v.picklist(['department', 'queue', 'ivr_menu', 'extension']),
	/** '' with the name for a record of a department the account does not see */
	id: v.string(),
	name: v.string(),
	department_id: v.string()
});
export type PromptSetUse = v.InferOutput<typeof PromptSetUse>;

export const PromptSet = v.object({
	id: v.string(),
	name: v.string(),
	department_id: v.string(),
	is_default: v.boolean(),
	/** Whatever names no set plays this one; none does in multi-company mode */
	plays_unnamed: v.boolean(),
	recordings: v.number(),
	/** What names it */
	uses: v.array(PromptSetUse),
	created_at: v.string(),
	updated_at: v.string()
});
export type PromptSet = v.InferOutput<typeof PromptSet>;
export const PromptSetPage = pageOf(PromptSet);

export function allPromptSets(signal?: AbortSignal): Promise<PromptSet[]> {
	return allItems((limit, offset) =>
		api(wrapped(PromptSetPage), '/api/prompts/sets', { query: { limit, offset }, signal })
	);
}
