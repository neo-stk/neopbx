/**
 * Call from and Number shown (#402): a call the person starts goes out from
 * the device they picked (it rings first, then dials) and shows the number
 * they picked; an emergency call ignores both; the choice stays for the
 * next call; a device or number that is gone falls back to this device and
 * the usual number.
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { MyCallerIDs, OwnDevice } from '../../../src/lib/api/owndevices.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { readPref, writePref } from '#lib/util/storage.ts';
import {
	choicePref,
	effectiveChoice,
	NO_CHOICE,
	offersChoice,
	parseChoice
} from '../../../src/lib/webcaller/callfrom.ts';

const api = vi.hoisted(() => ({ callFrom: vi.fn(), shown: vi.fn() }));
vi.mock('../../../src/lib/api/owndevices.ts', async (orig) => ({
	...(await orig<object>()),
	callFromDevice: api.callFrom,
	getShownCallerID: api.shown
}));

const { caller } = await import('../../../src/lib/webcaller/caller.svelte.ts');
const { default: CallFrom } = await import('../../../src/lib/caller/CallFrom.svelte');

type Strings = Parameters<typeof setStrings>[2];

function device(id: string, name: string, over: Partial<OwnDevice> = {}): OwnDevice {
	return {
		id,
		name,
		kind: 'desk_phone',
		client_kind: '',
		own: false,
		enabled: true,
		registered: true,
		last_seen_at: null,
		created_at: '2026-12-01T00:00:00Z',
		...over
	};
}

const IDS: MyCallerIDs = {
	items: [
		{ number: '+493023125201', line: '' },
		{ number: '+493023125000', line: 'Main line' }
	],
	default: '+493023125201'
};
const DESK = device('31', 'Desk phone');

/** A softphone that records its calls; 110 and 112 are emergency numbers */
function fakePhone() {
	const calls: [string, string][] = [];
	return {
		calls,
		phone: {
			call: (n: string, shown = '') => {
				calls.push([n, shown]);
				return Promise.resolve('sp-1');
			},
			emergencyNumberOf: (n: string) => (n === '112' || n === '110' ? n : null)
		},
		snapshot: { device_id: '25' }
	};
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	api.callFrom.mockReset().mockResolvedValue({ id: 'c-1' });
	api.shown.mockReset().mockResolvedValue({ number: '', set_by_rule: false });
	caller.profile = { web_device_id: '25', extension: { id: '7' } } as never;
	caller.myDevices = [device('25', 'Chrome', { kind: 'web', client_kind: 'web', own: true }), DESK];
	caller.callerIds = IDS;
	writePref(choicePref('7'), null);
	caller.choose(NO_CHOICE);
});

afterEach(() => {
	caller.phone = null;
	caller.profile = null;
	caller.myDevices = [];
	caller.callerIds = null;
});

describe('the choice', () => {
	test('a device that is off, gone or not connected and a number not listed fall back', () => {
		const here = '25';
		const devices = [
			DESK,
			device('32', 'Off', { enabled: false }),
			device('33', 'Away', { registered: false })
		];
		expect(effectiveChoice({ device: '31', number: '+493023125000' }, devices, here, IDS)).toEqual({
			device: '31',
			number: '+493023125000'
		});
		expect(effectiveChoice({ device: '32', number: '+493023125999' }, devices, here, IDS)).toEqual(NO_CHOICE);
		expect(effectiveChoice({ device: '33', number: '' }, devices, here, IDS)).toEqual(NO_CHOICE);
		// This device is no choice of its own, and the usual number is no choice
		expect(effectiveChoice({ device: '25', number: '+493023125201' }, devices, here, IDS)).toEqual(NO_CHOICE);
		expect(offersChoice([], here, IDS)).toBe(true);
		expect(
			offersChoice([device('25', 'Chrome')], here, { items: [IDS.items[0]!], default: IDS.default })
		).toBe(false);
		expect(parseChoice('not json')).toEqual(NO_CHOICE);
	});
});

describe('placing a call', () => {
	test('from this device it shows the chosen number; an emergency call shows the usual one', async () => {
		const p = fakePhone();
		caller.phone = p as never;
		caller.choose({ number: '+493023125000' });
		expect(await caller.place('+493023125999')).toBe('sp-1');
		await caller.place('112');
		expect(p.calls).toEqual([
			['+493023125999', '+493023125000'],
			['112', '']
		]);
		expect(api.callFrom).not.toHaveBeenCalled();
	});

	test('from the desk phone the server rings it first; an emergency call still goes out here', async () => {
		const p = fakePhone();
		caller.phone = p as never;
		caller.choose({ device: '31', number: '+493023125000' });
		expect(await caller.place('+493023125999')).toBeNull();
		expect(api.callFrom).toHaveBeenCalledWith('+493023125999', '31', '+493023125000');
		await caller.place('110');
		expect(p.calls).toEqual([['110', '']]);
		expect(api.callFrom).toHaveBeenCalledOnce();
	});

	test('the choice stays for the next call of the same extension', () => {
		caller.choose({ device: '31' });
		expect(parseChoice(readPref(choicePref('7')))).toEqual({ device: '31', number: '' });
	});
});

describe('the dial pad', () => {
	test('offers this device and the desk phone, and the numbers by their line', async () => {
		caller.phone = fakePhone() as never;
		render(CallFrom);
		const from = screen.getByRole('combobox', { name: 'Call from' });
		expect([...from.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
			'This device',
			'Desk phone'
		]);
		const shown = screen.getByRole('combobox', { name: 'Number shown' });
		expect([...shown.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
			'+49 30 23125 201',
			'+49 30 23125 000'
		]);
		expect(shown.querySelector('optgroup')?.label).toBe('Main line');
		await fireEvent.change(from, { target: { value: '31' } });
		await fireEvent.change(shown, { target: { value: '+493023125000' } });
		expect(caller.choice).toEqual({ device: '31', number: '+493023125000' });
	});

	test('a number whose rule sets what is shown stands there instead of the choice', async () => {
		caller.phone = fakePhone() as never;
		api.shown.mockImplementation((n: string) =>
			Promise.resolve(
				n.startsWith('040')
					? { number: '+493023125040', set_by_rule: true }
					: { number: '+493023125000', set_by_rule: false }
			)
		);
		const view = render(CallFrom, { to: '030 23125123' });
		await vi.waitFor(() => expect(api.shown).toHaveBeenCalledOnce());
		expect(screen.getByRole('combobox', { name: 'Number shown' })).toBeTruthy();
		await view.rerender({ to: '040 66969123' });
		expect((await screen.findByRole('status')).textContent).toContain('+49 30 23125 040');
		expect(screen.queryByRole('combobox', { name: 'Number shown' })).toBeNull();
		// Another number, and an emergency number, which is asked of nobody
		await view.rerender({ to: '112' });
		expect(screen.getByRole('combobox', { name: 'Number shown' })).toBeTruthy();
		await new Promise((r) => setTimeout(r, 300));
		expect(api.shown).toHaveBeenCalledTimes(2);
	});

	test('shows nothing without a choice', () => {
		caller.phone = fakePhone() as never;
		caller.myDevices = [];
		caller.callerIds = { items: [IDS.items[0]!], default: IDS.default };
		render(CallFrom);
		expect(screen.queryByRole('combobox')).toBeNull();
	});
});
