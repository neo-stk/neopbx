/**
 * ESLint and Prettier side by side, for local runs (CI runs both in full, without a cache):
 *
 *   node scripts/lint.ts fast      every file, from the cache in .svelte-kit/lint
 *   node scripts/lint.ts changed   the files changed against origin/main, committed or not
 */
import { execFileSync, spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, lstatSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const root = join(import.meta.dirname, '..');
const cache = join(root, '.svelte-kit', 'lint');

/** Drops the cache when the rules or the tools changed: ESLint and Prettier don't see every such change */
function freshCache() {
	const hash = createHash('sha256');
	const rules = readdirSync(join(root, 'eslint-rules')).map((f) => `eslint-rules/${f}`);
	for (const file of [
		'eslint.config.ts',
		'.prettierrc',
		'tsconfig.json',
		'package-lock.json',
		...rules.sort()
	])
		hash.update(`${file}\n`).update(readFileSync(join(root, file)));
	const key = hash.digest('hex');
	const keyFile = join(cache, 'key');
	if (existsSync(keyFile) && readFileSync(keyFile, 'utf8') === key) return;
	rmSync(cache, { recursive: true, force: true });
	mkdirSync(cache, { recursive: true });
	writeFileSync(keyFile, key);
}

function git(...args: string[]): string {
	return execFileSync('git', args, { cwd: root, encoding: 'utf8', maxBuffer: 1 << 28 });
}

/** The files of web-ui that differ from where the branch left origin/main, and the new ones */
function changedFiles(): string[] {
	const base = git('merge-base', 'origin/main', 'HEAD').trim();
	const names =
		git('diff', '--name-only', '--relative', '-z', base) +
		git('ls-files', '--others', '--exclude-standard', '-z');
	const files = [...new Set(names.split('\0'))].filter(Boolean);
	// Not a deleted file, nor the kit's submodule
	return files.filter((f) => lstatSync(join(root, f), { throwIfNoEntry: false })?.isFile());
}

/** Runs a tool of node_modules, prints what it says once it is done and answers whether it passed */
function run(name: string, bin: string, args: string[]): Promise<boolean> {
	return new Promise((resolve) => {
		const child = spawn(process.execPath, [join(root, 'node_modules', bin), ...args], {
			cwd: root,
			env: process.stdout.isTTY ? { FORCE_COLOR: '1', ...process.env } : process.env
		});
		const out: Buffer[] = [];
		child.stdout.on('data', (d: Buffer) => out.push(d));
		child.stderr.on('data', (d: Buffer) => out.push(d));
		child.on('close', (code) => {
			process.stdout.write(`${name}: ${code === 0 ? 'passed' : 'failed'}\n${Buffer.concat(out).toString()}`);
			resolve(code === 0);
		});
	});
}

const eslint = (...args: string[]) => run('ESLint', 'eslint/bin/eslint.js', args);
const prettier = (...args: string[]) => run('Prettier', 'prettier/bin/prettier.cjs', ['--check', ...args]);

async function fast(): Promise<boolean[]> {
	freshCache();
	const cached = (file: string) => [
		'--cache',
		'--cache-strategy',
		'content',
		'--cache-location',
		join(cache, file)
	];
	// Worth their start only while there is no cache
	const workers = existsSync(join(cache, 'eslint')) ? [] : ['--concurrency=2'];
	return Promise.all([eslint('.', ...workers, ...cached('eslint')), prettier('.', ...cached('prettier'))]);
}

async function changed(): Promise<boolean[]> {
	const files = changedFiles();
	// Windows takes no longer command line
	if (files.length > 200) return fast();
	const code = files.filter((f) => /\.([cm]?[jt]s|svelte)$/.test(f));
	console.warn(`${files.length} files changed against origin/main`);
	return Promise.all([
		code.length === 0 || eslint('--no-warn-ignored', ...code),
		files.length === 0 || prettier('--ignore-unknown', ...files)
	]);
}

const modes: Record<string, () => Promise<boolean[]>> = { fast, changed };
const mode = modes[process.argv[2] ?? ''];
if (!mode) {
	console.error('Usage: node scripts/lint.ts fast|changed');
	process.exit(2);
}
if ((await mode()).includes(false)) process.exitCode = 1;
