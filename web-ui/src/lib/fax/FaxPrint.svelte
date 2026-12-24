<!--
  Where the paper of a fax is (docs/fax.md, Printing): waiting for its
  printer and why, printing, printed, or what a person has to look after.
  Nothing for a fax that was never to be printed.
-->
<script lang="ts">
	import type { Fax } from '#lib/api/fax.ts';
	import { printText } from './faxes.ts';

	let { fax }: { fax: Fax } = $props();

	const line = $derived(printText(fax));
	const look = $derived(!!fax.print && (fax.print.state === 'failed' || fax.print.state === 'unsure'));
</script>

{#if line}
	<p class={['np-fax-print', look && 'look']} role="status">{line}</p>
{/if}

<style>
	.np-fax-print {
		margin: 0;
		color: var(--np-ink-2);
	}
	.look {
		color: var(--np-ink);
		font-weight: 500;
	}
</style>
