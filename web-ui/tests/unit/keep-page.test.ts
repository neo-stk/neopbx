// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, test } from 'vitest';

/** The app's source files, without the kit */
function sources(dir: string): string[] {
	return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
		const path = join(dir, e.name);
		if (e.isDirectory()) return sources(path);
		return /\.(svelte|ts)$/.test(e.name) ? [path] : [];
	});
}

describe('a page with unsaved changes', () => {
	// A page that asks before the browser leaves it has changes a reload
	// would lose: it also keeps the page from loading again by itself
	// when its code did not arrive (hooks.client.ts, #1908)
	test('that warns on leaving keeps the page', () => {
		const files = sources('src').filter((f) => !f.endsWith('hooks.client.ts'));
		const warns = files.filter((f) => /warnOnLeave\(|'beforeunload'/.test(readFileSync(f, 'utf8')));
		expect(warns.length).toBeGreaterThan(3);
		const missing = warns.filter((f) => !readFileSync(f, 'utf8').includes('keepPage()'));
		expect(missing, 'pages that warn on leaving without keepPage()').toEqual([]);
	});
});
