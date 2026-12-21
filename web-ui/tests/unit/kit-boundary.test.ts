/**
 * The shared UI kit is the git submodule web-ui/kit (neo-stk/ui). The
 * console's import paths stay as they were: the `imports` map of
 * package.json sends #lib/ui/*, #lib/styles/* and each kit file of the
 * mixed folders into kit/src/lib. This checks that the map and the kit
 * agree, that the kit's packages are the console's, that there is one copy
 * of each kit module at run time, and that NeoPBX's brand sets what the
 * kit leaves to it.
 */
import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { render, screen } from '@testing-library/svelte';
import { describe, expect, test } from 'vitest';

const UI = path.resolve(__dirname, '../..');
const KIT = path.join(UI, 'kit');
const pkg = JSON.parse(fs.readFileSync(path.join(UI, 'package.json'), 'utf8')) as {
	imports: Record<string, string>;
	dependencies: Record<string, string>;
	devDependencies: Record<string, string>;
};
const kitPkg = JSON.parse(fs.readFileSync(path.join(KIT, 'package.json'), 'utf8')) as {
	peerDependencies: Record<string, string>;
};

function files(dir: string): string[] {
	return fs.readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
		const full = path.join(dir, e.name);
		return e.isDirectory() ? files(full) : [full];
	});
}

const kitLib = path.join(KIT, 'src', 'lib');
const kitFiles = files(kitLib).map((f) => path.relative(kitLib, f).split(path.sep).join('/'));
/** Folders the kit owns whole: one pattern each */
const WHOLE = ['ui', 'styles', 'kit'];

describe('the imports map', () => {
	test('every kit file of a mixed folder has its line, so #lib/<path> finds it', () => {
		const missing = kitFiles
			.filter((f) => !WHOLE.includes(f.split('/')[0]!))
			.filter((f) => pkg.imports[`#lib/${f}`] !== `./kit/src/lib/${f}`)
			.map((f) => `"#lib/${f}": "./kit/src/lib/${f}",`);
		expect(missing).toEqual([]);
	});

	test('every line points at a file or folder of the kit that is there', () => {
		const broken = Object.entries(pkg.imports)
			.filter(([key]) => key !== '#lib' && key !== '#lib/*')
			.filter(([, target]) => !fs.existsSync(path.join(UI, target.replace(/\*$/, ''))));
		expect(broken).toEqual([]);
	});

	test('no copy of a kit file is left in src/lib', () => {
		const shadows = kitFiles.filter((f) => fs.existsSync(path.join(UI, 'src', 'lib', f)));
		expect(shadows).toEqual([]);
		for (const dir of WHOLE.filter((d) => d !== 'kit'))
			expect(fs.existsSync(path.join(UI, 'src', 'lib', dir)), `src/lib/${dir}`).toBe(false);
	});
});

describe("the kit's packages", () => {
	test('every package the kit needs is in package.json, at the same version', () => {
		const ours = { ...pkg.dependencies, ...pkg.devDependencies };
		const wrong = Object.entries(kitPkg.peerDependencies)
			.filter(([name, version]) => ours[name] !== version)
			.map(
				([name, version]) => `${name}: the kit needs ${version}, package.json has ${ours[name] ?? 'none'}`
			);
		expect(wrong).toEqual([]);
	});

	test("the kit's imports of Svelte resolve to the console's Svelte", () => {
		const fromKit = createRequire(path.join(kitLib, 'ui', 'Button.svelte')).resolve('svelte/package.json');
		const fromConsole = createRequire(path.join(UI, 'src', 'routes', '+layout.svelte')).resolve(
			'svelte/package.json'
		);
		expect(fromKit).toBe(fromConsole);
		expect(fs.existsSync(path.join(KIT, 'node_modules'))).toBe(false);
	});
});

describe('one copy of each kit module', () => {
	test('the console, the #kit path and the kit itself load the same toast list', async () => {
		const viaLib = await import('#lib/ui/toasts.svelte.ts');
		const viaKit = await import('#kit/ui/toasts.svelte.ts');
		expect(viaLib.toasts).toBe(viaKit.toasts);
		// ToastHost imports the list with the kit's own #lib path
		const ToastHost = (await import('#lib/ui/ToastHost.svelte')).default;
		render(ToastHost);
		viaLib.toast.error('Kit and console share one list');
		expect(await screen.findByText('Kit and console share one list')).toBeInTheDocument();
		viaLib.toasts.items = [];
	});

	test("the kit's setup is the one the console filled in", async () => {
		const { host } = await import('#kit/kit/host.ts');
		expect(host().storagePrefix).toBe('neopbx_');
	});
});

describe("NeoPBX's brand", () => {
	test('brand.css sets every value the kit leaves to the product', async () => {
		const { BRAND_TOKENS } = await import('#kit/kit/brand.ts');
		const css = fs.readFileSync(path.join(UI, 'src', 'lib', 'brand', 'brand.css'), 'utf8');
		const unset = BRAND_TOKENS.filter((name) => !new RegExp(`^\\s*${name}\\s*:`, 'm').test(css));
		expect(unset).toEqual([]);
	});
});
