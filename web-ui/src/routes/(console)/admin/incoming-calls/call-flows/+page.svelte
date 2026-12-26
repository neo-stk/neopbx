<!--
  Call flows (/call-flows, callflow.view): the flows the permission reaches,
  by number, with the version calls run and whether the draft has changes
  that are not published. Search by name or number is in the address
  (?q=). Add call flow (callflow.edit) opens the sheet, then the designer.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { listFlows, type CallFlow } from '#lib/api/callflows.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import FlowSheet from './FlowSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('callflow.view');
	const canCreate = canWrite('callflow.edit');

	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));
	const query = $derived(page.url.searchParams.get('q') ?? '');

	let rows = $state.raw<CallFlow[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let departments = $state.raw<Department[]>([]);
	let searchText = $state(untrack(() => query));
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listFlows({ limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE, q: query });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('callflows.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void pageNo;
		void query;
		untrack(() => void load());
	});

	$effect(() => {
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(d) => (departments = d),
			() => (departments = [])
		);
		return () => ctrl.abort();
	});

	let adding = $state(false);

	function open(f: { id: string }) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/call-flows/${encodeURIComponent(f.id)}`));
	}

	function go(p: number, q: string) {
		const parts = [q ? `q=${encodeURIComponent(q)}` : '', p > 1 ? `page=${p}` : ''].filter(Boolean);
		const s = parts.join('&');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(s ? `/admin/incoming-calls/call-flows?${s}` : '/admin/incoming-calls/call-flows'), {
			replace: true,
			reset: false
		});
	}

	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	function onsearch(value: string) {
		searchText = value;
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => go(1, value.trim()), 250);
	}
	$effect(() => () => clearTimeout(searchTimer));
	$effect(() => {
		const value = query;
		untrack(() => {
			if (value !== searchText.trim()) searchText = value;
		});
	});

	const columns = $derived<Column<CallFlow>[]>([
		{ id: 'number', label: t('callflows.number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('callflows.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'published', label: t('callflows.published_col'), cell: publishedCell },
		{ id: 'draft', label: t('callflows.draft_col'), cell: draftCell },
		{ id: 'updated', label: t('callflows.updated_col'), cell: updatedCell }
	]);
</script>

{#snippet numberCell(f: CallFlow)}{f.number}{/snippet}
{#snippet nameCell(f: CallFlow)}{f.name}{/snippet}
{#snippet publishedCell(f: CallFlow)}{#if f.published_version}<Status
			tone="good"
			label={t('callflows.version_n', { version: formatNumber(f.published_version) })}
		/>{:else}<Status tone="neutral" label={t('callflows.not_published')} />{/if}{/snippet}
{#snippet draftCell(f: CallFlow)}{#if f.draft_changed && f.published_version}<Status
			tone="waiting"
			label={t('callflows.draft_changed')}
		/>{:else if f.draft_changed}{t('callflows.draft_only')}{:else}{t('callflows.draft_same')}{/if}{/snippet}
{#snippet updatedCell(f: CallFlow)}<Time value={f.updated_at} />{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide call-flows-page">
		<div class="page-head">
			<h1>{t('server.nav.call_flows')}</h1>
			{#if canCreate}
				<div class="page-actions">
					<Button class="add-flow" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
						>{t('callflows.add')}</Button
					>
				</div>
			{/if}
		</div>
		<ReadOnlyHint writes={['callflow.edit']} />

		<section class="section" aria-labelledby="flows-title">
			<h2 id="flows-title" class="sr-only">{t('server.nav.call_flows')}</h2>
			<Toolbar>
				{#snippet search()}
					<SearchField
						label={t('callflows.search')}
						value={searchText}
						oninput={(e) => onsearch(e.currentTarget.value)}
					/>
				{/snippet}
			</Toolbar>
			{#if !loading && !loadError}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('callflows.count_one', 'callflows.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<Table
				{rows}
				{columns}
				key={(f) => f.id}
				label={t('server.nav.call_flows')}
				onrowclick={open}
				loading={loading && !rows.length}
				loadingText={t('callflows.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={query ? t('callflows.empty_search') : t('callflows.empty')}
			/>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('callflows.pages')}
					onchange={(p) => go(p, query)}
				/>
			{/if}
		</section>
	</div>

	{#if adding}
		<FlowSheet {departments} onclose={() => (adding = false)} onsaved={(f) => open(f)} />
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.call-flows-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
