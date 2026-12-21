/**
 * Phone numbers as the console shows them. In a right-to-left language a
 * number is wrapped in a left-to-right isolate, so it keeps its own order
 * and its + in front ("+49 30 23125 417", not "417 23125 30 49+"), in a
 * cell, in a sentence and in an option alike (#376). Other languages get
 * it as it is. Never for the value of a field: people edit that, and the
 * server reads it.
 */

import { formatPhone } from '#lib/i18n/format.ts';
import { i18n } from '#lib/i18n/i18n.svelte.ts';

/** A number, a pattern or a prefix that reads left to right in every language */
export function ltr(text: string): string {
	return i18n.dir === 'rtl' && text ? `\u2066${text}\u2069` : text;
}

/** A phone number as people read it */
export function phoneText(number: string): string {
	return ltr(formatPhone(number));
}
