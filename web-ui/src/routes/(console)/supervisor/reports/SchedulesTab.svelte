<!--
  The scheduled reports (report.schedule): each row says which report goes
  out how often, as which file, to how many people, when next and how the
  last run went. Schedule a report (the one primary) and a click on a row
  open the schedule's sheet.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import { listSchedules, type ReportDefinition, type ReportSchedule } from '#lib/api/reports.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { RUN_STATUS_KEY, runTone, whenKey } from '#lib/reports/schedule.ts';
	import { hourText } from '#lib/reports/view.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import ScheduleSheet from './ScheduleSheet.svelte';

	interface Props {
		defs: ReportDefinition[];
		defsLoading: boolean;
		defsError: string | null;
		onretry: () => void;
	}

	let { defs, defsLoading, defsError, onretry }: Props = $props();

	let rows = $state.raw<ReportSchedule[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			const p = await listSchedules();
			rows = p.items;
			total = p.total;
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status !== 500 ? err.message : t('reports.schedules_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void load();
	});

	// A link from a scheduled report's mail opens its sheet, once: a closed
	// one stays closed
	let linked = '';
	let open = $state<ReportSchedule | null | 'new'>(null);
	$effect(() => {
		const want = page.url.searchParams.get('schedule');
		if (want && want !== linked && open === null) {
			const s = rows.find((r) => r.id === want);
			if (s) {
				linked = want;
				open = s;
			}
		}
	});

	const reportName = (id: string) => defs.find((d) => d.id === id)?.name ?? id;
	const when = (s: ReportSchedule) => {
		const w = whenKey(s);
		return t(w.key, {
			weekday: formatWeekday(w.weekday, { words: true }),
			day: w.day,
			hour: hourText(w.hour)
		});
	};

	const columns = $derived<Column<ReportSchedule>[]>([
		{ id: 'name', label: t('reports.col_schedule'), cell: nameCell, primary: true },
		{ id: 'when', label: t('reports.col_when'), cell: whenCell },
		{ id: 'format', label: t('reports.col_format'), cell: formatCell },
		{ id: 'recipients', label: t('reports.col_recipients'), cell: recipientsCell, align: 'num' },
		{ id: 'next', label: t('reports.col_next_run'), cell: nextCell },
		{ id: 'last', label: t('reports.col_last_run'), cell: lastCell }
	]);
</script>

{#snippet nameCell(s: ReportSchedule)}{s.name}<span class="cell-sub">{reportName(s.report_id)}</span
	>{/snippet}
{#snippet whenCell(s: ReportSchedule)}{when(s)}{/snippet}
{#snippet formatCell(s: ReportSchedule)}{t(
		s.format === 'pdf' ? 'reports.format_pdf' : 'reports.format_csv'
	)}{/snippet}
{#snippet recipientsCell(s: ReportSchedule)}{s.recipients.length}{/snippet}
{#snippet nextCell(s: ReportSchedule)}{#if s.enabled && s.next_run_at}<Time
			value={s.next_run_at}
		/>{:else}<Status tone="neutral" label={t('reports.schedule_off')} />{/if}{/snippet}
{#snippet lastCell(s: ReportSchedule)}{#if s.last_status}<Status
			tone={runTone(s.last_status as 'sent')}
			label={t(RUN_STATUS_KEY[s.last_status] ?? 'reports.run_sent')}
		/>{:else}<Empty />{/if}{/snippet}

<section class="section" aria-labelledby="schedules-title">
	<div class="section-head schedules-head">
		<!-- The tab above names the list: the heading is for screen readers -->
		<h2 id="schedules-title" class="sr-only">{t('reports.tab_scheduled')}</h2>
		<Button variant="primary" icon="add" onclick={() => (open = 'new')} disabled={defs.length === 0}
			>{t('reports.schedule_add')}</Button
		>
	</div>
	<p class="section-description">{t('reports.schedules_description')}</p>
	{#if defsError}
		<Notice tone="danger" role="alert" message={defsError} />
		<Button onclick={onretry}>{t('errors.try_again')}</Button>
	{/if}
	{#if !loading && !loadError && total > rows.length}
		<div class="list-count" aria-live="polite">
			<CountLine
				text={t(pluralKey('reports.schedules_one', 'reports.schedules_other', total))}
				values={{ count: total }}
			/>
		</div>
	{/if}
	<div class="schedule-table">
		<Table
			{rows}
			{columns}
			key={(s) => s.id}
			label={t('reports.tab_scheduled')}
			onrowclick={(s) => (open = s)}
			loading={(loading || defsLoading) && !rows.length}
			loadingText={t('reports.schedules_loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={t('reports.schedules_empty')}
			scrollX
		/>
	</div>
</section>

{#if open !== null}
	<ScheduleSheet
		schedule={open === 'new' ? null : open}
		{defs}
		start={null}
		onclose={() => (open = null)}
		onsaved={() => {
			open = null;
			void load();
		}}
	/>
{/if}

<style>
	.schedule-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.schedules-head {
		justify-content: flex-end;
	}
	.list-count {
		margin: 0;
	}
</style>
