/**
 * What happened with somebody: a recorded call opens with its recording, one
 * that failed or is still being prepared says so instead of leaving its
 * place empty (#417), and a hidden number shows the calls it was picked by.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import PersonHistory from '../../../src/lib/caller/PersonHistory.svelte';
import { numberParty } from '../../../src/lib/caller/party.ts';
import { recent } from '../../../src/lib/caller/recent.svelte.ts';
import { ui } from '../../../src/lib/caller/ui.svelte.ts';
import type { HistoryRow } from '../../../src/lib/webcaller/history.ts';

let recording = 'ready';
vi.mock('../../../src/lib/api/recordings.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/recordings.ts')>()),
	listRecordings: vi.fn(async () => ({
		items: [{ id: 'r1', state: recording, duration_ms: 32000 }],
		total: 1
	}))
}));
const api = vi.hoisted(() => ({ listHistory: vi.fn() }));
vi.mock('../../../src/lib/api/history.ts', () => api);

const event = (over: object) => ({
	id: 'c1',
	kind: 'call',
	at: '2026-12-17T09:15:00.000Z',
	direction: 'in',
	failed: false,
	seconds: 32,
	pages: 0,
	text: '',
	line: '',
	recorded: false,
	conversation_id: '',
	...over
});

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	api.listHistory.mockReset();
	api.listHistory.mockResolvedValue({
		items: [
			event({ recorded: true }),
			event({ id: 'c2', failed: true, seconds: 0 }),
			event({ id: 'c3', line: 'Support line', seconds: 545 }),
			event({ id: 'v1', kind: 'voicemail', seconds: 24 }),
			event({ id: 'f1', kind: 'fax', direction: 'out', pages: 2 }),
			event({ id: 'm1', kind: 'message', text: 'At my desk until five', conversation_id: '7' })
		],
		total: 6
	});
});
afterEach(() => {
	cleanup();
	ui.selected = null;
});

const props = { numbers: ['+493023125418'], extensionId: '', calls: [] };

test('calls, voicemail, faxes and messages in words; a fax and a message lead to theirs', async () => {
	render(PersonHistory, props);
	expect(await screen.findByText('Called you, 0:32')).toBeVisible();
	expect(screen.getByText('Called you on Support line, 9:05')).toBeVisible();
	expect(screen.getByText('Missed call')).toBeVisible();
	expect(screen.getByText('Voicemail, 0:24')).toBeVisible();
	expect(screen.getByRole('link', { name: /Fax sent, 2 pages/ })).toHaveAttribute(
		'href',
		expect.stringContaining('/phone/fax?fax=f1')
	);
	expect(screen.getByRole('link', { name: /At my desk until five/ })).toHaveAttribute(
		'href',
		expect.stringContaining('/phone/chat?c=7')
	);
});

test('opening a fax or chat from PersonHistory clears the open person overlay', async () => {
	ui.open(numberParty('+493023125418', 'Anna Becker'));
	render(PersonHistory, props);
	const link = await screen.findByRole('link', { name: /Fax sent, 2 pages/ });
	link.addEventListener('click', (e) => e.preventDefault());
	await fireEvent.click(link);
	expect(ui.selected).toBeNull();
});

test.each([
	['ready', null],
	['failed', 'The recording of this call could not be saved.'],
	['processing', 'The recording is still being prepared.']
])('a recorded call opens with its recording: %s', async (state, sentence) => {
	recording = state;
	render(PersonHistory, props);
	await fireEvent.click(await screen.findByRole('button', { name: /Called you, 0:32/ }));
	if (sentence) {
		expect(await screen.findByText(sentence)).toBeVisible();
		expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
	} else expect(await screen.findByRole('button', { name: 'Play' })).toBeVisible();
});

test('a call that ends brings its news, and the pages that were loaded stay', async () => {
	const at = (n: number) => new Date(Date.UTC(2026, 11, 17, 9, 0) - n * 60_000).toISOString();
	const calls = Array.from({ length: 30 }, (_, i) => event({ id: `c${i}`, at: at(i), seconds: 60 + i }));
	api.listHistory.mockImplementation(async ({ offset, limit }: { offset: number; limit: number }) => ({
		items: calls.slice(offset, offset + limit),
		total: calls.length
	}));
	render(PersonHistory, props);
	await fireEvent.click(await screen.findByRole('button', { name: 'Show more' }));
	expect(await screen.findByText('Called you, 1:29')).toBeVisible();
	calls.unshift(event({ id: 'new', at: at(-5), seconds: 5 }));
	recent.calls = [];
	expect(await screen.findByText('Called you, 0:05')).toBeVisible();
	expect(screen.getByText('Called you, 1:29')).toBeVisible();
	expect(screen.getAllByText(/^Called you, /)).toHaveLength(31);
});

test('with more news than a page the old entries go, so the list has no hole', async () => {
	const at = (n: number) => new Date(Date.UTC(2026, 11, 17, 9, 0) - n * 60_000).toISOString();
	const make = (id: string, n: number, seconds: number) => event({ id, at: at(n), seconds });
	const calls = Array.from({ length: 30 }, (_, i) => make(`c${i}`, i, 60 + i));
	api.listHistory.mockImplementation(async ({ offset, limit }: { offset: number; limit: number }) => ({
		items: calls.slice(offset, offset + limit),
		total: calls.length
	}));
	render(PersonHistory, props);
	expect(await screen.findByText('Called you, 1:00')).toBeVisible();
	calls.unshift(...Array.from({ length: 25 }, (_, i) => make(`n${i}`, i - 40, 600 + i)));
	recent.calls = [];
	expect(await screen.findByText('Called you, 10:00')).toBeVisible();
	expect(screen.queryByText('Called you, 1:00')).toBeNull();
	// Show more goes on where the first page ends
	await fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
	expect(await screen.findByText('Called you, 10:24')).toBeVisible();
	expect(screen.getByText('Called you, 1:00')).toBeVisible();
});

test('a hidden number asks the server nothing and shows its own call', async () => {
	const call = {
		id: 'x',
		kind: 'missed',
		at: '2026-12-17T09:15:00.000Z',
		talk_seconds: 0,
		line: ''
	} as HistoryRow;
	render(PersonHistory, { ...props, numbers: [], calls: [call] });
	expect(await screen.findByText('Missed call')).toBeVisible();
	expect(api.listHistory).not.toHaveBeenCalled();
});
