<!--
  The reports tab: the report, the period and the filters live in the
  address (lib/reports/view.ts), so a link shows the same table. The
  server runs the report over the reader's time zone and pages it (100
  rows); the last row of the table holds the totals over every row.
  Export CSV is the one primary action; Export PDF and Schedule sit next
  to it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		reportExportHref,
		reportFilters,
		runReport,
		type ReportDefinition,
		type ReportFilters,
		type ReportResult,
		type ReportRow
	} from '#lib/api/reports.ts';
	import { readerTimeZone } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import {
		NUMBER_PARAMS,
		PERIODS,
		PERIOD_KEY,
		RECORD_PARAMS,
		cellText,
		numeric,
		peopleColumns,
		periodOf,
		presetOf,
		recordChoices,
		reportQuery,
		reportViewFromParams,
		reportViewSearch,
		shownParams,
		todayIn,
		totalsRow,
		type ParamName,
		type Period,
		type ReportView
	} from '#lib/reports/view.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import ScheduleSheet from './ScheduleSheet.svelte';

	interface Props {
		defs: ReportDefinition[];
		defsLoading: boolean;
		defsError: string | null;
		onretry: () => void;
		scheduling: boolean;
	}

	let { defs, defsLoading, defsError, onretry, scheduling }: Props = $props();

	const PAGE_SIZE = 100;
	const zone = readerTimeZone();
	const today = todayIn(zone);

	/* ── The view, from the address ── */

	const view = $derived(reportViewFromParams(page.url.searchParams));
	const def = $derived(defs.find((d) => d.id === view.report) ?? defs[0]);
	const shown = $derived(shownParams(def));

	function show(next: ReportView, push = true) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/supervisor/reports${reportViewSearch(next)}`), { replace: !push, reset: false });
	}

	function setParam(name: ParamName, value: string) {
		show({ ...view, report: def?.id ?? view.report, params: { ...view.params, [name]: value }, page: 1 });
	}

	/* ── Data ── */

	let result = $state.raw<ReportResult | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	const query = $derived(reportQuery(view, def, zone));

	async function load() {
		const d = def;
		if (!d) return;
		const gen = ++generation;
		loading = true;
		try {
			const r = await runReport(d.id, query, { limit: PAGE_SIZE, offset: (view.page - 1) * PAGE_SIZE });
			if (gen !== generation) return;
			result = r;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			result = null;
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('reports.load_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void query;
		void view.page;
		if (def) untrack(() => void load());
	});

	let filters = $state.raw<ReportFilters | null>(null);
	$effect(() => {
		reportFilters().then(
			(f) => (filters = f),
			() => (filters = null)
		);
	});

	/* ── Choices ── */

	const reportOptions = $derived(defs.map((d) => ({ value: d.id, label: d.name })));
	const preset = $derived(presetOf(view.from, view.to, today));
	const periodOptions = $derived([
		...PERIODS.map((p) => ({ value: p as string, label: t(PERIOD_KEY[p]) })),
		{ value: 'custom', label: t(PERIOD_KEY.custom) }
	]);
	const days = $derived(
		view.from || view.to ? { from: view.from, to: view.to } : periodOf('last_7_days', today)
	);

	function choose(name: ParamName): { value: string; label: string }[] {
		const any = { value: '', label: t('reports.filter_any', { name: labelOf(name) }) };
		if (RECORD_PARAMS[name] || name === 'tag') return [any, ...recordChoices(filters, name)];
		const p = def?.params.find((x) => x.name === name);
		const first = name === 'group_by' ? [] : [any];
		return [...first, ...(p?.choices ?? []).map((c) => ({ value: c.value, label: c.label }))];
	}

	/** A filter with nothing to choose between is not shown */
	function offered(name: ParamName): boolean {
		if (view.params[name]) return true;
		// One rule or tag is a choice too: its calls, or all of them
		if (name === 'tag' || name === 'inbound_rule_id') return recordChoices(filters, name).length > 0;
		return !RECORD_PARAMS[name] || recordChoices(filters, name).length > 1;
	}

	function labelOf(name: ParamName): string {
		return def?.params.find((p) => p.name === name)?.label ?? name;
	}

	/* ── The table ── */

	const weekText = (week: number, year: number) => t('reports.week', { week, year });
	const columns = $derived(peopleColumns(result?.columns ?? []));
	const totalLabel = $derived(t('reports.total'));
	const rows = $derived.by(() => {
		const list: (ReportRow & { __key?: string })[] = (result?.items ?? []).map((r, i) => ({
			...r,
			__key: String(i)
		}));
		const tr = totalsRow(result?.totals ?? null, columns, totalLabel);
		if (tr && list.length > 0) list.push({ ...tr, __key: 'total' });
		return list;
	});
	const tableColumns = $derived<Column<ReportRow & { __key?: string }>[]>(
		columns.map((c, i) => ({
			id: c.key,
			label: c.label,
			primary: i === 0,
			align: numeric(c.type) ? ('num' as const) : ('start' as const),
			text: (r: ReportRow) =>
				r.__key === 'total' && r[c.key] === totalLabel
					? totalLabel
					: cellText(c.type, r[c.key], result?.words ?? {}, weekText)
		}))
	);

	/* ── Export and schedule ── */

	let exportMessage = $state('');
	function exportAs(format: 'csv' | 'pdf') {
		if (!def) return;
		location.assign(link(reportExportHref(def.id, query, format)));
		exportMessage = t(format === 'csv' ? 'reports.export_csv_started' : 'reports.export_pdf_started');
	}

	let scheduleOpen = $state(false);
</script>

{#snippet periodControls()}
	<Select
		aria-label={t('reports.period')}
		small
		options={periodOptions}
		value={preset}
		onchange={(e) => {
			const p = e.currentTarget.value;
			if (p === 'custom') return;
			const d = periodOf(p as Period, today);
			show({ ...view, report: def?.id ?? '', from: d.from, to: d.to, page: 1 });
		}}
	/>
	<label class="day-filter">
		<span>{t('reports.from')}</span>
		<Input
			type="date"
			small
			value={days.from}
			onchange={(e) =>
				show({ ...view, report: def?.id ?? '', from: e.currentTarget.value, to: days.to, page: 1 })}
		/>
	</label>
	<label class="day-filter">
		<span>{t('reports.to')}</span>
		<Input
			type="date"
			small
			value={days.to}
			onchange={(e) =>
				show({ ...view, report: def?.id ?? '', from: days.from, to: e.currentTarget.value, page: 1 })}
		/>
	</label>
{/snippet}

{#if defsLoading && defs.length === 0}
	<p class="note" role="status">{t('reports.catalogue_loading')}</p>
{:else if defsError}
	<Notice tone="danger" role="alert" message={defsError} />
	<Button onclick={onretry}>{t('errors.try_again')}</Button>
{:else if defs.length === 0}
	<p class="note">{t('reports.catalogue_empty')}</p>
{:else}
	<section class="section" aria-labelledby="report-title">
		<div class="report-head">
			<Select
				aria-label={t('reports.report')}
				width="medium"
				options={reportOptions}
				value={def?.id}
				onchange={(e) =>
					show({ report: e.currentTarget.value, from: view.from, to: view.to, params: {}, page: 1 })}
			/>
			<div class="report-actions">
				<Button variant="primary" icon="download" onclick={() => exportAs('csv')}
					>{t('reports.export_csv')}</Button
				>
				<Button icon="download" onclick={() => exportAs('pdf')}>{t('reports.export_pdf')}</Button>
				{#if scheduling}
					<Button icon="send" onclick={() => (scheduleOpen = true)}>{t('reports.schedule_this')}</Button>
				{/if}
			</div>
		</div>
		<FormStatus message={exportMessage} tone="ok" />
		<!-- The picker above names the report: the heading is for screen readers -->
		<h2 id="report-title" class="sr-only">{def?.name ?? ''}</h2>
		<Toolbar class="report-filters">
			{@render periodControls()}
			{#each shown as name (name)}
				{#if NUMBER_PARAMS.includes(name)}
					<label class="day-filter number-filter">
						<span>{labelOf(name)}</span>
						<Input
							type="number"
							small
							min={0}
							max={3600}
							value={view.params[name] ?? ''}
							onchange={(e) => setParam(name, e.currentTarget.value)}
						/>
					</label>
				{:else if name === 'action'}
					<Input
						small
						aria-label={labelOf(name)}
						placeholder={labelOf(name)}
						value={view.params[name] ?? ''}
						onchange={(e) => setParam(name, e.currentTarget.value.trim())}
					/>
				{:else if offered(name)}
					<Select
						aria-label={labelOf(name)}
						small
						options={choose(name)}
						value={view.params[name] ?? (name === 'group_by' ? (choose(name)[0]?.value ?? '') : '')}
						onchange={(e) => setParam(name, e.currentTarget.value)}
					/>
				{/if}
			{/each}
		</Toolbar>
		{#if result?.note}
			<Notice tone="info" message={result.note} />
		{/if}
		{#if !loading && !loadError && result && result.total > PAGE_SIZE}
			<div class="list-count" aria-live="polite">
				<CountLine
					text={t(pluralKey('reports.rows_one', 'reports.rows_other', result.total))}
					values={{ count: result.total }}
				/>
			</div>
		{/if}
		<div class="report-table">
			<Table
				{rows}
				columns={tableColumns}
				key={(r) => String(r.__key)}
				label={def?.name ?? t('server.nav.reports')}
				rowClass={(r) => r.__key === 'total' && 'total-row'}
				loading={loading && !result}
				loadingText={t('reports.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('reports.empty')}
				scrollX
			/>
		</div>
		{#if result && result.total > PAGE_SIZE}
			<Pagination
				page={view.page}
				total={result.total}
				pageSize={PAGE_SIZE}
				label={t('reports.pages')}
				onchange={(p) => show({ ...view, report: def?.id ?? '', page: p })}
			/>
		{/if}
	</section>
{/if}

{#if scheduleOpen && def}
	<ScheduleSheet
		schedule={null}
		{defs}
		start={{
			report_id: def.id,
			params: Object.fromEntries(
				Object.entries(query).filter(([k]) => !['from', 'to', 'time_zone'].includes(k))
			)
		}}
		onclose={() => (scheduleOpen = false)}
		onsaved={() => (scheduleOpen = false)}
	/>
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
	}
	.report-head {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		align-items: center;
		justify-content: space-between;
	}
	.report-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.day-filter {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		color: var(--text-muted);
	}
	/* The label keeps its line beside a field of a set width (a field as
	   wide as its label squeezes the label); a label longer than the row
	   wraps and puts the field below it */
	.number-filter {
		flex-wrap: wrap;
		max-width: 100%;
	}
	.number-filter > span {
		flex: none;
		max-width: 100%;
	}
	.number-filter > :global(.form-input) {
		width: 12ch;
	}
	.list-count {
		margin: 0;
	}
	.report-table :global(tr.total-row td),
	.report-table :global(tr.total-row th) {
		font-weight: 600;
		border-top: 1px solid var(--rule);
	}
</style>
