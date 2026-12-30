import { describe, expect, it } from 'vitest';
import { findNumbers, numberInSelection, type Plan } from '../../src/detect.ts';
import { countries } from '../../sources.ts';
import de from '../../../../neopbx-server/numbering/countries/de.json' with { type: 'json' };

const DE = de as Plan;
const plans = [DE];
const dial = (text: string) => findNumbers(text, DE, plans).map((f) => f.dial);
const texts = (text: string) => findNumbers(text, DE, plans).map((f) => f.text);

describe('numbers that become links', () => {
	it('international numbers with a plus', () => {
		expect(dial('Call us at +49 30 23125000.')).toEqual(['+493023125000']);
		expect(dial('+49 (0)30 23125-000')).toEqual(['+493023125000']);
		expect(dial('+493023125000')).toEqual(['+493023125000']);
		expect(dial('London +44 20 7946 0000')).toEqual(['+442079460000']);
	});

	it('international numbers with the 00 prefix and a separator', () => {
		expect(dial('0049 30 23125000')).toEqual(['+493023125000']);
	});

	it('national numbers with a separator', () => {
		expect(dial('Tel. 030 23125000')).toEqual(['03023125000']);
		expect(dial('(030) 2312-5000')).toEqual(['03023125000']);
		expect(dial('030/23125000')).toEqual(['03023125000']);
		expect(dial('Telefon: 030 231 25 100, Fax: 030 231 25 109')).toEqual(['03023125100', '03023125109']);
	});

	it('keeps the sentence out of the link', () => {
		expect(texts('Ring 030 23125000.')).toEqual(['030 23125000']);
		expect(texts('(030 23125000)')).toEqual(['030 23125000']);
	});

	it('an order number counts when a phone word stands before it', () => {
		expect(dial('Tel.-Nr.: 030 23125000')).toEqual(['03023125000']);
	});
});

describe('what stays text', () => {
	it.each([
		['a price', 'Only 0 30,00 € today'],
		['a price with the currency first', 'EUR 030 2312'],
		['a date', 'Delivered on 01.02.2026'],
		['a date with dashes', 'Due 2026-12-06'],
		['a date in the national form', 'Valid until 01-02-2026'],
		['a time range', 'Open 0800 - 1700'],
		['a version', 'Version 0.9.12 released'],
		['an IP address', 'Server 10.0.0.1'],
		['a postal code', '01067 Dresden'],
		['digits without a separator', 'Call 03023125000'],
		['an order number', 'Order no. 030 23125000'],
		['an IBAN', 'IBAN DE89 3704 0044 0532 0130 00'],
		['an invoice number with 00', 'Invoice 0010 3456 7890'],
		['a decimal number', 'Pi is 3.14159 and e is 2.71828'],
		['part of a longer token', 'Item A-030 23125000'],
		['a percentage', '0 30 15 %'],
		['a too short national number', 'Room 030 12'],
		['too many digits', '+49 30 23125000 12345 6789']
	])('%s', (_what, text) => {
		expect(dial(text)).toEqual([]);
	});
});

describe('a selection', () => {
	it('may be digits alone, an extension or a tel: link', () => {
		expect(numberInSelection('03023125000', DE, plans)).toBe('03023125000');
		expect(numberInSelection(' 202 ', DE, plans)).toBe('202');
		expect(numberInSelection('tel:+49-30-23125000', DE, plans)).toBe('+493023125000');
		expect(numberInSelection('tel:+49%2030%2023125000', DE, plans)).toBe('+493023125000');
		expect(numberInSelection('tel:%2331%23112', DE, plans)).toBe('#31#112');
		expect(numberInSelection('tel:%E0%A4%A', DE, plans)).toBeNull();
		expect(numberInSelection('+49 (0)30 23125-000', DE, plans)).toBe('+493023125000');
		// Two numbers are none, whatever stands between them, and none is taken out of a text
		for (const s of [
			'030 23125 417\n030 23125 418',
			'030 23125 417 030 23125 418',
			'112, Büro 030 23125 417',
			'Notruf 112',
			'Emergency 911, office (212) 555-0142'
		])
			expect(numberInSelection(s, DE, plans), s).toBeNull();
	});

	it('is no number when an emergency number or help line stands beside another', () => {
		const all = countries() as Plan[];
		const home = all.find((p) => p.country === 'DE')!;
		for (const s of ['030 23125 417 / 112', '110/03023125417', '110 / 112', '1/12', '24/7', '9/11'])
			expect(numberInSelection(s, home, all), s).toBeNull();
		// With only a blank between them too
		expect(numberInSelection('112 030 23125 417', home, all)).toBeNull();
		expect(numberInSelection('030/23125417', home, all)).toBe('03023125417');
		expect(numberInSelection('030 23125 - 100', home, all)).toBe('03023125100');
		expect(numberInSelection('069 / 90009 - 110', home, all)).toBe('06990009110');
		expect(numberInSelection('0711/112', home, all)).toBe('0711112');
		expect(numberInSelection('00 49 / 112', home, all)).toBe('0049112');
		expect(numberInSelection('#31#/112', home, all)).toBe('#31#112');
	});

	it('keeps the zero in parentheses of a landline in Italy only', () => {
		const all = countries() as Plan[];
		for (const [s, want] of [
			['+39 (0)6 1234 5678', '+390612345678'],
			['+39 (0)333 123 4567', '+393331234567'],
			['+48 (0)90 123 45 67', '+48901234567']
		] as const)
			expect(numberInSelection(s, DE, all), s).toBe(want);
	});

	it('is no number when it holds words', () => {
		expect(numberInSelection('call me at 202', DE, plans)).toBeNull();
		expect(numberInSelection('', DE, plans)).toBeNull();
	});

	it('keeps what follows a second zero in parentheses', () => {
		expect(numberInSelection('+49 (0)30 23125 (0)12', DE, plans)).toBe('+493023125012');
	});
});

// Countries without a national prefix, with the plans the build puts in.
describe('national numbers in Italy and Luxembourg (#1264)', () => {
	const all = countries() as Plan[];
	const of = (country: string) => all.find((p) => p.country === country)!;
	const found = (country: string, text: string) => findNumbers(text, of(country), all).map((f) => f.dial);

	it.each([
		['a landline', 'IT', 'Ufficio di Roma: 06 1234 5678.', '0612345678'],
		['a landline with a slash', 'IT', 'Torino 011/1234567', '0111234567'],
		['a mobile phone', 'IT', 'Scrivi a Marco, 333 123 4567', '3331234567'],
		['a landline after a phone word', 'LU', 'Tél. : 4796 1234', '47961234'],
		['a landline in pairs after a phone word', 'LU', 'Telefon 26 12 34 56', '26123456'],
		['a mobile phone after a phone word', 'LU', 'GSM: 621 123 456', '621123456'],
		['a mobile phone', 'LU', 'Marc, 621 12 34 56', '621123456']
	])('%s in %s', (_what, country, text, number) => {
		expect(found(country, text)).toEqual([number]);
	});

	it.each([
		['a number no phone word names', 'LU', 'Il y a 4796 1234 habitants'],
		['a phone word further away', 'LU', 'Les téléphones vendus en 2026: 4796 1234'],
		['an amount', 'LU', 'Budget 621 123 456'],
		['an amount in Italy', 'IT', 'Bilancio 333 123 456'],
		['a date with spaces', 'IT', 'Aggiornato il 06 12 2026'],
		['a date with slashes', 'IT', 'Aggiornato il 06/12/2026'],
		['a price', 'IT', '333 123 4567 €'],
		['an order number', 'IT', 'Order 06 1234 5678'],
		['a start no public number has', 'LU', 'Tél. 04796 1234'],
		['too many digits', 'IT', 'Tel. 06 1234 567890'],
		['digits without a separator', 'IT', 'Codice 0612345678'],
		['a VAT number', 'IT', 'P. IVA 06 1234 5678'],
		['an emergency number', 'IT', 'Tel. 1 1 2'],
		['two emergency numbers', 'IT', 'Tel. 113 / 118'],
		['two emergency numbers without a slash', 'IT', 'Tel. 112 118'],
		['three emergency numbers', 'PL', 'Tel. 997 998 999'],
		['an emergency number before another', 'LU', 'Tél. 112 / 4796 12'],
		['an emergency number after another', 'LU', 'Tél. 4796 1234 / 112'],
		['an emergency number after a German number', 'DE', 'Feuerwehr 030 23125 / 112'],
		['a German number', 'LU', 'Tél. 030 23125000']
	])('%s stays text in %s', (_what, country, text) => {
		expect(found(country, text)).toEqual([]);
	});

	it('never makes a link of an emergency number or a help line', () => {
		for (const country of ['IT', 'LU'])
			for (const n of of(country).emergency_and_help!)
				for (const spaced of [n.replace(/(.{2})(?=.)/g, '$1 '), n.replace(/(.{3})(?=.)/g, '$1 ')])
					expect(found(country, `Tel. ${spaced}`), spaced).toEqual([]);
	});
});
