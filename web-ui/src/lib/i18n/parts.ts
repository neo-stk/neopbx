/**
 * Short pieces side by side that are no list of words: the state and the
 * time of a row, a number and its name, the members of a group in a cell.
 * They stand with the comma of the console's language (#2547). A list
 * inside a sentence goes through formatWords, which ends it in "and".
 */

import { i18n } from '#lib/i18n/i18n.svelte.ts';

const COMMA: Readonly<Record<string, string>> = { ar: '، ', ja: '、', zh: '，', 'zh-TW': '，' };

/** The pieces that say something, with the language's comma between them */
export function joinParts(parts: readonly (string | null | undefined | false)[]): string {
	return parts.filter(Boolean).join(COMMA[i18n.lang] ?? ', ');
}
