/**
 * The speech parts of the console with the real English strings: the
 * transcript panel of a message or a recording, and Settings › Speech.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setCsrfToken } from '../../../src/lib/api/client.ts';
import type { SpeechResult, SpeechSettings, SpeechStatus } from '../../../src/lib/api/speech.ts';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import SpeechTab from '../../../src/lib/settings/tabs/SpeechTab.svelte';
import TranscriptPanel from '../../../src/lib/speech/TranscriptPanel.svelte';

type Strings = Parameters<typeof setStrings>[2];
const s = en.speech;

beforeEach(() => {
	setStrings('en', 'ltr', en as unknown as Strings);
	setCsrfToken('t0k');
});

afterEach(() => {
	vi.unstubAllGlobals();
});

const json = (data: unknown, status = 200) =>
	new Response(JSON.stringify(status < 300 ? { success: true, data } : data), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});

/** A fetch that answers by method and path, and records every request */
function server(routes: Record<string, (body: unknown) => Response>) {
	const calls: { method: string; path: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
			const url = new URL(String(input), 'http://localhost');
			const method = init?.method ?? 'GET';
			const body = typeof init?.body === 'string' ? JSON.parse(init.body) : init?.body;
			calls.push({ method, path: url.pathname, body });
			const h = routes[`${method} ${url.pathname}`];
			return h ? h(body) : json({ success: false, error: 'not here', code: 'not_found' }, 404);
		})
	);
	return calls;
}

function result(over: Partial<SpeechResult> = {}): SpeechResult {
	return {
		source: 'recording',
		source_id: '7',
		transcript_state: 'done',
		text: 'Fernhill IT, Jonas speaking. Hi, it is Mira about the invoice.',
		language: 'en',
		segments: [
			{ channel: 1, start_ms: 0, end_ms: 1800, text: 'Fernhill IT, Jonas speaking.', words: [] },
			{ channel: 2, start_ms: 2100, end_ms: 4200, text: 'Hi, it is Mira about the invoice.', words: [] }
		],
		speakers: [
			{ channel: 1, name: 'Jonas Weber', number: '201' },
			{ channel: 2, name: '', number: '+493023125990' }
		],
		engine: 'local',
		model: 'base',
		error: '',
		transcribed_at: '2026-12-06T09:00:00.000Z',
		processing_ms: 2100,
		audio_ms: 4200,
		summary: '',
		summary_state: 'none',
		summary_engine: '',
		summary_model: '',
		summary_error: '',
		summarized_at: null,
		department_id: '1',
		summary_available: false,
		sentiment_score: null,
		sentiment_state: 'none',
		sentiment_error: '',
		...over
	};
}

describe('TranscriptPanel', () => {
	test('shows who said what on each channel, how it was made, and the summary', async () => {
		server({
			'GET /api/speech/recordings/7': () =>
				json(
					result({ summary: 'Mira asks about the invoice.', summary_state: 'done', summary_available: true })
				)
		});
		render(TranscriptPanel, { source: 'recording', id: '7' });
		const lines = await screen.findAllByRole('listitem');
		expect(lines.map((l) => l.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'0:00 Jonas Weber Fernhill IT, Jonas speaking.',
			'0:02 +493023125990 Hi, it is Mira about the invoice.'
		]);
		expect(screen.getByText(/Made on this server with base\./)).toBeTruthy();
		expect(screen.getByText('Mira asks about the invoice.')).toBeTruthy();
		expect(screen.getByRole('button', { name: s.make_summary_again })).toBeTruthy();
	});

	test('shows the mood of a call that has a score, and nothing about it without one', async () => {
		server({
			'GET /api/speech/recordings/7': () => json(result({ sentiment_score: 4, sentiment_state: 'done' })),
			'GET /api/speech/recordings/8': () => json(result({ source_id: '8' }))
		});
		const { rerender } = render(TranscriptPanel, { source: 'recording', id: '7' });
		expect(await screen.findByText('Positive, 4 of 5')).toBeTruthy();
		await rerender({ source: 'recording', id: '8' });
		await screen.findAllByRole('listitem');
		expect(screen.queryByText(s.mood_title)).toBeNull();
	});

	test('a failed transcript says why, and asking again says it is being made', async () => {
		const calls = server({
			'GET /api/speech/voicemail/3': () =>
				json(
					result({
						source: 'voicemail',
						source_id: '3',
						transcript_state: 'failed',
						error: 'time_budget',
						segments: [],
						text: ''
					})
				),
			'POST /api/speech/voicemail/3/transcribe': () =>
				json(
					result({ source: 'voicemail', source_id: '3', transcript_state: 'pending', segments: [], text: '' })
				)
		});
		render(TranscriptPanel, { source: 'voicemail', id: '3' });
		expect(await screen.findByText('No transcript: the job ran out of its time budget.')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: s.make_transcript_again }));
		await waitFor(() => expect(screen.getAllByText(s.transcript_requested).length).toBeGreaterThan(0));
		expect(calls.filter((c) => c.method === 'POST').map((c) => c.path)).toEqual([
			'/api/speech/voicemail/3/transcribe'
		]);
		// While it is made there is no button to ask again.
		expect(screen.queryByRole('button', { name: s.make_transcript_again })).toBeNull();
	});

	test("the server's refusal is said next to the button", async () => {
		server({
			'GET /api/speech/recordings/7': () =>
				json(result({ transcript_state: 'none', segments: [], text: '' })),
			'POST /api/speech/recordings/7/transcribe': () =>
				json(
					{ success: false, error: 'No speech engine is ready for this.', code: 'speech_engine_not_ready' },
					409
				)
		});
		render(TranscriptPanel, { source: 'recording', id: '7' });
		await fireEvent.click(await screen.findByRole('button', { name: s.make_transcript }));
		expect(await screen.findByText('No speech engine is ready for this.')).toBeTruthy();
	});
});

function settings(over: Partial<SpeechSettings> = {}): SpeechSettings {
	return {
		transcription: 'local',
		transcribe_voicemail: true,
		transcribe_recordings: false,
		language: '',
		text_generation: 'off',
		summarize_voicemail: false,
		summarize_recordings: false,
		score_sentiment: false,
		summary_department_ids: [],
		summary_prompt: '',
		text_to_speech: 'off',
		local: {
			model: 'base',
			threads: 0,
			nice: 10,
			max_jobs: 1,
			time_budget_seconds: 600,
			max_audio_seconds: 3600
		},
		service: {
			base_url: 'https://llm.example.com/v1',
			speech_to_text_model: 'whisper-1',
			text_model: 'small-chat',
			text_to_speech_model: '',
			voice: '',
			allow_private: false,
			timeout_seconds: 120,
			max_upload_bytes: 26214400,
			retries: 2
		},
		api_key_set: true,
		recording_transcripts_differ: false,
		voicemail_transcripts_differ: false,
		leaving: [],
		...over
	};
}

const status: SpeechStatus = {
	roles: [
		{ role: 'speech_to_text', engine: 'local', ready: true, reason: '', model: 'base' },
		{ role: 'text_generation', engine: 'off', ready: false, reason: 'off', model: '' },
		{ role: 'text_to_speech', engine: 'off', ready: false, reason: 'off', model: '' }
	],
	local: {
		engine_installed: true,
		engine_version: 'v1.9.6',
		arch: 'amd64',
		cpu_supported: true,
		build_published: true,
		models: ['base']
	},
	install: {
		state: 'idle',
		model: '',
		step: '',
		done_bytes: 0,
		total_bytes: 0,
		error: '',
		started_at: null,
		finished_at: null
	},
	speed_percent: 40,
	speed_jobs: 3,
	queue: [],
	recent: [],
	default_threads: 2
};

const models = [
	{
		name: 'base',
		file: 'ggml-base.bin',
		size_bytes: 147951465,
		sha256: '60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe',
		memory_bytes: 524288000,
		speed: 'fast',
		installed: true,
		source: 'https://huggingface.co/ggerganov/whisper.cpp',
		licence: 'MIT'
	}
];

function speechServer(extra: Record<string, (body: unknown) => Response> = {}) {
	return server({
		'GET /api/speech/settings': () => json(settings()),
		'GET /api/speech/status': () => json(status),
		'GET /api/speech/models': () => json(models),
		'GET /api/departments': () => json({ items: [{ id: '1', name: 'Support' }], total: 1 }),
		...extra
	});
}

describe('Settings › Speech', () => {
	test('says nothing leaves the server, and warns with the host once a role goes to the service', async () => {
		speechServer();
		render(SpeechTab);
		expect(await screen.findByText(s.nothing_leaves)).toBeTruthy();
		expect(screen.getByText('The engine is installed (version v1.9.6).')).toBeTruthy();
		const [online] = screen.getAllByRole('radio', { name: s.engine_openai });
		expect(online).toBeTruthy();
		await fireEvent.click(online as HTMLElement);
		expect(screen.queryByText(s.nothing_leaves)).toBeNull();
		expect(screen.getByText(s.leaving_title)).toBeTruthy();
		expect(
			screen.getByText(
				'Sent to llm.example.com: audio for transcripts. Everything else stays on this server.'
			)
		).toBeTruthy();
		expect(
			screen.getByText('With this, the audio of voicemail and recordings is sent to llm.example.com.')
		).toBeTruthy();
	});

	test('saves only what changed, with the time budget in seconds', async () => {
		const calls = speechServer({
			'PATCH /api/speech/settings': () =>
				json(settings({ local: { ...settings().local, time_budget_seconds: 900 } }))
		});
		render(SpeechTab);
		const budget = await screen.findByLabelText(s.time_budget);
		await fireEvent.input(budget, { target: { value: '15' } });
		await fireEvent.click(await screen.findByRole('button', { name: en.settings_ui.save_changes }));
		await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true));
		expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ local: { time_budget_seconds: 900 } });
	});

	test('a number out of range is said next to it and nothing is sent', async () => {
		const calls = speechServer();
		render(SpeechTab);
		const nice = await screen.findByLabelText(s.nice);
		await fireEvent.input(nice, { target: { value: '25' } });
		expect(await screen.findByText(s.nice_invalid)).toBeTruthy();
		await fireEvent.click(await screen.findByRole('button', { name: en.settings_ui.save_changes }));
		expect(calls.some((c) => c.method === 'PATCH')).toBe(false);
	});
});
