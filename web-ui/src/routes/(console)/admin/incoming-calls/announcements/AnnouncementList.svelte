<!--
  The admins' own announcements (GET /api/announcements, prompt.view): the
  languages they are recorded in and what plays them. Adding, renaming and
  deleting need prompt.edit in the announcement's department; the server
  refuses to delete one that something still plays.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		allAnnouncements,
		byLanguage,
		deleteAnnouncement,
		type Announcement,
		type AnnouncementUse
	} from '#lib/api/announcements.ts';
	import type { MusicDepartment } from '#lib/api/media.ts';
	import { KIND_KEY } from '#lib/callrules/callrules.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import AnnouncementSheet from './AnnouncementSheet.svelte';

	interface Props {
		departments: readonly MusicDepartment[];
		canEdit: boolean;
		/** The page's button opens the sheet for a new one */
		creating: boolean;
	}

	let { departments, canEdit, creating = $bindable() }: Props = $props();

	let list = $state.raw<Announcement[]>([]);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let open = $state.raw<Announcement | null>(null);

	async function load() {
		loading = true;
		try {
			list = await allAnnouncements();
			error = null;
		} catch (err) {
			error = failureText(err, t('announcements.load_failed')) ?? '';
		} finally {
			loading = false;
		}
	}

	$effect(() => untrack(() => void load()));

	const languages = $derived(session.raw?.lang.available ?? []);
	const languageText = (a: Announcement) =>
		a.recordings.length === 1 && a.recordings[0]?.language === ''
			? t('announcements.all_languages')
			: joinParts(
					byLanguage(a.recordings).map((r) =>
						r.language === ''
							? t('ivr.greeting_default')
							: (languages.find((l) => l.code === r.language)?.native ?? r.language)
					)
				);

	const useText = (u: AnnouncementUse) =>
		u.id ? `${t(KIND_KEY[u.kind] ?? 'ivr.hours_title')} ${u.name}` : t('announcements.used_elsewhere');

	async function remove(a: Announcement) {
		const ok = await confirm({
			title: t('announcements.delete_title'),
			message: t('announcements.delete_confirm', { name: a.name }),
			confirmLabel: t('music.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteAnnouncement(a.id);
			toast.success(t('music.deleted', { name: a.name }));
			void load();
		} catch (err) {
			toast.error(failureText(err, t('music.action_failed')) ?? '');
		}
	}

	const columns = $derived<Column<Announcement>[]>([
		{ id: 'name', label: t('music.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'recordings', label: t('server.nav.recordings'), cell: recordingsCell },
		{ id: 'use', label: t('music.used_by'), cell: useCell },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('music.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet nameCell(a: Announcement)}{a.name}{#if departments.length > 1}<span class="cell-sub"
			>{departments.find((d) => d.department_id === a.department_id)?.name ?? ''}</span
		>{/if}{/snippet}
{#snippet recordingsCell(a: Announcement)}{#if a.recordings.length}{languageText(a)}{:else}<Empty
			word={t('announcements.no_recording')}
		/>{/if}{/snippet}
{#snippet useCell(a: Announcement)}{#if a.uses.length}{joinParts([
			...new Set(a.uses.map(useText))
		])}{:else}<Empty word={t('music.unused')} />{/if}{/snippet}
{#snippet actionsCell(a: Announcement)}
	<MenuButton kebab label={t('music.actions_for', { name: a.name })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => (open = a)}>{t('music.open')}</MenuItem>
		<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(a)}
			>{t('music.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

<div class="announcement-table">
	<Table
		rows={list}
		{columns}
		key={(a) => a.id}
		onrowclick={(a) => (open = a)}
		label={t('server.nav.announcements')}
		loading={loading && !list.length}
		loadingText={t('music.loading')}
		{error}
		onretry={() => void load()}
		emptyText={t('announcements.empty')}
	/>
</div>

{#if creating || open}
	<AnnouncementSheet
		announcement={creating ? null : open}
		{departments}
		editable={canEdit}
		onclose={() => {
			creating = false;
			open = null;
		}}
		onchanged={() => void load()}
	/>
{/if}

<style>
	.announcement-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
