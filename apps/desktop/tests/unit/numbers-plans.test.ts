import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { cleanNumber, isEmergencyNumber, numberOfLink, PLUS_PREFIXES } from '../../src/numbers.ts';

// The server's number plans: the server decides by them which dialled
// strings are emergency calls.
const plansDir = path.resolve(
	path.dirname(fileURLToPath(import.meta.url)),
	'../../../../neopbx-server/numbering/countries'
);

type Plan = {
	country: string;
	country_code: string;
	international_prefix: string;
	national_prefix: string;
	anonymous_prefixes?: string[];
	emergency: { numbers: string[]; dialled_prefixes?: string[] };
};

const plans: Plan[] = fs
	.readdirSync(plansDir)
	.filter((f) => f.endsWith('.json'))
	.map((f) => JSON.parse(fs.readFileSync(path.join(plansDir, f), 'utf8')) as Plan);

/**
 * Every form in which the server takes an emergency number of a country, as
 * the server's own code writes them (numbering/testdata/emergency_forms.json,
 * which TestEmergencyFormsFileIsCurrent keeps current, #1361).
 */
const formsByCountry = JSON.parse(
	fs.readFileSync(path.resolve(plansDir, '../testdata/emergency_forms.json'), 'utf8')
) as Record<string, Record<string, string>>;

/**
 * How the server reads dialled strings: each country's forms with what
 * phones, links and people add after them, and strings that only look like
 * one, mapped to the number it sends or "" (numbering/testdata/
 * emergency_readings.json, which TestEmergencyReadingsFileIsCurrent keeps
 * current, P157b).
 */
const readingsByCountry = JSON.parse(
	fs.readFileSync(path.resolve(plansDir, '../testdata/emergency_readings.json'), 'utf8')
) as Record<string, Record<string, string>>;

function serverForms(p: Plan): Set<string> {
	return new Set(Object.keys(formsByCountry[p.country]!));
}

describe('cleanNumber and the number plans (#1325)', () => {
	it('takes a plus after the prefixes of the plans', () => {
		expect(plans.length).toBeGreaterThan(0);
		expect(new Set(PLUS_PREFIXES)).toEqual(
			new Set(['#31#', '*31#', ...plans.flatMap((p) => p.anonymous_prefixes ?? [])])
		);
	});

	// An emergency call is never refused (P84): every form the server takes
	// is dialable, also written with spaces ("3651 +33 17").
	for (const p of plans) {
		it(`${p.country}: every emergency form the server takes is dialable`, () => {
			const refused = [...serverForms(p)].flatMap((f) => {
				const spaced = f.split('').join(' ');
				return [...(cleanNumber(f) === f ? [] : [f]), ...(cleanNumber(spaced) === f ? [] : [spaced])];
			});
			expect(refused).toEqual([]);
		});
	}

	it('refuses a plus anywhere else', () => {
		for (const s of ['+', '12+34', '3652+3317', '++4930', '+49+30', '#31#++49112'])
			expect(cleanNumber(s), s).toBeNull();
		expect(cleanNumber('3651 +33 17')).toBe('3651+3317');
		expect(cleanNumber('#31# +49 112')).toBe('#31#+49112');
		expect(numberOfLink('tel:3651+33-17')).toBe('3651+3317');
	});
});

describe('isEmergencyNumber reads a number as the server does (P157b)', () => {
	for (const p of plans) {
		it(`${p.country}: every dialable string of the server's readings`, () => {
			const list = { country: p.country, numbers: p.emergency.numbers, forms: formsByCountry[p.country]! };
			const readings = readingsByCountry[p.country]!;
			const wrong = Object.entries(readings).flatMap(([dialled, asWritten]) => {
				// Tones, URI parameters and letters are no number here: the
				// app takes no such link or selection at all.
				const sent = cleanNumber(dialled);
				if (sent === null) return [];
				// The server gets the cleaned number: "+48 (0) 112 #" as +48112#
				const want = readings[sent] ?? asWritten;
				return isEmergencyNumber(dialled, [list]) === (want !== '')
					? []
					: [`${dialled}: the server says "${want}"`];
			});
			expect(wrong).toEqual([]);
		});
	}
});

describe('cleanNumber keeps the 0 that belongs to the number', () => {
	it('drops "(0)" after +49 and +48, keeps it of a landline in Italy', () => {
		expect(cleanNumber('+49 (0)30 23125000')).toBe('+493023125000');
		expect(cleanNumber('+39 (0)6 1234567')).toBe('+39061234567');
		expect(cleanNumber('+39 (0)333 123 4567')).toBe('+393331234567');
		expect(cleanNumber('+48 (0)90 123 45 67')).toBe('+48901234567');
		// An emergency number behind it is the number, as in the phone app and the extension
		expect(cleanNumber('+352 (0) 113')).toBe('+352113');
		expect(cleanNumber('+39 (0)112')).toBe('+39112');
		expect(cleanNumber('+48 (0) 112')).toBe('+48112');
		expect(
			new Set(
				plans
					.filter((p) => !(p as unknown as { national_prefix?: string }).national_prefix)
					.map((p) => p.country)
			)
		).toEqual(new Set(['CZ', 'DK', 'ES', 'IT', 'LI', 'LU', 'PL']));
	});
});
