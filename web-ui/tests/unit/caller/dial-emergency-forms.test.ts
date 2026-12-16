/**
 * The dial pad takes an emergency number in a form its field refuses (a
 * pause, tones, an extension written down) and places the bare number;
 * any other such text is still no number (P158a (5)).
 */
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';

type Strings = Parameters<typeof setStrings>[2];

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	caller.phone = {
		phone: { dialTargetOf: (n: string) => (/^112(p|w|,| ext)/.test(n) ? '112' : null) }
	} as unknown as SoftphoneState;
});
afterEach(() => {
	caller.phone = null;
	vi.restoreAllMocks();
});

test('112p4 and "112 ext 5" are placed as 112; 202p4 is no number', async () => {
	const dial = vi.spyOn(caller, 'dial').mockResolvedValue(undefined as never);
	expect(await ui.dial('112p4')).toBe(true);
	expect(await ui.dial(' 112 ext 5 ')).toBe(true);
	expect(dial.mock.calls.map((c) => c[0])).toEqual(['112', '112']);
	expect(await ui.dial('202p4')).toBe(false);
	expect(ui.notice).toBe(en.webcaller.number_needed);
	expect(dial).toHaveBeenCalledTimes(2);
});
