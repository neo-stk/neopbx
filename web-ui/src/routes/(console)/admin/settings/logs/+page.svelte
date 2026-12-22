<!--
  Settings > Logs (/admin/settings/logs): the audit log (audit.view, who
  changed what) or the event log (log.view, what the server did), one at a
  time with a switch between them when the person may read both
  (?log=events), and how long the logs are kept under More (log.view;
  saving needs server.config), and the call record output (server.config).
  Each list keeps its filters in the address.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import SettingsSection from '#lib/settings/SettingsSection.svelte';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import AuditPart from './AuditPart.svelte';
	import CallRecordsPart from './CallRecordsPart.svelte';
	import EventsTab from './events/EventsTab.svelte';
	import RetentionTab from './events/RetentionTab.svelte';

	type Log = 'audit' | 'events';

	const audit = $derived(can('audit.view'));
	const events = $derived(can('log.view'));
	const shown = $derived<Log>(
		!audit || (events && page.url.searchParams.get('log') === 'events') ? 'events' : 'audit'
	);

	function choose(log: Log) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(log === 'events' ? '/admin/settings/logs?log=events' : '/admin/settings/logs'), {
			reset: false
		});
	}
</script>

{#if audit || events}
	<SettingsSection applies={t('settings.applies_now')}>
		{#if audit && events}
			<SegmentedFilter
				class="log-choice"
				label={t('settings.logs.which')}
				options={[
					{ value: 'audit', label: t('server.nav.audit') },
					{ value: 'events', label: t('server.nav.logs') }
				]}
				value={shown}
				onchange={choose}
			/>
		{/if}
		{#if shown === 'audit'}
			<AuditPart />
		{:else}
			<section class="settings-part" id="event-log" aria-labelledby="event-log-title">
				<div class="page-head">
					<h3 class="part-title" id="event-log-title">{t('server.nav.logs')}</h3>
				</div>
				<EventsTab />
			</section>
		{/if}
		{#if events}
			<SettingsMore id="logs-more" title={t('settings.logs.more')}>
				<RetentionTab />
			</SettingsMore>
		{/if}
		{#if can('server.config')}
			<SettingsMore id="call-records" title={t('call_records.title')}>
				<CallRecordsPart />
			</SettingsMore>
		{/if}
	</SettingsSection>
{:else}
	<NoAccess />
{/if}
