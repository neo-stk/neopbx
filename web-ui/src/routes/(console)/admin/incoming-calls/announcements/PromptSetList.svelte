<!--
  The prompt sets (GET /api/prompts/sets, prompt.view): how many recordings
  each has and what speaks with it. A row opens the set's prompts. Adding,
  renaming and deleting need prompt.edit in the set's department; the
  default set stays.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { allPromptSets, type PromptSet, type PromptSetUse } from '#lib/api/announcements.ts';
	import type { MusicDepartment } from '#lib/api/media.ts';
	import { deletePromptSet } from '#lib/api/prompts.ts';
	import { KIND_KEY } from '#lib/callrules/callrules.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { canWrite, holdsIn } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import PromptSetDialog from './PromptSetDialog.svelte';

	interface Props {
		departments: readonly MusicDepartment[];
	}

	let { departments }: Props = $props();

	const canEdit = canWrite('prompt.edit');
	let list = $state.raw<PromptSet[]>([]);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let editing = $state.raw<{ set: PromptSet | null } | null>(null);

	async function load() {
		loading = true;
		try {
			list = await allPromptSets();
			error = null;
		} catch (err) {
			error = failureText(err, t('prompt_sets.load_failed')) ?? '';
		} finally {
			loading = false;
		}
	}

	$effect(() => untrack(() => void load()));

	const useText = (u: PromptSetUse) =>
		u.id
			? `${t(u.kind === 'department' ? 'audit.target_department' : (KIND_KEY[u.kind] ?? ''))} ${u.name}`
			: t('announcements.used_elsewhere');
	const uses = (s: PromptSet) => [...new Set(s.uses.map(useText))];

	function open(s: PromptSet) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/announcements/sets/${s.id}`));
	}

	async function remove(s: PromptSet) {
		const ok = await confirm({
			title: t('prompt_sets.delete_title'),
			message: s.uses.length
				? t('prompt_sets.delete_used', { name: s.name, uses: joinParts(uses(s)) })
				: t('announcements.delete_confirm', { name: s.name }),
			confirmLabel: t('music.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deletePromptSet(s.id);
			toast.success(t('music.deleted', { name: s.name }));
			void load();
		} catch (err) {
			toast.error(failureText(err, t('music.action_failed')) ?? '');
		}
	}

	const columns = $derived<Column<PromptSet>[]>([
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

{#snippet nameCell(s: PromptSet)}{s.name}{#if departments.length > 1}<span class="cell-sub"
			>{departments.find((d) => d.department_id === s.department_id)?.name ?? ''}</span
		>{/if}{/snippet}
{#snippet recordingsCell(s: PromptSet)}{#if s.recordings}{formatNumber(s.recordings)}{:else}<Empty
			word={t('announcements.no_recording')}
		/>{/if}{/snippet}
{#snippet useCell(s: PromptSet)}
	{@const words = [...(s.plays_unnamed ? [t('prompt_sets.used_default')] : []), ...uses(s)]}
	{#if words.length}{joinParts(words)}{:else}<Empty word={t('music.unused')} />{/if}{/snippet}
{#snippet actionsCell(s: PromptSet)}
	<MenuButton kebab label={t('music.actions_for', { name: s.name })}>
		<MenuItem class="act-open" icon={ICONS.open} onselect={() => open(s)}>{t('music.open')}</MenuItem>
		{#if holdsIn('prompt.edit', s.department_id)}
			<MenuItem class="act-rename" icon={ICONS.edit} onselect={() => (editing = { set: s })}
				>{t('chat.rename_ellipsis')}</MenuItem
			>
			{#if !s.is_default}
				<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(s)}
					>{t('music.delete_menu')}</MenuItem
				>
			{/if}
		{/if}
	</MenuButton>
{/snippet}

<section class="section prompt-sets" aria-labelledby="prompt-sets">
	<div class="section-head">
		<h2 id="prompt-sets">{t('audit.area_prompt_set')}</h2>
		{#if canEdit}
			<Button class="add-set" size="sm" icon={ICONS.add} onclick={() => (editing = { set: null })}
				>{t('prompt_sets.add')}</Button
			>
		{/if}
	</div>
	<Table
		rows={list}
		{columns}
		key={(s) => s.id}
		onrowclick={open}
		label={t('audit.area_prompt_set')}
		loading={loading && !list.length}
		loadingText={t('music.loading')}
		{error}
		onretry={() => void load()}
		emptyText={t('music.unused')}
	/>
</section>

{#if editing}
	<PromptSetDialog
		set={editing.set}
		{departments}
		onclose={() => (editing = null)}
		onsaved={(s) => {
			const added = !editing?.set;
			editing = null;
			if (added) open(s);
			else void load();
		}}
	/>
{/if}

<style>
	.prompt-sets :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
