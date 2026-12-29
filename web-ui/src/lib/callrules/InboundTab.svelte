<!--
  Call rules › Inbound (route.view): the inbound rules by DID, each with
  its caller pattern and destination, in the order they are tried. A DID
  filter narrows the list. With route.edit: add, change, delete.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { deleteInboundRule, listInboundRules, type InboundRule } from '#lib/api/callrules.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { allDIDs, listDestinations, type DID, type DestinationOption } from '#lib/api/trunks.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { ltr, phoneText } from '#lib/i18n/phone.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import InboundRuleSheet from './InboundRuleSheet.svelte';
	import { KIND_KEY, destinationParts } from './callrules.ts';

	const canEdit = canWrite('route.edit');

	let rules = $state.raw<InboundRule[]>([]);
	let dids = $state.raw<DID[]>([]);
	let destinations = $state.raw<DestinationOption[]>([]);
	let did = $state('');
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			rules = await listInboundRules(did ? { did_id: did } : {});
			loadError = null;
		} catch (err) {
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('callrules.list_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void did;
		untrack(() => void load());
	});

	$effect(() => {
		const ctrl = new AbortController();
		if (can('number.view'))
			allDIDs(ctrl.signal).then(
				(list) => (dids = list),
				() => (dids = [])
			);
		listDestinations({}, ctrl.signal).then(
			(list) => (destinations = list),
			() => (destinations = [])
		);
		return () => ctrl.abort();
	});

	const didNumber = (id: string) => {
		const n = dids.find((d) => d.id === id)?.number;
		return n ? phoneText(n) : id;
	};

	let editing = $state<{ rule: InboundRule | null } | null>(null);

	async function remove(r: InboundRule) {
		const ok = await confirm({
			title: t('callrules.delete_inbound_title'),
			message: t('callrules.delete_inbound_confirm', {
				pattern: r.caller_pattern,
				number: didNumber(r.did_id)
			}),
			confirmLabel: t('callrules.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteInboundRule(r.id);
			toast.success(t('callrules.inbound_deleted'));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('callrules.action_failed'));
		}
	}

	const columns = $derived<Column<InboundRule>[]>([
		{ id: 'did', label: t('callrules.did'), cell: didCell, primary: true },
		{ id: 'pattern', label: t('callrules.caller_pattern'), cell: patternCell },
		{ id: 'destination', label: t('callrules.destination'), cell: destCell, minWidth: '12rem' },
		{ id: 'position', label: t('callrules.position'), cell: positionCell, align: 'num' },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('callrules.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions'
					} as Column<InboundRule>
				]
			: [])
	]);
</script>

{#snippet didCell(r: InboundRule)}{didNumber(r.did_id)}{#if r.name}<span class="cell-sub">{r.name}</span
		>{/if}{/snippet}
{#snippet patternCell(r: InboundRule)}{r.caller_pattern === 'anonymous'
		? t('callrules.pattern_anonymous')
		: r.caller_pattern === '*'
			? t('callrules.pattern_any')
			: ltr(r.caller_pattern)}{/snippet}
{#snippet destCell(r: InboundRule)}{@const o = destinations.find(
		(x) => x.kind === r.destination.kind && x.id === r.destination.id
	)}{#if o}{@const p = destinationParts(o)}{t('callrules.dest_option', {
			kind: p.kindKey ? t(p.kindKey) : p.kind,
			number: p.number,
			name: p.name || p.number
		})}{:else}{@const kindKey = KIND_KEY[r.destination.kind]}{t('callrules.dest_hidden', {
			kind: kindKey ? t(kindKey) : r.destination.kind,
			id: r.destination.id
		})}{/if}{/snippet}
{#snippet positionCell(r: InboundRule)}{formatNumber(r.position)}{/snippet}
{#snippet actionsCell(r: InboundRule)}
	<MenuButton kebab label={t('callrules.inbound_actions_for', { pattern: r.caller_pattern })}>
		<MenuItem icon={ICONS.edit} onselect={() => (editing = { rule: r })}>{t('callrules.edit')}</MenuItem>
		<MenuDivider />
		<MenuItem icon={ICONS.delete} danger onselect={() => void remove(r)}
			>{t('callrules.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

<section class="section" aria-labelledby="inbound-title">
	<div class="section-head">
		<h2 id="inbound-title">{t('callrules.inbound_title')}</h2>
		{#if canEdit && dids.length}
			<Button class="add-inbound" icon={ICONS.add} onclick={() => (editing = { rule: null })}
				>{t('callrules.add_inbound')}</Button
			>
		{/if}
	</div>
	<p class="note">{t('callrules.inbound_note')}</p>
	{#if dids.length > 1}
		<div class="filter">
			<Select
				aria-label={t('callrules.filter_did')}
				width="host"
				options={[
					{ value: '', label: t('callrules.filter_did_any') },
					...dids.map((d) => ({ value: d.id, label: d.number }))
				]}
				bind:value={did}
			/>
		</div>
	{/if}
	<div class="inbound-table">
		<Table
			rows={rules}
			{columns}
			key={(r) => r.id}
			label={t('callrules.inbound_title')}
			onrowclick={canEdit ? (r) => (editing = { rule: r }) : undefined}
			loading={loading && !rules.length}
			loadingText={t('callrules.loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={did ? t('callrules.inbound_none_match') : t('callrules.inbound_empty')}
		/>
	</div>
</section>

{#if editing}
	<InboundRuleSheet
		rule={editing.rule}
		{dids}
		didId={did}
		onclose={() => (editing = null)}
		onsaved={() => void load()}
	/>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.filter {
		margin-block-end: var(--space-3);
	}
	.inbound-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
		font-weight: 400;
	}
</style>
