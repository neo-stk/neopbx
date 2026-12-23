<!--
  One prompt of a set: each piece of it to listen to, and with `editable`
  to record with the microphone or by phone, to upload as WAV or MP3, or to
  give back to the sound pack. Each change plays on the next call.
-->
<script lang="ts">
	import {
		removeSound,
		soundPath,
		uploadSound,
		type CataloguePrompt,
		type PromptSound
	} from '#lib/api/prompts.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import RecordMenu from '#lib/media/RecordMenu.svelte';
	import { link } from '#lib/nav.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { spoken } from '#lib/prompts/prompts.ts';
	import Button from '#lib/ui/Button.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		set: string;
		prompt: CataloguePrompt;
		language: string;
		editable: boolean;
		onclose: () => void;
		onchanged: () => void;
	}

	let { set, prompt, language, editable, onclose, onchanged }: Props = $props();

	let busy = $state(false);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let stamp = $state(Date.now());

	const words = (s: PromptSound) => s.text || spoken(prompt);

	function done(message: string) {
		line = { message, tone: 'ok' };
		stamp = Date.now();
		onchanged();
	}

	async function save(s: PromptSound, file: File) {
		await uploadSound(set, s.id, language, file);
		done(t('ivr.recording_uploaded'));
	}

	async function upload(s: PromptSound, files: FileList | null) {
		const file = files?.[0];
		if (!file) return;
		busy = true;
		try {
			await save(s, file);
		} catch (err) {
			line = { message: failureText(err, t('ivr.upload_failed')) ?? '', tone: 'error' };
		} finally {
			busy = false;
		}
	}

	async function remove(s: PromptSound) {
		const ok = await confirm({
			title: t('ivr.remove_recording_title'),
			message: t('ivr.remove_recording_confirm'),
			confirmLabel: t('ivr.remove_recording'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await removeSound(set, s.id, language);
			done(t('ivr.recording_removed'));
		} catch (err) {
			line = { message: failureText(err, t('music.action_failed')) ?? '', tone: 'error' };
		}
	}
</script>

<Sheet class="prompt-sheet" title={spoken(prompt)} status={line.message} statusTone={line.tone} {onclose}>
	<ul class="sounds">
		{#each prompt.sounds as s (s.id)}
			<li class="sound" data-sound={s.id} data-source={s.source}>
				<div class="head">
					{#if prompt.sounds.length > 1}<span class="words">{words(s)}</span>{/if}
					<span class="from"
						>{s.source === 'custom'
							? t('audit.target_recording')
							: s.source === 'pack'
								? t('ivr.prompt_set_none')
								: t('announcements.no_recording')}{#if s.duration_ms}
							<span class="length">{formatClock(Math.round(s.duration_ms / 1000))}</span>{/if}</span
					>
				</div>
				{#if s.source !== 'missing'}
					<audio
						controls
						preload="none"
						src={`${link(soundPath(set, s.id, language))}&v=${stamp}`}
						aria-label={t('music.listen_to', { name: words(s) })}
					></audio>
				{/if}
				{#if editable}
					<div class="actions">
						<RecordMenu size="sm" text={words(s)} disabled={busy} onsave={(file) => save(s, file)} />
						<FilePicker
							class="sound-file"
							aria-label={t('ivr.recording_file')}
							accept="audio/wav,audio/x-wav,audio/mpeg,.wav,.mp3"
							disabled={busy}
							bind:files={() => null, (files) => void upload(s, files)}
						/>
						{#if s.source === 'custom'}
							<Button
								size="sm"
								class="remove-sound"
								icon={ICONS.delete}
								disabled={busy}
								onclick={() => void remove(s)}>{t('ivr.remove_recording_menu')}</Button
							>
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ul>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.sounds {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.sound {
		display: grid;
		gap: var(--space-3);
		padding-block: var(--space-4);
	}
	.sound:first-child {
		padding-block-start: 0;
	}
	.sound + .sound {
		border-block-start: 1px solid var(--rule);
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: var(--space-1) var(--space-4);
	}
	.words {
		font-weight: var(--strong);
	}
	.from {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.length {
		margin-inline-start: var(--space-2);
		font-variant-numeric: tabular-nums;
	}
	.sound audio {
		width: 100%;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
</style>
