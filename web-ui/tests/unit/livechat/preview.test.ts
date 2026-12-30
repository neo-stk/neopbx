import { readFileSync } from 'node:fs';
import path from 'node:path';
import { afterEach, beforeAll, expect, test, vi } from 'vitest';
import { draw, type Sample } from '#lib/livechat/preview.ts';
import { DEFAULT_LOOK, EMPTY_TEXTS } from '#lib/livechat/widgets.ts';

// The preview draws with the script a website loads.

const assets = path.resolve(__dirname, '../../../../neopbx-server/widget/assets');
const en = JSON.parse(readFileSync(path.join(assets, 'lang/en.json'), 'utf8')) as Record<string, string>;
let root: ShadowRoot;

beforeAll(() => {
	window.__neopbxWidgetNoBoot = true;
	window.eval(readFileSync(path.join(assets, 'widget.js'), 'utf8'));
	const attach = Element.prototype.attachShadow;
	Element.prototype.attachShadow = function (this: Element) {
		return (root = attach.call(this, { mode: 'open' }));
	};
});
afterEach(() => vi.unstubAllGlobals());

const sample = (over: Partial<Sample> = {}): Sample => ({
	look: DEFAULT_LOOK,
	texts: { ...EMPTY_TEXTS, title: 'Fernhill IT' },
	language: 'en',
	icon: '',
	calls: false,
	question: 'In blue?',
	answer: 'Yes.',
	agent: 'Clara',
	picture: '',
	...over
});

test('shows an open chat with the look of the sheet and sends nothing', async () => {
	const fetch = vi.fn();
	vi.stubGlobal('fetch', fetch);
	const stage = document.createElement('div');
	document.body.append(stage);
	const lib = window.NeoPBXWidget!;
	draw(
		lib,
		en,
		stage,
		sample({ look: { ...DEFAULT_LOOK, show_on_mobile: false, position: 'start' }, calls: true })
	);
	expect(root.querySelector('h2')?.textContent).toBe('Fernhill IT');
	expect([...root.querySelectorAll('.m')].map((m) => m.textContent)).toEqual([
		`${en.you}In blue?`,
		'ClaraYes.'
	]);
	expect(root.querySelector('.p')?.hasAttribute('hidden')).toBe(false);
	// A preview in a narrow window still shows a widget that is not for phones
	expect(root.querySelector('.w')?.className).toMatch(/\bstart\b/);
	expect(root.querySelector('.w')?.className).not.toMatch(/nomobile/);
	const call = [...root.querySelectorAll('button')].find((b) => b.textContent === en.call)!;
	call.click();
	expect(document.activeElement).toBe(document.body);
	expect(fetch).not.toHaveBeenCalled();

	// A change draws it again in the same place, with one font stylesheet at most
	const plex = { ...DEFAULT_LOOK, font: 'ibm_plex_sans' as const };
	draw(lib, en, stage, sample({ look: plex, icon: '/icon.png', picture: '/clara.jpg' }));
	draw(lib, en, stage, sample({ look: plex, icon: '/icon.png', picture: '/clara.jpg' }));
	expect(stage.children).toHaveLength(1);
	expect(document.head.querySelectorAll('link[href$="/widget/v1/font.css"]')).toHaveLength(1);
	expect(root.querySelector('.l img')?.getAttribute('src')).toBe('/icon.png');
	await vi.waitFor(() => expect(root.querySelector('.a img')?.getAttribute('src')).toBe('/clara.jpg'));
});
