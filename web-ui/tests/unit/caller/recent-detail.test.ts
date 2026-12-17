/**
 * A recent call's recording (#417): a ready one plays, one that failed or
 * is still being prepared says so instead of leaving its place empty.
 */
import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { HistoryRow } from '../../../src/lib/webcaller/history.ts';

let state = 'ready';
vi.mock('../../../src/lib/api/recordings.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/api/recordings.ts')>()),
	listRecordings: vi.fn(async () => ({
		items: [{ id: 'r1', state, duration_ms: 32000 }],
		total: 1
	}))
}));
vi.mock('../../../src/lib/caller/chat-peer.ts', async (orig) => ({
	...(await orig<typeof import('../../../src/lib/caller/chat-peer.ts')>()),
	findChatPeer: vi.fn(async () => null),
	isNumberInPhonebook: vi.fn(async () => true)
}));

type Strings = Parameters<typeof setStrings>[2];
beforeEach(() => setStrings('en', 'ltr', en as unknown as Strings));
afterEach(() => cleanup());

const row: HistoryRow = {
	id: 'seed0101',
	kind: 'incoming',
	name: 'Caller from Berlin',
	number: '+493023125992',
	callback: '+493023125992',
	at: '2026-12-17T09:15:00.000Z',
	talk_seconds: 32,
	elsewhere: false,
	line: '',
	asFax: false,
	extension_id: ''
};

async function show(s: string) {
	state = s;
	const RecentDetail = (await import('../../../src/lib/caller/RecentDetail.svelte')).default;
	render(RecentDetail, { props: { row, side: true } });
}

test('a ready recording plays', async () => {
	await show('ready');
	expect(await screen.findByRole('button', { name: 'Play' })).toBeInTheDocument();
	expect(screen.queryByText('The recording of this call could not be saved.')).toBeNull();
});

test('a failed recording says so instead of an empty place', async () => {
	await show('failed');
	expect(await screen.findByText('The recording of this call could not be saved.')).toBeInTheDocument();
	expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
});

test('a recording still being prepared says so', async () => {
	await show('processing');
	expect(await screen.findByText('The recording is still being prepared.')).toBeInTheDocument();
});
