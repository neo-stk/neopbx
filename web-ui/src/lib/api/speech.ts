/**
 * Speech: /api/speech/settings, /status, /models (install and remove),
 * /check, /speak, /search, and the transcripts of voicemail messages and
 * recordings (/api/speech/voicemail/{id}, /api/speech/recordings/{id},
 * each with /transcribe and /summarize). Shapes as in openapi.json
 * (SpeechSettings, SpeechLocalSettings, SpeechServiceSettings,
 * SpeechStatus, SpeechLocalStatus, SpeechInstall, SpeechQueueItem,
 * SpeechJobDone, SpeechModel, SpeechResult, SpeechSegment, SpeechHit,
 * SpeechHitPage). docs/speech.md describes the model.
 */

import * as v from 'valibot';
import { link } from '#lib/nav.ts';
import { ApiError, api, getCsrfToken, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const ROLES = ['speech_to_text', 'text_generation', 'text_to_speech'] as const;
export type Role = (typeof ROLES)[number];

/** Transcripts of the recordings of a queue or an extension, or of the messages of a voicemail box: as the server is set, or its own */
export const RECORDING_TRANSCRIPTS = ['server', 'on', 'off'] as const;
export type RecordingTranscripts = (typeof RECORDING_TRANSCRIPTS)[number];

export const SpeechLocalSettings = v.object({
	model: v.string(),
	threads: v.number(),
	nice: v.number(),
	max_jobs: v.number(),
	time_budget_seconds: v.number(),
	max_audio_seconds: v.number()
});
export type SpeechLocalSettings = v.InferOutput<typeof SpeechLocalSettings>;

export const SpeechServiceSettings = v.object({
	base_url: v.string(),
	speech_to_text_model: v.string(),
	text_model: v.string(),
	text_to_speech_model: v.string(),
	voice: v.string(),
	allow_private: v.boolean(),
	timeout_seconds: v.number(),
	max_upload_bytes: v.number(),
	retries: v.number()
});
export type SpeechServiceSettings = v.InferOutput<typeof SpeechServiceSettings>;

export const SpeechSettings = v.object({
	transcription: v.picklist(['off', 'local', 'openai']),
	transcribe_voicemail: v.boolean(),
	transcribe_recordings: v.boolean(),
	language: v.string(),
	text_generation: v.picklist(['off', 'openai']),
	summarize_voicemail: v.boolean(),
	summarize_recordings: v.boolean(),
	/** Score the mood of recorded calls, in the departments that get summaries */
	score_sentiment: v.boolean(),
	summary_department_ids: v.array(v.string()),
	summary_prompt: v.string(),
	text_to_speech: v.picklist(['off', 'openai']),
	local: SpeechLocalSettings,
	service: SpeechServiceSettings,
	api_key_set: v.boolean(),
	/** A queue or an extension has its own setting for recording transcripts */
	recording_transcripts_differ: v.boolean(),
	/** A voicemail box has its own setting for its transcripts */
	voicemail_transcripts_differ: v.boolean(),
	leaving: v.array(v.picklist(ROLES))
});
export type SpeechSettings = v.InferOutput<typeof SpeechSettings>;

/** A change of the settings: what it leaves out keeps its value, inside local and service too */
export type SpeechSettingsChange = Partial<
	Omit<
		SpeechSettings,
		| 'local'
		| 'service'
		| 'api_key_set'
		| 'recording_transcripts_differ'
		| 'voicemail_transcripts_differ'
		| 'leaving'
	> & {
		local: Partial<SpeechLocalSettings>;
		service: Partial<SpeechServiceSettings>;
		/** The service's key: left out keeps it, '' removes it */
		api_key: string;
	}
>;

export const SpeechLocalStatus = v.object({
	engine_installed: v.boolean(),
	engine_version: v.string(),
	arch: v.string(),
	cpu_supported: v.boolean(),
	build_published: v.boolean(),
	models: v.array(v.string())
});
export type SpeechLocalStatus = v.InferOutput<typeof SpeechLocalStatus>;

export const SpeechInstall = v.object({
	state: v.picklist(['idle', 'running', 'done', 'failed']),
	model: v.string(),
	step: v.string(),
	done_bytes: v.number(),
	total_bytes: v.number(),
	error: v.string(),
	started_at: v.nullable(v.string()),
	finished_at: v.nullable(v.string())
});
export type SpeechInstall = v.InferOutput<typeof SpeechInstall>;

const Kind = v.picklist(['transcript', 'summary', 'sentiment']);
const Source = v.picklist(['voicemail', 'recording']);

export const SpeechQueueItem = v.object({
	kind: Kind,
	source: Source,
	source_id: v.string(),
	running: v.boolean(),
	queued_at: v.string(),
	started_at: v.nullable(v.string())
});
export type SpeechQueueItem = v.InferOutput<typeof SpeechQueueItem>;

export const SpeechJobDone = v.object({
	kind: Kind,
	source: Source,
	source_id: v.string(),
	engine: v.string(),
	ok: v.boolean(),
	error: v.string(),
	duration_ms: v.number(),
	finished_at: v.string()
});
export type SpeechJobDone = v.InferOutput<typeof SpeechJobDone>;

export const SpeechRoleState = v.object({
	role: v.picklist(ROLES),
	engine: v.string(),
	ready: v.boolean(),
	reason: v.string(),
	model: v.string()
});
export type SpeechRoleState = v.InferOutput<typeof SpeechRoleState>;

export const SpeechStatus = v.object({
	roles: v.array(SpeechRoleState),
	local: SpeechLocalStatus,
	install: SpeechInstall,
	speed_percent: v.number(),
	speed_jobs: v.number(),
	queue: v.array(SpeechQueueItem),
	recent: v.array(SpeechJobDone),
	default_threads: v.number()
});
export type SpeechStatus = v.InferOutput<typeof SpeechStatus>;

export const SPEEDS = ['fast', 'medium', 'slow', 'slowest'] as const;

export const SpeechModel = v.object({
	name: v.string(),
	file: v.string(),
	size_bytes: v.number(),
	sha256: v.string(),
	memory_bytes: v.number(),
	speed: v.picklist(SPEEDS),
	installed: v.boolean(),
	licence: v.string(),
	source: v.string()
});
export type SpeechModel = v.InferOutput<typeof SpeechModel>;

export const SpeechWord = v.object({ text: v.string(), start_ms: v.number(), end_ms: v.number() });

export const SpeechSegment = v.object({
	channel: v.number(),
	start_ms: v.number(),
	end_ms: v.number(),
	text: v.string(),
	words: v.array(SpeechWord)
});
export type SpeechSegment = v.InferOutput<typeof SpeechSegment>;

export const SpeechSpeaker = v.object({ channel: v.number(), name: v.string(), number: v.string() });
export type SpeechSpeaker = v.InferOutput<typeof SpeechSpeaker>;

export const SUMMARY_STATES = ['none', 'pending', 'done', 'failed'] as const;

export const SpeechResult = v.object({
	source: Source,
	source_id: v.string(),
	transcript_state: v.string(),
	text: v.string(),
	language: v.string(),
	segments: v.array(SpeechSegment),
	speakers: v.array(SpeechSpeaker),
	engine: v.string(),
	model: v.string(),
	error: v.string(),
	transcribed_at: v.nullable(v.string()),
	processing_ms: v.number(),
	audio_ms: v.number(),
	summary: v.string(),
	summary_state: v.picklist(SUMMARY_STATES),
	summary_engine: v.string(),
	summary_model: v.string(),
	summary_error: v.string(),
	summarized_at: v.nullable(v.string()),
	department_id: v.string(),
	summary_available: v.boolean(),
	/** The mood of a recorded call, 1 (very negative) to 5 (very positive); null without one */
	sentiment_score: v.nullable(v.number()),
	sentiment_state: v.picklist(SUMMARY_STATES),
	sentiment_error: v.string()
});
export type SpeechResult = v.InferOutput<typeof SpeechResult>;

export const SpeechHit = v.object({
	source: Source,
	source_id: v.string(),
	at: v.string(),
	from_number: v.string(),
	from_name: v.string(),
	to_number: v.string(),
	to_name: v.string(),
	duration_ms: v.number(),
	snippet: v.string(),
	box_id: v.string()
});
export type SpeechHit = v.InferOutput<typeof SpeechHit>;

export const SpeechHitPage = pageOf(SpeechHit);
export type SpeechHitPage = v.InferOutput<typeof SpeechHitPage>;

export function getSpeechSettings(signal?: AbortSignal): Promise<SpeechSettings> {
	return api(wrapped(SpeechSettings), '/api/speech/settings', { signal });
}

export function saveSpeechSettings(body: SpeechSettingsChange): Promise<SpeechSettings> {
	return api(wrapped(SpeechSettings), '/api/speech/settings', { method: 'PATCH', body });
}

export function getSpeechStatus(signal?: AbortSignal): Promise<SpeechStatus> {
	return api(wrapped(SpeechStatus), '/api/speech/status', { signal });
}

export function listSpeechModels(signal?: AbortSignal): Promise<SpeechModel[]> {
	return api(wrapped(v.array(SpeechModel)), '/api/speech/models', { signal });
}

export function installSpeechModel(name: string): Promise<SpeechInstall> {
	return api(wrapped(SpeechInstall), `/api/speech/models/${encodeURIComponent(name)}/install`, {
		method: 'POST',
		body: {}
	});
}

export function removeSpeechModel(name: string): Promise<SpeechLocalStatus> {
	return api(wrapped(SpeechLocalStatus), `/api/speech/models/${encodeURIComponent(name)}`, {
		method: 'DELETE'
	});
}

export function checkSpeechService(): Promise<{ models: number }> {
	return api(wrapped(v.object({ models: v.number() })), '/api/speech/check', { method: 'POST', body: {} });
}

/** The text spoken by the text-to-speech engine, as a WAV file */
export async function speakText(text: string, language: string): Promise<Blob> {
	const res = await fetch(link('/api/speech/speak'), {
		method: 'POST',
		credentials: 'same-origin',
		headers: {
			'Content-Type': 'application/json',
			Accept: 'audio/wav, application/json',
			'X-CSRF-Token': getCsrfToken()
		},
		body: JSON.stringify({ text, language })
	});
	if (res.ok) return res.blob();
	let message = '';
	let code = '';
	try {
		const body = (await res.json()) as { error?: string; code?: string };
		message = body.error ?? '';
		code = body.code ?? '';
	} catch {
		// not JSON
	}
	throw new ApiError(message, res.status, { code });
}

export interface SearchQuery {
	q: string;
	source?: '' | 'voicemail' | 'recording';
	limit?: number;
	offset?: number;
}

export function searchTranscripts(query: SearchQuery, signal?: AbortSignal): Promise<SpeechHitPage> {
	return api(wrapped(SpeechHitPage), '/api/speech/search', {
		query: { q: query.q, source: query.source || undefined, limit: query.limit, offset: query.offset },
		signal
	});
}

export type Source = 'voicemail' | 'recording';

function sourcePath(source: Source, id: string): string {
	return `/api/speech/${source === 'voicemail' ? 'voicemail' : 'recordings'}/${encodeURIComponent(id)}`;
}

export function getTranscript(source: Source, id: string, signal?: AbortSignal): Promise<SpeechResult> {
	return api(wrapped(SpeechResult), sourcePath(source, id), { signal });
}

export function requestTranscript(source: Source, id: string): Promise<SpeechResult> {
	return api(wrapped(SpeechResult), `${sourcePath(source, id)}/transcribe`, { method: 'POST', body: {} });
}

export function requestSummary(source: Source, id: string): Promise<SpeechResult> {
	return api(wrapped(SpeechResult), `${sourcePath(source, id)}/summarize`, { method: 'POST', body: {} });
}
