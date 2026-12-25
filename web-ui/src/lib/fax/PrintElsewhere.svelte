<!--
  Prints a fax on another printer than its box's, in the console
  (docs/fax.md, Print by hand). The web caller has the same in its sheet
  (lib/caller/FaxPrinterSheet.svelte).
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import type { Fax } from '#lib/api/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import { Elsewhere, mayBeOut } from './elsewhere.svelte.ts';
	import type { FaxStore } from './store.svelte.ts';

	let { fax, store, onclose }: { fax: Fax; store: FaxStore; onclose: () => void } = $props();

	const other = untrack(() => new Elsewhere(fax, store));
	onMount(() => void other.load());

	async function print() {
		if (await other.print()) onclose();
	}
</script>

<Dialog open title={t('fax.print.elsewhere')} class="fax-elsewhere" {onclose} beforeclose={() => !other.busy}>
	{#if fax.print && mayBeOut(fax)}
		<p class="look">{t('fax.print.state.unsure', { printer: fax.print.printer_name })}</p>
	{/if}
	{#if !other.printers}
		<States kind="loading" message={t('settings.fax.printers_title')} />
	{:else if other.printers.length}
		<RowList label={t('settings.fax.printers_title')}>
			{#each other.printers as p (p.id)}
				<ListRow title={p.name} current={other.picked === p.id} onclick={() => (other.picked = p.id)} />
			{/each}
		</RowList>
	{:else if !other.error}
		<p>{t('fax.print.elsewhere_none')}</p>
	{/if}
	<FormStatus message={other.error} tone="error" />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" busy={other.busy} disabled={!other.picked} onclick={() => void print()}
			>{t('fax.print.action')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.look {
		margin: 0 0 var(--space-4);
	}
</style>
