// @vitest-environment node
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { PINNED, changed, withoutReports } from '../../vite-plugins/mediapipe.ts';

const root = path.resolve(import.meta.dirname, '../..');
const bundle = () =>
	fs.readFileSync(path.join(root, 'node_modules/@mediapipe/tasks-vision/vision_bundle.mjs'), 'utf8');

test('the installed files are the ones pinned, and any other is named', () => {
	expect(changed(root)).toEqual([]);
	const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mediapipe-'));
	fs.writeFileSync(path.join(dir, 'a'), 'other');
	const [sum] = Object.values(PINNED);
	expect(changed(dir, { a: sum!, b: sum! })).toEqual(['a', 'b']);
	fs.rmSync(dir, { recursive: true });
});

test('the library is left without an address to report to or a timer for it', () => {
	expect(bundle()).toMatch(/https:\/\/\w/);
	const code = withoutReports(bundle());
	expect(code).not.toMatch(/https?:\/\//);
	expect(code).not.toContain('setInterval');
});

test('a library that looks different fails the build', () => {
	expect(() => withoutReports(bundle().replace('v1/log', 'v2/log'))).toThrow('looks different');
	expect(() => withoutReports(bundle() + bundle())).toThrow('looks different');
});
