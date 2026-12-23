<!--
  The recording of one greeting: listen to it and remove it, or upload a
  WAV or MP3 file that then plays instead of the prompts (ivr.edit). Each action
  happens at once and says so below.
-->
<script lang="ts">
	import { greetingPath, removeGreeting, uploadGreeting, type IVRMenu } from '#lib/api/ivr.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import RecordMenu from '#lib/media/RecordMenu.svelte';
	import { link } from '#lib/nav.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		menu: IVRMenu;
		language: string;
		/** The language's name for screen readers */
		languageName: string;
		canEdit: boolean;
		onchanged: (m: IVRMenu) => void;
	}

	let { menu, language, languageName, canEdit, onchanged }: Props = $props();

	let files = $state<FileList | null>(null);
	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let stamp = $state(Date.now());

	const saved = $derived(menu.greetings.find((g) => g.language === language));

	async function save(file: File) {
		onchanged(await uploadGreeting(menu.id, language, file));
		stamp = Date.now();
		files = null;
		line = { message: t('ivr.recording_uploaded'), tone: 'ok' };
	}

	async function upload() {
		const file = files?.[0];
		if (!file) return;
		busy = true;
		try {
			await save(file);
		} catch (err) {
			line = { message: failureText(err, t('ivr.upload_failed')) ?? '', tone: 'error' };
		} finally {
			busy = false;
		}
	}

	async function remove() {
		const ok = await confirm({
			title: t('ivr.remove_recording_title'),
			message: t('ivr.remove_recording_confirm'),
			confirmLabel: t('ivr.remove_recording'),
			danger: true
		});
		if (!ok) return;
		try {
			onchanged(await removeGreeting(menu.id, language));
			line = { message: t('ivr.recording_removed'), tone: 'ok' };
		} catch (err) {
			line = { message: failureText(err, t('ivr.action_failed')) ?? '', tone: 'error' };
		}
	}
</script>

<div class="recording">
	{#if saved?.has_recording}
		<p class="recording-line">{t('ivr.recording_plays')}</p>
		<audio
			controls
			preload="none"
			src={link(greetingPath(menu.id, language)) + `?v=${stamp}`}
			aria-label={t('ivr.listen', { language: languageName })}
		></audio>
		{#if canEdit}
			<Button size="sm" class="remove-recording" icon={ICONS.delete} onclick={() => void remove()}
				>{t('ivr.remove_recording_menu')}</Button
			>
		{/if}
	{:else if canEdit && saved}
		<Field label={t('ivr.recording_file')} hint={t('ivr.recording_hint')}>
			{#snippet children(f)}<FilePicker
					{...f}
					class="recording-file"
					accept="audio/wav,audio/x-wav,audio/mpeg,.wav,.mp3"
					bind:files
				/>{/snippet}
		</Field>
		<Button
			size="sm"
			class="upload-recording"
			icon={ICONS.upload}
			{busy}
			disabled={!files?.length}
			onclick={() => void upload()}>{t('ivr.upload')}</Button
		>
		<RecordMenu size="sm" disabled={busy} onsave={save} />
	{:else if canEdit}
		<p class="muted">{t('ivr.recording_after_save')}</p>
	{/if}
	<FormStatus message={line.message} tone={line.tone} />
</div>

<style>
	.recording {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	.recording-line {
		margin: 0;
		flex-basis: 100%;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.muted {
		color: var(--text-muted);
	}
	audio {
		max-width: 100%;
	}
</style>
