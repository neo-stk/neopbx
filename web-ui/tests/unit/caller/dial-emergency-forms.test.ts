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
import { writePref } from '#lib/util/storage.ts';
import { choicePref, NO_CHOICE } from '../../../src/lib/webcaller/callfrom.ts';

const api = vi.hoisted(() => ({ callFrom: vi.fn() }));
vi.mock('../../../src/lib/api/owndevices.ts', async (orig) => ({
	...(await orig<object>()),
	callFromDevice: api.callFrom
}));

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

test('with Call from and Number shown remembered, 112, 112p4 and "112 ext 5" still go out from the browser at once (#402)', async () => {
	const placed: [string, string][] = [];
	caller.phone = {
		phone: {
			dialTargetOf: (n: string) => (/^112(p|w|,| ext)/.test(n) ? '112' : null),
			emergencyNumberOf: (n: string) => (n.trim().startsWith('112') ? '112' : null),
			call: (n: string, shown = '') => {
				placed.push([n, shown]);
				return Promise.resolve('sp-1');
			}
		},
		snapshot: { device_id: '25' }
	} as unknown as SoftphoneState;
	caller.profile = { web_device_id: '25', extension: { id: '7' } } as never;
	caller.myDevices = [
		{
			id: '31',
			name: 'Desk phone',
			kind: 'desk_phone',
			client_kind: '',
			own: false,
			enabled: true,
			registered: true,
			last_seen_at: null,
			created_at: '2026-12-01T00:00:00Z'
		}
	];
	caller.callerIds = {
		items: [
			{ number: '+493023125201', line: '' },
			{ number: '+493023125000', line: 'Main line' }
		],
		default: '+493023125201'
	};
	caller.choose({ device: '31', number: '+493023125000' });
	expect(caller.choice).toEqual({ device: '31', number: '+493023125000' });
	try {
		expect(await ui.dial('112')).toBe(true);
		expect(await ui.dial('112p4')).toBe(true);
		expect(await ui.dial(' 112 ext 5 ')).toBe(true);
		expect(placed).toEqual([
			['112', ''],
			['112', ''],
			['112', '']
		]);
		expect(api.callFrom).not.toHaveBeenCalled();
	} finally {
		caller.choose(NO_CHOICE);
		writePref(choicePref('7'), null);
		caller.profile = null;
		caller.myDevices = [];
		caller.callerIds = null;
	}
});
