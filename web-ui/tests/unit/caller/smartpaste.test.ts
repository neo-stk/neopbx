// @vitest-environment node
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { EMERGENCY, pastedNumber, smartPasteNumber } from '#lib/caller/smartpaste.ts';

/** The cases the phone app's smart paste is tested with too (#973) */
const cases = JSON.parse(
	fs.readFileSync(path.resolve(__dirname, '../../fixtures/smart-paste.json'), 'utf8')
) as {
	paste: [string, string][];
	pasteRefused: string[];
	offer: [string, string][];
	offerRefused: string[];
};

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
		for (const [input, want] of cases.paste) expect(pastedNumber(input), input).toBe(want);
	});

	it('Paste refuses what is no phone number', () => {
		for (const input of cases.pasteRefused) expect(pastedNumber(input), input).toBeNull();
	});

	it('the dial pad offers a clear phone number by itself', () => {
		for (const [input, want] of cases.offer) expect(smartPasteNumber(input), input).toBe(want);
	});

	it('and never a sign-in code, a date, a link or a short number', () => {
		for (const input of cases.offerRefused) expect(smartPasteNumber(input), input).toBeNull();
	});
});
