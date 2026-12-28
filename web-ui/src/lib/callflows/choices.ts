/** The steps a person can add, by what they are for: the picker and the sidebar show the same ones */
import { t } from '#lib/i18n/i18n.svelte.ts';
import type { Designer } from './designer.svelte.ts';
import { ADD_KEY, SHORT_KEY, STEP_GROUPS, textOf, TYPE_ABOUT_KEY } from './labels.ts';
import { componentOf } from './model.ts';
import { typeReason } from './restricted.ts';

export interface StepChoice {
	type: string;
	name: string;
	about: string;
	/** The same in a few words */
	short: string;
	/** Why the person may not add it, '' when they may */
	reason: string;
}

/** Whether one of the texts has what was typed */
export function matches(query: string, ...texts: string[]): boolean {
	const q = query.trim().toLocaleLowerCase();
	return !q || texts.some((x) => x.toLocaleLowerCase().includes(q));
}

export function stepChoices(d: Designer, query: string): { group: string; steps: StepChoice[] }[] {
	return STEP_GROUPS.map((g) => ({
		group: t(g.key),
		steps: g.types
			.filter((type) => componentOf(d.catalogue, type))
			.map((type) => ({
				type,
				name: textOf(ADD_KEY, type),
				about: textOf(TYPE_ABOUT_KEY, type, ''),
				short: textOf(SHORT_KEY, type, ''),
				reason: typeReason(d.restricted, type)
			}))
			.filter((s) => matches(query, s.name, s.about, s.short))
	})).filter((g) => g.steps.length);
}
