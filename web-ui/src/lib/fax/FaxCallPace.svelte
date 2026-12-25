<!--
  How far a fax call is, under its line on the live board and on the call
  screen: the moving bar (FaxMeter) and about how long it still takes.
  Nothing before the first page.
-->
<script lang="ts">
	import type { CallFax } from '#lib/api/calls.ts';
	import { faxCallPace } from './calls.ts';
	import { faxNow, useFaxClock } from './clock.svelte.ts';
	import FaxMeter from './FaxMeter.svelte';
	import { leftText } from './faxes.ts';
	import { leftOf } from './pace.ts';

	let { fax }: { fax: CallFax | null | undefined } = $props();

	const pace = $derived(faxCallPace(fax));
	useFaxClock(() => !!pace?.leftMs);
	const left = $derived(pace ? leftText(leftOf(pace, faxNow())) : '');
</script>

{#if fax && pace}
	<div class="np-fax-call">
		<FaxMeter {pace} pages={fax.page_count} />
		{#if left}<span>{left}</span>{/if}
	</div>
{/if}

<style>
	.np-fax-call {
		display: grid;
		gap: var(--np-space-1, var(--space-1));
		width: 260px;
		max-width: 100%;
		color: var(--np-ink-2, var(--text-muted));
	}
</style>
