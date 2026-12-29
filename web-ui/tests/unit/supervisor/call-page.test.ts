/**
 * The transcript on a call's page: it follows the recording shown, and one
 * that is being made appears without a reload.
 */
import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import type { SpeechResult } from '../../../src/lib/api/speech.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import { session } from '../../../src/lib/state/session.svelte.ts';
import call from '../../fixtures/calls/call.json';
import filters from '../../fixtures/calls/filters.json';
import { recording } from '../recordings/fixtures.ts';

vi.mock('$app/state', () => ({
	page: { params: { id: 'log0045' }, url: new URL('http://localhost/supervisor/calls/log0045') }
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/recordings/delete.ts', () => ({ askAndDelete: vi.fn(async () => 'deleted') }));
const { default: CallPage } =
	await import('../../../src/routes/(console)/supervisor/calls/[id]/+page.svelte');

const speech = (id: string, over: Partial<SpeechResult>): SpeechResult => ({
	source: 'recording',
	source_id: id,
	transcript_state: 'done',
	text: '',
	language: 'en',
	segments: [],
	speakers: [],
	engine: 'local',
	model: 'base',
	error: '',
	transcribed_at: null,
	processing_ms: 0,
	audio_ms: 0,
	summary: '',
	summary_state: 'none',
	summary_engine: '',
	summary_model: '',
	summary_error: '',
	summarized_at: null,
	department_id: '2',
	summary_available: false,
	sentiment_score: null,
	sentiment_state: 'none',
	sentiment_error: '',
	...over
});
const said = (id: string, text: string) =>
	speech(id, { text, segments: [{ channel: 1, start_ms: 0, end_ms: 900, text, words: [] }] });

let transcripts: Record<string, SpeechResult>;

function open(ids: string[]) {
	const items = ids.map((id) => recording({ id, call_id: 'log0045' }));
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: string) => {
			const path = new URL(input, 'http://localhost').pathname;
			const id = path.split('/').at(-1)!;
			const data =
				path === '/api/recordings'
					? { items, total: items.length, limit: 10, offset: 0 }
					: path.startsWith('/api/speech/')
						? transcripts[id]
						: path.endsWith('/filters')
							? filters.data
							: { ...call.data, has_recording: true };
			return new Response(JSON.stringify({ success: true, data }), {
				headers: { 'Content-Type': 'application/json' }
			});
		})
	);
	render(CallPage);
}

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Parameters<typeof setStrings>[2]);
	session.isOwner = true;
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	session.isOwner = false;
});

test('shows the transcript of the next recording once the one shown is deleted', async () => {
	transcripts = { a: said('a', 'The first part.'), b: said('b', 'The second part.') };
	open(['a', 'b']);
	expect(await screen.findByText('The first part.')).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: en.recordings.delete }));
	expect(await screen.findByText('The second part.')).toBeInTheDocument();
	expect(screen.queryByText('The first part.')).toBeNull();
});

test('shows a transcript that is being made as soon as it is there', async () => {
	vi.useFakeTimers();
	transcripts = { a: speech('a', { transcript_state: 'pending' }) };
	open(['a']);
	await vi.advanceTimersByTimeAsync(100);
	expect(screen.getByText(en.speech.transcript_pending)).toBeInTheDocument();
	transcripts = { a: said('a', 'Here it is.') };
	await vi.advanceTimersByTimeAsync(3100);
	expect(screen.getByText('Here it is.')).toBeInTheDocument();
});
