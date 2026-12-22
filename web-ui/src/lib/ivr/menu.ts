/**
 * IVR menus without DOM: destinations as the pickers hold them, the
 * checks of the key table, the prompts the console offers and the words
 * of an option. The server checks everything again.
 */

import { ACTIONS, KEYS, type Action, type Extension, type IVRMenu, type IVROption } from '#lib/api/ivr.ts';
import type { Destination } from '#lib/api/schedules.ts';
import type { DestinationOption } from '#lib/api/trunks.ts';

/** A destination as a picker's value: "kind:id", '' for none */
export function destValue(d: Destination | null | undefined): string {
	return d ? `${d.kind}:${d.id}` : '';
}

/** The destination of a picker's value; null for none */
export function destOf(value: string): Destination | null {
	const i = value.indexOf(':');
	if (i <= 0) return null;
	return { kind: value.slice(0, i), id: value.slice(i + 1) };
}

/** A place a call can go, as the pickers list it */
export interface Target {
	value: string;
	kind: string;
	number: string;
	name: string;
}

/** The extensions, menus and voicemail boxes a picker offers, by number; except leaves one menu out (the menu itself) */
export function targets(
	extensions: readonly Extension[],
	menus: readonly IVRMenu[],
	boxes: readonly Pick<DestinationOption, 'kind' | 'id' | 'number' | 'name'>[],
	except = ''
): Target[] {
	const out: Target[] = [
		...extensions.map((x) => ({
			value: `extension:${x.id}`,
			kind: 'extension',
			number: x.number,
			name: x.name
		})),
		...menus
			.filter((m) => m.id !== except)
			.map((m) => ({ value: `ivr_menu:${m.id}`, kind: 'ivr_menu', number: m.number, name: m.name })),
		...boxTargets(boxes)
	];
	return out.sort((a, b) => a.number.length - b.number.length || a.number.localeCompare(b.number));
}

/** Voicemail boxes as places of a picker */
export function boxTargets(
	boxes: readonly Pick<DestinationOption, 'kind' | 'id' | 'number' | 'name'>[]
): Target[] {
	return boxes.map((b) => ({ value: `${b.kind}:${b.id}`, kind: b.kind, number: b.number, name: b.name }));
}

/** The language keys of the actions */
export const ACTION_KEY: Record<Action, string> = {
	destination: 'ivr.action_destination',
	repeat: 'ivr.action_repeat',
	end_call: 'ivr.action_end_call',
	back: 'ivr.action_back',
	language: 'ivr.action_language',
	dial_by_name: 'ivr.action_dial_by_name'
};

export { ACTIONS, KEYS };

/** The prompts an option can say, with the language keys of their names */
export const OPTION_PROMPTS: { value: string; key: string }[] = [
	{ value: 'ivr.press_key', key: 'ivr.prompt_press_key' },
	{ value: 'ivr.option_reception', key: 'ivr.prompt_reception' },
	{ value: 'ivr.option_sales', key: 'ivr.prompt_sales' },
	{ value: 'ivr.option_support', key: 'ivr.prompt_support' },
	{ value: 'ivr.option_accounts', key: 'ivr.prompt_accounts' },
	{ value: 'ivr.option_voicemail', key: 'ivr.prompt_voicemail' },
	{ value: 'ivr.option_directory', key: 'ivr.prompt_directory' },
	{ value: 'ivr.option_repeat', key: 'ivr.prompt_repeat' },
	{ value: 'ivr.option_language_en', key: 'ivr.prompt_language_en' },
	{ value: 'ivr.option_language_de', key: 'ivr.prompt_language_de' }
];

/** The prompts a greeting can start with */
export const GREETING_PROMPTS: { value: string; key: string }[] = [
	{ value: 'ivr.welcome', key: 'ivr.prompt_welcome' },
	{ value: 'general.welcome', key: 'ivr.prompt_general_welcome' },
	{ value: 'general.thank_you_for_calling', key: 'ivr.prompt_thanks' },
	{ value: 'hours.closed', key: 'ivr.prompt_closed' },
	{ value: 'hours.holiday', key: 'ivr.prompt_holiday' },
	{ value: 'hours.break', key: 'ivr.prompt_break' }
];

/** The first key no option has yet, in the order of the keypad; '' when all twelve are taken */
export function nextKey(options: readonly Pick<IVROption, 'key'>[]): string {
	return KEYS.find((k) => !options.some((o) => o.key === k)) ?? '';
}

/** A new option for the next free key */
export function newOption(options: readonly IVROption[]): IVROption | null {
	const key = nextKey(options);
	if (!key) return null;
	return { key: key as IVROption['key'], action: 'destination', destination: null, language: '', prompt: '' };
}

/** What is wrong with an option of the table: 'key' (twice), 'destination' or 'language' missing, or null */
export function optionProblem(
	o: IVROption,
	all: readonly IVROption[]
): 'key' | 'destination' | 'language' | null {
	if (all.filter((x) => x.key === o.key).length > 1) return 'key';
	if (o.action === 'destination' && !o.destination) return 'destination';
	if (o.action === 'language' && !/^[a-z]{2}$/.test(o.language)) return 'language';
	return null;
}

/** The options as the server takes them: what an action does not use is cleared, in keypad order */
export function cleanOptions(options: readonly IVROption[]): IVROption[] {
	return [...options]
		.sort((a, b) => KEYS.indexOf(a.key) - KEYS.indexOf(b.key))
		.map((o) => ({
			...o,
			destination: o.action === 'destination' || o.action === 'language' ? o.destination : null,
			language: o.action === 'language' ? o.language : ''
		}));
}

/** A caller pattern the server takes: anonymous, *, or digits (a + first) with a * at the start or the end */
export function validPattern(p: string): boolean {
	return p === 'anonymous' || p === '*' || /^\*?\+?[0-9]+\*?$/.test(p);
}
