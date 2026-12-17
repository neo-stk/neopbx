/**
 * The music on hold class of a queue or a parking slot is picked from the
 * classes that exist (#447), and the sheet still works without them.
 */
import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { MusicClass } from '../../../src/lib/api/media.ts';
import MusicClassPicker from '../../../src/lib/media/MusicClassPicker.svelte';
import { musicClassOptions } from '../../../src/lib/media/music.ts';

const allowed = { prompt: true };
vi.mock('#lib/state/session.svelte.ts', async (orig) => ({
	...(await orig<typeof import('#lib/state/session.svelte.ts')>()),
	can: (p: string) => p !== 'prompt.view' || allowed.prompt
}));

const cls = (name: string, files: number): MusicClass => ({
	name,
	source: 'upload',
	sort: 'alpha',
	files,
	duration_ms: 0,
	pack: '',
	in_use: [],
	created_at: null,
	updated_at: null
});
const CLASSES = [cls('fernhill', 3), cls('empty', 0), cls('jazz', 1)];

vi.mock('../../../src/lib/api/media.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/media.ts')>()),
	listMusicClasses: vi.fn(async () => CLASSES)
}));

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	allowed.prompt = true;
});
afterEach(() => cleanup());

describe('the class choices', () => {
	test('the default class first, then the classes with music', () => {
		expect(musicClassOptions(CLASSES, '', 'The default class')).toEqual([
			{ value: '', label: 'The default class' },
			{ value: 'fernhill', label: 'fernhill' },
			{ value: 'jazz', label: 'jazz' }
		]);
	});

	test('keep a current class that is not among them, so opening a sheet changes nothing', () => {
		expect(musicClassOptions(CLASSES, 'empty', 'The default class').map((o) => o.value)).toEqual([
			'',
			'fernhill',
			'jazz',
			'empty'
		]);
	});
});

describe('the picker', () => {
	test('is a select of the classes', async () => {
		render(MusicClassPicker, { props: { value: 'jazz', id: 'music' } });
		const select = await screen.findByRole('combobox');
		expect(select).toHaveValue('jazz');
		expect([...select.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
			'The default class',
			'fernhill',
			'jazz'
		]);
	});

	test('is the text box without the right to read the classes', () => {
		allowed.prompt = false;
		render(MusicClassPicker, { props: { value: 'jazz', id: 'music' } });
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByRole('textbox')).toHaveValue('jazz');
	});
});
