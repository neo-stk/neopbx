<!--
  Found on the network (/admin/devices?tab=found, device.view everywhere):
  the phones that asked for their address over SIP PnP in the last 24
  hours, as they describe themselves. A phone gets nothing until someone
  adds it: Add phone opens the add sheet with its model and MAC address
  filled in, a phone NeoPBX has opens its page.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { getSettings, listDiscovered, type DiscoveredPhone, type PhoneModel } from '#lib/api/phones.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { modelName } from './phones.ts';

	interface Props {
		models: readonly PhoneModel[];
		page: number;
		onpage: (page: number) => void;
		onadd: (phone: DiscoveredPhone) => void;
		/** Load again when it changes: a phone was added */
		version?: number;
	}
	let { models, page, onpage, onadd, version = 0 }: Props = $props();

	const PAGE_SIZE = 50;
	const canEdit = canWrite('device.edit');

	let rows = $state.raw<DiscoveredPhone[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let error = $state<string | null>(null);
	/** What the SIP PnP listener does; unknown without server.config */
	let pnp = $state('listening');

	async function load(signal?: AbortSignal) {
		loading = true;
		try {
			const answer = await listDiscovered(PAGE_SIZE, (page - 1) * PAGE_SIZE, signal);
			rows = answer.items;
			total = answer.total;
			error = null;
		} catch (err) {
			if (signal?.aborted) return;
			error = err instanceof ApiError && err.status === 403 ? err.message : t('phones.list_failed');
		}
		loading = false;
	}

	$effect(() => {
		void version;
		void page;
		const ctrl = new AbortController();
		untrack(() => void load(ctrl.signal));
		return () => ctrl.abort();
	});
	$effect(() => {
		if (!can('server.config')) return;
		const ctrl = new AbortController();
		getSettings(ctrl.signal).then(
			(s) => (pnp = s.pnp_state),
			() => (pnp = 'listening')
		);
		return () => ctrl.abort();
	});

	const columns = $derived<Column<DiscoveredPhone>[]>([
		{ id: 'phone', label: t('phones.col_phone'), cell: phoneCell, primary: true, minWidth: '9rem' },
		{ id: 'firmware', label: t('phones.firmware'), cell: firmwareCell, class: 'col-wide' },
		{ id: 'address', label: t('phones.col_address'), cell: addressCell, class: 'col-nowrap col-wide' },
		{ id: 'seen', label: t('sites.col_seen'), cell: seenCell, class: 'col-nowrap col-wide' },
		{ id: 'actions', label: t('presence.actions'), labelHidden: true, cell: actionCell, align: 'actions' }
	]);
</script>

{#snippet phoneCell(p: DiscoveredPhone)}
	<span class="found-model">
		{p.model_id
			? `${p.vendor} ${modelName(p.model_id, models)}`
			: [p.vendor, p.model].filter(Boolean).join(' ') || t('phones.registration_unknown')}
	</span>
	<span class="found-mac mono" dir="ltr">{p.mac}</span>
	<span class="found-mac found-narrow mono" dir="ltr">{p.address}</span>
{/snippet}
{#snippet firmwareCell(p: DiscoveredPhone)}{#if p.firmware}{p.firmware}{:else}<Empty />{/if}{/snippet}
{#snippet addressCell(p: DiscoveredPhone)}<span class="mono" dir="ltr">{p.address}</span>{/snippet}
{#snippet seenCell(p: DiscoveredPhone)}<Time value={p.at} />{/snippet}
{#snippet actionCell(p: DiscoveredPhone)}
	{#if p.phone_id}
		<a class="found-open" href={link(`/admin/devices/phones/${encodeURIComponent(p.phone_id)}`)}
			>{t('phones.byhand_open_phone')}</a
		>
	{:else if canEdit}
		<Button class="add-found" size="sm" icon={ICONS.add} onclick={() => onadd(p)}>{t('phones.add')}</Button>
	{/if}
{/snippet}

<section class="section found-phones" aria-labelledby="found-title">
	<h2 id="found-title" class="sr-only">{t('phones.tab_found')}</h2>
	<Table
		{rows}
		{columns}
		key={(p) => p.mac}
		label={t('phones.tab_found')}
		loading={loading && !rows.length}
		loadingText={t('phones.loading')}
		{error}
		onretry={() => void load()}
		emptyText={pnp === 'off'
			? t('phones.found_off')
			: pnp === 'blocked'
				? t('phones.found_blocked')
				: t('phones.found_empty')}
	/>
	{#if total > PAGE_SIZE}
		<Pagination {page} {total} pageSize={PAGE_SIZE} label={t('phones.pages')} onchange={onpage} />
	{/if}
</section>

<style>
	.found-model {
		display: block;
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.found-mac {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.found-narrow {
		display: none;
	}
	/* On a phone the button to add stays in view */
	@media (max-width: 640px) {
		.found-phones :global(.col-wide) {
			display: none;
		}
		.found-narrow {
			display: block;
		}
	}
	.found-open {
		display: inline-flex;
		align-items: center;
		min-height: 44px;
	}
</style>
