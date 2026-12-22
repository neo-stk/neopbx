<!--
  Ring groups (/ring-groups, ringgroup.view): the ring groups the
  permission reaches, with their number, strategy, members and where
  unanswered calls go. Add ring group (ringgroup.edit) and a click on a row
  open the sheet; the row menu deletes. The search is in the address
  (?q=&page=).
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
		allRingGroups,
		deleteRingGroup,
		listRingGroups,
		type ExtensionChoice,
		type RingGroup
	} from '#lib/api/ringgroups.ts';
	import { listVoicemailTargets, type DestinationOption } from '#lib/api/trunks.ts';
	import { pluralKey, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { link } from '#lib/nav.ts';
	import { DESTINATION_KIND_KEY, STRATEGY_KEY, label as nameOf } from '#lib/ringgroups/groups.ts';
	import { applyRingGroupCall, ringingIn, type RingingNow } from '#lib/ringgroups/ringing.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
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
	import RingGroupSheet from './RingGroupSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('ringgroup.view');
	const canEdit = canWrite('ringgroup.edit');

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));
	const q = $derived(page.url.searchParams.get('q') ?? '');

	let rows = $state.raw<RingGroup[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listRingGroups({ q, limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('ring_groups.list_failed');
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

	/* What the sheet and the columns name: extensions, other groups, departments */
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let groups = $state.raw<RingGroup[]>([]);
	let departments = $state.raw<Department[]>([]);
	let boxes = $state.raw<DestinationOption[]>([]);
	async function loadChoices() {
		const [x, g, d, b] = await Promise.allSettled([
			allExtensions(),
			allRingGroups(),
			allDepartments(),
			listVoicemailTargets()
		]);
		extensions = x.status === 'fulfilled' ? x.value : [];
		groups = g.status === 'fulfilled' ? g.value : [];
		departments = d.status === 'fulfilled' ? d.value : [];
		boxes = b.status === 'fulfilled' ? b.value : [];
	}
	$effect(() => {
		if (allowed) untrack(() => void loadChoices());
	});
	const extensionById = $derived(new Map(extensions.map((x) => [x.id, x])));
	const groupById = $derived(new Map(groups.map((g) => [g.id, g])));
	const departmentName = $derived(new Map(departments.map((d) => [d.id, d.name])));

	// Who rings now, as the server pushes it (#319)
	let ringingNow = $state.raw<RingingNow>({});
	$effect(() => onConsoleEvents((e) => (ringingNow = applyRingGroupCall(ringingNow, e))));
	function ringingNames(g: RingGroup): string {
		return joinParts(
			ringingIn(ringingNow, g.id).map((id) => {
				const x = extensionById.get(id);
				return x ? x.name || x.number : '';
			})
		);
	}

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
		void goto(link(qs ? `/admin/incoming-calls/ring-groups?${qs}` : '/admin/incoming-calls/ring-groups'), {
			replace: true,
			reset: false
		});
	}

	let editing = $state<{ group: RingGroup | null } | null>(null);

	function saved() {
		void load();
		void loadChoices();
	}

	async function remove(g: RingGroup) {
		const ok = await confirm({
			title: t('ring_groups.delete_title'),
			message: t('ring_groups.delete_confirm', { name: g.name }),
			confirmLabel: t('ring_groups.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteRingGroup(g.id);
			toast.success(t('ring_groups.deleted_done', { name: g.name }));
			saved();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('ring_groups.action_failed'));
		}
	}

	function destinationText(g: RingGroup): string | null {
		const d = g.no_answer_destination;
		if (!d) return null;
		const target =
			d.kind === 'extension' ? extensionById.get(d.id) : d.kind === 'ring_group' ? groupById.get(d.id) : null;
		if (target) return nameOf(target);
		const box = d.kind === 'voicemail' ? boxes.find((b) => b.id === d.id) : null;
		if (box) return `${t('incoming.kind_voicemail')} ${nameOf(box)}`;
		const key = (DESTINATION_KIND_KEY as Record<string, string>)[d.kind];
		return key ? t(key) : d.kind;
	}

	const columns = $derived<Column<RingGroup>[]>([
		{ id: 'number', label: t('ring_groups.col_number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('ring_groups.col_name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'strategy', label: t('ring_groups.col_strategy'), cell: strategyCell, class: 'col-nowrap' },
		{ id: 'members', label: t('ring_groups.col_members'), cell: membersCell, minWidth: '12rem' },
		{ id: 'no_answer', label: t('ring_groups.col_no_answer'), cell: noAnswerCell },
		...(departments.length > 1
			? [
					{
						id: 'department',
						label: t('ring_groups.col_department'),
						cell: departmentCell
					} as Column<RingGroup>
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
					} as Column<RingGroup>
				]
			: [])
	]);
</script>

{#snippet numberCell(g: RingGroup)}<span class="number">{g.number}</span>{/snippet}
{#snippet nameCell(g: RingGroup)}{@const ringing = ringingNames(g)}{g.name}{#if ringing}<span
			class="cell-sub ringing">{t('ring_groups.ringing_now', { names: ringing })}</span
		>{/if}{/snippet}
{#snippet strategyCell(g: RingGroup)}{t(STRATEGY_KEY[g.strategy])}{/snippet}
{#snippet membersCell(g: RingGroup)}{#if g.members.length}{tn(
			'ring_groups.members_count_one',
			'ring_groups.members_count_other',
			g.members.length
		)}<span class="cell-sub">{joinParts(g.members.map((m) => m.name))}</span>{:else}<Empty
			word={t('ring_groups.no_members')}
		/>{/if}{/snippet}
{#snippet noAnswerCell(g: RingGroup)}{@const text = destinationText(g)}{#if text}{text}{:else}<Empty
			word={t('destinations.none')}
		/>{/if}{/snippet}
{#snippet departmentCell(g: RingGroup)}{departmentName.get(g.department_id) ?? ''}{/snippet}
{#snippet actionsCell(g: RingGroup)}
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
	<div class="page page-wide ring-groups-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.ring_groups'))}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="add-ring-group"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (editing = { group: null })}>{t('ring_groups.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />
		<ReadOnlyHint writes={['ringgroup.edit']} />

		<section class="section" aria-labelledby="ring-groups-title">
			<h2 id="ring-groups-title" class="sr-only">{t('server.nav.ring_groups')}</h2>
			<Toolbar class="ring-group-filters">
				{#snippet search()}<SearchField label={t('ring_groups.search')} bind:value={searchInput} />{/snippet}
			</Toolbar>
			{#if !loading && !loadError && (q || total > PAGE_SIZE)}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('ring_groups.count_one', 'ring_groups.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<Table
				{rows}
				{columns}
				key={(g) => g.id}
				label={t('server.nav.ring_groups')}
				onrowclick={canEdit ? (g) => (editing = { group: g }) : undefined}
				loading={loading && !rows.length}
				loadingText={t('ring_groups.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={q ? t('ring_groups.empty_filtered') : t('ring_groups.empty')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('ring_groups.pages')}
					onchange={(p) => show(q, p)}
				/>
			{/if}
		</section>
	</div>

	{#if editing}
		<RingGroupSheet
			group={editing.group}
			{extensions}
			ringGroups={groups}
			{boxes}
			{departments}
			onclose={() => (editing = null)}
			onsaved={saved}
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
	.ring-groups-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.ring-groups-page :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.ring-groups-page :global(.cell-sub.ringing) {
		color: var(--text);
	}
</style>
