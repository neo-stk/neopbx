// @vitest-environment node
/**
 * In a git checkout the build uses the kit at the commit the checkout pins: a
 * kit left behind by a git pull is brought there, a kit with commits of its
 * own past the pin or with changes stops the build with what to run, a kit
 * whose commit is staged with git add is built as it is, and a folder without
 * git is built as it is.
 */
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ensureKit } from '../../vite-plugins/kit.ts';

const env = {
	...process.env,
	GIT_AUTHOR_NAME: 'test',
	GIT_AUTHOR_EMAIL: 'test@localhost',
	GIT_COMMITTER_NAME: 'test',
	GIT_COMMITTER_EMAIL: 'test@localhost',
	// submodules from a local path
	GIT_CONFIG_COUNT: '1',
	GIT_CONFIG_KEY_0: 'protocol.file.allow',
	GIT_CONFIG_VALUE_0: 'always'
};
let root = '';

function git(cwd: string, ...args: string[]): string {
	return execFileSync('git', args, { cwd, env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
}

function commit(dir: string, file: string, text: string): string {
	fs.writeFileSync(path.join(dir, file), text);
	git(dir, 'add', '.');
	git(dir, 'commit', '-qm', text);
	return git(dir, 'rev-parse', 'HEAD');
}

/** A kit repository and a product whose web-ui/kit pins its second commit, cloned with the kit at its first. */
function setup(): { kit: string; product: string; first: string; second: string } {
	const kit = path.join(root, 'ui');
	fs.mkdirSync(kit);
	git(kit, 'init', '-q');
	const first = commit(kit, 'package.json', '{"v":1}');
	const upstream = path.join(root, 'upstream');
	fs.mkdirSync(path.join(upstream, 'web-ui'), { recursive: true });
	git(upstream, 'init', '-q');
	git(upstream, 'submodule', 'add', '-q', kit, 'web-ui/kit');
	git(upstream, 'commit', '-qm', 'pin v1');
	const product = path.join(root, 'product');
	git(root, 'clone', '-q', '--recurse-submodules', upstream, product);
	const second = commit(kit, 'package.json', '{"v":2}');
	git(path.join(upstream, 'web-ui', 'kit'), 'pull', '-q');
	git(upstream, 'commit', '-qam', 'pin v2');
	git(product, 'pull', '-q');
	return { kit, product, first, second };
}

beforeEach(() => {
	root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'kit-pin-')));
	for (const [key, value] of Object.entries(env)) if (value !== undefined) vi.stubEnv(key, value);
});

afterEach(() => {
	vi.unstubAllEnvs();
	fs.rmSync(root, { recursive: true, force: true });
});

test('a kit a git pull left behind is brought to the pinned commit', () => {
	const { product, first, second } = setup();
	const dir = path.join(product, 'web-ui', 'kit');
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(first);
	ensureKit(dir);
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(second);
	expect(fs.readFileSync(path.join(dir, 'package.json'), 'utf8')).toBe('{"v":2}');
}, 30_000);

test('a kit with commits of its own past the pin stops the build', () => {
	const { product, second } = setup();
	const dir = path.join(product, 'web-ui', 'kit');
	git(dir, 'checkout', '-q', second);
	const own = commit(dir, 'package.json', '{"v":"mine"}');
	expect(() => ensureKit(dir)).toThrow(
		`web-ui/kit is at ${own.slice(0, 9)}, the checkout pins ${second.slice(0, 9)} (the kit has commits past the pin): ` +
			'run "git submodule update --init web-ui/kit", or "git add web-ui/kit" to pin the kit you have'
	);
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(own);
}, 30_000);

test('an old kit with changes stops the build and keeps them', () => {
	const { product, first } = setup();
	const dir = path.join(product, 'web-ui', 'kit');
	fs.writeFileSync(path.join(dir, 'package.json'), '{"v":"editing"}');
	expect(() => ensureKit(dir)).toThrow('(the kit has changes)');
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(first);
	expect(fs.readFileSync(path.join(dir, 'package.json'), 'utf8')).toBe('{"v":"editing"}');
}, 30_000);

test('a kit branch staged with git add is built as it is', () => {
	const { product, second } = setup();
	const dir = path.join(product, 'web-ui', 'kit');
	git(dir, 'checkout', '-q', second);
	const branch = commit(dir, 'package.json', '{"v":"branch"}');
	expect(() => ensureKit(dir)).toThrow('(the kit has commits past the pin)');
	git(product, 'add', 'web-ui/kit');
	expect(() => ensureKit(dir)).not.toThrow();
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(branch);
}, 30_000);

test('a kit at the pinned commit, and one in a folder without git, are left alone', () => {
	const { product, second } = setup();
	const dir = path.join(product, 'web-ui', 'kit');
	ensureKit(dir);
	expect(() => ensureKit(dir)).not.toThrow();
	expect(git(dir, 'rev-parse', 'HEAD')).toBe(second);
	// the release's source archive: the kit's files, no git anywhere
	const plain = path.join(root, 'plain', 'web-ui', 'kit');
	fs.mkdirSync(plain, { recursive: true });
	fs.writeFileSync(path.join(plain, 'package.json'), '{"v":1}');
	expect(() => ensureKit(plain)).not.toThrow();
	expect(fs.readFileSync(path.join(plain, 'package.json'), 'utf8')).toBe('{"v":1}');
}, 30_000);
