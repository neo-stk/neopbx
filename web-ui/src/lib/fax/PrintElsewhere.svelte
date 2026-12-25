<!--
  Prints a fax on another printer than its box's, when the computer that
  has it has been off for long (docs/fax.md, Through a computer).
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { listPrinters, type Fax, type FaxPrinter } from '#lib/api/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import type { FaxStore } from './store.svelte.ts';

	let { fax, store, onclose }: { fax: Fax; store: FaxStore; onclose: () => void } = $props();

	let printers = $state.raw<FaxPrinter[] | null>(null);
	let picked = $state('');
	let busy = $state(false);
	let error = $state('');

	const words = (err: unknown) =>
		err instanceof Error && err.message ? err.message : t('fax.action_failed');

	onMount(() => {
		listPrinters()
			.then((all) => {
				// Those that print now, for this fax's department
				printers = all.filter(
					(p) => !p.problem && (!p.department_id || p.department_id === fax.department_id)
				);
				picked = printers[0]?.id ?? '';
			})
			.catch((err) => {
				printers = [];
				error = words(err);
			});
	});

	async function print() {
		busy = true;
		error = '';
		try {
			await store.print(fax, picked);
			onclose();
		} catch (err) {
			error = words(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog open title={t('fax.print.elsewhere')} class="fax-elsewhere" {onclose} beforeclose={() => !busy}>
	{#if fax.print && fax.print.state !== 'waiting'}
		<p class="look">{t('fax.print.state.unsure', { printer: fax.print.printer_name })}</p>
	{/if}
	{#if !printers}
		<States kind="loading" message={t('settings.fax.printers_title')} />
	{:else if printers.length}
		<RowList label={t('settings.fax.printers_title')}>
			{#each printers as p (p.id)}
				<ListRow title={p.name} sub={p.model} current={picked === p.id} onclick={() => (picked = p.id)} />
			{/each}
		</RowList>
	{:else if !error}
		<p>{t('fax.print.elsewhere_none')}</p>
	{/if}
	<FormStatus message={error} tone="error" />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" {busy} disabled={!picked} onclick={() => void print()}
			>{t('fax.print.action')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.look {
		margin: 0 0 var(--space-4);
	}
</style>
