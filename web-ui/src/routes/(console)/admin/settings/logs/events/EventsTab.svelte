<!--
  The server's events: the level, the source, part of a code or a value,
  and the days, all in the address (lib/logs/events.ts). 50 events a page.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		LEVELS,
		SOURCES,
		eventsExportHref,
		listEvents,
		purgeEvents,
		type ServerEvent
	} from '#lib/api/logs.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import {
		EMPTY_EVENTS_VIEW,
		LEVEL_KEY,
		SOURCE_KEY,
		eventQuery,
		eventsViewFromParams,
		eventsViewSearch,
		levelTone,
		type EventsView
	} from '#lib/logs/events.ts';
	import { link } from '#lib/nav.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';

	const PAGE_SIZE = 50;

	const view = $derived(eventsViewFromParams(page.url.searchParams));
	let searchInput = $state(untrack(() => view.search));

	function show(next: EventsView, push = true) {
		const search = eventsViewSearch(next);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/settings/logs?log=events${search ? `&${search.slice(1)}` : ''}`), {
			replace: !push,
			reset: false
		});
	}

	$effect(() => {
		const s = searchInput.trim();
		if (s === untrack(() => view.search)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), search: s, page: 1 }, false), 300);
		return () => clearTimeout(timer);
	});
	// Only a change of the search in the address may set the field: another
	// filter changing the address must not undo what is being typed.
	const viewSearched = $derived(view.search);
	$effect(() => {
		const s = viewSearched;
		untrack(() => {
			if (s !== searchInput.trim()) searchInput = s;
		});
	});

	let rows = $state.raw<ServerEvent[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		loading = true;
		try {
			const p = await listEvents({ ...eventQuery(v), limit: PAGE_SIZE, offset: (v.page - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			rows = p.items;
			total = p.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('logs.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void view;
		untrack(() => void load());
	});

	const filtered = $derived(Boolean(view.level || view.source || view.search || view.from || view.to));
	const levelOptions = $derived([
		{ value: '', label: t('logs.level_any') },
		...LEVELS.map((l) => ({ value: l as string, label: t(LEVEL_KEY[l] ?? l) }))
	]);
	const sourceOptions = $derived([
		{ value: '', label: t('logs.source_any') },
		...SOURCES.map((s) => ({ value: s as string, label: t(SOURCE_KEY[s] ?? s) }))
	]);

	let actionMessage = $state('');
	let actionTone = $state<'ok' | 'error'>('ok');

	function exportCsv() {
		location.assign(link(eventsExportHref(eventQuery(view))));
		actionTone = 'ok';
		actionMessage = t('logs.export_started');
	}

	async function purge() {
		const yes = await confirm({
			title: t('logs.purge_title'),
			message: t('logs.purge_message'),
			confirmLabel: t('logs.purge_confirm'),
			danger: true
		});
		if (!yes) return;
		try {
			const n = await withStepUp(() => purgeEvents());
			actionTone = 'ok';
			actionMessage = t(pluralKey('logs.purged_one', 'logs.purged_other', n), { count: n });
			void load();
		} catch (err) {
			if (err instanceof StepUpCancelled) return;
			actionTone = 'error';
			actionMessage = err instanceof ApiError && err.status !== 500 ? err.message : t('logs.purge_failed');
		}
	}

	const columns = $derived<Column<ServerEvent>[]>([
		{ id: 'at', label: t('logs.col_time'), cell: atCell, primary: true, class: 'col-nowrap' },
		{ id: 'level', label: t('logs.col_level'), cell: levelCell },
		{ id: 'source', label: t('logs.col_source'), text: (e) => t(SOURCE_KEY[e.source] ?? e.source) },
		{ id: 'message', label: t('logs.col_message'), cell: messageCell, minWidth: '16rem' }
	]);
</script>

{#snippet atCell(e: ServerEvent)}<Time value={e.at} seconds />{/snippet}
{#snippet levelCell(e: ServerEvent)}<Status
		tone={levelTone(e.level)}
		label={t(LEVEL_KEY[e.level] ?? e.level)}
	/>{/snippet}
{#snippet messageCell(e: ServerEvent)}{e.message}<span class="cell-sub">{e.code}</span>{/snippet}

<section class="section" aria-labelledby="events-title">
	<div class="section-head">
		<h3 id="events-title" class="sr-only">{t('logs.tab_events')}</h3>
		<Button icon="download" onclick={exportCsv}>{t('logs.export')}</Button>
	</div>
	<FormStatus message={actionMessage} tone={actionTone} />
	<Toolbar>
		{#snippet search()}
			<SearchField label={t('logs.search')} bind:value={searchInput} small />
		{/snippet}
		<Select
			aria-label={t('logs.col_level')}
			small
			options={levelOptions}
			value={view.level}
			onchange={(e) => show({ ...view, level: e.currentTarget.value, page: 1 })}
		/>
		<Select
			aria-label={t('logs.col_source')}
			small
			options={sourceOptions}
			value={view.source}
			onchange={(e) => show({ ...view, source: e.currentTarget.value, page: 1 })}
		/>
		<label class="day-filter">
			<span>{t('logs.from')}</span>
			<Input
				type="date"
				small
				value={view.from}
				onchange={(e) => show({ ...view, from: e.currentTarget.value, page: 1 })}
			/>
		</label>
		<label class="day-filter">
			<span>{t('logs.to')}</span>
			<Input
				type="date"
				small
				value={view.to}
				onchange={(e) => show({ ...view, to: e.currentTarget.value, page: 1 })}
			/>
		</label>
		{#if filtered}
			<Button
				size="sm"
				variant="ghost"
				onclick={() => {
					searchInput = '';
					show({ ...EMPTY_EVENTS_VIEW });
				}}>{t('logs.filters_clear')}</Button
			>
		{/if}
	</Toolbar>
	{#if !loading && !loadError}
		<div class="list-count" aria-live="polite">
			<CountLine text={t(pluralKey('logs.count_one', 'logs.count_other', total))} values={{ count: total }} />
		</div>
	{/if}
	<div class="event-table">
		<Table
			{rows}
			{columns}
			key={(e) => e.id}
			label={t('logs.tab_events')}
			loading={loading && !rows.length}
			loadingText={t('logs.loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={filtered ? t('logs.none_match') : t('logs.empty')}
			scrollX
		/>
	</div>
	{#if total > PAGE_SIZE}
		<Pagination
			page={view.page}
			{total}
			pageSize={PAGE_SIZE}
			label={t('logs.pages')}
			onchange={(p) => show({ ...view, page: p })}
		/>
	{/if}
	{#if can('server.config')}
		<DangerZone
			title={t('logs.danger_title')}
			rows={[
				{
					title: t('logs.purge_row'),
					consequence: t('logs.purge_consequence'),
					action: t('logs.purge'),
					onclick: () => void purge()
				}
			]}
		/>
	{/if}
</section>

<style>
	.day-filter {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		color: var(--text-muted);
	}
	.list-count {
		margin: 0;
	}
	.event-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.event-table :global(td.col-nowrap),
	.event-table :global(th.col-nowrap) {
		white-space: nowrap;
	}
</style>
