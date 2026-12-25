// @vitest-environment node
/**
 * Playwright loads every spec in e2e/ in plain Node, without the Svelte
 * compiler. A module a spec imports from src/ must therefore not reach a
 * .svelte or .svelte.ts file through its imports: runes like $state are
 * not defined there, and every e2e shard stops before its first test.
 * This follows the value imports (type-only imports are erased) from each
 * spec through src/ and names the chain that reaches Svelte.
 */
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { dirname, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, test } from 'vitest';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const LIB = join(ROOT, 'src/lib');

/** The nearest package.json above a file that has an imports map: web-ui's, or the kit's (web-ui/kit) */
function importsOf(file: string): { dir: string; imports: Record<string, string> } {
	for (let dir = dirname(file); dir !== dirname(dir); dir = dirname(dir)) {
		const pkg = join(dir, 'package.json');
		if (!existsSync(pkg)) continue;
		const imports = (JSON.parse(readFileSync(pkg, 'utf8')) as { imports?: Record<string, string> }).imports;
		if (imports) return { dir, imports };
	}
	return { dir: ROOT, imports: {} };
}

/** A #-specifier as Node and Vite resolve it: the exact key, else the longest pattern before its * */
export function resolveHash(spec: string, from: string): string | null {
	const { dir, imports } = importsOf(from);
	if (imports[spec]) return join(dir, imports[spec]);
	let best: [string, string] | null = null;
	for (const [key, target] of Object.entries(imports)) {
		if (!key.endsWith('*') || !spec.startsWith(key.slice(0, -1))) continue;
		if (!best || key.length > best[0].length) best = [key, target];
	}
	return best ? join(dir, best[1].replace('*', spec.slice(best[0].length - 1))) : null;
}

/** The modules a file imports at run time, as paths; packages are left out */
export function valueImports(file: string, source: string): string[] {
	const out: string[] = [];
	const re = /^\s*(?:import|export)\s+(type\s+)?(?:[^'";]*?\s+from\s+)?['"]([^'"]+)['"]/gm;
	for (const m of source.matchAll(re)) {
		const [, typeOnly, spec] = m;
		if (typeOnly || !spec) continue;
		let path: string;
		if (spec.startsWith('#')) {
			const found = resolveHash(spec, file);
			if (!found) throw new Error(`${file}: ${spec} is in no imports map`);
			path = found;
		} else if (spec.startsWith('.')) path = resolve(dirname(file), spec);
		else continue;
		if (!existsSync(path) && existsSync(path + '.ts')) path += '.ts';
		out.push(path);
	}
	return out;
}

/** The import chain from file to the first Svelte module, or null */
export function svelteChain(file: string, seen = new Set<string>()): string[] | null {
	if (file.endsWith('.svelte') || file.endsWith('.svelte.ts')) return [file];
	if (seen.has(file) || !existsSync(file)) return null;
	seen.add(file);
	for (const next of valueImports(file, readFileSync(file, 'utf8'))) {
		const chain = svelteChain(next, seen);
		if (chain) return [file, ...chain];
	}
	return null;
}

describe('what the e2e specs import from src', () => {
	const specs = readdirSync(join(ROOT, 'e2e'), { recursive: true })
		.map(String)
		.filter((f) => f.endsWith('.ts'))
		.map((f) => join(ROOT, 'e2e', f));

	test('finds the specs', () => {
		expect(specs.length).toBeGreaterThan(0);
	});

	test.each(specs.map((s) => [relative(ROOT, s), s]))('%s stays outside Svelte', (_, spec) => {
		const chain = svelteChain(spec);
		expect(chain?.map((f) => relative(ROOT, f)).join(' -> ') ?? null).toBeNull();
	});

	test('the check sees a rune module behind a plain one', () => {
		// format.ts (in the shared UI kit) imports i18n.svelte.ts
		const format = resolveHash('#lib/i18n/format.ts', join(LIB, 'index.ts'));
		expect(format && svelteChain(format)?.map((f) => relative(ROOT, f).split(sep).join('/'))).toEqual([
			'kit/src/lib/i18n/format.ts',
			'kit/src/lib/i18n/i18n.svelte.ts'
		]);
		expect(valueImports('/x/a.ts', "import type { A } from './b.ts';\nimport { c } from './c.ts';")).toEqual([
			resolve('/x/c.ts')
		]);
	});

	test('#lib paths follow the imports map: the kit for its files, src/lib for the rest', () => {
		const from = join(LIB, 'index.ts');
		expect(resolveHash('#lib/ui/Button.svelte', from)).toBe(join(ROOT, 'kit/src/lib/ui/Button.svelte'));
		expect(resolveHash('#lib/api/client.ts', from)).toBe(join(ROOT, 'src/lib/api/client.ts'));
		// A spec's #lib import is followed into the kit
		expect(
			valueImports(join(ROOT, 'e2e/x.spec.ts'), "import { formatDate } from '#lib/i18n/format.ts';")
		).toEqual([join(ROOT, 'kit/src/lib/i18n/format.ts')]);
		// Inside the kit, #lib is the kit's own
		expect(resolveHash('#lib/util/display.ts', join(ROOT, 'kit/src/lib/ui/Avatar.svelte'))).toBe(
			join(ROOT, 'kit/src/lib/util/display.ts')
		);
	});
});
