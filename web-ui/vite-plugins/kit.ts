/**
 * The shared UI kit is the git submodule web-ui/kit (neodeskapp/ui). A
 * checkout without it (git worktree add, a clone without
 * --recurse-submodules) gets it here, before Vite, vitest or svelte-kit
 * sync read a single import; when that fails, the one line says what to run.
 *
 * In a git checkout the kit must also be at the commit the checkout pins: a
 * git pull moves the pin, not the kit. An older kit is brought there the same
 * way; a kit with commits of its own past the pin, or with changes, stops
 * the build with what to run. A folder that is no git checkout (the
 * release's source archive, a Docker build) is built with the kit it holds.
 */
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

export const KIT_DIR = path.resolve(import.meta.dirname, '..', 'kit');

/** git's output, or null when it failed. */
function git(cwd: string, ...args: string[]): string | null {
	try {
		return execFileSync('git', args, { cwd, stdio: ['ignore', 'pipe', 'ignore'], encoding: 'utf8' }).trim();
	} catch {
		return null;
	}
}

/** Whether the folder is the top of a git checkout of its own; git writes C:/... on Windows */
function ownCheckout(dir: string): boolean {
	const top = git(dir, 'rev-parse', '--show-toplevel');
	try {
		return !!top && fs.realpathSync(top) === fs.realpathSync(dir);
	} catch {
		return false;
	}
}

export function ensureKit(dir: string = KIT_DIR): void {
	const parent = path.dirname(dir);
	const name = path.relative(parent, dir);
	if (!fs.existsSync(path.join(dir, 'package.json'))) {
		git(parent, 'submodule', 'update', '--init', '--', name);
		if (!fs.existsSync(path.join(dir, 'package.json')))
			throw new Error(
				'web-ui/kit is missing: run "git submodule update --init web-ui/kit" in the repository'
			);
		return;
	}
	const pinned = /^160000 ([0-9a-f]{40}) /.exec(git(parent, 'ls-files', '--stage', '--', name) ?? '')?.[1];
	// No pin (no git checkout), or a kit folder that is no checkout of its own
	if (!pinned || !ownCheckout(dir)) return;
	const have = git(dir, 'rev-parse', 'HEAD');
	if (have === pinned) return;
	const stop = (why: string) =>
		new Error(
			`web-ui/kit is at ${have?.slice(0, 9)}, the checkout pins ${pinned.slice(0, 9)} (${why}): ` +
				'run "git submodule update --init web-ui/kit", or "git add web-ui/kit" to pin the kit you have'
		);
	if (have && git(dir, 'merge-base', '--is-ancestor', pinned, have) !== null)
		throw stop('the kit has commits past the pin');
	if (git(dir, 'status', '--porcelain')) throw stop('the kit has changes');
	git(parent, 'submodule', 'update', '--init', '--', name);
	if (git(dir, 'rev-parse', 'HEAD') !== pinned) throw stop('fetching the pinned commit failed');
	console.warn(`web-ui/kit moved from ${have?.slice(0, 9)} to the pinned ${pinned.slice(0, 9)}`);
}
