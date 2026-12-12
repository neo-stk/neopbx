<!--
  The fetch log: every request of a phone, newest first, with the file,
  the address, whether it came over HTTPS, the device certificate and the
  answer with its reason in words (REASON_KEY). With phoneId it is one
  phone's log (GET /api/phones/{id}/fetches), without it the whole log
  (GET /api/provisioning/fetches), where lines of unknown phones show
  only to system roles.
-->
<script lang="ts">
	import { allFetches, phoneFetches, type PhoneFetch } from '#lib/api/phones.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { REASON_KEY } from './phones.ts';

	let { phoneId = '', level = 2 }: { phoneId?: string; level?: 2 | 3 } = $props();

	const PAGE_SIZE = 50;
	let rows = $state.raw<PhoneFetch[]>([]);
	let total = $state(0);
	let pageNo = $state(1);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const offset = (pageNo - 1) * PAGE_SIZE;
			const page = phoneId
				? await phoneFetches(phoneId, PAGE_SIZE, offset)
				: await allFetches(PAGE_SIZE, offset);
			if (gen !== generation) return;
			rows = page.items;
			total = page.total;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof Error && err.message ? err.message : t('phones.log_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void phoneId;
		void pageNo;
		void load();
	});

	const columns = $derived<Column<PhoneFetch>[]>([
		{ id: 'at', label: t('phones.col_at'), cell: atCell, class: 'col-nowrap', primary: true },
		...(phoneId ? [] : [{ id: 'mac', label: t('phones.col_mac'), cell: macCell, class: 'col-nowrap' }]),
		{ id: 'file', label: t('phones.col_file'), cell: fileCell },
		{ id: 'address', label: t('phones.col_address'), cell: addressCell, class: 'col-nowrap' },
		{ id: 'answer', label: t('phones.col_answer'), cell: answerCell },
		{ id: 'certificate', label: t('phones.col_certificate'), cell: certCell, class: 'col-nowrap' }
	]);
</script>

{#snippet atCell(f: PhoneFetch)}<Time value={f.at} seconds />{/snippet}
{#snippet macCell(f: PhoneFetch)}{#if f.mac}<span class="mono" dir="ltr">{f.mac}</span>{:else}<Empty
		/>{/if}{/snippet}
{#snippet fileCell(f: PhoneFetch)}<span class="mono" dir="ltr">{f.file}</span>
	<span class="cell-sub">{f.secure ? t('phones.over_https') : t('phones.over_http')}</span>{/snippet}
{#snippet addressCell(f: PhoneFetch)}<span class="mono" dir="ltr">{f.address}</span>{/snippet}
{#snippet answerCell(f: PhoneFetch)}<Status
		tone={f.result === 'served' ? 'good' : 'danger'}
		label={f.result === 'served' ? t('phones.served') : t('phones.refused')}
	/>
	<span class="cell-sub">{t(REASON_KEY[f.reason])}</span>
	{#if f.identity_changed && f.reason !== 'identity_changed'}<span class="cell-sub"
			>{t('phones.fetch_identity_changed')}</span
		>{/if}{/snippet}
{#snippet certCell(f: PhoneFetch)}{f.certificate === 'verified'
		? t('phones.cert_verified')
		: f.certificate === 'invalid'
			? t('phones.cert_invalid')
			: t('phones.cert_none')}{/snippet}

<section class="section fetch-log" aria-labelledby="fetch-log-title{phoneId}">
	<svelte:element this={`h${level}`} id="fetch-log-title{phoneId}" class={phoneId ? '' : 'sr-only'}
		>{t('phones.tab_log')}</svelte:element
	>
	<Table
		rows={loading && !rows.length ? [] : rows}
		{columns}
		key={(f) => f.id}
		label={t('phones.tab_log')}
		loading={loading && !rows.length}
		loadingText={t('phones.log_loading')}
		error={loadError}
		onretry={() => void load()}
		emptyText={phoneId ? t('phones.log_empty_phone') : t('phones.log_empty')}
	/>
	{#if total > PAGE_SIZE}
		<Pagination
			page={pageNo}
			{total}
			pageSize={PAGE_SIZE}
			label={t('phones.log_pages')}
			onchange={(p) => (pageNo = p)}
		/>
	{/if}
</section>

<style>
	.fetch-log :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.fetch-log :global(td.col-nowrap) {
		white-space: nowrap;
	}
	h3 {
		margin: 0;
	}
</style>
