/**
 * The prompts a queue plays when a caller comes in and while they wait,
 * picked from the catalogue instead of typed (#2301).
 */

import { ANNOUNCEMENT_GROUP, promptText, type Prompt } from '#lib/callflows/names.ts';

/** The catalogue groups a queue's intro and comfort prompts come from, and the announcements */
export const QUEUE_PROMPT_GROUPS: readonly string[] = ['queue', 'general', ANNOUNCEMENT_GROUP];

/**
 * The prompts a queue can play, by what they say: those of its groups
 * without placeholders (a queue gives them no values), and the ones it
 * plays already when they are none of them, so opening the sheet changes
 * nothing.
 */
export function queuePromptChoices(
	prompts: readonly Prompt[],
	have: readonly string[]
): { value: string; label: string }[] {
	const out = prompts
		.filter((p) => QUEUE_PROMPT_GROUPS.includes(p.group) && !p.vars?.length)
		.map((p) => ({ value: p.key, label: promptText(p) }))
		.sort((a, b) => a.label.localeCompare(b.label));
	for (const key of have) if (key && !out.some((o) => o.value === key)) out.push({ value: key, label: key });
	return out;
}
