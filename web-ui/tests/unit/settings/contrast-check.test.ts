// @vitest-environment node
/**
 * The browser's contrast check finds exactly the pairs the server's does,
 * for every palette of neopbx-server/console/branding/testdata/
 * contrast-cases.json (written by the Go check). A change to either side
 * that the other lacks fails here or in TestContrastCasesFile.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import {
	check,
	derive,
	onAccent,
	parseColor,
	problemsOf,
	ratio,
	withAccent,
	type Palette
} from '../../../src/lib/settings/contrast.ts';

interface Case {
	name: string;
	theme: 'light' | 'dark';
	palette: Palette;
	accent: string;
	problems: string[];
}

const cases = JSON.parse(
	fs.readFileSync(
		path.resolve(__dirname, '../../../../neopbx-server/console/branding/testdata/contrast-cases.json'),
		'utf8'
	)
) as Case[];

const found = (c: Case) =>
	check(c.theme, withAccent(derive(c.palette, c.theme === 'dark'), c.accent, c.theme === 'dark'))
		.map((p) => `${p.front} on ${p.back}`)
		.sort();

describe('the same pairs as the server', () => {
	test.each(cases.map((c) => [c.name, c] as const))('%s', (_name, c) => {
		expect(found(c)).toEqual([...c.problems].sort());
	});
});

test('the cases pass and fail, so the comparison means something', () => {
	expect(cases.filter((c) => c.problems.length === 0).length).toBeGreaterThanOrEqual(2);
	expect(cases.filter((c) => c.problems.length > 0).length).toBeGreaterThanOrEqual(4);
});

test('the text on the accent is white on a deep accent and near black on a pale one', () => {
	expect(onAccent(derive({ accentBlue: '#0b5c2e' }, false))).toBe('#ffffff');
	expect(onAccent(derive({ accentBlue: '#9ec5ff' }, false))).toBe('#0c1b1e');
});

test("a colour's own problems: the accent's include the focus ring", () => {
	const light = cases.find((c) => c.name === 'pale accent')!;
	const problems = check('light', withAccent(derive(light.palette, false), light.accent, false));
	expect(problemsOf('accentBlue', problems).some((p) => p.front === '--focus')).toBe(true);
	expect(problemsOf('textPrimary', problems)).toEqual([]);
});

test('the colour reader and the ratio', () => {
	expect(parseColor('#abc')).toEqual([170, 187, 204, 1]);
	expect(parseColor('rgba(27, 98, 207, 0.15)')).toEqual([27, 98, 207, 0.15]);
	expect(parseColor('red')).toBeNull();
	expect(ratio([0, 0, 0, 1], [255, 255, 255, 1])).toBeCloseTo(21, 0);
});
