<!--
  Lines › Dial codes (/admin/lines/dial-codes, route.view): every code
  people dial on their phone to start a feature, with the feature's name
  and what it does in the console's words (#323). Someone who may change
  the server's settings (server.config) changes a code or switches it off
  in a sheet, with the refusals of neopbx dial-codes set. A code that
  calls the emergency services is marked; it never runs as itself.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getStatusNames,
		listFeatureCodes,
		type FeatureCode,
		type StatusNames
	} from '#lib/api/forwarding.ts';
	import { featureName, featureWhat } from '#lib/dialcodes/dialcodes.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import DialCodeSheet from './DialCodeSheet.svelte';

	const allowed = can('route.view');
	const canEdit = canWrite('server.config');

	let rows = $state.raw<FeatureCode[]>([]);
	let names = $state.raw<StatusNames | null>(null);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const list = await listFeatureCodes();
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('dialcodes.load_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		untrack(() => void load());
		const ctrl = new AbortController();
		getStatusNames(ctrl.signal).then(
			(n) => (names = n),
			() => {}
		);
		return () => ctrl.abort();
	});

	let editing = $state<FeatureCode | null>(null);

	const nameOf = (c: FeatureCode) => featureName(c.feature, names, t) || c.feature;
	const columns = $derived<Column<FeatureCode>[]>([
		{ id: 'code', label: t('dialcodes.col_code'), cell: codeCell, primary: true, sortValue: (c) => c.code },
		{ id: 'feature', label: t('dialcodes.col_feature'), cell: featureCell, sortValue: nameOf },
		{ id: 'what', label: t('dialcodes.col_what'), cell: whatCell },
		{ id: 'state', label: t('dialcodes.col_state'), cell: stateCell, class: 'col-nowrap' }
	]);
</script>

{#snippet codeCell(c: FeatureCode)}<span class="code">{c.code}</span>{/snippet}
{#snippet featureCell(c: FeatureCode)}{nameOf(c)}{/snippet}
{#snippet whatCell(c: FeatureCode)}{featureWhat(c.feature, names, t)}{/snippet}
{#snippet stateCell(c: FeatureCode)}
	{#if c.emergency_clash}
		<Status tone="warning" label={t('dialcodes.clash')} />
	{:else if c.overlaps}
		<Status
			tone="warning"
			label={t('dialcodes.overlaps', { feature: featureName(c.overlaps, names, t) || c.overlaps })}
		/>
	{:else if c.enabled}
		<Status tone="success" label={t('dialcodes.on')} />
	{:else}
		<Status tone="neutral" label={t('dialcodes.off')} />
	{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide dial-codes-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'lines', t('server.nav.dial_codes'))}</h1>
		</div>
		<EntryTabs area="admin" entry="lines" />
		<ReadOnlyHint writes={['server.config']} />
		<p class="note">{t('dialcodes.note')}</p>
		<Table
			{rows}
			{columns}
			key={(c) => c.id}
			label={t('server.nav.dial_codes')}
			{loading}
			loadingText={t('dialcodes.loading')}
			error={loadError}
			onretry={() => void load()}
			onrowclick={canEdit ? (c) => (editing = c) : undefined}
		/>
	</div>
	{#if editing}
		<DialCodeSheet
			code={editing}
			name={nameOf(editing)}
			onclose={() => (editing = null)}
			onsaved={() => {
				editing = null;
				void load();
			}}
		/>
	{/if}
	<StepUpHost />
{/if}

<style>
	.note {
		margin: 0 0 var(--space-4);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.code {
		font-variant-numeric: tabular-nums;
		font-weight: 600;
	}
</style>
