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
	selected: [string, 'call' | 'fill', string][];
	paste: [string, string][];
	pasteRefused: string[];
	offer: [string, string][];
	offerRefused: string[];
};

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

	it('the dial shortcut calls only the number that is meant', () => {
		for (const [input, does, want] of cases.selected)
			expect(selectedNumber(input), input).toEqual({ [does]: want });
		for (const [input, want] of cases.several)
			expect(selectedNumber(input), input).toEqual({
				choose: want.map(([number, fax]) => ({ number, fax }))
			});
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
