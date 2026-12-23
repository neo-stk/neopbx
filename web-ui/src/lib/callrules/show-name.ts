/**
 * Where the name of a queue or a number goes with the caller's name on the
 * devices that ring for it.
 */
export const SHOW_NAMES = ['off', 'before', 'after'] as const;
export type ShowName = (typeof SHOW_NAMES)[number];

/** The choices, in the order a menu lists them */
export function showNameOptions(t: (key: string) => string): { value: ShowName; label: string }[] {
	return [
		{ value: 'off', label: t('numbers.show_name_off') },
		{ value: 'before', label: t('numbers.show_name_before') },
		{ value: 'after', label: t('numbers.show_name_after') }
	];
}
