<!--
  Security › Events (server.config): what the protection saw and did in
  the last 90 days, newest first (GET /api/security/events): automatic
  blocks with the failures counted and the last user name, known
  addresses it spared, entries whose time ran out and feed fetches. A
  filter picks one kind.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { EVENT_KINDS, listSecurityEvents, type EventKind, type SecurityEvent } from '#lib/api/security.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { EVENT_KEY, SOURCE_KEY, eventTone } from './security.ts';

	const PAGE_SIZE = 50;
	let rows = $state.raw<SecurityEvent[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let kind = $state<EventKind | ''>('');
	let page = $state(1);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await listSecurityEvents({ limit: PAGE_SIZE, offset: (page - 1) * PAGE_SIZE, kind });
			if (gen !== generation) return;
			rows = list.items;
			total = list.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('security.events_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void kind;
		void page;
		untrack(() => void load());
	});

	const kindOptions = $derived([
		{ value: '' as const, label: t('security.filter_kind_all') },
		...EVENT_KINDS.map((k) => ({ value: k, label: t(EVENT_KEY[k]) }))
	]);

	/** What a block counted, or what a fetch did */
	function detail(e: SecurityEvent): string {
		const parts: string[] = [];
		if (e.kind === 'blocked' || e.kind === 'spared' || e.kind === 'unproven') {
			const source = SOURCE_KEY[e.detail as keyof typeof SOURCE_KEY];
			if (source) parts.push(t(source));
			parts.push(tn('security.event_attempts_one', 'security.event_attempts_other', e.attempts));
			if (e.username) parts.push(t('security.event_user', { name: e.username }));
		} else if (e.kind === 'limited') {
			parts.push(t('security.event_left_out', { count: formatNumber(e.attempts) }));
			if (e.username) parts.push(t('security.event_user', { name: e.username }));
		} else if (e.kind === 'feed_fetched') {
			parts.push(t('security.event_feed_entries', { count: formatNumber(e.attempts) }));
		} else if (e.kind === 'feed_failed') {
			parts.push(e.detail);
		}
		return joinParts(parts);
	}

	const columns = $derived<Column<SecurityEvent>[]>([
		{ id: 'at', label: t('security.col_time'), cell: atCell, class: 'col-nowrap' },
		{ id: 'kind', label: t('security.col_kind'), cell: kindCell, class: 'col-nowrap' },
		{ id: 'address', label: t('security.col_address'), cell: addressCell, primary: true },
		{ id: 'detail', label: t('security.col_detail'), cell: detailCell, minWidth: '14rem' }
	]);
</script>

{#snippet atCell(e: SecurityEvent)}<Time value={e.at} kind="dateTime" relative={false} />{/snippet}
{#snippet kindCell(e: SecurityEvent)}<Status
		tone={eventTone(e.kind)}
		label={t(EVENT_KEY[e.kind])}
	/>{/snippet}
{#snippet addressCell(e: SecurityEvent)}<span class="mono">{e.address}</span>{/snippet}
{#snippet detailCell(e: SecurityEvent)}{detail(e)}{/snippet}

<SettingsBody saveModel="none">
	<SettingsGroup id="events-list" title={t('security.events_title')} description={t('security.events_desc')}>
		<div class="group-body">
			<div class="toolbar">
				<Select
					options={kindOptions}
					value={kind}
					aria-label={t('security.filter_kind')}
					width="medium"
					onchange={(e) => {
						kind = e.currentTarget.value as EventKind | '';
						page = 1;
					}}
				/>
			</div>
			<div class="events-table">
				<Table
					{rows}
					{columns}
					key={(e) => e.id}
					label={t('security.events_title')}
					loading={loading && !rows.length}
					loadingText={t('security.events_loading')}
					error={loadError}
					onretry={() => void load()}
					emptyText={t('security.events_empty')}
				/>
			</div>
			{#if total > PAGE_SIZE}
				<Pagination
					{page}
					pageCount={Math.ceil(total / PAGE_SIZE)}
					{total}
					pageSize={PAGE_SIZE}
					onchange={(p) => (page = p)}
				/>
			{/if}
		</div>
	</SettingsGroup>
</SettingsBody>

<style>
	.group-body {
		padding-inline: var(--row-pad-x);
	}
	.toolbar {
		margin-block-end: var(--space-3);
	}
	.mono {
		font-family: var(--mono);
		overflow-wrap: anywhere;
	}
	.events-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
