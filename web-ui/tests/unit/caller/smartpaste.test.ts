// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import {
	EMERGENCY,
	looked,
	pastedNumbers,
	selectedNumber,
	smartPasteNumbers
} from '#lib/caller/smartpaste.ts';

/** The cases the phone app's smart paste is tested with too (#973) */
const cases = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../fixtures/smart-paste.json'), 'utf8')
) as {
	several: [string, [string, boolean][]][];
	notSeveral: [string, string][];
	reads: {
		home: string;
		text: string;
		paste: string | null;
		shortcut: { call: string } | { fill: string };
		tel?: string | null;
	}[];
	paste: [string, string][];
	pasteRefused: string[];
	offer: [string, string][];
	offerRefused: string[];
};

const countries = path.resolve(__dirname, '../../../../neopbx-server/numbering/countries');
const helpAt = (country: string) =>
	new Set(
		(
			JSON.parse(fs.readFileSync(path.join(countries, `${country.toLowerCase()}.json`), 'utf8')) as {
				emergency: { numbers: string[] };
			}
		).emergency.numbers
	);

const one = (number: string) => [{ number, fax: false }];

describe('smart paste, the same rules as the phone app', () => {
	it('knows every emergency number of the number plans (#1284)', () => {
		const dir = path.resolve(__dirname, '../../../../neopbx-server/numbering/countries');
		const missed = fs
			.readdirSync(dir)
			.filter((f) => f.endsWith('.json'))
			.flatMap(
				(f) =>
					(JSON.parse(fs.readFileSync(path.join(dir, f), 'utf8')) as { emergency: { numbers: string[] } })
						.emergency.numbers
			)
			.filter((n) => !EMERGENCY.has(n));
		expect(missed).toEqual([]);
	});

	it('Paste takes a number written any way people write one', () => {
		for (const [input, want] of cases.paste) expect(pastedNumbers(input), input).toEqual(one(want));
	});

	it('gives every number of a text with several, and names the fax (#1037)', () => {
		for (const [input, want] of cases.several) {
			const all = want.map(([number, fax]) => ({ number, fax }));
			expect(pastedNumbers(input), input).toEqual(all);
			expect(smartPasteNumbers(input), input).toEqual(all);
		}
		for (const [input, want] of cases.notSeveral) expect(pastedNumbers(input), input).toEqual(one(want));
	});

	it('reads a long pasted text once, not again at every gap', () => {
		for (const text of ['1 - ', '030 / ', '1\n', '( 0'].map((t) => t.repeat(4000 / t.length))) {
			looked.at = 0;
			pastedNumbers(text);
			// Each character once, and up to 40 after each gap
			expect(looked.at, JSON.stringify(text.slice(0, 6))).toBeLessThan(text.length * 25);
		}
	});

	it('reads a text the same in Paste, for the dial shortcut and as a link', () => {
		for (const { home, text, paste, shortcut, tel } of cases.reads) {
			const help = helpAt(home);
			const at = `${home}: ${text}`;
			expect(pastedNumbers(text, help), at).toEqual(paste === null ? [] : one(paste));
			expect(selectedNumber(text, help), at).toEqual(shortcut);
			if (tel !== undefined)
				expect(pastedNumbers('tel:' + text, help), at).toEqual(tel === null ? [] : one(tel));
		}
	});

	it('the dial shortcut shows several numbers to pick from, and cuts a long text at a word', () => {
		for (const [input, want] of cases.several)
			expect(selectedNumber(input), input).toEqual({
				choose: want.map(([number, fax]) => ({ number, fax }))
			});
		expect(selectedNumber('202 '.repeat(40))).toEqual({ fill: Array(15).fill('202').join(' ') });
	});

	it('the dial shortcut calls every form of an emergency number the server takes, alone', () => {
		const forms = JSON.parse(
			fs.readFileSync(path.resolve(countries, '../testdata/emergency_forms.json'), 'utf8')
		) as Record<string, Record<string, string>>;
		const refused = Object.entries(forms).flatMap(([home, list]) =>
			Object.keys(list).filter((form) => !('call' in selectedNumber(form, helpAt(home))))
		);
		expect(refused).toEqual([]);
	});

	it('gives at most six', () => {
		const many = Array.from({ length: 9 }, (_, i) => `030 23125 41${i}`).join(', ');
		expect(pastedNumbers(many)).toHaveLength(6);
	});

	it('Paste refuses what is no phone number', () => {
		for (const input of cases.pasteRefused) expect(pastedNumbers(input), input).toEqual([]);
	});

	it('the dial pad offers a clear phone number by itself', () => {
		for (const [input, want] of cases.offer) expect(smartPasteNumbers(input), input).toEqual(one(want));
	});

	it('and never a sign-in code, a date, a link or a short number', () => {
		for (const input of cases.offerRefused) expect(smartPasteNumbers(input), input).toEqual([]);
	});
});
