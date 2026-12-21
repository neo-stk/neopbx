/**
 * The weekday chips and summaries of the admin pages stand among the
 * console's words, so they use the console language even when the Formats
 * are of another one (#992).
 */
import { afterEach, describe, expect, test } from 'vitest';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { formatPrefs } from '#lib/i18n/prefs.svelte.ts';
import { makeNames } from '#lib/callflows/names.ts';

afterEach(() => {
	formatPrefs.formats = 'auto';
	setStrings('en', 'ltr', {});
});

describe('a weekday in a call flow sentence', () => {
	test('is named in the console language, not in the Formats locale', () => {
		setStrings('en', 'ltr', {});
		formatPrefs.formats = 'de-DE';
		const names = makeNames({ prompts: [], destinations: [], schedules: [], extensions: [] });
		expect(names.weekday(1)).toBe('Mon');
		expect(names.weekday(7)).toBe('Sun');
	});
});
