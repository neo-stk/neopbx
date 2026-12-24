// @vitest-environment node
/**
 * The build's version (vite-plugins/version.ts): the same sources give the
 * same one wherever they lie and whenever they were written (#2585), and a
 * changed source or setting another, as the web caller's service worker
 * names its cache after it.
 */
import { mkdirSync, mkdtempSync, rmSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, expect, test } from 'vitest';
import { buildVersion } from '../../vite-plugins/version.ts';

const made: string[] = [];
afterEach(() => made.splice(0).forEach((dir) => rmSync(dir, { recursive: true })));

function tree(files: Record<string, string>, seconds: number): string {
	const root = mkdtempSync(join(tmpdir(), 'build-version-'));
	made.push(root);
	for (const [name, text] of Object.entries(files)) {
		const path = join(root, name);
		mkdirSync(dirname(path), { recursive: true });
		writeFileSync(path, text);
		utimesSync(path, seconds, seconds);
	}
	return root;
}

test('the version follows the sources, not the folder or the clock', () => {
	const files = { 'src/a.ts': 'a', 'static/b.txt': 'b', 'package.json': '{}' };
	const version = buildVersion(tree(files, 1000), ['', '']);
	expect(version).toMatch(/^[0-9a-f]{16}$/);
	expect(buildVersion(tree({ ...files, 'kit/node_modules/x.js': 'x' }, 2000), ['', ''])).toBe(version);
	expect(buildVersion(tree({ ...files, 'static/b.txt': 'c' }, 1000), ['', ''])).not.toBe(version);
	expect(buildVersion(tree(files, 1000), ['/pbx', ''])).not.toBe(version);
});
