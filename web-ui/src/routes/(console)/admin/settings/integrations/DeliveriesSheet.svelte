<!--
  A webhook's delivery log (GET /api/webhooks/{id}/deliveries): the
  deliveries newest first, narrowed to failed or waiting ones on request.
  Opening one shows the last attempt: the request's headers and body, the
  receiver's status, headers and the start of its answer, the error, and
  when it is tried next. Send again queues it at once (integration.edit).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listDeliveries, redeliver, type Delivery, type Webhook } from '#lib/api/webhooks.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		DELIVERY_KEY,
		DELIVERY_TONE,
		headerLines,
		mayRedeliver,
		prettyJSON
	} from '#lib/integrations/webhooks.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';

	let { webhook, canRedeliver, onclose }: { webhook: Webhook; canRedeliver: boolean; onclose: () => void } =
		$props();

	const PAGE_SIZE = 25;
	let filter = $state<'' | 'failed' | 'pending'>('');
	let pageNo = $state(1);
	let rows = $state.raw<Delivery[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let open = $state.raw<Delivery | null>(null);
	let sending = $state(false);
	let sendState = $state<{ tone: 'neutral' | 'ok' | 'error'; message: string }>({
		tone: 'neutral',
		message: ''
	});
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const page = await listDeliveries(webhook.id, {
				status: filter,
				limit: PAGE_SIZE,
				offset: (pageNo - 1) * PAGE_SIZE
			});
			if (gen !== generation) return;
			rows = page.items;
			total = page.total;
			loadError = null;
			if (open) open = page.items.find((d) => d.id === open?.id) ?? open;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof Error && err.message ? err.message : t('webhooks.log_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void filter;
		void pageNo;
		untrack(() => void load());
	});

	async function sendAgain(d: Delivery) {
		sending = true;
		sendState = { tone: 'neutral', message: '' };
		try {
			open = await redeliver(webhook.id, d.id);
			sendState = { tone: 'ok', message: t('webhooks.redelivered') };
			void load();
		} catch (err) {
			sendState = {
				tone: 'error',
				message: err instanceof Error && err.message ? err.message : t('webhooks.action_failed')
			};
		} finally {
			sending = false;
		}
	}

	const columns = $derived<Column<Delivery>[]>([
		{ id: 'event', label: t('webhooks.col_event'), cell: eventCell, primary: true },
		{ id: 'status', label: t('webhooks.col_status'), cell: statusCell, class: 'col-nowrap' },
		{ id: 'when', label: t('webhooks.col_when'), cell: whenCell }
	]);
</script>

{#snippet eventCell(d: Delivery)}<span class="mono">{d.event_type}</span>{#if d.test}<span class="cell-sub"
			>{t('webhooks.test_delivery')}</span
		>{/if}{/snippet}
{#snippet statusCell(d: Delivery)}<Status
		tone={DELIVERY_TONE[d.status]}
		label={t(DELIVERY_KEY[d.status])}
	/><span class="cell-sub">{t('webhooks.attempts', { count: formatNumber(d.attempts) })}</span>{/snippet}
{#snippet whenCell(d: Delivery)}<Time value={d.updated_at} />{/snippet}
{#snippet statusFact()}{#if open}<Status
			tone={DELIVERY_TONE[open.status]}
			label={t(DELIVERY_KEY[open.status])}
		/>{/if}{/snippet}
{#snippet nextFact()}{#if open?.next_attempt_at}<Time value={open.next_attempt_at} />{/if}{/snippet}

<Sheet class="deliveries-sheet" title={t('webhooks.log_title')} subtitle={webhook.name} {onclose}>
	{#if open}
		<div class="detail">
			<Button
				class="back"
				icon="arrow_back"
				onclick={() => ((open = null), (sendState = { tone: 'neutral', message: '' }))}
				>{t('webhooks.back_to_log')}</Button
			>
			<h3 class="mono">{open.event_type}</h3>
			<Facts
				label={t('webhooks.log_title')}
				items={[
					{ label: t('webhooks.col_status'), value: statusFact },
					{ label: t('webhooks.fact_attempts'), value: formatNumber(open.attempts) },
					{
						label: t('webhooks.fact_next'),
						value: open.next_attempt_at ? nextFact : null,
						empty: t('webhooks.no_next')
					},
					{
						label: t('webhooks.fact_answer'),
						value: open.response ? String(open.response.status) : null,
						empty: t('webhooks.no_answer')
					},
					{
						label: t('webhooks.fact_duration'),
						value: t('webhooks.duration_ms', { ms: formatNumber(open.duration_ms) })
					},
					{ label: t('webhooks.fact_error'), value: open.error }
				]}
			/>
			{#if mayRedeliver(canRedeliver, open)}
				<div class="again">
					<Button icon={ICONS.retry} busy={sending} onclick={() => open && void sendAgain(open)}
						>{t('webhooks.redeliver')}</Button
					>
					<FormStatus tone={sendState.tone} message={sendState.message} />
				</div>
			{/if}
			<h4>{t('webhooks.request')}</h4>
			{#if open.body_hidden}
				<p class="note">{t('webhooks.body_hidden')}</p>
			{:else if open.request.body}
				<CodeBlock
					title={t('webhooks.request_headers')}
					code={'POST ' + open.request.url + '\n' + headerLines(open.request.headers)}
				/>
				<CodeBlock title={t('webhooks.request_body')} code={prettyJSON(open.request.body)} />
			{:else}
				<p class="note">{t('webhooks.not_sent_yet')}</p>
			{/if}
			<h4>{t('webhooks.response')}</h4>
			{#if open.response}
				<CodeBlock
					title={t('webhooks.response_headers')}
					code={'HTTP ' + open.response.status + '\n' + headerLines(open.response.headers)}
				/>
				{#if open.response.body}<CodeBlock
						title={t('webhooks.response_body')}
						code={prettyJSON(open.response.body)}
					/>{/if}
			{:else}
				<p class="note">{t('webhooks.no_answer')}</p>
			{/if}
		</div>
	{:else}
		<SegmentedFilter
			label={t('webhooks.log_filter')}
			options={[
				{ value: '', label: t('webhooks.filter_all') },
				{ value: 'failed', label: t('webhooks.filter_failed') },
				{ value: 'pending', label: t('webhooks.filter_pending') }
			]}
			value={filter}
			onchange={(v: string) => ((filter = v as '' | 'failed' | 'pending'), (pageNo = 1))}
		/>
		<div class="log-table">
			<Table
				{rows}
				{columns}
				key={(d) => d.id}
				label={t('webhooks.log_title')}
				loading={loading && !rows.length}
				loadingText={t('webhooks.log_loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={filter ? t('webhooks.log_empty_filtered') : t('webhooks.log_empty')}
				onrowclick={(d) => (open = d)}
			/>
		</div>
		{#if total > PAGE_SIZE}
			<Pagination
				page={pageNo}
				{total}
				pageSize={PAGE_SIZE}
				label={t('webhooks.log_pages')}
				onchange={(p) => (pageNo = p)}
			/>
		{/if}
		<p class="note">{t('webhooks.log_kept')}</p>
	{/if}
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Sheet>

<style>
	.detail {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.detail h3,
	.detail h4 {
		margin: var(--space-2) 0 0;
	}
	.again {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
	.note {
		margin: var(--space-3) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.log-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.log-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.detail :global(.back) {
		align-self: flex-start;
	}
</style>
