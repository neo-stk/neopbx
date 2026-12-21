<!--
  Links to other phone systems, a section of Lines › Sites and links
  (/admin/lines/sites, trunk.view; once Bridges): trunks to other phone systems, most often
  a second NeoPBX server (docs/bridges.md). A row says how the bridge
  works, where the other side is, the prefix people dial and whether the
  link holds. Add bridge makes one the other server pairs with and shows
  its pairing code; Pair with a code… makes the bridge that matches another
  server's code. Changes need trunk.edit from a system role; showing a code
  again or a new password asks for the password first.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteBridge,
		getBridgeStatus,
		listBridges,
		newBridgePassword,
		showBridgeCode,
		type Bridge,
		type BridgeStatus,
		type BridgeWithCode
	} from '#lib/api/bridges.ts';
	import { LINK_TEXT, LINK_TONE, MODE_KEY, otherSide, reachLine } from '#lib/bridges/bridges.ts';
	import { allDepartments } from '#lib/api/departments.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import BridgeSheet from './BridgeSheet.svelte';
	import CodeDialog from './BridgeCodeDialog.svelte';
	import PairSheet from './PairSheet.svelte';

	const allowed = can('trunk.view');
	const canEdit = canWrite('trunk.edit');

	let rows = $state.raw<Bridge[]>([]);
	let statuses = $state.raw<Record<string, BridgeStatus>>({});
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await listBridges();
			if (gen !== generation) return;
			rows = list;
			loadError = null;
			const answers = await Promise.allSettled(list.map((b) => getBridgeStatus(b.id)));
			if (gen !== generation) return;
			const next: Record<string, BridgeStatus> = {};
			list.forEach((b, i) => {
				const a = answers[i];
				if (a?.status === 'fulfilled') next[b.id] = a.value;
			});
			statuses = next;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('bridges.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
	});

	/* The names of the departments a bridge may be limited to, when the person may see them */
	let departmentNames = $state.raw<Record<string, string>>({});
	$effect(() => {
		if (!allowed || !can('department.view')) return;
		const ctrl = new AbortController();
		allDepartments(ctrl.signal).then(
			(list) => (departmentNames = Object.fromEntries(list.map((d) => [d.id, d.name]))),
			() => {}
		);
		return () => ctrl.abort();
	});

	let editing = $state.raw<Bridge | 'new' | null>(null);
	let pairing = $state(false);
	let code = $state.raw<BridgeWithCode | null>(null);

	async function showCode(b: Bridge) {
		try {
			code = await withStepUp(() => showBridgeCode(b.id));
		} catch (err) {
			const text = failureText(err, t('bridges.action_failed'));
			if (text) toast.error(text);
		}
	}

	async function renewPassword(b: Bridge) {
		const ok = await confirm({
			title: t('bridges.password_title'),
			message: t('bridges.password_confirm', { name: b.name }),
			confirmLabel: t('bridges.password_do'),
			confirmIcon: ICONS.password
		});
		if (!ok) return;
		try {
			code = await withStepUp(() => newBridgePassword(b.id));
			toast.success(t('bridges.password_done', { name: b.name }));
		} catch (err) {
			const text = failureText(err, t('bridges.action_failed'));
			if (text) toast.error(text);
		}
	}

	async function remove(b: Bridge) {
		const ok = await confirm({
			title: t('bridges.delete_title'),
			message: t('bridges.delete_confirm', { name: b.name }),
			confirmLabel: t('bridges.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteBridge(b.id);
			toast.success(t('bridges.deleted', { name: b.name }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('bridges.action_failed'));
		}
	}

	const columns = $derived<Column<Bridge>[]>([
		{ id: 'name', label: t('bridges.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'other', label: t('bridges.other_side'), cell: otherCell },
		{ id: 'prefix', label: t('bridges.prefix'), cell: prefixCell, class: 'col-nowrap' },
		{ id: 'state', label: t('bridges.state'), cell: stateCell, class: 'col-nowrap' },
		{
			id: 'actions',
			label: t('bridges.actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet nameCell(b: Bridge)}{b.name}<span class="cell-sub">{t(MODE_KEY[b.mode])}</span>{/snippet}
{#snippet otherCell(b: Bridge)}{otherSide(b, t('bridges.registers_here'))}{#if b.peer_name}<span
			class="cell-sub">{t('bridges.peer_name', { name: b.peer_name })}</span
		>{/if}{/snippet}
{#snippet prefixCell(b: Bridge)}{@const reach = reachLine(b, (id) => departmentNames[id])}{#if b.prefix}<span
			class="mono">{b.prefix}</span
		>{:else}<Empty word={t('bridges.no_prefix')} />{/if}<span class="cell-sub"
		>{t(reach.key, reach.values)}</span
	>{/snippet}
{#snippet stateCell(b: Bridge)}
	{@const s = statuses[b.id]}
	{#if !b.enabled}
		<Status tone="neutral" label={t('bridges.off')} />
	{:else if s}
		<Status tone={LINK_TONE[s.link]} label={t(LINK_TEXT[s.link])} />
		{#if s.calls_up}<span class="cell-sub"
				><CountLine
					text={t(pluralKey('bridges.calls_one', 'bridges.calls_other', s.calls_up))}
					values={{ count: s.calls_up }}
				/></span
			>{/if}
	{:else}
		<Empty word={t('bridges.state_unknown')} />
	{/if}
{/snippet}
{#snippet actionsCell(b: Bridge)}
	{#if canEdit}
		<MenuButton kebab label={t('bridges.actions_for', { name: b.name })}>
			<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = b)}
				>{t('bridges.edit')}</MenuItem
			>
			{#if b.mode !== 'register'}
				<MenuItem class="act-code" icon={ICONS.view} onselect={() => void showCode(b)}
					>{t('bridges.show_code')}</MenuItem
				>
			{/if}
			{#if b.mode === 'accept'}
				<MenuItem class="act-password" icon={ICONS.password} onselect={() => void renewPassword(b)}
					>{t('bridges.password_menu')}</MenuItem
				>
			{/if}
			<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(b)}
				>{t('bridges.delete_menu')}</MenuItem
			>
		</MenuButton>
	{/if}
{/snippet}

{#if allowed}
	<section id="links" class="section bridges-page" aria-labelledby="bridges-title">
		<div class="section-head">
			<h2 id="bridges-title">{t('lines.links_title')}</h2>
			{#if canEdit}
				<div class="section-actions">
					<Button class="pair-bridge" size="sm" icon={ICONS.link} onclick={() => (pairing = true)}
						>{t('bridges.pair_menu')}</Button
					>
					<Button class="add-bridge" size="sm" icon={ICONS.add} onclick={() => (editing = 'new')}
						>{t('bridges.add')}</Button
					>
				</div>
			{/if}
		</div>
		<div class="bridges-table">
			<Table
				{rows}
				{columns}
				key={(b) => b.id}
				label={t('lines.links_title')}
				loading={loading && !rows.length}
				loadingText={t('bridges.loading')}
				error={loadError}
				onretry={() => void load()}
				emptyText={t('bridges.empty')}
			/>
		</div>
		<p class="section-note">{t('bridges.how_note')}</p>
	</section>

	{#if editing}
		<BridgeSheet
			bridge={editing === 'new' ? null : editing}
			onclose={() => (editing = null)}
			oncreated={(b) => {
				editing = null;
				code = b;
				void load();
			}}
			onsaved={() => {
				editing = null;
				void load();
			}}
		/>
	{/if}
	{#if pairing}
		<PairSheet
			onclose={() => (pairing = false)}
			onpaired={() => {
				pairing = false;
				void load();
			}}
		/>
	{/if}
	{#if code}
		<CodeDialog bridge={code} onclose={() => (code = null)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.section-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.bridges-table :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.bridges-table :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.mono {
		font-family: var(--mono);
	}
</style>
