<!--
  Paging groups (/paging-groups, ringgroup.view): the paging groups the
  permission reaches, with their members and who may page them, and the
  intercom settings below. Add paging group (ringgroup.edit) and a click
  on a row open the sheet; the row menu deletes. Changing intercom needs
  ringgroup.edit from a system role; the server refuses everyone else.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		allExtensions,
		deletePagingGroup,
		getIntercom,
		listPagingGroups,
		type ExtensionChoice,
		type IntercomSettings,
		type PagingGroup
	} from '#lib/api/ringgroups.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { link } from '#lib/nav.ts';
	import { INTERCOM_SCOPE_KEY, SENDERS_KEY } from '#lib/ringgroups/groups.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, canWriteEverywhere, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import IntercomDialog from './IntercomDialog.svelte';
	import PagingGroupSheet from './PagingGroupSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('ringgroup.view');
	const canEdit = canWrite('ringgroup.edit');
	/** The intercom settings belong to the server: ringgroup.edit in every department changes them */
	const canIntercom = $derived(canWriteEverywhere('ringgroup.edit'));

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));
	const q = $derived(page.url.searchParams.get('q') ?? '');

	let rows = $state.raw<PagingGroup[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listPagingGroups({ q, limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('paging.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		void q;
		untrack(() => void load());
	});

	let extensions = $state.raw<ExtensionChoice[]>([]);
	let departments = $state.raw<Department[]>([]);
	let intercom = $state.raw<IntercomSettings | null>(null);
	let intercomError = $state(false);
	$effect(() => {
		if (!allowed) return;
		untrack(() => {
			void Promise.allSettled([allExtensions(), allDepartments()]).then(([x, d]) => {
				extensions = x.status === 'fulfilled' ? x.value : [];
				departments = d.status === 'fulfilled' ? d.value : [];
			});
			getIntercom().then(
				(s) => (intercom = s),
				() => (intercomError = true)
			);
		});
	});
	const departmentName = $derived(new Map(departments.map((d) => [d.id, d.name])));

	let searchInput = $state(untrack(() => q));
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const value = searchInput.trim();
		if (value === untrack(() => q)) return;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => show(value, 1), 250);
		return () => clearTimeout(searchTimer);
	});

	function show(search: string, p: number) {
		const parts: string[] = [];
		if (search) parts.push(`q=${encodeURIComponent(search)}`);
		if (p > 1) parts.push(`page=${p}`);
		const qs = parts.join('&');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(qs ? `/admin/devices/paging?${qs}` : '/admin/devices/paging'), {
			replace: true,
			reset: false
		});
	}

	let editing = $state<{ group: PagingGroup | null } | null>(null);
	let changingIntercom = $state(false);

	async function remove(g: PagingGroup) {
		const ok = await confirm({
			title: t('paging.delete_title'),
			message: t('paging.delete_confirm', { name: g.name }),
			confirmLabel: t('ring_groups.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deletePagingGroup(g.id);
			toast.success(t('ring_groups.deleted_done', { name: g.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('ring_groups.action_failed'));
		}
	}

	const columns = $derived<Column<PagingGroup>[]>([
		{ id: 'number', label: t('ring_groups.col_number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('ring_groups.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'members', label: t('ring_groups.col_members'), cell: membersCell, minWidth: '12rem' },
		{ id: 'senders', label: t('paging.col_senders'), cell: sendersCell },
		...(departments.length > 1
			? [
					{
						id: 'department',
						label: t('ring_groups.col_department'),
						cell: departmentCell
					} as Column<PagingGroup>
				]
			: []),
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('ring_groups.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions'
					} as Column<PagingGroup>
				]
			: [])
	]);
</script>

{#snippet numberCell(g: PagingGroup)}<span class="number">{g.number}</span>{/snippet}
{#snippet nameCell(g: PagingGroup)}{g.name}{/snippet}
{#snippet membersCell(g: PagingGroup)}{#if g.members.length}{tn(
			'ring_groups.members_count_one',
			'ring_groups.members_count_other',
			g.members.length
		)}<span class="cell-sub">{joinParts(g.members.map((m) => m.name))}</span>{:else}<Empty
			word={t('ring_groups.no_members')}
		/>{/if}{/snippet}
{#snippet sendersCell(g: PagingGroup)}{t(SENDERS_KEY[g.senders])}{#if g.senders === 'listed'}<span
			class="cell-sub">{joinParts(g.sender_extensions.map((m) => m.name))}</span
		>{/if}{/snippet}
{#snippet departmentCell(g: PagingGroup)}{departmentName.get(g.department_id) ?? ''}{/snippet}
{#snippet actionsCell(g: PagingGroup)}
	<MenuButton kebab label={t('ring_groups.actions_for', { name: g.name })}>
		<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { group: g })}
			>{t('ring_groups.edit_menu')}</MenuItem
		>
		<MenuDivider />
		<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(g)}
			>{t('ring_groups.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide paging-groups-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'devices', t('server.nav.paging'))}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="add-paging-group"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (editing = { group: null })}>{t('paging.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="devices" />
		<ReadOnlyHint writes={['ringgroup.edit']} />

		<section class="section" aria-labelledby="paging-groups-title">
			<h2 id="paging-groups-title" class="sr-only">{t('server.nav.paging')}</h2>
			<Toolbar class="paging-group-filters">
				{#snippet search()}<SearchField label={t('paging.search')} bind:value={searchInput} />{/snippet}
			</Toolbar>
			{#if !loading && !loadError && (q || total > PAGE_SIZE)}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('paging.count_one', 'paging.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<Table
				{rows}
				{columns}
				key={(g) => g.id}
				label={t('server.nav.paging')}
				onrowclick={canEdit ? (g) => (editing = { group: g }) : undefined}
				loading={loading && !rows.length}
				loadingText={t('paging.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={q ? t('paging.empty_filtered') : t('paging.empty')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('paging.pages')}
					onchange={(p) => show(q, p)}
				/>
			{/if}
		</section>

		<section class="section intercom" aria-labelledby="intercom-title">
			<h2 id="intercom-title">{t('paging.intercom_title')}</h2>
			{#if intercom}
				<p class="intercom-text">{t('paging.intercom_text', { code: intercom.code })}</p>
				<p class="intercom-scope">
					{t('paging.intercom_scope_line', { scope: t(INTERCOM_SCOPE_KEY[intercom.scope]) })}
				</p>
				{#if canIntercom}
					<div class="intercom-actions">
						<Button class="change-intercom" icon={ICONS.edit} onclick={() => (changingIntercom = true)}
							>{t('paging.intercom_change')}</Button
						>
					</div>
				{/if}
			{:else if intercomError}
				<p class="intercom-text">{t('paging.intercom_failed')}</p>
			{/if}
		</section>
	</div>

	{#if editing}
		<PagingGroupSheet
			group={editing.group}
			{extensions}
			{departments}
			onclose={() => (editing = null)}
			onsaved={() => void load()}
		/>
	{/if}
	{#if changingIntercom && intercom}
		<IntercomDialog
			settings={intercom}
			onclose={() => (changingIntercom = false)}
			onsaved={(s) => (intercom = s)}
		/>
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.number {
		font-variant-numeric: tabular-nums;
	}
	.paging-groups-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.paging-groups-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.intercom p {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
	}
	.intercom-scope {
		color: var(--text-muted);
	}
	.intercom-actions {
		display: flex;
	}
</style>
