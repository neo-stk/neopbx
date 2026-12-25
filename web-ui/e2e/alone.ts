/**
 * Tests of several files that cannot run at the same time, because they
 * change or count something a server has once: the calls that are up, the
 * list of desk phones. Playwright runs the files side by side and keeps only
 * the tests of one file in order. Tests of one file need `mode: 'serial'`
 * and not this.
 *
 * In a test: `await alone('desk phones')` (the fixture in fixtures.ts), held
 * until the test ends. For a whole file: holdAlone() in beforeAll, and what
 * it answers at the end of afterAll.
 */
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/** How long a test waits for the others: the longest file that holds something takes two minutes */
export const ALONE_WAIT = 240_000;

/** Whether the worker with this process id is still there */
function runs(pid: number): boolean {
	try {
		process.kill(pid, 0);
		return true;
	} catch (e) {
		return (e as NodeJS.ErrnoException).code === 'EPERM';
	}
}

/** Waits until no other worker holds `what` and answers how to give it back */
export async function holdAlone(what: string): Promise<() => void> {
	const key = createHash('sha256')
		.update(`${process.env.NEOPBX_URL ?? ''} ${what}`)
		.digest('hex')
		.slice(0, 16);
	const file = path.join(os.tmpdir(), `neopbx-e2e-${key}.lock`);
	const until = Date.now() + ALONE_WAIT;
	for (;;) {
		try {
			fs.writeFileSync(file, String(process.pid), { flag: 'wx' });
			return () => fs.rmSync(file, { force: true });
		} catch (e) {
			if ((e as NodeJS.ErrnoException).code !== 'EEXIST') throw e;
		}
		try {
			// A worker that was stopped gave nothing back
			const holder = Number(fs.readFileSync(file, 'utf8'));
			if (holder && !runs(holder)) fs.rmSync(file, { force: true });
		} catch (e) {
			// It was given back just now
			if ((e as NodeJS.ErrnoException).code !== 'ENOENT') throw e;
		}
		if (Date.now() > until)
			throw new Error(`Another test held "${what}" for ${ALONE_WAIT / 1000} s (${file})`);
		await new Promise((done) => setTimeout(done, 100));
	}
}
