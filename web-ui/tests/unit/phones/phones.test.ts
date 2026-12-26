// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { Phone } from '../../../src/lib/api/phones.ts';
import { FETCH_REASONS } from '../../../src/lib/api/phones.ts';
import {
	newURL,
	phoneState,
	phonesViewFromParams,
	registrationState,
	keysPastCapacity,
	deskPhonePath,
	phonesViewSearch,
	readMAC,
	REASON_KEY,
	reasonOf,
	UNCONFIRMED_KEY,
	unconfirmedKeys
} from '../../../src/lib/phones/phones.ts';
import phones from '../../fixtures/phones/phones.json';

const strings = en as unknown as Record<string, Record<string, string>>;
const text = (key: string) => strings[key.split('.')[0]!]?.[key.split('.')[1]!];

describe('readMAC', () => {
	test.each([
		['00:04:13:AA:BB:01', '00:04:13:aa:bb:01'],
		['000413aabb01', '00:04:13:aa:bb:01'],
		['00-04-13-aa-bb-01', '00:04:13:aa:bb:01'],
		[' 0004.13aa.bb01 ', '00:04:13:aa:bb:01'],
		['MAC: 00-04-13-AA-BB-01', '00:04:13:aa:bb:01'],
		['S/N 1234 MAC 000413AABB01 HW 2', '00:04:13:aa:bb:01']
	])('reads %s', (input, want) => {
		expect(readMAC(input)).toBe(want);
	});

	test.each([
		'',
		'0004 13aa bb',
		'000413aabb01 000413aabb02',
		'000000000000',
		'ffffffffffff',
		'zz0413aabb01',
		'000413aabb012'
	])('refuses %s', (input) => {
		expect(readMAC(input)).toBeNull();
	});
});

test('newURL: another device on the phone or on a handset, not a first one', () => {
	const phone = (device_id: string | null, handset?: string) =>
		({ device_id, handsets: handset ? [{ slot: 2, device_id: handset }] : [] }) as unknown as Phone;
	expect(newURL(phone('1'), phone('2'))).toBe(true);
	expect(newURL(phone('1', '3'), phone('1', '4'))).toBe(true);
	expect(newURL(phone(null), phone('1'))).toBe(false);
	expect(newURL(phone('1', '3'), phone('1', '3'))).toBe(false);
	expect(newURL(phone('1'), phone('1', '3'))).toBe(false);
});

describe('phoneState', () => {
	const now = Date.parse('2026-12-05T12:00:00.000Z');
	const base = phones.data.items[0] as unknown as Phone;
	const with_ = (p: Partial<Phone>) => ({ ...base, ...p }) as Phone;

	test('a phone without a device says so first', () => {
		expect(phoneState(with_({ device_id: null }), now).key).toBe('phones.state_no_device');
	});
	test('an open window bound to an address, an open window, never fetched, fetched', () => {
		const open = '2026-12-05T12:10:00.000Z';
		const lf = { at: '2026-12-05T11:00:00.000Z', address: '192.0.2.1', user_agent: 'x', firmware: '' };
		expect(
			phoneState(with_({ window_until: open, window_address: '192.0.2.1', last_fetch: lf }), now).key
		).toBe('phones.state_window_bound');
		expect(phoneState(with_({ window_until: open, window_address: null, last_fetch: null }), now).key).toBe(
			'phones.state_window'
		);
		expect(phoneState(with_({ window_until: '2026-12-05T11:00:00.000Z', last_fetch: null }), now).key).toBe(
			'phones.state_never'
		);
		expect(phoneState(with_({ window_until: null, last_fetch: lf }), now)).toEqual({
			key: 'phones.state_fetched',
			tone: 'good'
		});
	});
	test('the seeded phones show every state the list needs', () => {
		const keys = (phones.data.items as unknown as Phone[]).map((p) => phoneState(p, now).key);
		expect(keys).toContain('phones.state_fetched');
		expect(keys).toContain('phones.state_no_device');
	});
});

describe('the words of the fetch log and of the catalogue', () => {
	test('every fetch reason has a sentence in English', () => {
		for (const r of FETCH_REASONS) expect(text(REASON_KEY[r]), r).toBeTruthy();
		// A reset does not help a phone whose certificate has expired (#3155)
		expect(text(reasonOf({ reason: 'certificate_required', certificate: 'expired' }))).not.toContain('Reset');
		expect(text(reasonOf({ reason: 'certificate_required', certificate: 'none' }))).toContain('Reset');
	});

	test('every unconfirmed code the server knows has a sentence', () => {
		const go = fs.readFileSync(
			path.resolve(__dirname, '../../../../neopbx-server/provisioning/catalog.go'),
			'utf8'
		);
		const block = /var UnconfirmedCodes = \[\]string\{([^}]*)\}/.exec(go)?.[1] ?? '';
		const codes = [...block.matchAll(/"([a-z0-9_]+)"/g)].map((m) => m[1]!);
		expect(codes.length).toBeGreaterThan(10);
		expect(Object.keys(UNCONFIRMED_KEY).sort()).toEqual([...codes].sort());
		for (const key of Object.values(UNCONFIRMED_KEY)) expect(text(key), key).toBeTruthy();
	});

	test('an unknown code is left out, not shown raw', () => {
		expect(unconfirmedKeys(['user_agent_mac', 'moon_phase'])).toEqual(['phones.unconfirmed_user_agent_mac']);
	});
});

describe('a desk phone in the list', () => {
	test('says whether it is registered', () => {
		expect(registrationState({ registration: 'online' })).toEqual({ key: 'phones.registered', tone: 'good' });
		expect(registrationState({ registration: 'offline' }).key).toBe('phones.not_registered');
		expect(registrationState({ registration: 'unknown' }).key).toBe('phones.registration_unknown');
		expect(registrationState({ registration: 'online', login_change_pending: true })).toEqual({
			key: 'phones.login_pending',
			tone: 'warning'
		});
	});
	test('opens a provisioned phone page, else the by-hand values of its device', () => {
		expect(deskPhonePath({ phone_id: '4', device_id: '9' })).toBe('/admin/devices/phones/4');
		expect(deskPhonePath({ phone_id: null, device_id: '9' })).toBe('/admin/devices/phones/by-hand/9');
		expect(deskPhonePath({ phone_id: null, device_id: null })).toBeNull();
	});
});

describe('keys a model cannot hold (#1151)', () => {
	const keys = [1, 2, 3, 10].map((position) => ({ position }));
	test('are the ones past its key capacity', () => {
		expect(keysPastCapacity(keys, { key_capacity: 2 }).map((k) => k.position)).toEqual([3, 10]);
		expect(keysPastCapacity(keys, { key_capacity: 10 })).toEqual([]);
	});
	test('none without a model', () => {
		expect(keysPastCapacity(keys, null)).toEqual([]);
	});
});

describe('the view in the address', () => {
	test('reads tab, search, vendor and page and writes them back', () => {
		const v = phonesViewFromParams(new URLSearchParams('tab=log&q=0004&vendor=snom&page=3'));
		expect(v).toEqual({ tab: 'log', search: '0004', setup: '', vendor: 'snom', page: 3 });
		expect(phonesViewSearch(v)).toBe('?tab=log&q=0004&vendor=snom&page=3');
		const hand = phonesViewFromParams(new URLSearchParams('setup=manual'));
		expect(hand.setup).toBe('manual');
		expect(phonesViewSearch(hand)).toBe('?setup=manual');
	});
	test('an unknown tab, a bad vendor and page 1 fall back', () => {
		const v = phonesViewFromParams(new URLSearchParams('tab=admin&setup=both&vendor=../x&page=-2'));
		expect(v).toEqual({ tab: 'phones', search: '', setup: '', vendor: '', page: 1 });
		expect(phonesViewSearch(v)).toBe('');
	});
});
