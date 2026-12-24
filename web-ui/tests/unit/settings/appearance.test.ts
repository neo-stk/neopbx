// @vitest-environment node
/**
 * Settings › Appearance without DOM: values from the recorded answer, the
 * request with the changed fields, the contrast warnings of what the
 * values would show, and the checks of a picked file.
 */
import { expect, test } from 'vitest';
import type { Appearance } from '../../../src/lib/api/appearance.ts';
import {
	appearanceChange,
	appearanceValues,
	baseColors,
	freeName,
	pictureProblem,
	previewProblems,
	themeProblems,
	toBase64
} from '../../../src/lib/settings/appearance.ts';
import fixture from '../../fixtures/settings/appearance.json';

const a = fixture.data as Appearance;

test('the values from the answer and only the changed fields back', () => {
	const v = appearanceValues(a);
	expect(v.theme_id).toBe('');
	expect(v.theme_mode).toBe('system');
	expect(
		appearanceChange({ ...v, app_name: ' Fernhill Phone ', theme_id: '1' }, ['app_name', 'theme_id'])
	).toEqual({ app_name: 'Fernhill Phone', theme_id: '1' });
});

test('the colours the values would show: the chosen theme, else the built-in', () => {
	expect(baseColors(a, '').light.accentBlue).toBe('#1b62cf');
	expect(baseColors(a, '1').light.accentBlue).toBe('#0b5c2e');
	expect(baseColors(a, 'gone').light.accentBlue).toBe('#1b62cf');
});

test('an accent that reads passes, a pale one names its pairs in the right theme', () => {
	const v = appearanceValues(a);
	expect(previewProblems(a, v)).toEqual([]);
	expect(previewProblems(a, { ...v, accent_light: '#0b5c2e' })).toEqual([]);
	const pale = previewProblems(a, { ...v, accent_light: '#9ec5ff' });
	expect(pale.length).toBeGreaterThan(0);
	expect(pale.every((p) => p.theme === 'light')).toBe(true);
	expect(pale.some((p) => p.front === '--accent' && p.back === '--bg')).toBe(true);
	const navy = previewProblems(a, { ...v, accent_dark: '#1b2a4a' });
	expect(navy.every((p) => p.theme === 'dark')).toBe(true);
});

test("a theme's problems in both palettes", () => {
	const th = a.themes[0]!;
	expect(themeProblems(th.light, th.dark)).toEqual([]);
	const problems = themeProblems({ ...th.light, textSecondary: '#b0b6b8' }, th.dark);
	expect(problems.some((p) => p.theme === 'light' && p.front === '--text-muted')).toBe(true);
});

test('a picked file: the type and the size the server takes', () => {
	expect(pictureProblem('logo', { type: 'image/webp', size: 1000 })).toBe('');
	expect(pictureProblem('favicon', { type: 'image/jpeg', size: 1000 })).toBe('type');
	expect(pictureProblem('favicon', { type: 'image/png', size: 128 * 1024 + 1 })).toBe('size');
	expect(pictureProblem('logo', { type: 'image/gif', size: 10 })).toBe('type');
});

test('a free name for a new theme', () => {
	expect(freeName('My theme', a.themes)).toBe('My theme');
	expect(freeName('fernhill green', a.themes)).toBe('fernhill green (2)');
});

test('base64 of a file, also past the chunk size', async () => {
	const bytes = new Uint8Array(70000).map((_, i) => i % 251);
	const text = await toBase64(new Blob([bytes]));
	expect(Buffer.from(text, 'base64').equals(Buffer.from(bytes))).toBe(true);
});
