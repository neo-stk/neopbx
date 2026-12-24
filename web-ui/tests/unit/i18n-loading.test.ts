// @vitest-environment node
/**
 * "Loading the console" is announced before the console's strings load, so
 * the console carries it in every language itself (#635): the table holds
 * every language file's text, and the start picks the saved language, else
 * the browser's.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import {
	LOADING_CONSOLE,
	RATE_LIMITED,
	RATE_LIMITED_ADDRESS,
	UNREACHABLE,
	loadingConsoleText,
	rateLimitedText,
	unreachableText
} from '../../src/lib/i18n/loading.ts';

const langDir = path.resolve(__dirname, '../../../neopbx-server/console/static/files/lang');

describe('Loading the console before the strings load', () => {
	test('the table has every language file and its text', () => {
		const files = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
		const want: Record<string, string> = {};
		for (const f of files)
			want[f.slice(0, -5)] = JSON.parse(fs.readFileSync(path.join(langDir, f), 'utf8')).shell.loading_console;
		expect(LOADING_CONSOLE).toEqual(want);
	});

	test('the saved language wins, then the browser languages, then English', () => {
		expect(loadingConsoleText('de', ['fr-FR'])).toBe('Die Konsole wird geladen');
		expect(loadingConsoleText(null, ['de-AT', 'en'])).toBe('Die Konsole wird geladen');
		expect(loadingConsoleText(null, ['xx', 'pt-BR'])).toBe('A carregar a consola');
		expect(loadingConsoleText(null, ['zh-Hant-TW'])).toBe('正在載入主控台');
		expect(loadingConsoleText(null, ['zh-CN'])).toBe('正在加载控制台');
		expect(loadingConsoleText(null, ['xx'])).toBe('Loading the console');
		expect(loadingConsoleText('', [])).toBe('Loading the console');
	});

	test('a start the rate limit refused says so in every language, also before the strings load (#802)', () => {
		const files = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
		const want: Record<string, string> = {};
		for (const f of files)
			want[f.slice(0, -5)] = JSON.parse(fs.readFileSync(path.join(langDir, f), 'utf8')).shell.rate_limited;
		expect(RATE_LIMITED).toEqual(want);
		expect(rateLimitedText(null, ['de-DE'], 30)).toBe(
			'Der Server lehnt Anfragen kurz ab: Von deinem Konto kamen zu viele. Nächster Versuch in 30 s.'
		);
		expect(rateLimitedText(null, ['xx'], 5)).toContain('Next try in 5 s.');
	});

	test('a refusal that counted a network address names the address, not the account (#893)', () => {
		const files = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
		const want: Record<string, string> = {};
		for (const f of files)
			want[f.slice(0, -5)] = JSON.parse(
				fs.readFileSync(path.join(langDir, f), 'utf8')
			).shell.rate_limited_address;
		expect(RATE_LIMITED_ADDRESS).toEqual(want);
		expect(rateLimitedText(null, ['de-DE'], 30, true)).toContain('Netzwerkadresse');
		expect(rateLimitedText(null, ['de-DE'], 30, true)).not.toContain('Konto');
		expect(rateLimitedText(null, ['xx'], 5, true)).toBe(
			'The server refuses requests for a moment: too many came from your network address, which other people may share. Next try in 5 s.'
		);
	});

	test('a start without an answer from the server says so in every language (#974)', () => {
		const files = fs.readdirSync(langDir).filter((f) => f.endsWith('.json'));
		const want: Record<string, string> = {};
		for (const f of files)
			want[f.slice(0, -5)] = JSON.parse(fs.readFileSync(path.join(langDir, f), 'utf8')).shell.unreachable;
		expect(UNREACHABLE).toEqual(want);
		expect(unreachableText(null, ['de-DE'], 10)).toBe(
			'Der Server ist nicht erreichbar. Nächster Versuch in 10 s.'
		);
	});
});
