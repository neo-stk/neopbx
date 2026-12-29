<!--
  Records something to say with one's own phone: the server rings the
  person's extension, they speak after the tone, and the page then plays
  what they said. `onsave` uploads it like any file; nothing callers hear
  changes before Save. Closing the dialog while the phone rings or records
  ends the call. `text` is what to say, to read from.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		cancelPhoneRecording,
		phoneRecording,
		phoneRecordingFile,
		startPhoneRecording
	} from '#lib/api/prompts.ts';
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
	/** How many questions in a row may go unanswered before the call counts as lost */
	const MAX_LOST = 10;

	let phase = $state<'ringing' | 'recording' | 'recorded' | 'saving' | 'failed'>('ringing');
	let error = $state('');
	let file = $state.raw<File | null>(null);
	let url = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	let closed = false;
	/** The phone rings or records */
	let calling = false;

	function reset() {
		clearTimeout(timer);
		if (url) URL.revokeObjectURL(url);
		url = '';
		file = null;
	}

	/** The phone goes on ringing at worst: nobody is left to read an error */
	function hangUp() {
		cancelPhoneRecording().catch(() => undefined);
	}

	function fail(message: string) {
		calling = false;
		phase = 'failed';
		error = message;
	}

	async function start() {
		reset();
		error = '';
		phase = 'ringing';
		try {
			const { id } = await startPhoneRecording();
			if (closed) hangUp();
			else {
				calling = true;
				ask(id);
			}
		} catch (err) {
			fail(err instanceof Error && err.message ? err.message : t('media.record_failed'));
		}
	}

	function ask(id: string, lost = 0) {
		timer = setTimeout(async () => {
			let now;
			try {
				now = await phoneRecording();
			} catch (err) {
				if (closed) return;
				// The phone goes on without this page: a lost answer does not end the call, a refusal does
				const refused = err instanceof ApiError && err.status >= 400 && err.status < 500;
				if (!refused && lost + 1 < MAX_LOST) return ask(id, lost + 1);
				hangUp();
				return fail(t('media.phone_failed'));
			}
			if (closed) return;
			try {
				if (now.state === 'failed' || now.id !== id) return fail(t('media.phone_failed'));
				if (now.state !== 'ready') {
					phase = now.state;
					return ask(id);
				}
				calling = false;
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
			if (calling) hangUp();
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
