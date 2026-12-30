/**
 * Opening a person from Fax or Chat on desktop must not trap the user behind
 * PersonSide: Back returns to the opened fax/chat, clicking another fax row
 * leaves the person page, and ?fax= URL updates open the named fax even when
 * FaxTab is already mounted.
 */
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { Fax } from '#lib/api/fax.ts';

const nav = vi.hoisted(() => ({
	url: new URL('http://pbx.example.org/phone/fax')
}));

let reactiveUrl = $state(new URL('http://pbx.example.org/phone/fax'));

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: {
		get url() {
			return reactiveUrl;
		}
	}
}));
vi.mock('#lib/api/history.ts', () => ({
	listHistory: vi.fn(async () => ({ items: [], total: 0 }))
}));
vi.mock('#lib/api/phonebook.ts', () => ({
	listPhonebook: vi.fn(async () => ({ items: [], total: 0 }))
}));
vi.mock('#lib/api/chat.ts', () => ({
	listPeople: vi.fn(async () => ({ items: [] })),
	listSMSNumbers: vi.fn(async () => [])
}));

const { default: FaxTab } = await import('../../../src/lib/caller/FaxTab.svelte');
const { callerFax } = await import('../../../src/lib/caller/fax.svelte.ts');
const { numberParty } = await import('../../../src/lib/caller/party.ts');
const { ui } = await import('../../../src/lib/caller/ui.svelte.ts');
const { viewport } = await import('../../../src/lib/caller/viewport.svelte.ts');

type Strings = Parameters<typeof setStrings>[2];

function makeFax(id: string, remote_number: string, remote_name: string): Fax {
	return {
		id,
		box_id: 'b1',
		direction: 'in',
		status: 'received',
		remote_number,
		remote_name,
		pages: 1,
		read: true,
		has_document: false,
		created_at: '2026-12-20T09:00:00Z',
		updated_at: '2026-12-20T09:00:00Z'
	} as unknown as Fax;
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	viewport.layout = 'wide';
	viewport.panes = true;
	ui.selected = null;
	reactiveUrl = new URL('http://pbx.example.org/phone/fax');
	nav.url = reactiveUrl;
	vi.spyOn(callerFax, 'load').mockResolvedValue(undefined);
	vi.spyOn(callerFax, 'open').mockImplementation((f) => {
		callerFax.openId = f?.id ?? null;
	});
	callerFax.state = 'ready';
	callerFax.boxes = [{ id: 'b1', name: 'Personal', kind: 'user', extension_id: null }] as never;
	callerFax.items = [
		makeFax('f1', '+493023125111', 'Anna Becker'),
		makeFax('f2', '+493023125222', 'Ben Kohl')
	];
	callerFax.openId = 'f1';
});

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
	ui.selected = null;
	callerFax.openId = null;
	callerFax.items = [];
});

test('on desktop FaxTab, PersonSide shows Back and clicking another fax row closes PersonSide', async () => {
	ui.open(numberParty('+493023125111', 'Anna Becker'));
	render(FaxTab);
	// Back button must exist on desktop when PersonSide covers FaxTab
	const back = screen.getByRole('button', { name: en.caller.back });
	expect(back).toBeVisible();
	await fireEvent.click(back);
	expect(ui.selected).toBeNull();

	// Opening person again, then clicking a fax row in the list clears PersonSide and opens the fax
	ui.open(numberParty('+493023125111', 'Anna Becker'));
	flushSync();
	await fireEvent.click(screen.getByRole('button', { name: /Ben Kohl/ }));
	expect(ui.selected).toBeNull();
	expect(callerFax.openId).toBe('f2');
});

test('navigating to ?fax=f2 while FaxTab is already mounted opens f2', () => {
	render(FaxTab);
	expect(callerFax.openId).toBe('f1');
	reactiveUrl = new URL('http://pbx.example.org/phone/fax?fax=f2');
	flushSync();
	expect(callerFax.openId).toBe('f2');
});

test('Fax on the page of a person starts a fax to them and closes the page', async () => {
	callerFax.items = [];
	callerFax.canSend = true;
	const compose = vi.spyOn(callerFax, 'compose').mockReturnValue(undefined);
	const entry = {
		id: 'e1',
		name: 'Fernhill Supplies',
		company: '',
		email: '',
		note: '',
		numbers: [
			{ kind: 'work', number: '+493023125208' },
			{ kind: 'fax', number: '+493023125209' }
		]
	};
	ui.open({ ...numberParty('+493023125208', 'Fernhill Supplies'), entry } as never);
	render(FaxTab);
	const person = within(screen.getByRole('article', { name: 'Fernhill Supplies' }));
	await fireEvent.click(person.getByRole('button', { name: en.caller.tabs.fax }));
	expect(compose).toHaveBeenCalledWith({ number: '+493023125209', name: 'Fernhill Supplies' });
	expect(ui.selected).toBeNull();
});
