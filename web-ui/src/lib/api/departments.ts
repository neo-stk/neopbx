/**
 * /api/departments: departments, their settings and their members. Shapes
 * as in openapi.json (Department, DepartmentPage, MemberPage, MemberSet,
 * MemberRemoved).
 * In multi-company mode a department is a company and its number range may
 * not overlap another's (docs/accounts.md).
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

/** A line by id and name; both empty for a line the viewer may not see */
export const NamedLine = v.object({ id: v.string(), name: v.string() });
export type NamedLine = v.InferOutput<typeof NamedLine>;

export const Department = v.object({
	id: v.string(),
	name: v.string(),
	/** The department first-run setup renamed; it cannot be deleted */
	is_default: v.boolean(),
	language: v.string(),
	time_zone: v.string(),
	can_edit_company_settings: v.optional(v.boolean()),
	/** Shown in other departments' directories (phonebook, presence) */
	published: v.boolean(),
	/** '' when the department has no range */
	number_range_start: v.string(),
	number_range_end: v.string(),
	/** Its extensions that take its default hide their number on outside calls */
	hide_number: v.boolean(),
	/** Video calls between colleagues in the web caller (#396) */
	video_calls: v.boolean(),
	/** The prompt set its calls speak with, '' for the default set */
	prompt_set_id: v.string(),
	/** How many accounts belong to it */
	members: v.number(),
	created_at: v.string(),
	updated_at: v.string(),
	/** Only on one department's answer: the lines a hidden call of its extensions never uses */
	lines_that_cannot_hide: v.optional(v.array(NamedLine))
});
export type Department = v.InferOutput<typeof Department>;

export const DepartmentPage = pageOf(Department);
export type DepartmentPage = v.InferOutput<typeof DepartmentPage>;

export const Member = v.object({
	user_id: v.string(),
	username: v.string(),
	display_name: v.string(),
	/** The role's key in this department */
	role: v.string(),
	created_at: v.string()
});
export type Member = v.InferOutput<typeof Member>;

export const MemberPage = pageOf(Member);
export type MemberPage = v.InferOutput<typeof MemberPage>;

export const MemberSet = v.object({ user_id: v.string(), department_id: v.string(), role: v.string() });

/** In multi-company mode the account's extensions in the company it left stay there without it */
export const MemberRemoved = v.object({
	user_id: v.string(),
	department_id: v.string(),
	unassigned_extensions: v.array(v.object({ id: v.string(), number: v.string() }))
});
export type MemberRemoved = v.InferOutput<typeof MemberRemoved>;

export function listDepartments(
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<DepartmentPage> {
	return api(wrapped(DepartmentPage), '/api/departments', { query: { ...query }, signal });
}

/** Every department the person may see, for pickers (the server caps a page at 500) */
export async function allDepartments(signal?: AbortSignal): Promise<Department[]> {
	const out: Department[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await listDepartments({ limit: 500, offset }, signal);
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export function getDepartment(id: string, signal?: AbortSignal): Promise<Department> {
	return api(wrapped(Department), `/api/departments/${encodeURIComponent(id)}`, { signal });
}

export interface DepartmentFields {
	name?: string;
	language?: string;
	time_zone?: string;
	published?: boolean;
	number_range_start?: string;
	number_range_end?: string;
	hide_number?: boolean;
	video_calls?: boolean;
	prompt_set_id?: string;
}

export function createDepartment(body: DepartmentFields & { name: string }): Promise<Department> {
	return api(wrapped(Department), '/api/departments', { method: 'POST', body });
}

export function updateDepartment(id: string, body: DepartmentFields): Promise<Department> {
	return api(wrapped(Department), `/api/departments/${encodeURIComponent(id)}`, { method: 'PATCH', body });
}

/** Only an empty department that is not the default one */
export function deleteDepartment(id: string): Promise<unknown> {
	return api(Ok, `/api/departments/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function listMembers(
	id: string,
	query: { limit: number; offset: number },
	signal?: AbortSignal
): Promise<MemberPage> {
	return api(wrapped(MemberPage), `/api/departments/${encodeURIComponent(id)}/members`, {
		query: { ...query },
		signal
	});
}

/** Adds the account to the department, or changes its role there */
export function setMember(
	id: string,
	userId: string,
	role: string
): Promise<v.InferOutput<typeof MemberSet>> {
	return api(
		wrapped(MemberSet),
		`/api/departments/${encodeURIComponent(id)}/members/${encodeURIComponent(userId)}`,
		{ method: 'PUT', body: { role } }
	);
}

export function removeMember(id: string, userId: string): Promise<MemberRemoved> {
	return api(
		wrapped(MemberRemoved),
		`/api/departments/${encodeURIComponent(id)}/members/${encodeURIComponent(userId)}`,
		{ method: 'DELETE' }
	);
}
