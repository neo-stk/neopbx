// @vitest-environment node
/**
 * The web caller's reading of an emergency number (#1883): by the server's
 * list it takes every form the server takes (numbering/testdata/
 * emergency_forms.json, which the server's own code writes), also with a
 * run of # as the send key and codes that hide or show the number before
 * it (P157b, P158); without the list every country's numbers count (P90).
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test, vi } from 'vitest';
import {
	CALLING_CODES,
	emergencyKey,
	emergencyNumber,
	followEmergencyList
} from '../../../src/lib/softphone/emergency.ts';

const forms = JSON.parse(
	fs.readFileSync(
		path.resolve(__dirname, '../../../../neopbx-server/numbering/testdata/emergency_forms.json'),
		'utf8'
	)
) as Record<string, Record<string, string>>;

describe('emergencyNumber with the server list', () => {
	for (const [country, f] of Object.entries(forms)) {
		test(`${country}: every form, with the send key and codes before it`, () => {
			const list = { country, numbers: [...new Set(Object.values(f))], forms: f };
			const wrong: string[] = [];
			for (const [form, n] of Object.entries(f)) {
				for (const dialled of [form, `${form}#`, `${form}##`, `#31#*31#${form}`, `${form},1`]) {
					if (emergencyNumber(dialled, list) !== n)
						wrong.push(`${dialled}: ${emergencyNumber(dialled, list)}`);
				}
			}
			expect(wrong).toEqual([]);
		});
	}

	test('strings that only look like one are none', () => {
		const list = { country: 'DE', numbers: ['110', '112'], forms: forms.DE! };
		for (const s of ['1120', '11##2', '##112', '112a', '11p2', '1125', '#31#']) {
			expect(emergencyNumber(s, list), s).toBeNull();
		}
	});
});

describe('emergencyNumber without the list', () => {
	test('every country counts, in the forms people dial', () => {
		for (const [s, n] of Object.entries({
			'144': '144',
			'+41 144': '144',
			'0049 112': '112',
			'+49 (0) 112': '112',
			'0112': '112',
			'17#': '17',
			'#31#*31#118': '118',
			'999': '999',
			'141 999': '999',
			'+48 997': '997',
			'067 091': '091',
			'9911': '911',
			'011 1 911': '911'
		})) {
			expect(emergencyNumber(s, null), s).toBe(n);
		}
		expect(emergencyNumber('202', null)).toBeNull();
	});
});

test('without the list every calling code of a number plan counts', () => {
	const dir = path.resolve(__dirname, '../../../../neopbx-server/numbering/countries');
	const plans = fs
		.readdirSync(dir)
		.map((f) => JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8')) as { country_code: string });
	expect([...CALLING_CODES].sort()).toEqual(plans.map((p) => p.country_code).sort());
});

describe('emergencyKey', () => {
	test('reads as the server: ends, separators, the send key', () => {
		expect(emergencyKey('112##')).toBe('112');
		expect(emergencyKey('112 ext 5')).toBe('112');
		expect(emergencyKey('112p4')).toBe('112');
		expect(emergencyKey('+49 (0) 112')).toBe('+490112');
		expect(emergencyKey('112a')).toBeNull();
		expect(emergencyKey('*#')).toBe('*#');
	});
});

describe('the server list in the web caller', () => {
	test('is handed to the softphone, and a server that does not answer leaves the old one', async () => {
		const phone = { setEmergencyList: vi.fn() };
		const list = { country: 'DE', numbers: ['110', '112'], forms: { '112': '112' } };
		await followEmergencyList(phone, async () => list);
		expect(phone.setEmergencyList).toHaveBeenCalledWith(list);
		await followEmergencyList(phone, async () => {
			throw new Error('offline');
		});
		expect(phone.setEmergencyList).toHaveBeenCalledOnce();
	});

	test("the caller's start follows it", () => {
		const src = fs.readFileSync(
			path.resolve(__dirname, '../../../src/lib/webcaller/caller.svelte.ts'),
			'utf8'
		);
		const start = src.slice(src.indexOf('	start('), src.indexOf('\n	}\n', src.indexOf('	start(')));
		expect(start).toMatch(/poll\(\(\) => followEmergencyList\(phone\.phone\)/);
	});

	test('3651 is a code only on a French list, or without a list', () => {
		const de = { country: 'DE', numbers: ['110', '112'], forms: { '112': '112' } };
		const fr = { country: 'FR', numbers: ['112', '15'], forms: { '112': '112', '15': '15' } };
		expect(emergencyNumber('3651112', de)).toBeNull();
		expect(emergencyNumber('3651112', fr)).toBe('112');
		expect(emergencyNumber('3651112', null)).toBe('112');
	});
});
