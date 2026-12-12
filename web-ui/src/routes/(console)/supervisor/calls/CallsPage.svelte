<!--
  Call log (/calls): the call journal, newest first. Everyone sees the
  calls of their own extension; call.view adds the calls of the
  departments it reaches (the server decides). Filters: the days, the
  direction, how the call ended, an extension, a department, a trunk and
  part of a number; they live in the address (lib/calls/calllog.ts), so a
  reload or a shared link shows the same list. The server filters and
  pages (GET /api/calls). Names of extensions, trunks and departments come
  from GET /api/calls/filters.

  A click on a call opens its details in a sheet: the facts and the
  timeline of its segments and legs. Export CSV (the one primary) writes
  the calls of the filters into a file (GET /api/calls/export).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { callFilters, exportCalls, listCalls, type Call, type CallFilters } from '#lib/api/calls.ts';
	import { ApiError } from '#lib/api/client.ts';
	import {
		DIRECTION_KEY,
		EMPTY_VIEW,
		OUTCOME_KEY,
		outcomeKey,
		callLogQuery,
		callLogViewFromParams,
		callLogViewSearch,
		filtered as isFiltered,
		namesFrom,
		outcomeTone,
		seconds,
		sideName,
		sideNumber,
		textDir,
		word,
		type CallLogView
	} from '#lib/calls/calllog.ts';
	import { formatDuration } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { appPath, link } from '#lib/nav.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { HeldPushes } from '#lib/state/held-pushes.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import NewEntries from '#lib/ui/NewEntries.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import CallSheet from './CallSheet.svelte';
	import { allBoxes } from '#lib/api/fax.ts';
	import { FAX_CALL_KEY, faxCallBox, isFaxCall } from '#lib/fax/calls.ts';
	import Icon from '#lib/ui/Icon.svelte';

	let { area, entry }: { area?: string; entry?: string } = $props();

	const PAGE_SIZE = 50;

	/* ── The view, from the address ── */

	const view = $derived(callLogViewFromParams(page.url.searchParams));
	let numberInput = $state(untrack(() => view.number));

	function show(next: CallLogView, push = true) {
		const base = appPath(page.url.pathname);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`${base}${callLogViewSearch(next)}`), { replace: !push, reset: false });
	}

	// Typing stays instant; the list follows a moment later, on page 1
	$effect(() => {
		const n = numberInput.trim();
		if (n === untrack(() => view.number)) return;
		const timer = setTimeout(() => show({ ...untrack(() => view), number: n, page: 1 }, false), 300);
		return () => clearTimeout(timer);
	});
	$effect(() => {
		const n = view.number;
		untrack(() => {
			if (numberInput.trim() !== n) numberInput = n;
		});
	});

	/* ── Data ── */

	let rows = $state.raw<Call[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		const v = view;
		loading = true;
		try {
			const result = await listCalls({
				...callLogQuery(v),
				limit: PAGE_SIZE,
				offset: (v.page - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = result.items;
			total = result.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void view;
		untrack(() => void load());
	});

	// A call that ends lands in the journal: the first page loads again a
	// moment later (the journal writes in batches), or, while live updates
	// are paused, says that new calls wait (HeldPushes)
	const held = new HeldPushes(async () => {
		const from = held.begin();
		await load();
		held.loaded(from);
	});
	let reloadTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const off = onConsoleEvents((e) => {
			if (e.type !== 'call.ended' || untrack(() => view.page) !== 1) return;
			clearTimeout(reloadTimer);
			reloadTimer = setTimeout(() => held.push(), 1500);
		});
		return () => {
			off();
			clearTimeout(reloadTimer);
		};
	});
	let tableBox = $state<HTMLElement | null>(null);

	let filters = $state.raw<CallFilters | null>(null);
	$effect(() => {
		callFilters().then(
			(f) => (filters = f),
			() => (filters = null)
		);
	});
	const names = $derived(namesFrom(filters));

	// The names of the fax boxes in reach, for fax calls; read once a fax call shows
	let faxBoxNames = $state.raw(new Map<string, string>());
	let faxBoxesAsked = false;
	$effect(() => {
		if (faxBoxesAsked || !rows.some((c) => isFaxCall(c))) return;
		faxBoxesAsked = true;
		allBoxes().then(
			(boxes) => (faxBoxNames = new Map(boxes.map((b) => [b.id, b.name]))),
			() => {}
		);
	});

	const filtered = $derived(isFiltered(view));

	/* ── Filter choices ── */

	const directionOptions = $derived([
		{ value: '', label: t('calls.direction_any') },
		...Object.entries(DIRECTION_KEY).map(([value, key]) => ({ value, label: t(key) }))
	]);
	const outcomeOptions = $derived([
		{ value: '', label: t('calls.outcome_any') },
		...Object.entries(OUTCOME_KEY).map(([value, key]) => ({ value, label: t(key) }))
	]);
	const extensionOptions = $derived([
		{ value: '', label: t('calls.extension_any') },
		...(filters?.extensions ?? []).map((x) => ({
			value: x.id,
			label: x.number ? `${x.number} ${x.name}` : x.name
		}))
	]);
	const departmentOptions = $derived([
		{ value: '', label: t('calls.department_any') },
		...(filters?.departments ?? []).map((d) => ({ value: d.id, label: d.name }))
	]);
	const trunkOptions = $derived([
		{ value: '', label: t('calls.trunk_any') },
		...(filters?.trunks ?? []).map((x) => ({ value: x.id, label: x.name }))
	]);

	/* ── Export ── */

	let exporting = $state(false);
	let exportMessage = $state('');
	let exportTone = $state<'ok' | 'error'>('ok');

	async function exportCsv() {
		if (exporting) return;
		exporting = true;
		exportMessage = '';
		try {
			const file = await exportCalls(callLogQuery(view));
			const url = URL.createObjectURL(new Blob([file.text], { type: 'text/csv;charset=utf-8' }));
			const a = document.createElement('a');
			a.href = url;
			a.download = file.name;
			document.body.append(a);
			a.click();
			a.remove();
			setTimeout(() => URL.revokeObjectURL(url), 10_000);
			exportTone = 'ok';
			exportMessage = t(pluralKey('calls.exported_one', 'calls.exported_other', file.rows), {
				count: file.rows
			});
		} catch (err) {
			exportTone = 'error';
			exportMessage = err instanceof ApiError && err.status !== 500 ? err.message : t('calls.export_failed');
		} finally {
			exporting = false;
		}
	}

	/* ── The table ── */

	let open = $state.raw<Call | null>(null);

	const columns = $derived<Column<Call>[]>([
		{ id: 'started', label: t('calls.col_started'), cell: startedCell, primary: true, class: 'col-nowrap' },
		{ id: 'from', label: t('calls.col_from'), cell: fromCell, minWidth: '9rem' },
		{ id: 'to', label: t('calls.col_to'), cell: toCell, minWidth: '9rem' },
		{ id: 'direction', label: t('calls.col_direction'), cell: directionCell },
		{ id: 'talk', label: t('calls.col_talk'), cell: talkCell, align: 'num', class: 'col-nowrap' },
		{ id: 'outcome', label: t('calls.col_outcome'), cell: outcomeCell },
		{ id: 'trunk', label: t('calls.col_trunk'), cell: trunkCell }
	]);
</script>

{#snippet startedCell(c: Call)}<Time value={c.started_at} seconds />{/snippet}
{#snippet side(name: string, number: string)}{#if sideName(name, number)}<bdi
			dir={textDir(sideName(name, number))}>{sideName(name, number)}</bdi
		>{:else}{t('calls.anonymous')}{/if}{#if sideNumber(name, number)}<span class="cell-sub"
			><bdi dir="ltr">{sideNumber(name, number)}</bdi></span
		>{/if}{/snippet}
{#snippet fromCell(c: Call)}{@render side(c.from_name, c.from_number)}{/snippet}
{#snippet toCell(c: Call)}{@render side(c.to_name, c.to_number)}{/snippet}
{#snippet directionCell(c: Call)}{#if isFaxCall(c)}<span class="fax-kind"
			><Icon name="fax" />{t(FAX_CALL_KEY.fax)}</span
		><span class="cell-sub">{faxCallBox(c.direction, faxBoxNames.get(c.fax_box_id ?? '') ?? '', t)}</span
		>{:else}{word(DIRECTION_KEY, c.direction, t)}{/if}{/snippet}
{#snippet talkCell(c: Call)}{#if c.talk_ms > 0}<bdi>{formatDuration(seconds(c.talk_ms))}</bdi>{:else}<Empty
		/>{/if}{/snippet}
{#snippet outcomeCell(c: Call)}<Status
		tone={outcomeTone(c.outcome)}
		label={c.missed_as_fax
			? t(FAX_CALL_KEY.missed)
			: outcomeKey(c.outcome)
				? t(outcomeKey(c.outcome))
				: c.outcome}
	/>{/snippet}
{#snippet trunkCell(c: Call)}{#if c.trunk_id}{names.trunk(c.trunk_id) || c.trunk_id}{:else}<Empty
		/>{/if}{/snippet}

<div class="page page-wide call-log-page">
	<div class="page-head">
		<h1>
			{area && entry
				? entryTitle(session.nav, area, entry, t('server.nav.call_log'))
				: t('server.nav.call_log')}
		</h1>
		<div class="page-actions">
			<Button variant="primary" icon="download" busy={exporting} onclick={() => void exportCsv()}
				>{t('calls.export')}</Button
			>
		</div>
		<FormStatus message={exportMessage} tone={exportTone} />
	</div>
	{#if area && entry}<EntryTabs {area} {entry} />{/if}

	<section class="section" aria-labelledby="calls-title">
		<h2 id="calls-title" class="sr-only">{t('server.nav.call_log')}</h2>
		<Toolbar class="call-filters">
			{#snippet search()}
				<SearchField label={t('calls.search_number')} bind:value={numberInput} small />
			{/snippet}
			<Select
				aria-label={t('calls.col_direction')}
				small
				options={directionOptions}
				value={view.direction}
				onchange={(e) => show({ ...view, direction: e.currentTarget.value, page: 1 })}
			/>
			<Select
				aria-label={t('calls.col_outcome')}
				small
				options={outcomeOptions}
				value={view.outcome}
				onchange={(e) => show({ ...view, outcome: e.currentTarget.value, page: 1 })}
			/>
			{#if (filters?.extensions.length ?? 0) > 1 || view.extension}
				<Select
					aria-label={t('calls.extension')}
					small
					options={extensionOptions}
					value={view.extension}
					onchange={(e) => show({ ...view, extension: e.currentTarget.value, page: 1 })}
				/>
			{/if}
			{#if (filters?.departments.length ?? 0) > 1 || view.department}
				<Select
					aria-label={t('calls.department')}
					small
					options={departmentOptions}
					value={view.department}
					onchange={(e) => show({ ...view, department: e.currentTarget.value, page: 1 })}
				/>
			{/if}
			{#if (filters?.trunks.length ?? 0) > 0 || view.trunk}
				<Select
					aria-label={t('calls.col_trunk')}
					small
					options={trunkOptions}
					value={view.trunk}
					onchange={(e) => show({ ...view, trunk: e.currentTarget.value, page: 1 })}
				/>
			{/if}
			<label class="day-filter">
				<span>{t('calls.from')}</span>
				<Input
					type="date"
					small
					value={view.from}
					onchange={(e) => show({ ...view, from: e.currentTarget.value, page: 1 })}
				/>
			</label>
			<label class="day-filter">
				<span>{t('calls.to')}</span>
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
						numberInput = '';
						show({ ...EMPTY_VIEW });
					}}>{t('calls.filters_clear')}</Button
				>
			{/if}
		</Toolbar>
		{#if !loading && !loadError}
			<div class="list-count" aria-live="polite">
				<CountLine
					text={t(pluralKey('calls.count_one', 'calls.count_other', total))}
					values={{ count: total }}
				/>
			</div>
		{/if}
		<NewEntries {held} focus={() => tableBox} />
		<div class="call-table" bind:this={tableBox}>
			<Table
				{rows}
				{columns}
				key={(c) => c.id}
				label={t('server.nav.call_log')}
				onrowclick={(c) => (open = c)}
				loading={loading && !rows.length}
				loadingText={t('calls.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={filtered ? t('calls.none_match') : t('calls.empty')}
				scrollX
			/>
		</div>
		{#if total > PAGE_SIZE}
			<Pagination
				page={view.page}
				{total}
				pageSize={PAGE_SIZE}
				label={t('calls.pages')}
				onchange={(p) => show({ ...view, page: p })}
			/>
		{/if}
	</section>
</div>

{#if open}
	<CallSheet call={open} {names} onclose={() => (open = null)} />
{/if}

<style>
	.list-count {
		margin: 0;
	}
	.day-filter {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		color: var(--text-muted);
	}
	.call-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.call-table :global(td.col-nowrap),
	.call-table :global(th.col-nowrap) {
		white-space: nowrap;
	}
	.fax-kind {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.fax-kind :global(.material-icons) {
		font-size: 18px;
	}
</style>
