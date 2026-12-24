// @vitest-environment node
/**
 * A checkout without the kit's submodule (git worktree add makes one) gets
 * it at the first Vite, vitest or svelte-kit sync; when it can't, the one
 * line says what to run.
 */
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { expect, test } from 'vitest';
import { ensureKit, KIT_DIR } from '../../vite-plugins/kit.ts';

test('a kit that is there is left alone', () => {
	expect(() => ensureKit(KIT_DIR)).not.toThrow();
});

test('without the kit and no way to fetch it, one line says what to run', () => {
	const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'no-kit-'));
	try {
		expect(() => ensureKit(path.join(dir, 'kit'))).toThrow(
			'web-ui/kit is missing: run "git submodule update --init web-ui/kit" in the repository'
		);
	} finally {
		fs.rmSync(dir, { recursive: true, force: true });
	}
	// git looks for a repository above the folder first, which takes a while on Windows
}, 20_000);
