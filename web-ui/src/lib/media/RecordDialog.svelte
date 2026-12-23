<!--
  Records something to say with this computer's microphone: Start, Stop,
  listen to it, then save it or record again. `onsave` uploads the WAV
  file; the dialog stays open with the message of an error it throws.
  Nothing leaves the browser before Save. `text` is what to say, to read
  from.
-->
<script lang="ts">
	import { onDestroy } from 'svelte';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { microphoneProblem, microphoneState } from '#lib/softphone/media.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import AudioPlayer from './AudioPlayer.svelte';
	import { canRecord, startRecording, type Recording } from './recorder.ts';

	interface Props {
		title: string;
		text?: string;
		/** The longest recording in seconds; it stops by itself then */
		limit: number;
		onsave: (file: File) => Promise<void>;
		onclose: () => void;
	}

	let { title, text = '', limit, onsave, onclose }: Props = $props();

	type Phase = 'ready' | 'opening' | 'recording' | 'stopping' | 'recorded' | 'saving';
	let phase = $state<Phase>('ready');
	let error = $state('');
	let seconds = $state(0);
	let level = $state(0);
	let file = $state.raw<File | null>(null);
	let url = $state('');
	let recording: Recording | null = null;
	let timer: ReturnType<typeof setInterval> | undefined;
	let closed = false;

	function reset() {
		clearInterval(timer);
		if (url) URL.revokeObjectURL(url);
		url = '';
		file = null;
		seconds = 0;
		level = 0;
	}

	function why(err: unknown): string {
		if (microphoneState(err) === 'denied') return t('softphone.error.microphone_denied');
		const problem = microphoneProblem(err);
		if (problem === 'busy') return t('softphone.error.microphone_busy');
		if (problem === 'missing') return t('softphone.error.microphone_missing');
		return t('media.record_failed');
	}

	async function start() {
		reset();
		error = '';
		if (!canRecord()) {
			error = t('media.record_unsupported');
			return;
		}
		phase = 'opening';
		try {
			const opened = await startRecording();
			if (closed) {
				opened.cancel();
				return;
			}
			recording = opened;
			const began = performance.now();
			phase = 'recording';
			timer = setInterval(() => {
				level = recording?.level() ?? 0;
				seconds = Math.floor((performance.now() - began) / 1000);
				if (seconds >= limit) void stop();
			}, 100);
		} catch (err) {
			phase = 'ready';
			error = why(err);
		}
	}

	async function stop() {
		if (phase !== 'recording' || !recording) return;
		clearInterval(timer);
		phase = 'stopping';
		const running = recording;
		recording = null;
		try {
			const made = await running.stop();
			if (closed) return;
			file = made;
			url = URL.createObjectURL(made);
			phase = 'recorded';
		} catch {
			phase = 'ready';
			error = t('media.record_failed');
		}
	}

	async function save() {
		if (!file) return;
		phase = 'saving';
		error = '';
		try {
			await onsave(file);
		} catch (err) {
			phase = 'recorded';
			error = err instanceof Error && err.message ? err.message : t('media.record_failed');
		}
	}

	onDestroy(() => {
		closed = true;
		recording?.cancel();
		reset();
	});
</script>

<Dialog {title} {onclose}>
	{#if text}<p class="say">{text}</p>{/if}
	{#if phase === 'recorded' || phase === 'saving'}
		<AudioPlayer src={url} label={title} length={seconds} />
	{:else}
		<div class="take">
			<span class="clock" role="timer" aria-label={t('media.record_time')}
				>{formatClock(seconds)} / {formatClock(limit)}</span
			>
			<span
				class="meter"
				role="meter"
				aria-label={t('caller.settings.input_level')}
				aria-valuemin="0"
				aria-valuemax="100"
				aria-valuenow={level}><i style:inline-size={`${level}%`}></i></span
			>
		</div>
	{/if}
	<FormStatus tone={error ? 'error' : 'neutral'} message={error} />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		{#if phase === 'recorded' || phase === 'saving'}
			<Button icon="mic" disabled={phase === 'saving'} onclick={() => void start()}
				>{t('media.record_again')}</Button
			>
			<Button variant="primary" icon={ICONS.save} busy={phase === 'saving'} onclick={() => void save()}
				>{t('media.record_save')}</Button
			>
		{:else if phase === 'recording' || phase === 'stopping'}
			<Button variant="primary" icon="stop" busy={phase === 'stopping'} onclick={() => void stop()}
				>{t('media.record_stop')}</Button
			>
		{:else}
			<Button variant="primary" icon="mic" busy={phase === 'opening'} onclick={() => void start()}
				>{t('media.record_start')}</Button
			>
		{/if}
	{/snippet}
</Dialog>

<style>
	.say {
		margin: 0 0 var(--space-4);
		font-size: var(--text-lg);
	}
	.take {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		min-block-size: 3.5rem;
	}
	.clock {
		font-variant-numeric: tabular-nums;
	}
	.meter {
		flex: 1;
		overflow: hidden;
		block-size: 6px;
		border-radius: 3px;
		background: var(--hover);
	}
	.meter i {
		display: block;
		block-size: 100%;
		background: var(--accent);
	}
	/* Windows contrast themes drop backgrounds: the level keeps its own colour */
	@media (forced-colors: active) {
		.meter {
			border: 1px solid CanvasText;
		}
		.meter i {
			background: CanvasText;
			forced-color-adjust: none;
		}
	}
</style>
