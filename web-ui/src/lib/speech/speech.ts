/**
 * The speech pages without DOM: transcript lines with their speakers, the
 * words of states and reasons, the install's progress, the measured speed
 * of the local engine, which roles send data off the server, the change a
 * settings form makes, and the view of the transcript search in the
 * address.
 */

import type {
	Role,
	SpeechInstall,
	SpeechModel,
	SpeechResult,
	SpeechSettingsChange
} from '#lib/api/speech.ts';

/** One line of a transcript: what one speaker said in a row */
export interface Line {
	channel: number;
	/** The speaker's name or number; '' for a transcript of one voice */
	speaker: string;
	start_ms: number;
	text: string;
}

/** The speaker of a channel: the name, else the number, else the fallback */
export function speakerOf(result: Pick<SpeechResult, 'speakers'>, channel: number, fallback: string): string {
	const s = result.speakers.find((x) => x.channel === channel);
	return s?.name.trim() || s?.number || fallback;
}

/**
 * The transcript as lines: segments of the same channel in a row become
 * one line, so a dialogue reads as turns. fallback(channel) names a
 * channel without a known speaker.
 */
export function transcriptLines(
	result: Pick<SpeechResult, 'segments' | 'speakers'>,
	fallback: (channel: number) => string
): Line[] {
	const channels = new Set(result.segments.map((s) => s.channel));
	const named = channels.size > 1 || result.speakers.length > 0;
	const out: Line[] = [];
	for (const s of result.segments) {
		const text = s.text.trim();
		if (!text) continue;
		const last = out[out.length - 1];
		if (last && last.channel === s.channel) {
			last.text = `${last.text} ${text}`;
			continue;
		}
		out.push({
			channel: s.channel,
			speaker: named ? speakerOf(result, s.channel, fallback(s.channel)) : '',
			start_ms: s.start_ms,
			text
		});
	}
	return out;
}

/** The state of a transcript in one word: the voicemail's '' and the recording's none are the same */
export type TranscriptState = 'none' | 'pending' | 'done' | 'failed';

export function transcriptState(raw: string): TranscriptState {
	return raw === 'pending' || raw === 'done' || raw === 'failed' ? raw : 'none';
}

/** Why a transcript or a summary failed, as a language key */
export const REASON_KEY: Readonly<Record<string, string>> = {
	time_budget: 'speech.reason_time_budget',
	too_long: 'speech.reason_too_long',
	too_large: 'speech.reason_too_large',
	audio: 'speech.reason_audio',
	engine_not_ready: 'speech.reason_engine_not_ready',
	service_refused: 'speech.reason_service_refused',
	timeout: 'speech.reason_timeout',
	engine_failed: 'speech.reason_engine_failed',
	no_transcript: 'speech.reason_engine_failed',
	no_score: 'speech.reason_no_score'
};

/** The words of a sentiment score from 1 to 5, as language keys */
export const MOOD_KEY: Readonly<Record<number, string>> = {
	1: 'speech.mood_1',
	2: 'speech.mood_2',
	3: 'speech.mood_3',
	4: 'speech.mood_4',
	5: 'speech.mood_5'
};

export function reasonKey(reason: string): string {
	return REASON_KEY[reason] ?? 'speech.reason_engine_failed';
}

/** The share of the install that arrived, 0 to 1; null when it does not say */
export function installShare(install: SpeechInstall): number | null {
	if (install.state !== 'running' || install.total_bytes <= 0) return null;
	return Math.min(1, install.done_bytes / install.total_bytes);
}

/** The key of the install's state line */
export function installKey(install: SpeechInstall): string {
	switch (install.state) {
		case 'running':
			return install.step === 'engine' ? 'speech.install_engine_running' : 'speech.install_model_running';
		case 'done':
			return 'speech.install_done';
		case 'failed':
			return INSTALL_ERROR_KEY[install.error] ?? 'speech.install_failed_download';
	}
	return '';
}

export const INSTALL_ERROR_KEY: Readonly<Record<string, string>> = {
	no_build: 'speech.install_failed_no_build',
	checksum: 'speech.install_failed_checksum',
	archive: 'speech.install_failed_checksum',
	timeout: 'speech.install_failed_download',
	download: 'speech.install_failed_download'
};

/** The key that says how fast a model is */
export const SPEED_KEY: Readonly<Record<SpeechModel['speed'], string>> = {
	fast: 'speech.speed_fast',
	medium: 'speech.speed_medium',
	slow: 'speech.speed_slow',
	slowest: 'speech.speed_slowest'
};

/** The key that names a job: what it makes of what */
export function jobKey(
	kind: 'transcript' | 'summary' | 'sentiment',
	source: 'voicemail' | 'recording'
): string {
	if (kind === 'sentiment') return 'speech.job_sentiment_recording';
	if (kind === 'summary')
		return source === 'voicemail' ? 'speech.job_summary_voicemail' : 'speech.job_summary_recording';
	return source === 'voicemail' ? 'speech.job_transcript_voicemail' : 'speech.job_transcript_recording';
}

/** The key of a role's name */
export const ROLE_KEY: Readonly<Record<Role, string>> = {
	speech_to_text: 'speech.role_speech_to_text',
	text_generation: 'speech.role_text_generation',
	text_to_speech: 'speech.role_text_to_speech'
};

/** The values of the settings form */
export interface FormValues extends Record<string, unknown> {
	transcription: string;
	transcribe_voicemail: boolean;
	transcribe_recordings: boolean;
	language: string;
	model: string;
	threads: string;
	nice: string;
	max_jobs: string;
	time_budget_minutes: string;
	max_audio_minutes: string;
	text_generation: string;
	summarize_voicemail: boolean;
	summarize_recordings: boolean;
	score_sentiment: boolean;
	summary_department_ids: string[];
	summary_prompt: string;
	text_to_speech: string;
	base_url: string;
	speech_to_text_model: string;
	text_model: string;
	text_to_speech_model: string;
	voice: string;
	allow_private: boolean;
	timeout_seconds: string;
	retries: string;
}

/** The roles a form would send to the service */
export function leavingRoles(
	v: Pick<FormValues, 'transcription' | 'text_generation' | 'text_to_speech'>
): Role[] {
	const out: Role[] = [];
	if (v.transcription === 'openai') out.push('speech_to_text');
	if (v.text_generation === 'openai') out.push('text_generation');
	if (v.text_to_speech === 'openai') out.push('text_to_speech');
	return out;
}

/** A whole number of a field in a range, null when it is not one */
export function whole(text: string, min: number, max: number): number | null {
	if (!/^\d+$/.test(text.trim())) return null;
	const n = Number(text.trim());
	return n >= min && n <= max ? n : null;
}

/** Whether a field's value is refused, by its rule */
export function fieldInvalid(v: FormValues, field: keyof FormValues): boolean {
	switch (field) {
		case 'threads':
			return whole(v.threads, 0, 64) === null;
		case 'nice':
			return whole(v.nice, 0, 19) === null;
		case 'max_jobs':
			return whole(v.max_jobs, 1, 4) === null;
		case 'time_budget_minutes':
			return whole(v.time_budget_minutes, 1, 360) === null;
		case 'max_audio_minutes':
			return whole(v.max_audio_minutes, 1, 240) === null;
		case 'timeout_seconds':
			return whole(v.timeout_seconds, 5, 1800) === null;
		case 'retries':
			return whole(v.retries, 0, 5) === null;
		case 'base_url':
			return v.base_url.trim() !== '' && !baseURLOk(v.base_url, v.allow_private);
		case 'summary_prompt':
			return [...v.summary_prompt].length > 8000;
	}
	return false;
}

/** An address the server takes: https, or http with private addresses allowed */
export function baseURLOk(raw: string, allowPrivate: boolean): boolean {
	try {
		const u = new URL(raw.trim());
		if (u.username || u.password || u.search || u.hash) return false;
		return u.protocol === 'https:' || (u.protocol === 'http:' && allowPrivate);
	} catch {
		return false;
	}
}

/** The change of the settings a save sends: the fields that changed, local and service nested */
export function settingsChange(v: FormValues, fields: readonly string[]): SpeechSettingsChange {
	const out: SpeechSettingsChange = {};
	const local: NonNullable<SpeechSettingsChange['local']> = {};
	const service: NonNullable<SpeechSettingsChange['service']> = {};
	for (const f of fields) {
		switch (f) {
			case 'transcription':
				out.transcription = v.transcription as 'off' | 'local' | 'openai';
				break;
			case 'text_generation':
				out.text_generation = v.text_generation as 'off' | 'openai';
				break;
			case 'text_to_speech':
				out.text_to_speech = v.text_to_speech as 'off' | 'openai';
				break;
			case 'transcribe_voicemail':
			case 'transcribe_recordings':
			case 'summarize_voicemail':
			case 'summarize_recordings':
			case 'score_sentiment':
				out[f] = v[f];
				break;
			case 'language':
			case 'summary_prompt':
				out[f] = v[f];
				break;
			case 'summary_department_ids':
				out.summary_department_ids = [...v.summary_department_ids];
				break;
			case 'model':
				local.model = v.model;
				break;
			case 'threads':
			case 'nice':
			case 'max_jobs':
				local[f] = Number(v[f]);
				break;
			case 'time_budget_minutes':
				local.time_budget_seconds = Number(v.time_budget_minutes) * 60;
				break;
			case 'max_audio_minutes':
				local.max_audio_seconds = Number(v.max_audio_minutes) * 60;
				break;
			case 'base_url':
				service.base_url = v.base_url.trim();
				break;
			case 'speech_to_text_model':
			case 'text_model':
			case 'text_to_speech_model':
			case 'voice':
				service[f] = v[f].trim();
				break;
			case 'allow_private':
				service.allow_private = v.allow_private;
				break;
			case 'timeout_seconds':
			case 'retries':
				service[f] = Number(v[f]);
				break;
		}
	}
	if (Object.keys(local).length) out.local = local;
	if (Object.keys(service).length) out.service = service;
	return out;
}

/** The host of an address, for the notice; the address itself when it does not read */
export function hostOf(raw: string): string {
	try {
		return new URL(raw).host;
	} catch {
		return raw;
	}
}

/** The view of the transcript search in the address: ?q=&source=&page= */
export interface SearchView {
	q: string;
	source: '' | 'voicemail' | 'recording';
	page: number;
}

export function searchViewFromParams(p: Pick<URLSearchParams, 'get'>): SearchView {
	const source = p.get('source');
	const page = Number(p.get('page'));
	return {
		q: (p.get('q') ?? '').trim(),
		source: source === 'voicemail' || source === 'recording' ? source : '',
		page: Number.isInteger(page) && page > 0 ? page : 1
	};
}

export function searchViewSearch(v: SearchView): string {
	const p = new URLSearchParams();
	if (v.q) p.set('q', v.q);
	if (v.source) p.set('source', v.source);
	if (v.page > 1) p.set('page', String(v.page));
	const s = p.toString();
	return s ? `?${s}` : '';
}

/** Whether the search has enough to ask the server */
export function searchable(q: string): boolean {
	const n = [...q.trim()].length;
	return n >= 2 && n <= 200;
}

/** The languages a transcript can be set to, besides the box's and detecting it */
export const LANGUAGE_CHOICES = [
	'en',
	'de',
	'fr',
	'es',
	'it',
	'nl',
	'pl',
	'pt',
	'tr',
	'ar',
	'cs',
	'da',
	'sv',
	'no',
	'fi',
	'hu',
	'ro',
	'uk',
	'ja',
	'ko',
	'zh'
] as const;
