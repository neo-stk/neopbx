// @vitest-environment node
/**
 * The audit log page names every area and target the server writes
 * (neopbx-server/console, the literal action at each audit call), so no
 * entry shows a raw word and the area filter offers every area (#147).
 */
import fs from 'node:fs';
import path from 'node:path';
import { expect, test } from 'vitest';
import { AUDIT_AREA_KEY, TARGET_KEY } from '../../../src/lib/people/labels.ts';

const console_ = path.resolve(__dirname, '../../../../neopbx-server/console');

function goFiles(dir: string, out: string[] = []): string[] {
	for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
		const full = path.join(dir, e.name);
		if (e.isDirectory()) goFiles(full, out);
		else if (e.name.endsWith('.go') && !e.name.endsWith('_test.go')) out.push(full);
	}
	return out;
}

const code = goFiles(console_).map((f) => fs.readFileSync(f, 'utf8'));
const areas = new Set(
	code.flatMap((c) => [...c.matchAll(/(?:Action: |h\.audit\(r, )"([a-z_]+)\.[a-z_]+"/g)].map((m) => m[1]!))
);
const targets = new Set(code.flatMap((c) => [...c.matchAll(/TargetType: "([a-z_]+)"/g)].map((m) => m[1]!)));

test('the scan finds the areas and targets the server writes', () => {
	expect([...areas]).toEqual(expect.arrayContaining(['account', 'settings', 'pbx']));
	expect([...targets]).toEqual(expect.arrayContaining(['account', 'asterisk', 'theme']));
});

test('every area the server writes has a label', () => {
	expect([...areas].filter((a) => !AUDIT_AREA_KEY[a]).sort()).toEqual([]);
});

test('every target type the server writes has a label', () => {
	expect([...targets].filter((t) => !TARGET_KEY[t]).sort()).toEqual([]);
});
