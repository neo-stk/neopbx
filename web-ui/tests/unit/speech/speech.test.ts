// @vitest-environment node
/**
 * The speech pages' logic without DOM: transcript lines, states, the
 * install, the roles that leave the server, the settings change and the
 * search view in the address.
 */
import { describe, expect, test } from 'vitest';
import type { SpeechInstall } from '../../../src/lib/api/speech.ts';
import {
	baseURLOk,
	fieldInvalid,
	installKey,
	installShare,
	leavingRoles,
	reasonKey,
	searchable,
	searchViewFromParams,
	searchViewSearch,
	settingsChange,
	transcriptLines,
	transcriptState,
	type FormValues
} from '../../../src/lib/speech/speech.ts';

const seg = (channel: number, start_ms: number, text: string) => ({
	channel,
	start_ms,
	end_ms: start_ms + 1000,
	text,
	words: []
});

function form(over: Partial<FormValues> = {}): FormValues {
	return {
		transcription: 'local',
		transcribe_voicemail: true,
		transcribe_recordings: false,
		language: '',
		model: 'base',
		threads: '0',
		nice: '10',
		max_jobs: '1',
		time_budget_minutes: '10',
		max_audio_minutes: '60',
		text_generation: 'off',
		summarize_voicemail: false,
		summarize_recordings: false,
		score_sentiment: false,
		summary_department_ids: [],
		summary_prompt: '',
		text_to_speech: 'off',
		base_url: '',
		speech_to_text_model: '',
		text_model: '',
		text_to_speech_model: '',
		voice: '',
		allow_private: false,
		timeout_seconds: '120',
		retries: '2',
		...over
	};
}

describe('transcript lines', () => {
	test('joins the segments of one speaker in a row and names each channel of a stereo recording', () => {
		const lines = transcriptLines(
			{
				segments: [
					seg(1, 0, 'Hello,'),
					seg(1, 900, 'Fernhill IT.'),
					seg(2, 2000, 'Hi, it is Mira.'),
					seg(1, 4000, 'Go on.')
				],
				speakers: [{ channel: 1, name: 'Jonas Weber', number: '201' }]
			},
			(ch) => `Speaker ${ch}`
		);
		expect(lines).toEqual([
			{ channel: 1, speaker: 'Jonas Weber', start_ms: 0, text: 'Hello, Fernhill IT.' },
			{ channel: 2, speaker: 'Speaker 2', start_ms: 2000, text: 'Hi, it is Mira.' },
			{ channel: 1, speaker: 'Jonas Weber', start_ms: 4000, text: 'Go on.' }
		]);
	});

	test('a voicemail of one voice has no speaker names and skips empty segments', () => {
		const lines = transcriptLines(
			{ segments: [seg(0, 0, 'Please call back.'), seg(0, 1000, '  ')], speakers: [] },
			() => 'x'
		);
		expect(lines).toEqual([{ channel: 0, speaker: '', start_ms: 0, text: 'Please call back.' }]);
	});
});

describe('states and reasons', () => {
	test("the voicemail's empty state and unknown words read as none", () => {
		expect(transcriptState('')).toBe('none');
		expect(transcriptState('none')).toBe('none');
		expect(transcriptState('pending')).toBe('pending');
		expect(transcriptState('weird')).toBe('none');
	});

	test('an unknown failure reason reads as the engine failing', () => {
		expect(reasonKey('time_budget')).toBe('speech.reason_time_budget');
		expect(reasonKey('something_new')).toBe('speech.reason_engine_failed');
	});

	test('the install says its share only while it runs with a known size', () => {
		const base: SpeechInstall = {
			state: 'running',
			step: 'model',
			model: 'base',
			done_bytes: 50,
			total_bytes: 200,
			error: '',
			started_at: null,
			finished_at: null
		};
		expect(installShare(base)).toBe(0.25);
		expect(installShare({ ...base, total_bytes: 0 })).toBeNull();
		expect(installShare({ ...base, state: 'done' })).toBeNull();
		expect(installKey({ ...base, step: 'engine' })).toBe('speech.install_engine_running');
		expect(installKey({ ...base, state: 'failed', error: 'checksum' })).toBe(
			'speech.install_failed_checksum'
		);
	});
});

describe('the settings form', () => {
	test('names every role that sends data to the service, and none while all stay here', () => {
		expect(leavingRoles(form())).toEqual([]);
		expect(leavingRoles(form({ transcription: 'openai', text_to_speech: 'openai' }))).toEqual([
			'speech_to_text',
			'text_to_speech'
		]);
	});

	test('takes https, and http only with private addresses allowed', () => {
		expect(baseURLOk('https://api.example.com/v1', false)).toBe(true);
		expect(baseURLOk('http://10.0.0.5:8080/v1', false)).toBe(false);
		expect(baseURLOk('http://10.0.0.5:8080/v1', true)).toBe(true);
		expect(baseURLOk('https://user:pw@api.example.com/v1', false)).toBe(false);
		expect(baseURLOk('ftp://api.example.com', true)).toBe(false);
	});

	test('refuses numbers out of their range and an instruction over 8000 characters', () => {
		expect(fieldInvalid(form({ nice: '20' }), 'nice')).toBe(true);
		expect(fieldInvalid(form({ nice: '19' }), 'nice')).toBe(false);
		expect(fieldInvalid(form({ max_jobs: '0' }), 'max_jobs')).toBe(true);
		expect(fieldInvalid(form({ threads: '1.5' }), 'threads')).toBe(true);
		expect(fieldInvalid(form({ summary_prompt: 'x'.repeat(8001) }), 'summary_prompt')).toBe(true);
		expect(fieldInvalid(form({ summary_prompt: 'x'.repeat(8000) }), 'summary_prompt')).toBe(false);
	});

	test('sends only the changed fields, minutes as seconds, local and service nested', () => {
		const v = form({ time_budget_minutes: '15', base_url: ' https://llm.example.com/v1 ', retries: '3' });
		expect(settingsChange(v, ['time_budget_minutes', 'base_url', 'retries', 'transcribe_voicemail'])).toEqual(
			{
				transcribe_voicemail: true,
				local: { time_budget_seconds: 900 },
				service: { base_url: 'https://llm.example.com/v1', retries: 3 }
			}
		);
		expect(settingsChange(v, [])).toEqual({});
	});
});

describe('the search view', () => {
	test('reads and writes the address, dropping what is unknown or default', () => {
		const v = searchViewFromParams(new URLSearchParams('q=%20invoice%20&source=recording&page=3'));
		expect(v).toEqual({ q: 'invoice', source: 'recording', page: 3 });
		expect(searchViewSearch(v)).toBe('?q=invoice&source=recording&page=3');
		expect(searchViewFromParams(new URLSearchParams('source=fax&page=-1'))).toEqual({
			q: '',
			source: '',
			page: 1
		});
		expect(searchViewSearch({ q: '', source: '', page: 1 })).toBe('');
	});

	test('asks the server only for 2 to 200 characters', () => {
		expect(searchable('a')).toBe(false);
		expect(searchable(' ab ')).toBe(true);
		expect(searchable('x'.repeat(201))).toBe(false);
	});
});
