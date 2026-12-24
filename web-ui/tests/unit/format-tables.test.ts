// @vitest-environment node
/**
 * The tables the console and the server both hold are the same: the default
 * Formats locale of each console language (format.ts against the server's
 * humanize/locales.json) and the minor digits of each currency (currencies.ts
 * against the money package's ISO 4217 table). A currency one side lacks, or
 * counts in other digits, turns an amount into another amount; a language
 * one side lacks gets another locale in the console than in a mail.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { MINOR_DIGITS } from '#lib/i18n/currencies.ts';
import { LANGUAGE_FORMATS } from '#lib/i18n/format.ts';

const server = path.resolve(__dirname, '../../../neopbx-server');

describe('the server tables', () => {
	test('the default Formats locale of each language is the server humanize package’s', () => {
		const locales = JSON.parse(fs.readFileSync(path.join(server, 'humanize/locales.json'), 'utf8')) as {
			languages: Record<string, string>;
		};
		expect(LANGUAGE_FORMATS).toEqual(locales.languages);
	});

	test('the minor digits of each currency are the money package’s', () => {
		const source = fs.readFileSync(path.join(server, 'money/iso4217.go'), 'utf8');
		const table = /var minorDigits = map\[string\]int\{([\s\S]*?)\n\}/.exec(source)?.[1];
		expect(table, 'minorDigits in money/iso4217.go').toBeDefined();
		const digits = Object.fromEntries(
			[...(table ?? '').matchAll(/"([A-Z]{3})":\s*(\d)/g)].map((m) => [m[1], Number(m[2])])
		);
		expect(Object.keys(digits).length).toBeGreaterThan(150);
		expect(MINOR_DIGITS).toEqual(digits);
	});
});
