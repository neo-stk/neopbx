<!--
  A music on hold class. A music pack's class only says what it is. An
  uploaded class takes WAV or MP3 files, which the server trims and sets to
  the music packs' loudness; each file can be heard here, moved up or down
  and removed. Shuffled or in order is saved at once.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		deleteMusicFile,
		getMusicClass,
		musicFileAudioURL,
		orderMusicFiles,
		setMusicSort,
		uploadMusicFile,
		type MusicClassWithFiles,
		type MusicFile
	} from '#lib/api/media.ts';
	import { formatBytes, formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { moveFile } from '#lib/media/media.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	let {
		name,
		editable,
		onclose,
		onchanged
	}: { name: string; editable: boolean; onclose: () => void; onchanged: () => void } = $props();

	let c = $state.raw<MusicClassWithFiles | null>(null);
	let error = $state<string | null>(null);
	let busy = $state(false);
	let status = $state('');
	let files = $state<FileList | null>(null);

	async function load() {
		try {
			c = await getMusicClass(name);
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('music.class_failed');
		}
	}

	$effect(() => {
		void name;
		untrack(() => void load());
	});

	const upload = $derived(c?.source === 'upload');
	const canChange = $derived(editable && upload);

	/** True once the action went through; a failure stands in the sheet's status */
	async function run(action: () => Promise<unknown>, done: string): Promise<boolean> {
		busy = true;
		status = '';
		try {
			await action();
			status = done;
			await load();
			onchanged();
			return true;
		} catch (err) {
			status = err instanceof Error && err.message ? err.message : t('music.action_failed');
			return false;
		} finally {
			busy = false;
		}
	}

	async function add() {
		const file = files?.[0];
		if (!file) return;
		await run(() => uploadMusicFile(name, file), t('music.uploaded', { name: file.name }));
		files = null;
	}

	async function move(f: MusicFile, by: -1 | 1) {
		if (!c) return;
		const ids = moveFile(
			c.file_list.map((x) => x.id),
			f.id,
			by
		);
		await run(() => orderMusicFiles(name, ids), t('music.moved', { name: f.title }));
	}

	async function remove(f: MusicFile) {
		const ok = await confirm({
			title: t('music.remove_title'),
			message: t('music.remove_confirm', { name: f.title }),
			confirmLabel: t('music.remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		const done = t('music.removed', { name: f.title });
		if (await run(() => deleteMusicFile(name, f.id), done)) toast.success(done);
	}

	async function setSort(sort: 'random' | 'alpha') {
		if (!c || sort === c.sort) return;
		await run(
			() => setMusicSort(name, sort),
			sort === 'alpha' ? t('music.sort_saved_alpha') : t('music.sort_saved_random')
		);
	}

	const sortChoices = $derived([
		{ value: 'random' as const, title: t('music.sort_random'), description: t('music.sort_random_hint') },
		{ value: 'alpha' as const, title: t('music.sort_alpha'), description: t('music.sort_alpha_hint') }
	]);
</script>

<Sheet
	class="music-class-sheet"
	title={name}
	subtitle={c ? (upload ? t('music.source_upload') : t('music.source_pack')) : undefined}
	{status}
	statusTone="neutral"
	beforeclose={() => !busy}
	{onclose}
>
	{#if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if !c}
		<States kind="loading" />
	{:else}
		{#if !upload}
			<Notice tone="info" message={t('music.pack_note', { pack: c.pack })} />
		{/if}
		{#if c.files === 0}
			<Notice tone="warning" message={t('music.empty_class')} />
		{/if}
		{#if canChange}
			<FormSection title={t('music.order')}>
				<ChoiceList
					type="radio"
					label={t('music.order')}
					name="class-sort"
					choices={sortChoices}
					value={c.sort}
					onchange={(v: 'random' | 'alpha') => void setSort(v)}
				/>
			</FormSection>
			<FormSection title={t('music.add_file')}>
				<Field label={t('music.file')} hint={t('music.file_hint')}>
					{#snippet children(f)}<FilePicker
							{...f}
							accept="audio/wav,audio/x-wav,audio/mpeg,.wav,.mp3"
							bind:files
						/>{/snippet}
				</Field>
				<div class="upload-row">
					<Button
						class="upload-file"
						icon={ICONS.upload}
						{busy}
						disabled={!files?.length}
						onclick={() => void add()}>{t('music.upload')}</Button
					>
				</div>
			</FormSection>
		{/if}
		{#if upload}
			<FormSection title={t('music.files')}>
				{#if c.file_list.length === 0}
					<p class="note">{t('music.files_empty')}</p>
				{:else}
					<ol class="files" aria-label={t('music.files')}>
						{#each c.file_list as f, i (f.id)}
							<li class="file">
								<div class="file-head">
									<span class="file-title">{formatNumber(f.position)}. {f.title}</span>
									<span class="file-meta">{formatDuration(Math.round(f.duration_ms / 1000))}</span>
									<span class="file-meta">{formatBytes(f.size_bytes)}</span>
								</div>
								<audio
									class="player"
									controls
									preload="none"
									src={musicFileAudioURL(name, f.id)}
									aria-label={t('music.listen_to', { name: f.title })}
								></audio>
								{#if canChange}
									<div class="file-actions">
										<IconButton
											icon="expand_less"
											label={t('music.move_up', { name: f.title })}
											disabled={busy || i === 0}
											onclick={() => void move(f, -1)}
										/>
										<IconButton
											icon="expand_more"
											label={t('music.move_down', { name: f.title })}
											disabled={busy || i === c.file_list.length - 1}
											onclick={() => void move(f, 1)}
										/>
										<Button
											variant="danger-quiet"
											size="sm"
											icon={ICONS.delete}
											disabled={busy}
											onclick={() => void remove(f)}>{t('music.remove_menu')}</Button
										>
									</div>
								{/if}
							</li>
						{/each}
					</ol>
				{/if}
			</FormSection>
		{/if}
	{/if}
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('music.done')}</Button>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
	}
	.upload-row {
		margin-top: var(--space-2);
	}
	.files {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--rule);
	}
	.file {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--rule);
	}
	.file-head {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		justify-content: space-between;
	}
	.file-title {
		font-weight: var(--strong);
		overflow-wrap: anywhere;
	}
	.file-meta {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.player {
		width: 100%;
		max-width: var(--measure);
	}
	.file-actions {
		display: flex;
		gap: var(--space-2);
		align-items: center;
	}
</style>
