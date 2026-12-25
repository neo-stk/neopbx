<!--
  Prints a fax on another printer than its box's, in the web caller
  (docs/fax.md, Print by hand). The console has the same in its dialog
  (lib/fax/PrintElsewhere.svelte).
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import type { Fax } from '#lib/api/fax.ts';
	import { Elsewhere, mayBeOut } from '#lib/fax/elsewhere.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Btn from './Btn.svelte';
	import { callerFax } from './fax.svelte.ts';
	import Option from './Option.svelte';
	import Sheet from './Sheet.svelte';
	import { viewport } from './viewport.svelte.ts';

	let { fax, anchor, onclose }: { fax: Fax; anchor: HTMLElement | null; onclose: () => void } = $props();

	const other = untrack(() => new Elsewhere(fax, callerFax));
	onMount(() => void other.load());

	async function print() {
		if (await other.print()) onclose();
	}
</script>

<Sheet
	open
	title={t('fax.print.elsewhere')}
	kind="fax-printer"
	mode={viewport.sheetMode}
	{anchor}
	onclose={() => !other.busy && onclose()}
>
	{#if fax.print && mayBeOut(fax)}
		<p class="look">{t('fax.print.state.unsure', { printer: fax.print.printer_name })}</p>
	{/if}
	{#if other.printers?.length}
		<div role="radiogroup" aria-label={t('settings.fax.printers_title')}>
			{#each other.printers as p (p.id)}
				<Option title={p.name} checked={other.picked === p.id} onpick={() => (other.picked = p.id)} />
			{/each}
		</div>
	{:else if other.printers && !other.error}
		<p>{t('fax.print.elsewhere_none')}</p>
	{/if}
	{#if other.error}<p class="error" role="alert">{other.error}</p>{/if}
	{#snippet foot()}
		<Btn variant="primary" disabled={other.busy || !other.picked} onclick={() => void print()} wide
			>{t('fax.print.action')}</Btn
		>
	{/snippet}
</Sheet>

<style>
	p {
		margin: 0;
	}
	.look {
		margin-bottom: var(--np-space-3);
	}
	.error {
		margin-top: var(--np-space-3);
		color: var(--np-red);
	}
</style>
