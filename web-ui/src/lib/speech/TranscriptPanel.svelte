<!--
  The transcript and the summary of a voicemail message or a recording
  (GET /api/speech/voicemail/{id} or /api/speech/recordings/{id}): what was
  said, line by line with the speaker of each channel of a stereo
  recording and the time into the call, how it was made, the summary, and
  the mood of a recorded call.
  Whoever sees the message or the recording may ask for a transcript and,
  in a department that gets them, a summary; while one is made the panel
  asks again every few seconds. The server refuses what it cannot do
  (no engine ready) and the panel says why next to the button.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getTranscript,
		requestSummary,
		requestTranscript,
		type SpeechResult,
		type Source
	} from '#lib/api/speech.ts';
	import { formatClock, languageName } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import States from '#lib/ui/States.svelte';
	import CallMood from './CallMood.svelte';
	import { reasonKey, transcriptLines, transcriptState } from './speech.ts';

	interface Props {
		source: Source;
		id: string;
		/** Called when the transcript changed, so the list around it can read it again */
		onchanged?: () => void;
	}

	let { source, id, onchanged }: Props = $props();

	let result = $state.raw<SpeechResult | null>(null);
	let loadError = $state<string | null>(null);
	let busy = $state<'' | 'transcript' | 'summary'>('');
	let status = $state('');
	let statusTone = $state<'error' | 'ok'>('ok');
	let generation = 0;

	async function load() {
		const gen = ++generation;
		try {
			const r = await getTranscript(source, id);
			if (gen !== generation) return;
			const before = result;
			result = r;
			loadError = null;
			if (
				before &&
				(before.transcript_state !== r.transcript_state || before.summary_state !== r.summary_state)
			)
				onchanged?.();
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.message ? err.message : t('speech.transcript_load_failed');
		}
	}

	$effect(() => {
		void source;
		void id;
		untrack(() => {
			result = null;
			void load();
		});
	});

	const tstate = $derived(result ? transcriptState(result.transcript_state) : 'none');
	const waiting = $derived(
		tstate === 'pending' || result?.summary_state === 'pending' || result?.sentiment_state === 'pending'
	);

	// While something is made, read it again every few seconds.
	$effect(() => {
		if (!waiting) return;
		const timer = setInterval(() => void load(), 3000);
		return () => clearInterval(timer);
	});

	const lines = $derived(
		result ? transcriptLines(result, (ch) => t('speech.speaker_channel', { channel: String(ch) })) : []
	);

	const madeBy = $derived.by(() => {
		if (!result || tstate !== 'done' || !result.engine) return '';
		const by =
			result.engine === 'local'
				? t('speech.made_local', { model: result.model })
				: t('speech.made_service', { model: result.model });
		return result.language
			? `${by} ${t('speech.made_language', { language: languageName(result.language, result.language) })}`
			: by;
	});

	async function ask(what: 'transcript' | 'summary') {
		busy = what;
		status = '';
		try {
			result = what === 'transcript' ? await requestTranscript(source, id) : await requestSummary(source, id);
			statusTone = 'ok';
			status = what === 'transcript' ? t('speech.transcript_requested') : t('speech.summary_requested');
			onchanged?.();
		} catch (err) {
			statusTone = 'error';
			status = err instanceof Error && err.message ? err.message : t('speech.request_failed');
		} finally {
			busy = '';
		}
	}
</script>

<section class="transcript" aria-labelledby="transcript-{source}-{id}">
	<h3 id="transcript-{source}-{id}" class="transcript-title">{t('speech.transcript_title')}</h3>
	{#if loadError}
		<States kind="error" message={loadError} onretry={() => void load()} />
	{:else if !result}
		<States kind="loading" lines={2} />
	{:else}
		{#if tstate === 'done' && lines.length}
			<ol class="lines">
				{#each lines as line, i (i)}
					<li class="line">
						<span class="at">{formatClock(line.start_ms / 1000)}</span>
						<p class="said">
							{#if line.speaker}<span class="speaker">{line.speaker}</span>{/if}
							{line.text}
						</p>
					</li>
				{/each}
			</ol>
			{#if madeBy}<p class="made-by">{madeBy}</p>{/if}
		{:else if tstate === 'done'}
			<p class="muted">{t('speech.transcript_silent')}</p>
		{:else if tstate === 'pending'}
			<p class="muted" aria-live="polite">{t('speech.transcript_pending')}</p>
		{:else if tstate === 'failed'}
			<p class="muted">{t('speech.transcript_failed', { reason: t(reasonKey(result.error)) })}</p>
		{:else}
			<p class="muted">{t('speech.transcript_none')}</p>
		{/if}

		{#if result.summary_state !== 'none' || result.summary_available}
			<h3 class="transcript-title summary-title">{t('speech.summary_title')}</h3>
			{#if result.summary_state === 'done'}
				<p class="summary">{result.summary}</p>
			{:else if result.summary_state === 'pending'}
				<p class="muted" aria-live="polite">{t('speech.summary_pending')}</p>
			{:else if result.summary_state === 'failed'}
				<p class="muted">{t('speech.summary_failed', { reason: t(reasonKey(result.summary_error)) })}</p>
			{:else}
				<p class="muted">{t('speech.summary_none')}</p>
			{/if}
		{/if}

		<CallMood {result} />

		<div class="actions">
			{#if tstate !== 'pending'}
				<Button
					class="make-transcript"
					size="sm"
					busy={busy === 'transcript'}
					onclick={() => void ask('transcript')}
					>{tstate === 'none' ? t('speech.make_transcript') : t('speech.make_transcript_again')}</Button
				>
			{/if}
			{#if result.summary_available && tstate === 'done' && result.text && result.summary_state !== 'pending'}
				<Button class="make-summary" size="sm" busy={busy === 'summary'} onclick={() => void ask('summary')}
					>{result.summary_state === 'done'
						? t('speech.make_summary_again')
						: t('speech.make_summary')}</Button
				>
			{/if}
		</div>
		<FormStatus message={status} tone={statusTone} />
	{/if}
</section>

<style>
	.transcript {
		margin-block: var(--space-4);
		max-width: var(--measure);
	}
	.transcript-title {
		margin: 0 0 var(--space-2);
		font-size: var(--text-base);
		font-weight: 600;
	}
	.summary-title {
		margin-block-start: var(--space-4);
	}
	.lines {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-2);
	}
	.line {
		display: grid;
		grid-template-columns: 3.5rem 1fr;
		gap: var(--space-2);
		align-items: baseline;
	}
	.at {
		color: var(--text-muted);
		font-variant-numeric: tabular-nums;
		font-size: var(--text-sm);
	}
	.said {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.speaker {
		font-weight: var(--strong);
		margin-inline-end: var(--space-1);
	}
	.speaker::after {
		content: ':';
	}
	.summary {
		margin: 0;
		white-space: pre-line;
		overflow-wrap: anywhere;
	}
	.made-by,
	.muted {
		margin: var(--space-2) 0 0;
		color: var(--text-muted);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-block-start: var(--space-3);
	}
</style>
