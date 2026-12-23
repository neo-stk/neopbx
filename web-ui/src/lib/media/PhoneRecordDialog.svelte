<!--
  Records something to say with one's own phone: the server rings the
  person's extension, they speak after the tone, and the page then plays
  what they said. `onsave` uploads it like any file; nothing callers hear
  changes before Save. `text` is what to say, to read from.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { phoneRecording, phoneRecordingFile, startPhoneRecording } from '#lib/api/prompts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import AudioPlayer from './AudioPlayer.svelte';

	interface Props {
		title: string;
		text?: string;
		onsave: (file: File) => Promise<void>;
		onclose: () => void;
	}

	let { title, text = '', onsave, onclose }: Props = $props();

	/** How often the page asks how the call is going */
	const EVERY_MS = 1500;

	let phase = $state<'ringing' | 'recording' | 'recorded' | 'saving' | 'failed'>('ringing');
	let error = $state('');
	let file = $state.raw<File | null>(null);
	let url = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	let closed = false;

	function reset() {
		clearTimeout(timer);
		if (url) URL.revokeObjectURL(url);
		url = '';
		file = null;
	}

	function fail(message: string) {
		phase = 'failed';
		error = message;
	}

	async function start() {
		reset();
		error = '';
		phase = 'ringing';
		try {
			const { id } = await startPhoneRecording();
			if (!closed) ask(id);
		} catch (err) {
			fail(err instanceof Error && err.message ? err.message : t('media.record_failed'));
		}
	}

	function ask(id: string) {
		timer = setTimeout(async () => {
			try {
				const now = await phoneRecording();
				if (closed) return;
				if (now.state === 'failed' || now.id !== id) return fail(t('media.phone_failed'));
				if (now.state !== 'ready') {
					phase = now.state;
					return ask(id);
				}
				const made = await phoneRecordingFile();
				if (closed) return;
				file = made;
				url = URL.createObjectURL(made);
				phase = 'recorded';
			} catch {
				if (!closed) fail(t('media.phone_failed'));
			}
		}, EVERY_MS);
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

	onMount(() => {
		void start();
		return () => {
			closed = true;
			reset();
		};
	});
</script>

<Dialog {title} {onclose}>
	{#if text}<p class="say">{text}</p>{/if}
	{#if phase === 'recorded' || phase === 'saving'}
		<AudioPlayer src={url} label={title} />
	{:else if phase !== 'failed'}
		<p class="now" role="status">
			{phase === 'ringing' ? t('voicemail.greeting_ringing') : t('media.phone_recording')}
		</p>
	{/if}
	<FormStatus tone={error ? 'error' : 'neutral'} message={error} />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		{#if phase === 'recorded' || phase === 'saving' || phase === 'failed'}
			<Button
				icon="call"
				variant={phase === 'failed' ? 'primary' : undefined}
				disabled={phase === 'saving'}
				onclick={() => void start()}>{t('media.record_again')}</Button
			>
		{/if}
		{#if phase === 'recorded' || phase === 'saving'}
			<Button variant="primary" icon={ICONS.save} busy={phase === 'saving'} onclick={() => void save()}
				>{t('media.record_save')}</Button
			>
		{/if}
	{/snippet}
</Dialog>

<style>
	.say {
		margin: 0 0 var(--space-4);
		font-size: var(--text-lg);
	}
	.now {
		margin: 0;
	}
</style>
