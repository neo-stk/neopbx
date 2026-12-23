/**
 * The prompt sets and what they say (docs/prompts.md): the catalogue with
 * each sound's source (GET /api/prompts), a set's recordings, the sets
 * themselves, and the recording one makes by phone. Shapes as in
 * openapi.json (PromptPage, PromptSound, PromptSet, PhoneRecording).
 */

import * as v from 'valibot';
import { PromptSet } from './announcements.ts';
import { ApiError, Ok, api, wrapped } from './client.ts';
import { link } from '#lib/nav.ts';
import { pageOf } from './users.ts';

export const PromptRecording = v.object({
	id: v.string(),
	original_name: v.string(),
	original_type: v.picklist(['audio/wav', 'audio/mpeg']),
	original_bytes: v.number(),
	duration_ms: v.number(),
	/** null when the account was deleted */
	uploaded_by: v.nullable(v.string()),
	uploaded_at: v.string()
});

export const PromptSound = v.object({
	id: v.string(),
	form: v.picklist(['', 'one', 'other']),
	/** 0 for a whole text */
	piece: v.number(),
	/** '' for a tone */
	text: v.string(),
	source: v.picklist(['custom', 'pack', 'missing']),
	duration_ms: v.nullable(v.number()),
	recording: v.nullable(PromptRecording)
});
export type PromptSound = v.InferOutput<typeof PromptSound>;

export const CataloguePrompt = v.object({
	key: v.string(),
	group: v.string(),
	tone: v.boolean(),
	vars: v.array(v.object({ name: v.string(), type: v.string() })),
	texts: v.array(v.object({ form: v.string(), text: v.string() })),
	sounds: v.array(PromptSound)
});
export type CataloguePrompt = v.InferOutput<typeof CataloguePrompt>;
export const CataloguePage = pageOf(CataloguePrompt);

const Languages = pageOf(v.looseObject({ code: v.string() }));

/** The languages the prompts exist in */
export async function promptLanguages(signal?: AbortSignal): Promise<string[]> {
	return (await api(wrapped(Languages), '/api/prompts/languages', { signal })).items.map((l) => l.code);
}

export function listPrompts(
	query: {
		set_id: string;
		language: string;
		group?: string;
		search?: string;
		source?: string;
		limit: number;
		offset: number;
	},
	signal?: AbortSignal
): Promise<v.InferOutput<typeof CataloguePage>> {
	return api(wrapped(CataloguePage), '/api/prompts', { query, signal });
}

const setPath = (id: string) => `/api/prompts/sets/${encodeURIComponent(id)}`;

export function getPromptSet(id: string, signal?: AbortSignal): Promise<PromptSet> {
	return api(wrapped(PromptSet), setPath(id), { signal });
}

export function createPromptSet(body: { name: string; department_id?: string }): Promise<PromptSet> {
	return api(wrapped(PromptSet), '/api/prompts/sets', { method: 'POST', body });
}

export function renamePromptSet(id: string, name: string): Promise<PromptSet> {
	return api(wrapped(PromptSet), setPath(id), { method: 'PATCH', body: { name } });
}

export function deletePromptSet(id: string): Promise<unknown> {
	return api(Ok, setPath(id), { method: 'DELETE' });
}

/** The address a sound plays from: the set's recording, else the sound pack's */
export const soundPath = (set: string, sound: string, language: string) =>
	`/api/prompts/sounds/${encodeURIComponent(sound)}/audio?${new URLSearchParams({ language, set_id: set }).toString()}`;

const recordingPath = (set: string, sound: string) => `${setPath(set)}/sounds/${encodeURIComponent(sound)}`;

export function uploadSound(set: string, sound: string, language: string, file: File): Promise<PromptSound> {
	const form = new FormData();
	form.append('file', file, file.name);
	return api(wrapped(PromptSound), recordingPath(set, sound), {
		method: 'PUT',
		query: { language },
		body: form
	});
}

export function removeSound(set: string, sound: string, language: string): Promise<PromptSound> {
	return api(wrapped(PromptSound), recordingPath(set, sound), { method: 'DELETE', query: { language } });
}

export const PhoneRecording = v.object({
	id: v.string(),
	call_id: v.string(),
	state: v.picklist(['ringing', 'recording', 'ready', 'failed'])
});
export type PhoneRecording = v.InferOutput<typeof PhoneRecording>;

const PHONE = '/api/prompts/phone-recording';

/** Rings one's own extension to record what one says after the tone */
export function startPhoneRecording(): Promise<PhoneRecording> {
	return api(wrapped(PhoneRecording), PHONE, { method: 'POST' });
}

export function phoneRecording(signal?: AbortSignal): Promise<PhoneRecording> {
	return api(wrapped(PhoneRecording), PHONE, { signal });
}

/** Ends the call, whether it rings or records, and drops what it recorded */
export function cancelPhoneRecording(): Promise<unknown> {
	return api(Ok, PHONE, { method: 'DELETE' });
}

export async function phoneRecordingFile(): Promise<File> {
	const res = await fetch(link(`${PHONE}/audio`), { credentials: 'same-origin' });
	if (!res.ok) throw new ApiError('', res.status);
	return new File([await res.blob()], 'phone.wav', { type: 'audio/wav' });
}
