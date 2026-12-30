import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import {
	cleanNumber,
	formatDisplayNumber,
	isEmergencyNumber,
	linkInArgs,
	numberInText,
	numberOfLink,
	schemeOfLink
} from '../../src/numbers.ts';

describe('numbers from outside', () => {
	it('read tel:, callto: and sip: links', () => {
		expect(numberOfLink('tel:+49-30-23125000')).toBe('+493023125000');
		expect(numberOfLink('tel:%2B49%2030%2023125000')).toBe('+493023125000');
		expect(numberOfLink('callto://202')).toBe('202');
		expect(numberOfLink('tel:202;phone-context=example.com')).toBe('202');
		expect(numberOfLink('sip:202@example.com')).toBe('202');
		expect(numberOfLink('sip:+49-30-23125000@pbx.example.com;user=phone')).toBe('+493023125000');
		expect(numberOfLink('sip://+49%2030%2023125417@example.org?subject=call')).toBe('+493023125417');
		expect(numberOfLink('sip:clara@example.com')).toBeNull();
		expect(numberOfLink('mailto:clara@example.com')).toBeNull();
		expect(numberOfLink('tel:call-me')).toBeNull();
		// A raw # is part of the number, never where it is cut (#1364)
		expect(numberOfLink('tel:*31#112')).toBe('*31#112');
		expect(numberOfLink('tel:#31#112')).toBe('#31#112');
		expect(numberOfLink('tel:%2331%23112')).toBe('#31#112');
		expect(numberOfLink('tel:#31#+49-112')).toBe('#31#+49112');
		expect(numberOfLink('tel:112#section')).toBeNull();
		expect(schemeOfLink('SIP:202@example.com')).toBe('sip');
		expect(schemeOfLink('TEL:202')).toBe('tel');
		expect(schemeOfLink('callto:202')).toBe('callto');
		expect(schemeOfLink('https://example.com')).toBeNull();
	});

	it('find the link among the start arguments', () => {
		expect(linkInArgs(['/opt/NeoPBX/neopbx-desktop', '--hidden', 'tel:202'])).toBe('tel:202');
		expect(linkInArgs(['/opt/NeoPBX/neopbx-desktop', 'sip:202@example.com'])).toBe('sip:202@example.com');
		expect(linkInArgs(['/opt/NeoPBX/neopbx-desktop'])).toBeNull();
	});

	it('find the number in a selection', () => {
		expect(numberInText('030 23125000')).toBe('03023125000');
		expect(numberInText('+49 (0)30 23125-000')).toBe('+493023125000');
		expect(numberInText('Call Lena at 030 23125210 today')).toBe('03023125210');
		expect(numberInText('tel:202')).toBe('202');
		expect(numberInText('sip:202@example.com')).toBe('202');
		expect(numberInText('no number here')).toBeNull();
		expect(numberInText('page 12')).toBeNull();
		// An emergency number beside another number: not one to dial
		for (const t of ['030 23125 417 / 112', '110/03023125417', 'Call 030 23125 417 / 112 now', '1/12', 'on 1/12 at 9'])
			expect(numberInText(t), t).toBeNull();
		// Out of a text never an emergency number, and never two numbers as one
		expect(numberInText('112')).toBe('112');
		expect(numberInText('Notruf 112, Büro 030 23125 417')).toBe('03023125417');
		expect(numberInText('Emergency: 112')).toBeNull();
		expect(numberInText('030 23125 417 030 23125 418')).toBeNull();
		expect(numberInText('030 23125 417\n030 23125 418')).toBe('03023125417');
		expect(numberInText('030/23125417')).toBe('03023125417');
		expect(numberInText('030 23125 - 100')).toBe('03023125100');
		expect(numberInText('069 / 90009 - 110')).toBe('06990009110');
		expect(numberInText('00 49 / 112')).toBe('0049112');
		expect(numberInText('#31#/112')).toBe('#31#112');
		expect(cleanNumber('*20*202')).toBe('*20*202');
	});

	it('recognise emergency numbers and format numbers cleanly', () => {
		for (const n of ['112', '110', '911', '999', '+112', '112 ', '144']) expect(isEmergencyNumber(n)).toBe(true);
		// Austria's and Switzerland's emergency numbers ask too
		for (const n of ['122', '128', '133', '140', '141', '142', '143', '145', '147', '117', '118', '1414', '1415'])
			expect(isEmergencyNumber(n)).toBe(true);
		// and France's, Italy's and Luxembourg's
		for (const n of ['15', '17', '18', '114', '115', '119', '191', '196', '197', '116000', '116117', '113', '1530'])
			expect(isEmergencyNumber(n)).toBe(true);
		for (const n of ['202', '+493023125112', '03023125000', '1120']) expect(isEmergencyNumber(n)).toBe(false);
		expect(formatDisplayNumber('+493023125417')).toBe('+49 30 23125 417');
		expect(formatDisplayNumber('03023125234')).toBe('030 23125 234');
		expect(formatDisplayNumber('202')).toBe('202');
	});
});

/** The rows the web caller, the phone app and the browser extension are held to as well */
const { reads } = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../../../web-ui/tests/fixtures/smart-paste.json'), 'utf8')
) as {
	reads: { text: string; shortcut: { call?: string; fill?: string }; tel?: string | null }[];
};

describe('the shared cases of what a text means', () => {
	it('a tel: link gives the number of its row', () => {
		for (const { text, tel } of reads)
			if (tel !== undefined)
				expect(numberOfLink(`tel:${text}`)?.replace('*67', '#31#') ?? null, text).toBe(tel);
	});

	it('for the page of an older server a text gives the number that is meant or none', () => {
		for (const { text, shortcut } of reads) {
			const number = numberInText(text)?.replace('*67', '#31#') ?? null;
			// A number that stands on a line of its own is one, though the page has to ask
			const line = text.split('\n').find((l) => l.replace(/\D/g, '') === number);
			// and an extension out of a sentence is called, as before
			const extension = !!number && number.length < 6 && !isEmergencyNumber(number);
			if (number && !extension && !(text.includes('\n') && line)) expect(number, text).toBe(shortcut.call);
		}
	});
});
