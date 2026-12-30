<!--
  An announcement of the admins' own (prompt.edit in its department): its
  name, and a recording per language, WAV or MP3. A new one takes its name,
  its department and the first recording at once; on one that exists, a
  recording is added, heard and removed right away, and the name is saved.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		createAnnouncement,
		deleteAnnouncement,
		recordingPath,
		removeRecording,
		renameAnnouncement,
		byLanguage,
		uploadRecording,
		type Announcement
	} from '#lib/api/announcements.ts';
	import type { MusicDepartment } from '#lib/api/media.ts';
	import { formatDuration } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import RecordMenu from '#lib/media/RecordMenu.svelte';
	import { link } from '#lib/nav.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { departmentsWith, holdsIn, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		/** null adds one */
		announcement: Announcement | null;
		departments: readonly MusicDepartment[];
		editable: boolean;
		onclose: () => void;
		/** After every change, with the announcement as it is now */
		onchanged: (a: Announcement) => void;
	}

	let { announcement, departments, editable, onclose, onchanged }: Props = $props();

	let current = $state.raw(untrack(() => announcement));
	let files = $state<FileList | null>(null);
	let language = $state('');
	let busy = $state(false);
	let line = $state<{ message: string; tone: 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let stamp = $state(Date.now());

	const languages = $derived(session.raw?.lang.available ?? []);
	const languageName = (code: string) =>
		code === ''
			? current && current.recordings.length > 1
				? t('ivr.greeting_default')
				: t('announcements.all_languages')
			: (languages.find((l) => l.code === code)?.native ?? code);
	const languageOptions = $derived([
		{ value: '', label: t('announcements.all_languages') },
		...languages.filter((l) => l.code.length === 2).map((l) => ({ value: l.code, label: l.native }))
	]);

	const choices = $derived.by(() => {
		const own = departments
			.filter((d) => holdsIn('prompt.edit', d.department_id))
			.map((d) => ({ id: d.department_id, name: d.name }));
		if (own.length) return own;
		return holdsIn('prompt.edit', '') ? [] : departmentsWith('prompt.edit');
	});

	const form = createForm({
		initial: untrack(() => ({
			name: announcement?.name ?? '',
			department_id: ''
		})),
		validate: (v) => ({ name: v.name.trim() ? undefined : t('announcements.name_required') }),
		submit: async (v) => {
			try {
				if (current) {
					show(await renameAnnouncement(current.id, v.name.trim()));
					onclose();
					return;
				}
				const made = await createAnnouncement({
					name: v.name.trim(),
					department_id: v.department_id || choices[0]?.id || undefined
				});
				const file = files?.[0];
				if (file) {
					try {
						show(await uploadRecording(made.id, language, file));
					} catch (err) {
						// Without its recording nobody asked for it
						await deleteAnnouncement(made.id).catch(() => {});
						throw err;
					}
				} else show(made);
				onclose();
			} catch (err) {
				throw new FormError(failureText(err, t('music.action_failed')) ?? '');
			}
		}
	});

	function show(a: Announcement) {
		current = a;
		stamp = Date.now();
		onchanged(a);
	}

	async function run(action: () => Promise<Announcement>) {
		busy = true;
		line = { message: '', tone: 'neutral' };
		try {
			show(await action());
			files = null;
		} catch (err) {
			line = { message: failureText(err, t('music.action_failed')) ?? '', tone: 'error' };
		} finally {
			busy = false;
		}
	}

	async function add() {
		const file = files?.[0];
		const a = current;
		if (file && a) await run(() => uploadRecording(a.id, language, file));
	}

	/** A recording just made replaces the language's like an upload */
	async function save(file: File) {
		if (current) show(await uploadRecording(current.id, language, file));
	}

	async function remove(of: string) {
		const a = current;
		if (!a) return;
		const ok = await confirm({
			title: t('ivr.remove_recording_title'),
			message: languageName(of),
			confirmLabel: t('ivr.remove_recording'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (ok) await run(() => removeRecording(a.id, of));
	}
</script>

{#snippet picker()}
	<Field label={t('ivr.greeting_language')} width="medium">
		{#snippet children(f)}<Select
				{...f}
				class="recording-language"
				options={languageOptions}
				bind:value={language}
			/>{/snippet}
	</Field>
	<Field label={t('ivr.recording_file')} hint={t('music.file_hint')}>
		{#snippet children(f)}<FilePicker
				{...f}
				class="recording-file"
				accept="audio/wav,audio/x-wav,audio/mpeg,.wav,.mp3"
				bind:files
			/>{/snippet}
	</Field>
{/snippet}

<Sheet
	class="announcement-sheet"
	title={announcement ? announcement.name : t('announcements.add')}
	status={line.message || form.status.message}
	statusTone={line.tone === 'error' || form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !busy && !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<fieldset class="plain" disabled={!editable}>
			<Field label={t('music.name')} error={form.errors.name} required>
				{#snippet children(f)}<Input
						{...f}
						class="announcement-name"
						data-autofocus
						maxlength={60}
						placeholder={t('announcements.name_placeholder')}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
			{#if !current && choices.length > 1}
				<Field label={t('music.department')}>
					{#snippet children(f)}<Select
							{...f}
							options={choices.map((d) => ({ value: d.id, label: d.name }))}
							bind:value={
								() => form.values.department_id || choices[0]?.id || '',
								(id) => (form.values.department_id = id)
							}
						/>{/snippet}
				</Field>
			{/if}
			{#if !current}{@render picker()}{/if}
		</fieldset>
	</form>
	{#if current}
		<FormSection title={t('server.nav.recordings')}>
			{#if current.recordings.length}
				<ul class="recordings">
					{#each byLanguage(current.recordings) as r (r.language)}
						<li class="recording" data-language={r.language || 'default'}>
							<span class="recording-name">{languageName(r.language)}</span>
							<span class="recording-length">{formatDuration(Math.round(r.duration_ms / 1000))}</span>
							{#if editable}
								<IconButton
									icon={ICONS.delete}
									class="remove-recording"
									label={t('music.remove')}
									disabled={busy}
									onclick={() => void remove(r.language)}
								/>
							{/if}
							<audio
								controls
								preload="none"
								src={link(recordingPath(current.id, r.language)) + `?v=${stamp}`}
								aria-label={t('music.listen_to', { name: languageName(r.language) })}
							></audio>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="muted">{t('announcements.no_recording')}</p>
			{/if}
			{#if editable}
				{@render picker()}
				<div class="add">
					<Button
						class="upload-recording"
						icon={ICONS.upload}
						{busy}
						disabled={!files?.length}
						onclick={() => void add()}>{t('music.upload')}</Button
					>
					<RecordMenu disabled={busy} onsave={(file) => save(file)} />
				</div>
			{/if}
		</FormSection>
	{/if}
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{#if editable}
			<Button variant="primary" type="submit" form={form.id} busy={form.busy}
				>{announcement ? t('queues.save') : t('announcements.add')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.plain {
		border: 0;
		margin: 0;
		padding: 0;
		min-width: 0;
	}
	.recordings {
		list-style: none;
		margin: 0 0 var(--space-4);
		padding: 0;
	}
	.recording {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
		padding: var(--space-3) 0;
		border-block-end: 1px solid var(--rule);
	}
	.recording-name {
		flex: 1;
		font-weight: var(--strong);
	}
	.recording-length,
	.muted {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.add {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.recording audio {
		flex-basis: 100%;
		width: 100%;
	}
</style>
