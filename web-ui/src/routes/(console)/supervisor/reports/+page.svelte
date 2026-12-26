<!--
  Reports (/reports, report.view): pick a report, set the period and its
  filters, read the table with its totals, export it as CSV or PDF. The
  second tab lists the scheduled reports (report.schedule): each mails a
  report on a schedule, and its sheet shows its runs. The server reads only
  the departments the reader's permission reaches.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { listReports, type ReportDefinition } from '#lib/api/reports.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import ReportsTab from './ReportsTab.svelte';
	import SchedulesTab from './SchedulesTab.svelte';

	const allowed = $derived(can('report.view'));
	const scheduling = $derived(can('report.schedule'));
	// The mail of a scheduled report links to ?schedule= alone
	const tab = $derived(
		scheduling && (page.url.searchParams.get('tab') === 'scheduled' || page.url.searchParams.has('schedule'))
			? 'scheduled'
			: 'reports'
	);

	function go(id: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(id === 'scheduled' ? '/supervisor/reports?tab=scheduled' : '/supervisor/reports'), {
			replace: false
		});
	}

	let defs = $state.raw<ReportDefinition[]>([]);
	let defsError = $state<string | null>(null);
	let defsLoading = $state(true);

	async function loadDefs() {
		defsLoading = true;
		try {
			defs = await listReports();
			defsError = null;
		} catch (err) {
			defsError = err instanceof ApiError && err.status !== 500 ? err.message : t('reports.catalogue_failed');
		} finally {
			defsLoading = false;
		}
	}

	$effect(() => {
		if (allowed) void loadDefs();
	});

	const tabs = $derived([
		{ id: 'reports', label: t('reports.tab_reports') },
		...(scheduling ? [{ id: 'scheduled', label: t('reports.tab_scheduled') }] : [])
	]);
</script>

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide reports-page">
		<div class="page-head">
			<h1>{t('server.nav.reports')}</h1>
		</div>
		{#if tabs.length > 1}
			<Tabs {tabs} value={tab} label={t('reports.tabs_label')} onchange={go} />
		{/if}
		{#key tab}
			{#if tab === 'scheduled'}
				<SchedulesTab {defs} {defsLoading} {defsError} onretry={() => void loadDefs()} />
			{:else}
				<ReportsTab {defs} {defsLoading} {defsError} onretry={() => void loadDefs()} {scheduling} />
			{/if}
		{/key}
	</div>
{/if}
