import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { applyToRoot, load } from '#lib/shell/a11y.svelte.ts';
import { PREF, writePref } from '#lib/util/storage.ts';

// /console-boot.js applies the theme, the accessibility settings and the
// sidebar width before the first paint: the server answers it with
// boot/console-boot.js followed by the boot object. Run that file here
// and check that it puts on <html> what the app does, with the same keys.
const head = readFileSync(resolve(__dirname, '../../boot/console-boot.js'), 'utf8').trimEnd();

const boot = {
	lang: 'en',
	dir: 'ltr',
	theme_mode: 'light',
	palettes: { light: { accentBlue: '#1b62cf' }, dark: { accentBlue: '#58a6ff' } },
	strings_url: '/api/console/strings/en',
	public_paths: ['/login']
};

const root = document.documentElement;
const ATTRS = ['a11yReduceMotion', 'a11yMoreContrast', 'a11yUnderlineLinks', 'a11yReadableFont'] as const;

function stubSystem(answers: Record<string, boolean>) {
	vi.stubGlobal('matchMedia', (query: string) => ({
		matches: answers[query] ?? false,
		media: query,
		addEventListener: () => {},
		removeEventListener: () => {}
	}));
}

function run(object: object = boot): void {
	new Function(`${head}(${JSON.stringify(object)});`)();
}

function runBoot(): Record<string, string | undefined> {
	for (const a of ATTRS) root.removeAttribute(`data-${a.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())}`);
	run();
	return Object.fromEntries(ATTRS.map((a) => [a, root.dataset[a]]));
}

function runApp(): Record<string, string | undefined> {
	for (const a of ATTRS) root.removeAttribute(`data-${a.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())}`);
	applyToRoot(load());
	return Object.fromEntries(ATTRS.map((a) => [a, root.dataset[a]]));
}

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
	fetchMock = vi.fn(() => new Promise(() => {}));
	vi.stubGlobal('fetch', fetchMock);
	localStorage.clear();
	writePref(PREF.a11y, null);
	root.removeAttribute('style');
	delete (window as unknown as { __NEOPBX_BOOT__?: unknown }).__NEOPBX_BOOT__;
});
afterEach(() => vi.unstubAllGlobals());

const cases: { name: string; stored?: unknown; system?: Record<string, boolean> }[] = [
	{ name: 'nothing stored', system: {} },
	{
		name: 'nothing stored, the system asks for less motion and more contrast',
		system: { '(prefers-reduced-motion: reduce)': true, '(prefers-contrast: more)': true }
	},
	{
		name: 'on overrides the system',
		stored: { reduceMotion: 'on', moreContrast: 'on', underlineLinks: true },
		system: {}
	},
	{
		name: 'off overrides the system',
		stored: { reduceMotion: 'off', moreContrast: 'off', readableFont: true },
		system: { '(prefers-reduced-motion: reduce)': true, '(prefers-contrast: more)': true }
	},
	{
		name: 'unknown values follow the system',
		stored: { reduceMotion: 'maybe', readableFont: 'yes' },
		system: { '(prefers-reduced-motion: reduce)': true }
	}
];

for (const c of cases) {
	test(`the boot script and the app agree: ${c.name}`, () => {
		stubSystem(c.system ?? {});
		const store = () => {
			localStorage.clear();
			writePref(PREF.a11y, null);
			if (c.stored) localStorage.setItem(PREF.a11y, JSON.stringify(c.stored));
		};
		store();
		const fromBoot = runBoot();
		store();
		const fromApp = runApp();
		expect(fromBoot).toEqual(fromApp);
		for (const a of ATTRS) expect(fromBoot[a]).toMatch(/^(true|false)$/);
	});
}

test('blocked storage: the defaults, no error', () => {
	stubSystem({ '(prefers-contrast: more)': true });
	const spy = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
		throw new Error('blocked');
	});
	expect(runBoot()).toEqual({
		a11yReduceMotion: 'false',
		a11yMoreContrast: 'true',
		a11yUnderlineLinks: 'false',
		a11yReadableFont: 'false'
	});
	spy.mockRestore();
});

test('the theme the server resolved is applied, and a key this browser kept from before is not', () => {
	stubSystem({});
	localStorage.setItem('neopbx_theme_choice', 'dark');
	run();
	expect(root.dataset.theme).toBe('light');
	expect(root.getAttribute('data-theme-mode')).toBe('light');
	run({ ...boot, theme_mode: 'dark' });
	expect(root.dataset.theme).toBe('dark');
	expect(root.style.colorScheme).toBe('dark');
});

test('system mode follows the system colour scheme', () => {
	stubSystem({ '(prefers-color-scheme: dark)': true });
	run({ ...boot, theme_mode: 'system' });
	expect(root.dataset.theme).toBe('dark');
});

test('starts the strings and, outside the public pages, the bootstrap request', () => {
	stubSystem({});
	run();
	const urls = fetchMock.mock.calls.map((c) => c[0]);
	expect(urls).toEqual(['/api/console/strings/en', '/api/console/bootstrap']);
	expect((window as unknown as { __NEOPBX_BOOT__?: { lang: string } }).__NEOPBX_BOOT__?.lang).toBe('en');
});

test('a public page gets no bootstrap request', () => {
	stubSystem({});
	window.history.replaceState(null, '', '/login');
	run();
	window.history.replaceState(null, '', '/');
	expect(fetchMock.mock.calls.map((c) => c[0])).toEqual(['/api/console/strings/en']);
});
