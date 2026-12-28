<!--
  Announcements, prompt sets and music on hold (prompt.view). First the
  admins' own announcements (AnnouncementList) and the prompt sets
  (PromptSetList); then the classes callers hear
  while they wait (docs/media.md). The music packs bring their classes;
  admins make their own and fill them with WAV or MP3 files, which the
  server converts. A class plays its files shuffled or in order. The
  server's default class (server.config) and the class of each department
  sit below. Making and changing classes needs prompt.edit from a system
  role; a department's class prompt.edit in that department.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteMusicClass,
		getCallHandling,
		listMusicClasses,
		listMusicDepartments,
		setDefaultMusicClass,
		setMusicDepartment,
		type MusicClass,
		type MusicDepartment
	} from '#lib/api/media.ts';
	import { formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { usageText } from '#lib/media/media.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Field from '#lib/ui/Field.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import AnnouncementList from './AnnouncementList.svelte';
	import ClassSheet from './ClassSheet.svelte';
	import CreateClassDialog from './CreateClassDialog.svelte';
	import PromptSetList from './PromptSetList.svelte';

	const allowed = can('prompt.view');
	const canEdit = canWrite('prompt.edit');
	const canDefault = can('server.config');

	let classes = $state.raw<MusicClass[]>([]);
	let departments = $state.raw<MusicDepartment[]>([]);
	let defaultClass = $state<string | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const [list, depts] = await Promise.all([listMusicClasses(), listMusicDepartments()]);
			if (gen !== generation) return;
			classes = list;
			departments = depts;
			loadError = null;
			if (canDefault) {
				const ch = await getCallHandling().catch(() => null);
				if (gen === generation) defaultClass = ch?.music_on_hold_class ?? null;
			}
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('music.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	let announcing = $state(false);
	let creating = $state(false);
	let open = $state<string | null>(null);

	const deptNames = $derived(new Map(departments.map((d) => [d.department_id, d.name])));
	const playable = $derived(classes.filter((c) => c.files > 0));
	const classOptions = $derived(playable.map((c) => ({ value: c.name, label: c.name })));

	async function remove(c: MusicClass) {
		const ok = await confirm({
			title: t('music.delete_title'),
			message: t('music.delete_confirm', { name: c.name }),
			confirmLabel: t('music.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteMusicClass(c.name);
			toast.success(t('music.deleted', { name: c.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('music.action_failed'));
		}
	}

	async function saveDefault(name: string) {
		try {
			const ch = await setDefaultMusicClass(name);
			defaultClass = ch.music_on_hold_class;
			toast.success(t('music.default_saved', { name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('music.action_failed'));
		}
	}

	async function saveDepartment(d: MusicDepartment, cls: string) {
		try {
			await setMusicDepartment(d.department_id, cls);
			toast.success(
				cls
					? t('music.department_saved', { name: d.name, class: cls })
					: t('music.department_default', { name: d.name })
			);
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('music.action_failed'));
		}
	}

	const columns = $derived<Column<MusicClass>[]>([
		{ id: 'name', label: t('music.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'sort', label: t('music.order'), cell: sortCell, class: 'col-nowrap' },
		{ id: 'files', label: t('music.files'), cell: filesCell, class: 'col-nowrap' },
		{ id: 'use', label: t('music.used_by'), cell: useCell },
		{
			id: 'actions',
			label: t('music.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
	const deptColumns = $derived<Column<MusicDepartment>[]>([
		{ id: 'name', label: t('music.department'), cell: deptNameCell, primary: true },
		{ id: 'class', label: t('music.class'), cell: deptClassCell }
	]);
</script>

{#snippet nameCell(c: MusicClass)}{c.name}<span class="cell-sub"
		>{c.source === 'pack' ? t('music.source_pack') : t('music.source_upload')}</span
	>{/snippet}
{#snippet sortCell(c: MusicClass)}{c.sort === 'alpha'
		? t('music.sort_alpha')
		: t('music.sort_random')}{/snippet}
{#snippet filesCell(c: MusicClass)}{#if c.files}{tn('music.files_one', 'music.files_other', c.files, {
			count: formatNumber(c.files)
		})}<span class="cell-sub">{formatDuration(Math.round(c.duration_ms / 1000))}</span>{:else}<Empty
			word={t('music.no_files')}
		/>{/if}{/snippet}
{#snippet useCell(c: MusicClass)}
	{@const words = usageText(c, deptNames, {
		default: t('music.used_default'),
		department: (name) => t('music.used_department', { name }),
		queue: (name) => t('music.used_queue', { name }),
		discord: (name) => `${t('callrules.kind_discord_channel')} ${name}`,
		flow: (name) => `${t('callrules.kind_call_flow')} ${name}`
	})}
	{#if words.length}{joinParts(words)}{:else}<Empty word={t('music.unused')} />{/if}
{/snippet}
{#snippet actionsCell(c: MusicClass)}
	<MenuButton kebab label={t('music.actions_for', { name: c.name })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => (open = c.name)}>{t('music.open')}</MenuItem>
		{#if canEdit && c.source === 'upload'}
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(c)}
				>{t('music.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}
{#snippet deptNameCell(d: MusicDepartment)}{d.name}{/snippet}
{#snippet deptClassCell(d: MusicDepartment)}
	{#if canEdit}
		<Select
			small
			width="medium"
			aria-label={t('music.class_for', { name: d.name })}
			options={[{ value: '', label: t('music.server_default') }, ...classOptions]}
			value={d.class}
			onchange={(e: Event) => void saveDepartment(d, (e.currentTarget as HTMLSelectElement).value)}
		/>
	{:else}{d.class || t('music.server_default')}{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide music-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.announcements'))}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="add-announcement"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (announcing = true)}>{t('announcements.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />

		<section class="section" aria-label={t('server.nav.announcements')}>
			<AnnouncementList {departments} {canEdit} bind:creating={announcing} />
		</section>

		<PromptSetList {departments} />

		<section class="section" aria-labelledby="music-classes">
			<div class="section-head">
				<h2 id="music-classes">{t('audit.area_music')}</h2>
				{#if canEdit}
					<Button class="add-class" size="sm" icon={ICONS.add} onclick={() => (creating = true)}
						>{t('music.add')}</Button
					>
				{/if}
			</div>
			<div class="music-table">
				<Table
					rows={classes}
					{columns}
					key={(c) => c.name}
					onrowclick={(c) => (open = c.name)}
					label={t('music.classes')}
					loading={loading && !classes.length}
					loadingText={t('music.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('music.empty')}
				/>
			</div>
		</section>

		{#if canDefault}
			<section class="section" aria-labelledby="music-default">
				<h2 id="music-default">{t('music.default_title')}</h2>
				{#if defaultClass === null && !loading}
					<States kind="error" message={t('music.default_failed')} onretry={() => void load()} />
				{:else if defaultClass !== null}
					<Field
						label={t('music.default_label')}
						hint={t('music.default_hint')}
						effect={t('music.effect_now')}
						width="medium"
					>
						{#snippet children(f)}<Select
								{...f}
								options={classOptions}
								value={defaultClass ?? 'default'}
								onchange={(e: Event) => void saveDefault((e.currentTarget as HTMLSelectElement).value)}
							/>{/snippet}
					</Field>
				{/if}
			</section>
		{/if}

		<section class="section" aria-labelledby="music-departments">
			<h2 id="music-departments">{t('music.departments_title')}</h2>
			<p class="section-note">{t('music.departments_note')}</p>
			<Table
				rows={departments}
				columns={deptColumns}
				key={(d) => d.department_id}
				label={t('music.departments_title')}
				loading={loading && !departments.length}
				loadingText={t('music.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('music.departments_empty')}
			/>
		</section>
	</div>

	{#if creating}
		<CreateClassDialog
			onclose={() => (creating = false)}
			oncreated={(name) => {
				creating = false;
				open = name;
				void load();
			}}
		/>
	{/if}
	{#if open}
		<ClassSheet name={open} editable={canEdit} onclose={() => (open = null)} onchanged={() => void load()} />
	{/if}
{/if}

<style>
	.music-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.music-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
