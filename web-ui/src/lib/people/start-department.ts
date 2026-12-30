/** Where a new record may go: the departments in which the person holds the permission to edit such records */
import type { Department } from '#lib/api/departments.ts';
import { departmentsWith, holdsIn } from '#lib/state/session.svelte.ts';

export interface StartDepartments {
	/** The departments to pick from, the default one first */
	list: { id: string; name: string }[];
	/** What a new record names while nobody picked one: '' for the default department, which the server takes itself */
	start: string;
	/** The one a new record goes to while nobody picked one, for what is shown and asked by department */
	first: string;
}

/** `all` is empty for a person who may not list departments, and until they are there: their own rights then say where */
export function startDepartments(permission: string, all: readonly Department[]): StartDepartments {
	if (!all.length) {
		const list = holdsIn(permission, '') ? [] : departmentsWith(permission);
		return { list, start: list[0]?.id ?? '', first: list[0]?.id ?? '' };
	}
	const list = all
		.filter((d) => holdsIn(permission, d.id))
		.sort((a, b) => Number(b.is_default) - Number(a.is_default));
	const first = list[0];
	return { list, start: first && !first.is_default ? first.id : '', first: first?.id ?? '' };
}
