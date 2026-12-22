/**
 * /api/ivr-menus: digital receptionists (IVR menus) with their greetings,
 * keys, behaviour and office hours, and the recordings of their greetings.
 * Also the extensions the destination pickers offer (/api/extensions) and
 * free numbers (/api/numbers/free). Shapes as in openapi.json (IVRMenu,
 * IVRMenuPage, Extension, ExtensionPage); docs/ivr.md describes the model.
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { Destination, type HoursFields } from './schedules.ts';
import { pageOf } from './users.ts';
import { Extension, ExtensionPage, FreeNumbers } from './extensions.ts';

export const KEYS = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '*', '#'] as const;
export const ACTIONS = ['destination', 'repeat', 'end_call', 'back', 'language', 'dial_by_name'] as const;
export type Action = (typeof ACTIONS)[number];

export const IVROption = v.object({
	key: v.picklist(KEYS),
	action: v.picklist(ACTIONS),
	destination: v.nullable(Destination),
	language: v.string(),
	prompt: v.string()
});
export type IVROption = v.InferOutput<typeof IVROption>;

export const IVRGreeting = v.object({ language: v.string(), prompt: v.string(), has_recording: v.boolean() });
export type IVRGreeting = v.InferOutput<typeof IVRGreeting>;

export const IVRLanguageRule = v.object({ caller_pattern: v.string(), language: v.string() });
export type IVRLanguageRule = v.InferOutput<typeof IVRLanguageRule>;

export const IVRMenu = v.object({
	id: v.string(),
	number: v.string(),
	department_id: v.string(),
	name: v.string(),
	language: v.string(),
	/** The prompt set the menu speaks with; '' for the sound packs */
	prompt_set_id: v.string(),
	greetings: v.array(IVRGreeting),
	options: v.array(IVROption),
	language_rules: v.array(IVRLanguageRule),
	direct_dial: v.boolean(),
	timeout_seconds: v.number(),
	repeats: v.number(),
	max_invalid: v.number(),
	timeout_destination: v.nullable(Destination),
	invalid_destination: v.nullable(Destination),
	schedule_id: v.string(),
	closed_destination: v.nullable(Destination),
	break_destination: v.nullable(Destination),
	holiday_destination: v.nullable(Destination),
	created_at: v.string(),
	updated_at: v.string()
});
export type IVRMenu = v.InferOutput<typeof IVRMenu>;
export const IVRMenuPage = pageOf(IVRMenu);

export interface IVRMenuFields extends Partial<HoursFields> {
	number?: string;
	department_id?: string;
	name?: string;
	language?: string;
	prompt_set_id?: string;
	greetings?: { language: string; prompt: string }[];
	options?: IVROption[];
	language_rules?: IVRLanguageRule[];
	direct_dial?: boolean;
	timeout_seconds?: number;
	repeats?: number;
	max_invalid?: number;
	timeout_destination?: Destination | null;
	invalid_destination?: Destination | null;
}

export function listMenus(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<v.InferOutput<typeof IVRMenuPage>> {
	return api(wrapped(IVRMenuPage), '/api/ivr-menus', { query: { ...query }, signal });
}

export async function allMenus(signal?: AbortSignal): Promise<IVRMenu[]> {
	const out: IVRMenu[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await listMenus({ limit: 500, offset }, signal);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

const path = (id: string) => `/api/ivr-menus/${encodeURIComponent(id)}`;

export function getMenu(id: string, signal?: AbortSignal): Promise<IVRMenu> {
	return api(wrapped(IVRMenu), path(id), { signal });
}

export function createMenu(body: IVRMenuFields & { number: string; name: string }): Promise<IVRMenu> {
	return api(wrapped(IVRMenu), '/api/ivr-menus', { method: 'POST', body });
}

export function updateMenu(id: string, body: IVRMenuFields): Promise<IVRMenu> {
	return api(wrapped(IVRMenu), path(id), { method: 'PATCH', body });
}

export function deleteMenu(id: string): Promise<unknown> {
	return api(Ok, path(id), { method: 'DELETE' });
}

/** The language of a greeting in a path: 'default' for the greeting of every language */
export const greetingPath = (id: string, language: string) =>
	`${path(id)}/greetings/${encodeURIComponent(language || 'default')}/recording`;

/** Uploads a WAV or MP3 file as the recording of a greeting */
export function uploadGreeting(id: string, language: string, file: File): Promise<IVRMenu> {
	const form = new FormData();
	form.append('file', file, file.name);
	return api(wrapped(IVRMenu), greetingPath(id, language), { method: 'PUT', body: form });
}

export function removeGreeting(id: string, language: string): Promise<IVRMenu> {
	return api(wrapped(IVRMenu), greetingPath(id, language), { method: 'DELETE' });
}

/* ── What the destination pickers offer ── */

// The extension pages' schemas: one description of an extension for the whole console.
export { Extension, ExtensionPage };

export async function allExtensions(signal?: AbortSignal): Promise<Extension[]> {
	const out: Extension[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await api(wrapped(ExtensionPage), '/api/extensions', {
			query: { limit: 500, offset },
			signal
		});
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export { FreeNumbers };

export function freeNumbers(departmentId: string, signal?: AbortSignal): Promise<string[]> {
	return api(wrapped(FreeNumbers), '/api/numbers/free', {
		query: { department_id: departmentId || undefined, count: 5 },
		signal
	}).then((r) => r.numbers);
}
