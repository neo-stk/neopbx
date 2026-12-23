<!--
  Queues (/queues, queue.view): every queue with its number, strategy and
  agents, and its live numbers as sentences (who waits and for how long,
  how many agents are free, what was answered and abandoned since the
  counters' reset). The list polls every five seconds. Add queue and Edit
  open the sheet; Live view shows the callers and the agents' states, where
  queue.agents logs agents in and out; Reset counters… and Delete… ask
  first.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { deleteQueue, listQueues, resetQueueCounters, type QueueListItem } from '#lib/api/queues.ts';
	import { formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { STRATEGY_KEY, countersLine, liveLines, type Line } from '#lib/queues/queues.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { poll } from '#lib/state/live.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import QueueLiveSheet from './QueueLiveSheet.svelte';
	import QueueSheet from './QueueSheet.svelte';

	const PAGE_SIZE = 50;

	const allowed = can('queue.edit');
	const canEdit = canWrite('queue.edit');

	const q = $derived(page.url.searchParams.get('q') ?? '');
	const pageNo = $derived(Math.max(1, Number(page.url.searchParams.get('page')) || 1));

	let rows = $state.raw<QueueListItem[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let now = $state(Date.now());
	let search = $state(untrack(() => q));
	let generation = 0;

	async function load() {
		const gen = ++generation;
		try {
			const result = await listQueues({ q, limit: PAGE_SIZE, offset: (pageNo - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			now = Date.now();
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('queues.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void q;
		void pageNo;
		loading = true;
		return untrack(() => poll(load, { every: 5000 }));
	});

	function show(nextQ: string, nextPage = 1) {
		const s = [nextQ ? `q=${encodeURIComponent(nextQ)}` : '', nextPage > 1 ? `page=${nextPage}` : '']
			.filter(Boolean)
			.join('&');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/queues${s ? `?${s}` : ''}`), { replace: true, reset: false });
	}

	let editing = $state<{ id: string | null } | null>(null);
	let watching = $state.raw<QueueListItem | null>(null);

	async function resetCounters(row: QueueListItem) {
		const ok = await confirm({
			title: t('queues.reset_title'),
			message: t('queues.reset_confirm', { name: row.name }),
			confirmLabel: t('queues.reset'),
			confirmIcon: ICONS.reset
		});
		if (!ok) return;
		try {
			await resetQueueCounters(row.id);
			toast.success(t('queues.reset_done', { name: row.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('queues.action_failed'));
		}
	}

	async function remove(row: QueueListItem) {
		const ok = await confirm({
			title: t('queues.delete_title'),
			message: t('queues.delete_confirm', { name: row.name, number: row.number }),
			confirmLabel: t('queues.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteQueue(row.id);
			toast.success(t('queues.deleted_done', { name: row.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('queues.action_failed'));
		}
	}

	function say(line: Line): string {
		const v = line.values;
		return t(line.key, {
			count: formatNumber(v.count ?? 0),
			wait: formatDuration(v.seconds ?? 0),
			free: formatNumber(v.free ?? 0),
			total: formatNumber(v.total ?? 0),
			answered: formatNumber(v.answered ?? 0),
			abandoned: formatNumber(v.abandoned ?? 0),
			percent: formatNumber(v.percent ?? 0)
		});
	}

	/** No queue has live numbers: the link to the phone engine is off, said once above the list */
	const liveOff = $derived(rows.length > 0 && rows.every((r) => r.live === null));

	const columns = $derived<Column<QueueListItem>[]>([
		{ id: 'name', label: t('queues.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'strategy', label: t('queues.strategy'), cell: strategyCell },
		// Without live numbers (no link to the phone engine) the two columns would be empty
		...(liveOff
			? []
			: [
					{ id: 'now', label: t('queues.now'), cell: nowCell, minWidth: '14rem' },
					{ id: 'counters', label: t('queues.since_reset'), cell: countersCell }
				]),
		{
			id: 'actions',
			label: t('queues.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(row: QueueListItem)}{row.name}<span class="cell-sub"
		>{t('queues.number_line', { number: row.number })}</span
	>{/snippet}
{#snippet strategyCell(row: QueueListItem)}{t(STRATEGY_KEY[row.strategy])}{/snippet}
{#snippet nowCell(row: QueueListItem)}
	{#each liveLines(row.live, row.agents.length, now) as line, i (i)}<span class={i ? 'cell-sub' : ''}
			>{say(line)}</span
		>{/each}
{/snippet}
{#snippet countersCell(row: QueueListItem)}{@const line = countersLine(row.live)}{#if line}{say(
			line
		)}{/if}{/snippet}
{#snippet actionsCell(row: QueueListItem)}
	<MenuButton kebab label={t('queues.actions_for', { name: row.name })}>
		<MenuItem class="act-live" icon={ICONS.view} onselect={() => (watching = row)}
			>{t('queues.live_view')}</MenuItem
		>
		{#if canEdit}
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { id: row.id })}
				>{t('queues.edit')}</MenuItem
			>
			<MenuItem class="act-reset" icon={ICONS.reset} onselect={() => void resetCounters(row)}
				>{t('queues.reset_menu')}</MenuItem
			>
			<MenuDivider />
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(row)}
				>{t('queues.delete_menu')}</MenuItem
			>
		{/if}
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide queues-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'incoming-calls', t('server.nav.queues'))}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button
						class="add-queue"
						variant="primary"
						icon={ICONS.add}
						onclick={() => (editing = { id: null })}>{t('queues.add')}</Button
					>
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="incoming-calls" />

		<section class="section" aria-labelledby="queues-title">
			<h2 id="queues-title" class="sr-only">{t('server.nav.queues')}</h2>
			<Toolbar>
				<SearchField
					label={t('queues.search')}
					bind:value={search}
					onchange={() => show(search.trim())}
					onkeydown={(e) => {
						if (e.key === 'Enter') show(search.trim());
					}}
				/>
			</Toolbar>
			{#if !loading && !loadError && (q || total > PAGE_SIZE)}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('queues.count_one', 'queues.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			{#if liveOff}<Notice message={t('queues.live_off')} />{/if}
			<div class="queues-table">
				<Table
					{rows}
					{columns}
					key={(row) => row.id}
					label={t('server.nav.queues')}
					loading={loading && !rows.length}
					loadingText={t('queues.loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={q ? t('queues.empty_search') : t('queues.empty')}
				/>
			</div>
			{#if total > PAGE_SIZE}
				<Pagination
					page={pageNo}
					{total}
					pageSize={PAGE_SIZE}
					label={t('queues.pages')}
					onchange={(p) => show(q, p)}
				/>
			{/if}
		</section>
	</div>

	{#if editing}
		<QueueSheet id={editing.id} onclose={() => (editing = null)} onsaved={() => void load()} />
	{/if}
	{#if watching}
		<QueueLiveSheet queue={watching} onclose={() => (watching = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.queues-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
