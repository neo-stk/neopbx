/**
 * The mark of the arrow keys in the web caller's field stays on its person
 * while the list changes. How it reaches Call is in e2e/webcaller/app.spec.ts.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import TopField from '../../../src/lib/caller/TopField.svelte';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import { viewport } from '../../../src/lib/caller/viewport.svelte.ts';
import type { SoftphoneState } from '../../../src/lib/softphone/softphone.svelte.ts';
import { caller } from '../../../src/lib/webcaller/caller.svelte.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { listPhonebook } from '#lib/api/phonebook.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/api/owndevices.ts', () => ({
	getShownCallerID: vi.fn(async () => ({ set_by_rule: false, number: '' }))
}));
vi.mock('#lib/api/phonebook.ts', () => ({
	listPhonebook: vi.fn(async () => ({ items: [], total: 0 }))
}));
vi.mock('#lib/api/lookup.ts', () => ({
	searchLookup: vi.fn(async () => ({ results: [], notices: [] })),
	listLookupProviders: vi.fn(async () => [])
}));

type Strings = Parameters<typeof setStrings>[2];

const entry = (id: string, name: string, number: string) => ({
	id,
	scope: 'company',
	display_name: name,
	first_name: '',
	last_name: '',
	company: name,
	email: '',
	numbers: [{ kind: 'work', number }]
});

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	viewport.layout = 'wide';
	ui.number = '';
	ui.failure = '';
	caller.colleagues = [
		{ extension_id: 'e1', number: '102', name: 'Anna Becker', numbers: [] },
		{ extension_id: 'e2', number: '105', name: 'Anna Schmidt', numbers: [] }
	] as never;
	caller.favs = [{ extension_id: 'e1', name: 'Anna Becker' }] as never;
	caller.phone = {
		snapshot: { registration: 'registered', calls: [] },
		currentCall: null,
		phone: { emergencyNumberOf: () => null, dialTargetOf: (s: string) => s }
	} as unknown as SoftphoneState;
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	caller.phone = null;
	caller.colleagues = [];
	caller.favs = [];
	ui.number = '';
});

test('the mark stays on the person when the phonebook answers late, with somebody before them', async () => {
	const dial = vi.spyOn(ui, 'dial').mockResolvedValue(true);
	let answer: (p: unknown) => void = () => {};
	vi.mocked(listPhonebook).mockReturnValue(new Promise((done) => (answer = done)) as never);
	render(TopField);
	const input = screen.getByRole('combobox');
	input.focus();
	await fireEvent.input(input, { target: { value: 'sch' } });
	await vi.waitFor(() => expect(listPhonebook).toHaveBeenCalled());
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	const marked = () =>
		screen
			.getAllByRole('row')
			.map((r) => (r.querySelector('[aria-selected="true"]') ? r.querySelector('strong')?.textContent : ''))
			.filter(Boolean);
	expect(marked()).toEqual(['Anna Schmidt']);
	answer({ items: [entry('7', 'Schreinerei Holz', '+493023125701')], total: 1 });
	await vi.waitFor(() => expect(screen.getAllByRole('row')).toHaveLength(2));
	expect(screen.getAllByRole('row')[0]!.textContent).toContain('Schreinerei Holz');
	expect(marked()).toEqual(['Anna Schmidt']);
	await fireEvent.click(screen.getByRole('button', { name: 'Call Anna Schmidt' }));
	expect(dial).toHaveBeenCalledWith('105');
});

test('somebody who is gone from the list is marked no more', async () => {
	render(TopField);
	const input = screen.getByRole('combobox');
	input.focus();
	await fireEvent.input(input, { target: { value: 'Anna' } });
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	expect(screen.getByRole('button', { name: 'Call Anna Schmidt' })).toBeDefined();
	const all = caller.colleagues;
	caller.colleagues = all.slice(0, 1);
	flushSync();
	caller.colleagues = all;
	flushSync();
	expect(screen.getByRole('button', { name: 'Call Anna Becker' })).toBeDefined();
});

test('somebody else who has the number by then does not take the mark', async () => {
	render(TopField);
	const input = screen.getByRole('combobox');
	input.focus();
	await fireEvent.input(input, { target: { value: 'Anna' } });
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	expect(screen.getByRole('button', { name: 'Call Anna Schmidt' })).toBeDefined();
	caller.colleagues = [
		caller.colleagues[0],
		{ extension_id: 'e3', number: '105', name: 'Anna Zimmer', numbers: [] }
	] as never;
	flushSync();
	expect(screen.getAllByRole('row')[1]!.textContent).toContain('Anna Zimmer');
	// With nobody marked the first one is what Enter opens
	expect(document.querySelector('[role="row"] [aria-selected="true"]')!.textContent).toContain('Anna Becker');
	expect(screen.getByRole('button', { name: 'Call Anna Becker' })).toBeDefined();
});
