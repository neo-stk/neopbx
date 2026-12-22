import { describe, expect, it } from 'vitest';
import { findNumbers, numberInSelection, type Plan } from '../../src/detect.ts';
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
		expect(numberInSelection('+49 (0)30 23125-000', DE, plans)).toBe('+493023125000');
	});

	it('is no number when it holds words', () => {
		expect(numberInSelection('call me at 202', DE, plans)).toBeNull();
		expect(numberInSelection('', DE, plans)).toBeNull();
	});
});
